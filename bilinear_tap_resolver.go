package task

import (
	"errors"
	"math"
	"sync"
)

var (
	// ErrInvalidTexture 表示纹理注册参数不合法。
	ErrInvalidTexture = errors.New("invalid texture")
	// ErrTextureExists 表示纹理标识已经注册。
	ErrTextureExists = errors.New("texture exists")
	// ErrUnknownTexture 表示纹理标识没有注册。
	ErrUnknownTexture = errors.New("unknown texture")
	// ErrTexelOutOfRange 表示纹素坐标越界。
	ErrTexelOutOfRange = errors.New("texel out of range")
	// ErrInvalidWrap 表示环绕模式不在支持范围。
	ErrInvalidWrap = errors.New("invalid wrap")
	// ErrInvalidFilter 表示过滤模式不在支持范围。
	ErrInvalidFilter = errors.New("invalid filter")
	// ErrInvalidUV 表示 UV 不是有限值。
	ErrInvalidUV = errors.New("invalid uv")
	// ErrInvalidSnapshot 表示快照版本或字段不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// WrapMode 是环绕寻址模式。
type WrapMode int

const (
	// WrapRepeat 按纹理宽度循环。
	WrapRepeat WrapMode = iota
	// WrapMirror 按整数部分奇偶反射。
	WrapMirror
	// WrapBorder 越界时返回边界颜色。
	WrapBorder
)

// FilterMode 是过滤模式。
type FilterMode int

const (
	// FilterNearest 只取最近纹素。
	FilterNearest FilterMode = iota
	// FilterBilinear 取四个纹素做双线性加权。
	FilterBilinear
)

// Rgba 是一个 8 位四分量纹素。
type Rgba struct {
	R, G, B, A uint8
}

// Texel 是一个纹素坐标与取值。
type Texel struct {
	X, Y  int
	Value Rgba
}

// TapResult 是一次查询落到的四个纹素、权重与线性值。
type TapResult struct {
	Texels  [4]Texel
	Weights [4]float64
	Linear  [4]float64
}

// TapStats 是单张纹理的查询计数。
type TapStats struct {
	Resolves int
	Nearest  int
}

// TextureState 是单张纹理的快照。
type TextureState struct {
	ID     string
	Width  int
	Height int
	Srgb   bool
	Wrap   WrapMode
	Border Rgba
	Values []Rgba
}

// SamplerState 是采样器快照。
type SamplerState struct {
	Version  int
	Filter   FilterMode
	Textures []TextureState
	Stats    map[string]TapStats
}

// SamplerConfig 是采样器构造配置。
type SamplerConfig struct {
	Filter FilterMode
	Wrap   WrapMode
	Border Rgba
}

// TapQuad 按环绕与过滤规则解析纹理查询。
type TapQuad struct {
	mu        sync.Mutex
	filter    FilterMode
	defWrap   WrapMode
	defBorder Rgba
	tex       map[string]*textureEntry
	order     []string
	stats     map[string]TapStats
}

type textureEntry struct {
	width  int
	height int
	srgb   bool
	wrap   WrapMode
	border Rgba
	values []Rgba
}

// normalizeFilter 把非法过滤配置收敛到最近邻。
func normalizeFilter(mode FilterMode) FilterMode {
	if mode == FilterNearest || mode == FilterBilinear {
		return mode
	}
	return FilterNearest
}

// normalizeWrap 把非法环绕配置收敛到 repeat。
func normalizeWrap(mode WrapMode) WrapMode {
	if mode == WrapRepeat || mode == WrapMirror || mode == WrapBorder {
		return mode
	}
	return WrapRepeat
}

// finiteUV 报告 u/v 是否都是有限数（NaN 与正负无穷均不合法）。
func finiteUV(u, v float64) bool {
	return !math.IsNaN(u) && !math.IsInf(u, 0) &&
		!math.IsNaN(v) && !math.IsInf(v, 0)
}

// tapGrid 是一次双线性查询在纹素中心坐标系下的起点与小数权重。
type tapGrid struct {
	x0, y0 int
	wx, wy float64
}

// buildTapGrid 按 u*w-0.5、v*h-0.5 求向下取整起点与小数部分。
func buildTapGrid(u, v float64, w, h int) tapGrid {
	fx := u*float64(w) - 0.5
	fy := v*float64(h) - 0.5
	xf := math.Floor(fx)
	yf := math.Floor(fy)
	return tapGrid{
		x0: int(xf),
		y0: int(yf),
		wx: fx - xf,
		wy: fy - yf,
	}
}

// floorMod 是向下取整意义下的取模，结果恒落在 [0, n)，负下标也落到高位。
func floorMod(i, n int) int {
	m := i % n
	if m < 0 {
		m += n
	}
	return m
}

// mapTapIndex 按环绕模式映射原始 tap 下标。
// border 不折叠下标，越界时返回 inRange=false，由调用方改用边界颜色。
func mapTapIndex(i, n int, mode WrapMode) (mapped int, inRange bool) {
	switch mode {
	case WrapMirror:
		period := 2 * n
		m := floorMod(i, period)
		if m >= n {
			m = period - 1 - m
		}
		return m, true
	case WrapBorder:
		if i < 0 || i >= n {
			return i, false
		}
		return i, true
	default:
		return floorMod(i, n), true
	}
}

// srgbToLinear 执行 IEC 61966-2-1 的 sRGB 到线性光解码，输入输出均为 0..1。
func srgbToLinear(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

// tapLinear 求单个 tap 的四个线性分量；sRGB 纹理只解码 R/G/B，A 保持直通。
func tapLinear(value Rgba, srgb bool) [4]float64 {
	linear := [4]float64{
		float64(value.R) / 255.0,
		float64(value.G) / 255.0,
		float64(value.B) / 255.0,
		float64(value.A) / 255.0,
	}
	if srgb {
		linear[0] = srgbToLinear(linear[0])
		linear[1] = srgbToLinear(linear[1])
		linear[2] = srgbToLinear(linear[2])
	}
	return linear
}

// NewTapQuad 用给定配置构造采样器；非法过滤按最近邻、非法默认环绕按 repeat。
func NewTapQuad(cfg SamplerConfig) *TapQuad {
	return &TapQuad{
		filter:    normalizeFilter(cfg.Filter),
		defWrap:   normalizeWrap(cfg.Wrap),
		defBorder: cfg.Border,
		tex:       make(map[string]*textureEntry),
		order:     make([]string, 0),
		stats:     make(map[string]TapStats),
	}
}

// RegisterTexture 注册一张纹理，初始纹素全为 0；默认环绕与边界色取自构造配置。
func (q *TapQuad) RegisterTexture(id string, w, h int, srgb bool) error {
	if id == "" || w <= 0 || h <= 0 {
		return ErrInvalidTexture
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, exists := q.tex[id]; exists {
		return ErrTextureExists
	}
	q.tex[id] = &textureEntry{
		width:  w,
		height: h,
		srgb:   srgb,
		wrap:   q.defWrap,
		border: q.defBorder,
		values: make([]Rgba, w*h),
	}
	q.order = append(q.order, id)
	q.stats[id] = TapStats{}
	return nil
}

// SetTexel 写入一个纹素，坐标必须落在纹理范围内。
func (q *TapQuad) SetTexel(id string, x, y int, v Rgba) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	t, ok := q.tex[id]
	if !ok {
		return ErrUnknownTexture
	}
	if x < 0 || x >= t.width || y < 0 || y >= t.height {
		return ErrTexelOutOfRange
	}
	t.values[y*t.width+x] = v
	return nil
}

// SetSampler 设置纹理的环绕模式与越界使用的四分量边界颜色。
func (q *TapQuad) SetSampler(id string, wrap WrapMode, border [4]uint8) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	t, ok := q.tex[id]
	if !ok {
		return ErrUnknownTexture
	}
	if wrap != WrapRepeat && wrap != WrapMirror && wrap != WrapBorder {
		return ErrInvalidWrap
	}
	t.wrap = wrap
	t.border = Rgba{R: border[0], G: border[1], B: border[2], A: border[3]}
	return nil
}

// SetFilter 切换过滤模式，只接受最近邻与双线性。
func (q *TapQuad) SetFilter(filter FilterMode) error {
	if filter != FilterNearest && filter != FilterBilinear {
		return ErrInvalidFilter
	}
	q.mu.Lock()
	q.filter = filter
	q.mu.Unlock()
	return nil
}

// Filter 返回当前过滤模式。
func (q *TapQuad) Filter() FilterMode {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.filter
}

// Resolve 返回一次双线性查询的四个纹素、权重与四个线性分量。
// tap 顺序固定为左上、右上、左下、右下；权重为横纵小数权重的乘积。
func (q *TapQuad) Resolve(id string, u, v float64) (TapResult, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !finiteUV(u, v) {
		return TapResult{}, ErrInvalidUV
	}
	t, ok := q.tex[id]
	if !ok {
		return TapResult{}, ErrUnknownTexture
	}

	grid := buildTapGrid(u, v, t.width, t.height)
	rawX := [4]int{grid.x0, grid.x0 + 1, grid.x0, grid.x0 + 1}
	rawY := [4]int{grid.y0, grid.y0, grid.y0 + 1, grid.y0 + 1}
	weights := [4]float64{
		(1 - grid.wx) * (1 - grid.wy),
		grid.wx * (1 - grid.wy),
		(1 - grid.wx) * grid.wy,
		grid.wx * grid.wy,
	}

	result := TapResult{Weights: weights}
	var linear [4]float64
	for i := 0; i < 4; i++ {
		mappedX, xInRange := mapTapIndex(rawX[i], t.width, t.wrap)
		mappedY, yInRange := mapTapIndex(rawY[i], t.height, t.wrap)

		var value Rgba
		if t.wrap == WrapBorder && (!xInRange || !yInRange) {
			// 越界 tap 使用边界颜色，权重保持原值，不做重新归一化。
			value = t.border
			result.Texels[i] = Texel{X: rawX[i], Y: rawY[i], Value: value}
		} else {
			value = t.values[mappedY*t.width+mappedX]
			result.Texels[i] = Texel{X: mappedX, Y: mappedY, Value: value}
		}

		tap := tapLinear(value, t.srgb)
		for channel := 0; channel < 4; channel++ {
			linear[channel] += weights[i] * tap[channel]
		}
	}
	result.Linear = linear

	stats := q.stats[id]
	stats.Resolves++
	q.stats[id] = stats
	return result, nil
}

// ResolveNearest 返回最近纹素的整数坐标，坐标同样经过环绕映射。
// 最近点取双线性网格中权重更大的一侧（小数部分达到 0.5 时取靠后的 tap）。
func (q *TapQuad) ResolveNearest(id string, u, v float64) (int, int, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !finiteUV(u, v) {
		return 0, 0, ErrInvalidUV
	}
	t, ok := q.tex[id]
	if !ok {
		return 0, 0, ErrUnknownTexture
	}

	grid := buildTapGrid(u, v, t.width, t.height)
	rawX := grid.x0
	if grid.wx >= 0.5 {
		rawX = grid.x0 + 1
	}
	rawY := grid.y0
	if grid.wy >= 0.5 {
		rawY = grid.y0 + 1
	}
	mappedX, _ := mapTapIndex(rawX, t.width, t.wrap)
	mappedY, _ := mapTapIndex(rawY, t.height, t.wrap)

	stats := q.stats[id]
	stats.Nearest++
	q.stats[id] = stats
	return mappedX, mappedY, nil
}

// TexelValue 读取一个纹素，坐标必须落在纹理范围内。
func (q *TapQuad) TexelValue(id string, x, y int) (Rgba, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	t, ok := q.tex[id]
	if !ok {
		return Rgba{}, ErrUnknownTexture
	}
	if x < 0 || x >= t.width || y < 0 || y >= t.height {
		return Rgba{}, ErrTexelOutOfRange
	}
	return t.values[y*t.width+x], nil
}

// TextureSize 返回纹理宽高。
func (q *TapQuad) TextureSize(id string) (int, int, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	t, ok := q.tex[id]
	if !ok {
		return 0, 0, ErrUnknownTexture
	}
	return t.width, t.height, nil
}

// Stats 返回单张纹理的查询计数；未知纹理返回零值。
func (q *TapQuad) Stats(id string) TapStats {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.stats[id]
}

// ResetStats 清空所有纹理的查询计数。
func (q *TapQuad) ResetStats() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.stats = make(map[string]TapStats)
	for _, id := range q.order {
		q.stats[id] = TapStats{}
	}
	return nil
}

