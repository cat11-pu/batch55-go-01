package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数或状态不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidDepthRange 表示深度范围不在允许的两组之内。
	ErrInvalidDepthRange = errors.New("invalid depth range")
	// ErrDegenerate 表示输入几何退化。
	ErrDegenerate = errors.New("degenerate geometry")
	// ErrTooFewVertices 表示输入环的顶点数不足。
	ErrTooFewVertices = errors.New("too few vertices")
	// ErrInvalidParameter 表示边号或插值参数越界。
	ErrInvalidParameter = errors.New("invalid parameter")
)

// Vec4 是齐次坐标。
type Vec4 struct {
	X float64
	Y float64
	Z float64
	W float64
}

// Vec2 是二维贴图坐标。
type Vec2 struct {
	U float64
	V float64
}

// Vertex 是带属性与颜色的裁剪顶点。
type Vertex struct {
	Pos   Vec4
	UV    Vec2
	Color [4]float64
}

// Ring 是裁剪输出的凸多边形环。
type Ring []Vertex

// ClipConfig 是裁剪器的深度范围与额外顶点配置。
type ClipConfig struct {
	MinDepth float64
	MaxDepth float64
}

// ClipStats 是裁剪计数视图。
type ClipStats struct {
	TriangleClips int
	RingClips     int
	MaxOutput     int
	Dropped       int
}

// ClipPolygon 负责齐次空间的多平面裁剪与属性插值。
type ClipPolygon struct {
	cfg ClipConfig
}

// NewClipPolygon 用给定配置建立裁剪器。
func NewClipPolygon(cfg ClipConfig) *ClipPolygon {
	return &ClipPolygon{cfg: cfg}
}

// SetDepthRange 切换深度范围。
func (c *ClipPolygon) SetDepthRange(min, max float64) error {
	return errNotImplemented
}

// ClipTriangle 裁剪一个三角形。
func (c *ClipPolygon) ClipTriangle(a, b, c2 Vertex) (Ring, error) {
	return nil, errNotImplemented
}

// ClipRing 裁剪一个凸多边形环。
func (c *ClipPolygon) ClipRing(ring []Vertex) (Ring, error) {
	return nil, errNotImplemented
}

// AttributeAt 返回环上某条边在参数 t 处的插值顶点。
func (c *ClipPolygon) AttributeAt(ring []Vertex, edge int, t float64) (Vertex, error) {
	return Vertex{}, errNotImplemented
}

// WindingOf 返回环的绕序，逆时针为 1、顺时针为 -1。
func (c *ClipPolygon) WindingOf(ring []Vertex) (int, error) {
	return 0, errNotImplemented
}

// VertexCount 返回环的顶点数。
func (c *ClipPolygon) VertexCount(ring []Vertex) int {
	return 0
}

// MaxRingVertices 返回给定输入顶点数对应的输出上限。
func (c *ClipPolygon) MaxRingVertices(input int) int {
	return 0
}

// Reset 清空累计计数。
func (c *ClipPolygon) Reset() {}

// Stats 返回裁剪计数。
func (c *ClipPolygon) Stats() ClipStats {
	return ClipStats{}
}
