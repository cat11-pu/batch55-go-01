package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidMode 表示混合模式不在支持范围。
	ErrInvalidMode = errors.New("invalid blend mode")
	// ErrInvalidOpacity 表示不透明度不是 0 到 1 的有限值。
	ErrInvalidOpacity = errors.New("invalid opacity")
	// ErrLayerNotFound 表示层下标越界。
	ErrLayerNotFound = errors.New("layer not found")
	// ErrEmptyRect 表示合成矩形为空。
	ErrEmptyRect = errors.New("empty rect")
	// ErrInvalidSnapshot 表示快照版本或字段不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// Rgba 是一个 8 位三分量颜色。
type Rgba struct {
	R, G, B uint8
}

// BlendMode 是图层混合模式。
type BlendMode int

const (
	// ModeNormal 直接使用源色。
	ModeNormal BlendMode = iota
	// ModeMultiply 正片叠底。
	ModeMultiply
	// ModeScreen 滤色。
	ModeScreen
	// ModeOverlay 叠加，低半区与高半区公式不同。
	ModeOverlay
)

// LayerSpec 描述一张纯色图层的混合参数。
type LayerSpec struct {
	Mode    BlendMode
	Opacity float64
	Visible bool
	Fill    Rgba
}

// LayerStat 是单层的最近一次合成统计。
type LayerStat struct {
	Index         int
	Mode          BlendMode
	Opacity       float64
	Visible       bool
	Contributions int
}

// Rect 是一个像素矩形，区间按左闭右开理解。
type Rect struct {
	X0, Y0, X1, Y1 int
}

// Canvas 是合成结果。
type Canvas struct {
	Width, Height int
	Pixels        []Rgba
}

// BlendConfig 是画布配置。
type BlendConfig struct {
	Width, Height int
	Background    Rgba
}

// BlendState 是层栈快照。
type BlendState struct {
	Version    int
	Width      int
	Height     int
	Background Rgba
	Layers     []LayerSpec
}

// BlendLayer 按层序叠加纯色图层。
type BlendLayer struct {
	mu         sync.Mutex
	width      int
	height     int
	background Rgba
	layers     []LayerSpec
	contrib    []int
}

// NewBlendLayer 用给定配置构造合成器。
func NewBlendLayer(cfg BlendConfig) *BlendLayer {
	return &BlendLayer{width: cfg.Width, height: cfg.Height, background: cfg.Background}
}

// AddLayer 追加一张图层并返回下标。
func (b *BlendLayer) AddLayer(spec LayerSpec) (int, error) { return 0, errNotImplemented }

// SetLayer 替换指定下标的图层。
func (b *BlendLayer) SetLayer(index int, spec LayerSpec) error { return errNotImplemented }

// RemoveLayer 删除指定下标的图层。
func (b *BlendLayer) RemoveLayer(index int) error { return errNotImplemented }

// LayerCount 返回当前图层数。
func (b *BlendLayer) LayerCount() int { return 0 }

// Composite 合成整张画布。
func (b *BlendLayer) Composite() (Canvas, error) { return Canvas{}, errNotImplemented }

// CompositeRect 只合成给定矩形与画布的交集。
func (b *BlendLayer) CompositeRect(rect Rect) (Canvas, error) {
	return Canvas{}, errNotImplemented
}

// LayerStats 返回每层最近一次合成的贡献计数。
func (b *BlendLayer) LayerStats() []LayerStat { return nil }

// Reset 清空图层并恢复背景。
func (b *BlendLayer) Reset() error { return errNotImplemented }

// Snapshot 导出层栈快照。
func (b *BlendLayer) Snapshot() (BlendState, error) { return BlendState{}, errNotImplemented }

// Restore 从快照恢复层栈。
func (b *BlendLayer) Restore(st BlendState) error { return errNotImplemented }
