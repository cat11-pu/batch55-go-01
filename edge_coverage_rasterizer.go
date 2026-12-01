package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidSubpixel 表示子像素位数不在 1 到 8 之间。
	ErrInvalidSubpixel = errors.New("invalid subpixel bits")
	// ErrInvalidScissor 表示裁剪矩形不是非空矩形。
	ErrInvalidScissor = errors.New("invalid scissor")
	// ErrInvalidTile 表示 tile 不是非空矩形。
	ErrInvalidTile = errors.New("invalid tile")
	// ErrInvalidSnapshot 表示快照版本或字段不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// Vertex 是三角形顶点，单位为像素。
type Vertex struct {
	X, Y float64
}

// Triangle 保存三个顶点。
type Triangle struct {
	A, B, C Vertex
}

// Tile 是一个像素块，区间按左闭右开理解。
type Tile struct {
	X0, Y0, X1, Y1 int
}

// Coverage 是一个被覆盖的像素坐标。
type Coverage struct {
	X, Y int
}

// RasterConfig 是光栅化配置。
type RasterConfig struct {
	SubpixelBits int
	Scissor      [4]int
}

// RasterStats 记录累计统计。
type RasterStats struct {
	Triangles int
	Pixels    int
	Discarded int
}

// RasterState 是配置与统计快照。
type RasterState struct {
	Version      int
	SubpixelBits int
	Scissor      [4]int
	ScissorOn    bool
	Stats        RasterStats
}

// SpanCoverage 按边函数输出三角形覆盖像素。
type SpanCoverage struct {
	mu        sync.Mutex
	bits      int
	scissor   [4]int
	scissorOn bool
	stats     RasterStats
}

// NewSpanCoverage 用给定配置构造光栅化器。
func NewSpanCoverage(cfg RasterConfig) *SpanCoverage {
	return &SpanCoverage{bits: cfg.SubpixelBits, scissor: cfg.Scissor}
}

// SetSubpixel 设置子像素位数。
func (s *SpanCoverage) SetSubpixel(bits int) error { return errNotImplemented }

// Subpixel 返回当前子像素位数。
func (s *SpanCoverage) Subpixel() int { return 0 }

// SetScissor 设置裁剪矩形。
func (s *SpanCoverage) SetScissor(x0, y0, x1, y1 int) error { return errNotImplemented }

// ClearScissor 关闭裁剪。
func (s *SpanCoverage) ClearScissor() {}

// Scissor 返回当前裁剪矩形与是否启用。
func (s *SpanCoverage) Scissor() ([4]int, bool) { return [4]int{}, false }

// Rasterize 在 tile 内输出覆盖像素。
func (s *SpanCoverage) Rasterize(t Triangle, tile Tile) ([]Coverage, error) {
	return nil, errNotImplemented
}

// Coverage 输出整个三角形受裁剪约束后的覆盖像素。
func (s *SpanCoverage) Coverage(t Triangle) ([]Coverage, error) {
	return nil, errNotImplemented
}

// Count 返回覆盖像素数，不改变统计。
func (s *SpanCoverage) Count(t Triangle) int { return 0 }

// TileMask 返回 8x8 tile 网格的覆盖位图。
func (s *SpanCoverage) TileMask(t Triangle, tilesX, tilesY int) []uint64 { return nil }

// Stats 返回累计统计。
func (s *SpanCoverage) Stats() RasterStats { return RasterStats{} }

// Reset 清空统计。
func (s *SpanCoverage) Reset() error { return errNotImplemented }

// Snapshot 导出配置与统计快照。
func (s *SpanCoverage) Snapshot() (RasterState, error) {
	return RasterState{}, errNotImplemented
}

// Restore 从快照恢复配置与统计。
func (s *SpanCoverage) Restore(st RasterState) error { return errNotImplemented }
