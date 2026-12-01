package task

import (
	"errors"
	"math"
	"sync"
)

var (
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
	width := cfg.Width
	if width <= 0 {
		width = 1
	}
	height := cfg.Height
	if height <= 0 {
		height = 1
	}
	return &BlendLayer{
		width:      width,
		height:     height,
		background: cfg.Background,
		layers:     make([]LayerSpec, 0),
		contrib:    make([]int, 0),
	}
}

// validateSpec 校验图层参数，模式非法优先于不透明度非法返回。
func validateSpec(spec LayerSpec) error {
	if spec.Mode < ModeNormal || spec.Mode > ModeOverlay {
		return ErrInvalidMode
	}
	if math.IsNaN(spec.Opacity) || math.IsInf(spec.Opacity, 0) || spec.Opacity < 0 || spec.Opacity > 1 {
		return ErrInvalidOpacity
	}
	return nil
}

// AddLayer 追加一张图层并返回下标。
func (b *BlendLayer) AddLayer(spec LayerSpec) (int, error) {
	if err := validateSpec(spec); err != nil {
		return 0, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	index := len(b.layers)
	b.layers = append(b.layers, spec)
	b.contrib = append(b.contrib, 0)
	return index, nil
}

// SetLayer 替换指定下标的图层。
func (b *BlendLayer) SetLayer(index int, spec LayerSpec) error {
	if err := validateSpec(spec); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if index < 0 || index >= len(b.layers) {
		return ErrLayerNotFound
	}
	b.layers[index] = spec
	return nil
}

// RemoveLayer 删除指定下标的图层。
func (b *BlendLayer) RemoveLayer(index int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if index < 0 || index >= len(b.layers) {
		return ErrLayerNotFound
	}
	b.layers = append(b.layers[:index], b.layers[index+1:]...)
	b.contrib = append(b.contrib[:index], b.contrib[index+1:]...)
	return nil
}

// LayerCount 返回当前图层数。
func (b *BlendLayer) LayerCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.layers)
}

// blendChannel 按模式求单个通道的混合值，全程保留浮点。
func blendChannel(mode BlendMode, source, destination float64) float64 {
	switch mode {
	case ModeMultiply:
		return source * destination / 255
	case ModeScreen:
		return 255 - (255-source)*(255-destination)/255
	case ModeOverlay:
		if destination <= 127 {
			return 2 * source * destination / 255
		}
		return 255 - 2*(255-source)*(255-destination)/255
	default:
		return source
	}
}

// clamp8 做唯一一次四舍五入（floor(v+0.5)）并钳到 0..255。
func clamp8(value float64) uint8 {
	rounded := math.Floor(value + 0.5)
	if rounded < 0 {
		return 0
	}
	if rounded > 255 {
		return 255
	}
	return uint8(rounded)
}

// blendPixel 对单个像素自底向上叠加所有图层，返回最终颜色。
func (b *BlendLayer) blendPixel() Rgba {
	current := b.background
	for index, layer := range b.layers {
		if !layer.Visible {
			continue
		}
		b.contrib[index]++
		destination := [3]float64{float64(current.R), float64(current.G), float64(current.B)}
		source := [3]float64{float64(layer.Fill.R), float64(layer.Fill.G), float64(layer.Fill.B)}
		output := [3]float64{}
		for channel := 0; channel < 3; channel++ {
			blended := blendChannel(layer.Mode, source[channel], destination[channel])
			output[channel] = destination[channel] + (blended-destination[channel])*layer.Opacity
		}
		current = Rgba{R: clamp8(output[0]), G: clamp8(output[1]), B: clamp8(output[2])}
	}
	return current
}

// compositeLocked 是整幅与局部合成共用的串行实现，调用方必须持有锁。
func (b *BlendLayer) compositeLocked(rect Rect) (Canvas, error) {
	x0 := max(rect.X0, 0)
	y0 := max(rect.Y0, 0)
	x1 := min(rect.X1, b.width)
	y1 := min(rect.Y1, b.height)
	if x0 >= x1 || y0 >= y1 {
		return Canvas{}, ErrEmptyRect
	}

	for index := range b.contrib {
		b.contrib[index] = 0
	}

	width := x1 - x0
	height := y1 - y0
	canvas := Canvas{
		Width:  width,
		Height: height,
		Pixels: make([]Rgba, 0, width*height),
	}
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			canvas.Pixels = append(canvas.Pixels, b.blendPixel())
		}
	}
	return canvas, nil
}

// Composite 合成整张画布。
func (b *BlendLayer) Composite() (Canvas, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.compositeLocked(Rect{X0: 0, Y0: 0, X1: b.width, Y1: b.height})
}

// CompositeRect 只合成给定矩形与画布的交集。
func (b *BlendLayer) CompositeRect(rect Rect) (Canvas, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.compositeLocked(rect)
}

// LayerStats 返回每层最近一次合成的贡献计数。
func (b *BlendLayer) LayerStats() []LayerStat {
	b.mu.Lock()
	defer b.mu.Unlock()
	stats := make([]LayerStat, len(b.layers))
	for index, layer := range b.layers {
		stats[index] = LayerStat{
			Index:         index,
			Mode:          layer.Mode,
			Opacity:       layer.Opacity,
			Visible:       layer.Visible,
			Contributions: b.contrib[index],
		}
	}
	return stats
}

// Reset 清空图层并恢复背景。
func (b *BlendLayer) Reset() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.layers = make([]LayerSpec, 0)
	b.contrib = make([]int, 0)
	return nil
}

// Snapshot 导出层栈快照。
func (b *BlendLayer) Snapshot() (BlendState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	layers := make([]LayerSpec, len(b.layers))
	copy(layers, b.layers)
	return BlendState{
		Version:    1,
		Width:      b.width,
		Height:     b.height,
		Background: b.background,
		Layers:     layers,
	}, nil
}

// Restore 从快照恢复层栈。
func (b *BlendLayer) Restore(st BlendState) error {
	if st.Version != 1 || st.Width <= 0 || st.Height <= 0 {
		return ErrInvalidSnapshot
	}
	for _, layer := range st.Layers {
		if err := validateSpec(layer); err != nil {
			return ErrInvalidSnapshot
		}
	}

	layers := make([]LayerSpec, len(st.Layers))
	copy(layers, st.Layers)

	b.mu.Lock()
	defer b.mu.Unlock()
	b.width = st.Width
	b.height = st.Height
	b.background = st.Background
	b.layers = layers
	b.contrib = make([]int, len(layers))
	return nil
}
