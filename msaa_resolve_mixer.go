package task

import (
	"errors"
	"math"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidSampleCount 表示样本数不在 1、2、4、8 之内。
	ErrInvalidSampleCount = errors.New("invalid sample count")
	// ErrInvalidExtent 表示像素范围不合法。
	ErrInvalidExtent = errors.New("invalid extent")
	// ErrInvalidSample 表示样本下标越界。
	ErrInvalidSample = errors.New("invalid sample")
	// ErrOutOfBounds 表示像素坐标越界。
	ErrOutOfBounds = errors.New("out of bounds")
	// ErrInvalidColor 表示颜色分量越界或非有限。
	ErrInvalidColor = errors.New("invalid color")
	// ErrInvalidRect 表示解析矩形不合法。
	ErrInvalidRect = errors.New("invalid rect")
)

// Color 是一个线性或编码的分量颜色。
type Color struct {
	R, G, B float64
}

// ResolveConfig 保存解析器的初始配置。
type ResolveConfig struct {
	SampleCount int
	SRGB        bool
	Background  Color
	Width       int
	Height      int
}

// ResolveStats 记录写入与解析计数。
type ResolveStats struct {
	Pixels         int
	Samples        int
	Resolved       int
	BackgroundHits int
}

// ResolveMix 把多重采样颜色合成为单采样颜色。
type ResolveMix struct {
	mu    sync.Mutex
	n     int
	srgb  bool
	bg    Color
	w, h  int
	pix   map[int]*pixel
	stats ResolveStats
}

type pixel struct {
	colors [8]Color
	mask   uint8
}

// NewResolveMix 用给定配置构造解析器。
func NewResolveMix(cfg ResolveConfig) *ResolveMix {
	n := cfg.SampleCount
	switch n {
	case 1, 2, 4, 8:
	default:
		n = 4
	}

	r := &ResolveMix{n: n, srgb: cfg.SRGB, bg: cfg.Background}
	if cfg.Width > 0 && cfg.Height > 0 {
		r.w, r.h = cfg.Width, cfg.Height
		r.stats.Pixels = r.w * r.h
	}
	return r
}

// SampleCount 返回每像素样本数。
func (r *ResolveMix) SampleCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.n
}

// SetSampleCount 设置每像素样本数。
func (r *ResolveMix) SetSampleCount(n int) error {
	if !validSampleCount(n) {
		return ErrInvalidSampleCount
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.n = n
	r.pix = nil
	return nil
}

// SRGB 返回是否按 sRGB 目标解析。
func (r *ResolveMix) SRGB() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.srgb
}

// SetSRGB 设置是否按 sRGB 目标解析。
func (r *ResolveMix) SetSRGB(on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.srgb = on
}

// SetExtent 设置像素范围。
func (r *ResolveMix) SetExtent(w, h int) error {
	if w <= 0 || h <= 0 || w > 8192 || h > 8192 {
		return ErrInvalidExtent
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.w, r.h = w, h
	r.pix = nil
	r.stats.Pixels = w * h
	return nil
}

// SetBackground 设置未覆盖像素的背景色。
func (r *ResolveMix) SetBackground(c Color) error {
	if !validColor(c) {
		return ErrInvalidColor
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.bg = c
	return nil
}

// Background 返回当前背景色。
func (r *ResolveMix) Background() Color {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.bg
}

// WriteSample 写入一个样本颜色并置位掩码。
func (r *ResolveMix) WriteSample(x, y, i int, c Color) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !r.inBounds(x, y) {
		return ErrOutOfBounds
	}
	if i < 0 || i >= r.n {
		return ErrInvalidSample
	}
	if !validColor(c) {
		return ErrInvalidColor
	}

	key := y*r.w + x
	p := r.pix[key]
	if p == nil {
		if r.pix == nil {
			r.pix = make(map[int]*pixel)
		}
		p = &pixel{}
		r.pix[key] = p
	}
	p.colors[i] = c
	p.mask |= uint8(1) << uint(i)
	r.stats.Samples++
	return nil
}

// MaskOf 返回像素的样本掩码。
func (r *ResolveMix) MaskOf(x, y int) (uint8, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !r.inBounds(x, y) {
		return 0, ErrOutOfBounds
	}
	if p := r.pix[y*r.w+x]; p != nil {
		return p.mask, nil
	}
	return 0, nil
}

// SampleAt 返回像素某个样本的颜色与是否已写入。
func (r *ResolveMix) SampleAt(x, y, i int) (Color, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !r.inBounds(x, y) || i < 0 || i >= r.n {
		return Color{}, false
	}
	p := r.pix[y*r.w+x]
	if p == nil || p.mask&(uint8(1)<<uint(i)) == 0 {
		return Color{}, false
	}
	return p.colors[i], true
}

// ResolvePixel 解析单个像素。
func (r *ResolveMix) ResolvePixel(x, y int) (Color, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !r.inBounds(x, y) {
		return Color{}, ErrOutOfBounds
	}
	return r.resolvePixelLocked(x, y), nil
}

// ResolveRect 按行优先解析矩形区域。
func (r *ResolveMix) ResolveRect(x0, y0, x1, y1 int) ([]Color, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if x0 < 0 || y0 < 0 || x1 > r.w || y1 > r.h || x0 >= x1 || y0 >= y1 {
		return nil, ErrInvalidRect
	}

	out := make([]Color, 0, (x1-x0)*(y1-y0))
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			out = append(out, r.resolvePixelLocked(x, y))
		}
	}
	return out, nil
}

// Clear 清空样本与统计。
func (r *ResolveMix) Clear() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.pix = nil
	r.stats = ResolveStats{Pixels: r.w * r.h}
}

// Stats 返回累计统计。
func (r *ResolveMix) Stats() ResolveStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stats
}

func (r *ResolveMix) inBounds(x, y int) bool {
	return x >= 0 && y >= 0 && x < r.w && y < r.h
}

func (r *ResolveMix) resolvePixelLocked(x, y int) Color {
	r.stats.Resolved++

	p := r.pix[y*r.w+x]
	if p == nil || p.mask == 0 {
		r.stats.BackgroundHits++
		return r.bg
	}

	var sum Color
	count := 0
	for i := 0; i < r.n; i++ {
		if p.mask&(uint8(1)<<uint(i)) == 0 {
			continue
		}
		c := p.colors[i]
		if r.srgb {
			c.R = srgbToLinear(c.R)
			c.G = srgbToLinear(c.G)
			c.B = srgbToLinear(c.B)
		}
		sum.R += c.R
		sum.G += c.G
		sum.B += c.B
		count++
	}

	inv := 1.0 / float64(count)
	sum.R *= inv
	sum.G *= inv
	sum.B *= inv
	if r.srgb {
		sum.R = linearToSRGB(sum.R)
		sum.G = linearToSRGB(sum.G)
		sum.B = linearToSRGB(sum.B)
	}
	return sum
}

func validSampleCount(n int) bool {
	return n == 1 || n == 2 || n == 4 || n == 8
}

func validColor(c Color) bool {
	return validComponent(c.R) && validComponent(c.G) && validComponent(c.B)
}

func validComponent(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && v <= 1
}

func srgbToLinear(v float64) float64 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func linearToSRGB(v float64) float64 {
	if v <= 0.0031308 {
		return 12.92 * v
	}
	return 1.055*math.Pow(v, 1.0/2.4) - 0.055
}
