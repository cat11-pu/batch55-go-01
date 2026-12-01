package task

import (
	"errors"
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
	return &ResolveMix{n: cfg.SampleCount, srgb: cfg.SRGB, bg: cfg.Background, w: cfg.Width, h: cfg.Height}
}

// SampleCount 返回每像素样本数。
func (r *ResolveMix) SampleCount() int { return 0 }

// SetSampleCount 设置每像素样本数。
func (r *ResolveMix) SetSampleCount(n int) error { return errNotImplemented }

// SRGB 返回是否按 sRGB 目标解析。
func (r *ResolveMix) SRGB() bool { return false }

// SetSRGB 设置是否按 sRGB 目标解析。
func (r *ResolveMix) SetSRGB(on bool) {}

// SetExtent 设置像素范围。
func (r *ResolveMix) SetExtent(w, h int) error { return errNotImplemented }

// SetBackground 设置未覆盖像素的背景色。
func (r *ResolveMix) SetBackground(c Color) error { return errNotImplemented }

// Background 返回当前背景色。
func (r *ResolveMix) Background() Color { return Color{} }

// WriteSample 写入一个样本颜色并置位掩码。
func (r *ResolveMix) WriteSample(x, y, i int, c Color) error { return errNotImplemented }

// MaskOf 返回像素的样本掩码。
func (r *ResolveMix) MaskOf(x, y int) (uint8, error) { return 0, errNotImplemented }

// SampleAt 返回像素某个样本的颜色与是否已写入。
func (r *ResolveMix) SampleAt(x, y, i int) (Color, bool) { return Color{}, false }

// ResolvePixel 解析单个像素。
func (r *ResolveMix) ResolvePixel(x, y int) (Color, error) { return Color{}, errNotImplemented }

// ResolveRect 按行优先解析矩形区域。
func (r *ResolveMix) ResolveRect(x0, y0, x1, y1 int) ([]Color, error) {
	return nil, errNotImplemented
}

// Clear 清空样本与统计。
func (r *ResolveMix) Clear() {}

// Stats 返回累计统计。
func (r *ResolveMix) Stats() ResolveStats { return ResolveStats{} }