// Snapshot 导出采样器快照：版本 1、过滤模式、按注册顺序的纹理副本与计数。
func (q *TapQuad) Snapshot() (SamplerState, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	st := SamplerState{
		Version:  1,
		Filter:   q.filter,
		Textures: make([]TextureState, 0, len(q.order)),
		Stats:    make(map[string]TapStats, len(q.stats)),
	}
	for _, id := range q.order {
		t := q.tex[id]
		values := make([]Rgba, len(t.values))
		copy(values, t.values)
		st.Textures = append(st.Textures, TextureState{
			ID:     id,
			Width:  t.width,
			Height: t.height,
			Srgb:   t.srgb,
			Wrap:   t.wrap,
			Border: t.border,
			Values: values,
		})
	}
	for id, counts := range q.stats {
		st.Stats[id] = counts
	}
	return st, nil
}

// Restore 校验快照并整体恢复采样器；任何字段不合法都返回 ErrInvalidSnapshot
// 且不改动当前状态。
func (q *TapQuad) Restore(st SamplerState) error {
	if st.Version != 1 {
		return ErrInvalidSnapshot
	}
	seen := make(map[string]struct{}, len(st.Textures))
	for _, texture := range st.Textures {
		if texture.ID == "" || texture.Width <= 0 || texture.Height <= 0 {
			return ErrInvalidSnapshot
		}
		if _, duplicated := seen[texture.ID]; duplicated {
			return ErrInvalidSnapshot
		}
		seen[texture.ID] = struct{}{}
		if len(texture.Values) != texture.Width*texture.Height {
			return ErrInvalidSnapshot
		}
		if texture.Wrap != WrapRepeat && texture.Wrap != WrapMirror && texture.Wrap != WrapBorder {
			return ErrInvalidSnapshot
		}
	}

	filter := normalizeFilter(st.Filter)
	textures := make(map[string]*textureEntry, len(st.Textures))
	order := make([]string, 0, len(st.Textures))
	stats := make(map[string]TapStats, len(st.Textures))
	for _, texture := range st.Textures {
		values := make([]Rgba, len(texture.Values))
		copy(values, texture.Values)
		textures[texture.ID] = &textureEntry{
			width:  texture.Width,
			height: texture.Height,
			srgb:   texture.Srgb,
			wrap:   texture.Wrap,
			border: texture.Border,
			values: values,
		}
		order = append(order, texture.ID)
		if counts, ok := st.Stats[texture.ID]; ok {
			stats[texture.ID] = counts
		} else {
			stats[texture.ID] = TapStats{}
		}
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	q.filter = filter
	q.tex = textures
	q.order = order
	q.stats = stats
	return nil
}
