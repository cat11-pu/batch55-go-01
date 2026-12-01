package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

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
	mu     sync.Mutex
	filter FilterMode
	tex    map[string]*textureEntry
	order  []string
	stats  map[string]TapStats
}

type textureEntry struct {
	width  int
	height int
	srgb   bool
	wrap   WrapMode
	border Rgba
	values []Rgba
}

// NewTapQuad 用给定配置构造采样器。
func NewTapQuad(cfg SamplerConfig) *TapQuad { return &TapQuad{} }

// RegisterTexture 注册一张纹理。
func (q *TapQuad) RegisterTexture(id string, w, h int, srgb bool) error {
	return errNotImplemented
}

// SetTexel 写入一个纹素。
func (q *TapQuad) SetTexel(id string, x, y int, v Rgba) error { return errNotImplemented }

// SetSampler 设置纹理的环绕模式与边界颜色。
func (q *TapQuad) SetSampler(id string, wrap WrapMode, border [4]uint8) error {
	return errNotImplemented
}

// SetFilter 切换过滤模式。
func (q *TapQuad) SetFilter(filter FilterMode) error { return errNotImplemented }

// Filter 返回当前过滤模式。
func (q *TapQuad) Filter() FilterMode { return FilterNearest }

// Resolve 返回一次双线性查询的四个纹素、权重与线性值。
func (q *TapQuad) Resolve(id string, u, v float64) (TapResult, error) {
	return TapResult{}, errNotImplemented
}

// ResolveNearest 返回最近纹素坐标。
func (q *TapQuad) ResolveNearest(id string, u, v float64) (int, int, error) {
	return 0, 0, errNotImplemented
}

// TexelValue 读取一个纹素。
func (q *TapQuad) TexelValue(id string, x, y int) (Rgba, error) {
	return Rgba{}, errNotImplemented
}

// TextureSize 返回纹理尺寸。
func (q *TapQuad) TextureSize(id string) (int, int, error) { return 0, 0, errNotImplemented }

// Stats 返回单张纹理的查询计数。
func (q *TapQuad) Stats(id string) TapStats { return TapStats{} }

// ResetStats 清空所有查询计数。
func (q *TapQuad) ResetStats() error { return errNotImplemented }

// Snapshot 导出采样器快照。
func (q *TapQuad) Snapshot() (SamplerState, error) { return SamplerState{}, errNotImplemented }

// Restore 从快照恢复采样器。
func (q *TapQuad) Restore(st SamplerState) error { return errNotImplemented }
