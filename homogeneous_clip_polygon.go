package task

import (
	"errors"
	"math"
	"sync"
)

var (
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

const (
	// clipEpsilon 是几何判读的基础容差。
	clipEpsilon = 1e-12
	// clipPlanes 是齐次空间裁剪平面的数量。
	clipPlanes = 6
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
	mu    sync.Mutex
	cfg   ClipConfig
	busy  bool
	stats ClipStats
}

// NewClipPolygon 用给定配置建立裁剪器。
func NewClipPolygon(cfg ClipConfig) *ClipPolygon {
	if !validDepthRange(cfg.MinDepth, cfg.MaxDepth) {
		cfg.MinDepth = -1
		cfg.MaxDepth = 1
	}
	return &ClipPolygon{cfg: cfg}
}

// SetDepthRange 切换深度范围。
func (c *ClipPolygon) SetDepthRange(min, max float64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.busy {
		return ErrInvalidInput
	}
	if !validDepthRange(min, max) {
		return ErrInvalidDepthRange
	}
	c.cfg.MinDepth = min
	c.cfg.MaxDepth = max
	return nil
}

// validDepthRange 仅接受负一到一与零到一两组深度范围。
func validDepthRange(min, max float64) bool {
	if min == -1 && max == 1 {
		return true
	}
	if min == 0 && max == 1 {
		return true
	}
	return false
}

// beginClip 在裁剪主路径上锁定配置，禁止并发的深度范围切换。
func (c *ClipPolygon) beginClip() bool {
	c.mu.Lock()
	if c.busy {
		c.mu.Unlock()
		return false
	}
	c.busy = true
	return true
}

// endClip 解除配置锁定。
func (c *ClipPolygon) endClip() {
	c.busy = false
	c.mu.Unlock()
}

// planeFunc 是单个齐次裁剪平面的平面函数，保留侧取值不小于零。
type planeFunc func(Vertex) float64

// clipPlanesInOrder 按近、远、左、右、下、上的固定顺序返回平面函数。
func clipPlanesInOrder(cfg ClipConfig) [clipPlanes]planeFunc {
	return [clipPlanes]planeFunc{
		func(v Vertex) float64 { return v.Pos.Z - cfg.MinDepth*v.Pos.W },
		func(v Vertex) float64 { return cfg.MaxDepth*v.Pos.W - v.Pos.Z },
		func(v Vertex) float64 { return v.Pos.W + v.Pos.X },
		func(v Vertex) float64 { return v.Pos.W - v.Pos.X },
		func(v Vertex) float64 { return v.Pos.W + v.Pos.Y },
		func(v Vertex) float64 { return v.Pos.W - v.Pos.Y },
	}
}

// clipAgainstPlane 用 Sutherland-Hodgman 方式对单个平面裁剪凸环，保持输入绕序。
func clipAgainstPlane(ring []Vertex, f planeFunc) []Vertex {
	if len(ring) == 0 {
		return nil
	}
	out := make([]Vertex, 0, len(ring)+1)
	previous := ring[len(ring)-1]
	previousValue := f(previous)
	for _, current := range ring {
		currentValue := f(current)
		currentInside := currentValue >= 0
		previousInside := previousValue >= 0
		switch {
		case currentInside && previousInside:
			out = append(out, current)
		case currentInside && !previousInside:
			out = append(out, intersectVertex(previous, current, previousValue, currentValue), current)
		case !currentInside && previousInside:
			out = append(out, intersectVertex(previous, current, previousValue, currentValue))
		}
		previous = current
		previousValue = currentValue
	}
	return out
}

// intersectVertex 按两端平面函数值求参数并线性插值全部属性。
func intersectVertex(start, end Vertex, startValue, endValue float64) Vertex {
	denominator := startValue - endValue
	t := 0.0
	if math.Abs(denominator) > clipEpsilon {
		t = startValue / denominator
	}
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return lerpVertex(start, end, t)
}

// lerpVertex 用同一参数对位置、UV 与颜色做线性插值。
func lerpVertex(start, end Vertex, t float64) Vertex {
	oneMinusT := 1 - t
	return Vertex{
		Pos: Vec4{
			X: oneMinusT*start.Pos.X + t*end.Pos.X,
			Y: oneMinusT*start.Pos.Y + t*end.Pos.Y,
			Z: oneMinusT*start.Pos.Z + t*end.Pos.Z,
			W: oneMinusT*start.Pos.W + t*end.Pos.W,
		},
		UV: Vec2{
			U: oneMinusT*start.UV.U + t*end.UV.U,
			V: oneMinusT*start.UV.V + t*end.UV.V,
		},
		Color: [4]float64{
			oneMinusT*start.Color[0] + t*end.Color[0],
			oneMinusT*start.Color[1] + t*end.Color[1],
			oneMinusT*start.Color[2] + t*end.Color[2],
			oneMinusT*start.Color[3] + t*end.Color[3],
		},
	}
}

// ClipTriangle 裁剪一个三角形。
func (c *ClipPolygon) ClipTriangle(a, b, c2 Vertex) (Ring, error) {
	if !c.beginClip() {
		return nil, ErrInvalidInput
	}
	defer c.endClip()
	if triangleDegenerate(a, b, c2) {
		return nil, ErrDegenerate
	}
	out, dropped := c.clipConvex([]Vertex{a, b, c2})
	c.stats.TriangleClips++
	c.recordOutput(len(out), dropped)
	return Ring(out), nil
}

// triangleDegenerate 判断三点重合或投影面积为零。
func triangleDegenerate(a, b, c Vertex) bool {
	if a.Pos == b.Pos && b.Pos == c.Pos {
		return true
	}
	area, ok := projectedArea2([]Vertex{a, b, c})
	return !ok || math.Abs(area) <= clipEpsilon*areaScale([]Vertex{a, b, c})
}

// areaScale 给出随坐标量级缩放的容差基准。
func areaScale(ring []Vertex) float64 {
	scale := 1.0
	for _, v := range ring {
		if v.Pos.W == 0 {
			return scale
		}
		scale = math.Max(scale, math.Abs(v.Pos.X/v.Pos.W))
		scale = math.Max(scale, math.Abs(v.Pos.Y/v.Pos.W))
	}
	return scale * scale
}

// projectedArea2 返回 x/w、y/w 投影多边形的二倍带符号面积；w 为零时失败。
func projectedArea2(ring []Vertex) (float64, bool) {
	area := 0.0
	count := len(ring)
	for i := 0; i < count; i++ {
		current := ring[i]
		next := ring[(i+1)%count]
		if current.Pos.W == 0 || next.Pos.W == 0 {
			return 0, false
		}
		area += (current.Pos.X / current.Pos.W) * (next.Pos.Y / next.Pos.W)
		area -= (next.Pos.X / next.Pos.W) * (current.Pos.Y / current.Pos.W)
	}
	return area, true
}

// clipConvex 依次经过六个平面并执行输出顶点上限。
func (c *ClipPolygon) clipConvex(ring []Vertex) ([]Vertex, int) {
	planes := clipPlanesInOrder(c.cfg)
	current := ring
	for _, plane := range planes {
		current = clipAgainstPlane(current, plane)
		if len(current) == 0 {
			return nil, 0
		}
	}
	limit := c.MaxRingVertices(len(ring))
	if len(current) > limit {
		dropped := len(current) - limit
		return current[:limit], dropped
	}
	return current, 0
}

// recordOutput 只增不减地维护最大输出顶点数与丢弃计数。
func (c *ClipPolygon) recordOutput(output, dropped int) {
	if output > c.stats.MaxOutput {
		c.stats.MaxOutput = output
	}
	c.stats.Dropped += dropped
}

// ClipRing 裁剪一个凸多边形环。
func (c *ClipPolygon) ClipRing(ring []Vertex) (Ring, error) {
	if !c.beginClip() {
		return nil, ErrInvalidInput
	}
	defer c.endClip()
	if len(ring) < 3 {
		return nil, ErrTooFewVertices
	}
	input := make([]Vertex, len(ring))
	copy(input, ring)
	out, dropped := c.clipConvex(input)
	c.stats.RingClips++
	c.recordOutput(len(out), dropped)
	return Ring(out), nil
}

// AttributeAt 返回环上某条边在参数 t 处的插值顶点。
func (c *ClipPolygon) AttributeAt(ring []Vertex, edge int, t float64) (Vertex, error) {
	if edge < 0 || edge >= len(ring) {
		return Vertex{}, ErrInvalidParameter
	}
	if math.IsNaN(t) || t < 0 || t > 1 {
		return Vertex{}, ErrInvalidParameter
	}
	return lerpVertex(ring[edge], ring[(edge+1)%len(ring)], t), nil
}

// WindingOf 返回环的绕序，逆时针为 1、顺时针为 -1。
func (c *ClipPolygon) WindingOf(ring []Vertex) (int, error) {
	if len(ring) < 3 {
		return 0, ErrDegenerate
	}
	area, ok := projectedArea2(ring)
	if !ok || math.Abs(area) <= clipEpsilon*areaScale(ring) {
		return 0, ErrDegenerate
	}
	if area > 0 {
		return 1, nil
	}
	return -1, nil
}

// VertexCount 返回环的顶点数。
func (c *ClipPolygon) VertexCount(ring []Vertex) int {
	return len(ring)
}

// MaxRingVertices 返回给定输入顶点数对应的输出上限。
func (c *ClipPolygon) MaxRingVertices(input int) int {
	if input < 0 {
		return 0
	}
	return input + clipPlanes
}

// Reset 清空累计计数。
func (c *ClipPolygon) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stats = ClipStats{}
}

// Stats 返回裁剪计数。
func (c *ClipPolygon) Stats() ClipStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stats
}
