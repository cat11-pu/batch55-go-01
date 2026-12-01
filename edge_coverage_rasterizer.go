package task

import (
	"errors"
	"math"
	"sync"
)

var (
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

const coverageBlockSize = 8

type fixedPoint struct {
	X int64
	Y int64
}

type coverageConfig struct {
	bits      int
	scale     int64
	scissor   [4]int
	scissorOn bool
}

type coverageResult struct {
	pixels    []Coverage
	discarded bool
}

type edgeFunction struct {
	start      fixedPoint
	end        fixedPoint
	zeroAccept bool
}

// SpanCoverage 按边函数输出三角形覆盖像素。
type SpanCoverage struct {
	mu        sync.Mutex
	bits      int
	scissor   [4]int
	scissorOn bool
	stats     RasterStats
}

func normalizeSubpixelBits(bits int) int {
	if bits < 1 || bits > 8 {
		return 4
	}
	return bits
}

func isValidRectangle(x0, y0, x1, y1 int) bool {
	return x1 > x0 && y1 > y0
}

// NewSpanCoverage 用给定配置构造光栅化器。
func NewSpanCoverage(cfg RasterConfig) *SpanCoverage {
	return &SpanCoverage{
		bits:      normalizeSubpixelBits(cfg.SubpixelBits),
		scissor:   cfg.Scissor,
		scissorOn: isValidRectangle(cfg.Scissor[0], cfg.Scissor[1], cfg.Scissor[2], cfg.Scissor[3]),
	}
}

// SetSubpixel 设置子像素位数。
func (s *SpanCoverage) SetSubpixel(bits int) error {
	if bits < 1 || bits > 8 {
		return ErrInvalidSubpixel
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.bits = bits
	return nil
}

// Subpixel 返回当前子像素位数。
func (s *SpanCoverage) Subpixel() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bits
}

// SetScissor 设置裁剪矩形。
func (s *SpanCoverage) SetScissor(x0, y0, x1, y1 int) error {
	if !isValidRectangle(x0, y0, x1, y1) {
		return ErrInvalidScissor
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.scissor = [4]int{x0, y0, x1, y1}
	s.scissorOn = true
	return nil
}

// ClearScissor 关闭裁剪。
func (s *SpanCoverage) ClearScissor() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scissorOn = false
}

// Scissor 返回当前裁剪矩形与是否启用。
func (s *SpanCoverage) Scissor() ([4]int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scissor, s.scissorOn
}

// Rasterize 在 tile 内输出覆盖像素。
func (s *SpanCoverage) Rasterize(t Triangle, tile Tile) ([]Coverage, error) {
	if tile.X1 <= tile.X0 || tile.Y1 <= tile.Y0 {
		return nil, ErrInvalidTile
	}

	cfg := s.snapshotConfig()
	result := rasterizeTriangle(t, cfg, &tile)
	s.recordResult(result)
	return result.pixels, nil
}

// Coverage 输出整个三角形受裁剪约束后的覆盖像素。
func (s *SpanCoverage) Coverage(t Triangle) ([]Coverage, error) {
	cfg := s.snapshotConfig()
	result := rasterizeTriangle(t, cfg, nil)
	s.recordResult(result)
	return result.pixels, nil
}

// Count 返回覆盖像素数，不改变统计。
func (s *SpanCoverage) Count(t Triangle) int {
	cfg := s.snapshotConfig()
	return len(rasterizeTriangle(t, cfg, nil).pixels)
}

// TileMask 返回 8x8 tile 网格的覆盖位图。
func (s *SpanCoverage) TileMask(t Triangle, tilesX, tilesY int) []uint64 {
	if tilesX <= 0 || tilesY <= 0 {
		return nil
	}

	cfg := s.snapshotConfig()
	gridTile := Tile{
		X0: 0,
		Y0: 0,
		X1: tilesX * coverageBlockSize,
		Y1: tilesY * coverageBlockSize,
	}
	result := rasterizeTriangle(t, cfg, &gridTile)

	blockCount := tilesX * tilesY
	mask := make([]uint64, (blockCount+63)/64)
	for _, pixel := range result.pixels {
		blockX := pixel.X / coverageBlockSize
		blockY := pixel.Y / coverageBlockSize
		if blockX < 0 || blockY < 0 || blockX >= tilesX || blockY >= tilesY {
			continue
		}

		blockIndex := blockY*tilesX + blockX
		mask[blockIndex>>6] |= 1 << uint(blockIndex&63)
	}
	return mask
}

// Stats 返回累计统计。
func (s *SpanCoverage) Stats() RasterStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

// Reset 清空统计。
func (s *SpanCoverage) Reset() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stats = RasterStats{}
	return nil
}

// Snapshot 导出配置与统计快照。
func (s *SpanCoverage) Snapshot() (RasterState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return RasterState{
		Version:      1,
		SubpixelBits: s.bits,
		Scissor:      s.scissor,
		ScissorOn:    s.scissorOn,
		Stats:        s.stats,
	}, nil
}

// Restore 从快照恢复配置与统计。
func (s *SpanCoverage) Restore(st RasterState) error {
	if !isValidSnapshot(st) {
		return ErrInvalidSnapshot
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.bits = st.SubpixelBits
	s.scissor = st.Scissor
	s.scissorOn = st.ScissorOn
	s.stats = st.Stats
	return nil
}

func (s *SpanCoverage) snapshotConfig() coverageConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return coverageConfig{
		bits:      s.bits,
		scale:     int64(1) << uint(s.bits),
		scissor:   s.scissor,
		scissorOn: s.scissorOn,
	}
}

func (s *SpanCoverage) recordResult(result coverageResult) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if result.discarded {
		s.stats.Discarded++
		return
	}
	s.stats.Triangles++
	s.stats.Pixels += len(result.pixels)
}

func isValidSnapshot(st RasterState) bool {
	if st.Version != 1 || normalizeSubpixelBits(st.SubpixelBits) != st.SubpixelBits {
		return false
	}
	if st.ScissorOn && !isValidRectangle(st.Scissor[0], st.Scissor[1], st.Scissor[2], st.Scissor[3]) {
		return false
	}
	return st.Stats.Triangles >= 0 && st.Stats.Pixels >= 0 && st.Stats.Discarded >= 0
}

func rasterizeTriangle(t Triangle, cfg coverageConfig, tile *Tile) coverageResult {
	pixels := make([]Coverage, 0)

	a := snapVertex(t.A, cfg.scale)
	b := snapVertex(t.B, cfg.scale)
	c := snapVertex(t.C, cfg.scale)

	area2 := crossArea2(a, b, c)
	if area2 == 0 {
		return coverageResult{pixels: pixels, discarded: true}
	}
	if area2 < 0 {
		b, c = c, b
	}

	edges := [3]edgeFunction{
		newEdgeFunction(a, b),
		newEdgeFunction(b, c),
		newEdgeFunction(c, a),
	}

	x0, y0, x1, y1, ok := trianglePixelRange(a, b, c, cfg.scale)
	if !ok {
		return coverageResult{pixels: pixels}
	}

	if tile != nil {
		x0 = maxInt(x0, tile.X0)
		y0 = maxInt(y0, tile.Y0)
		x1 = minInt(x1, tile.X1)
		y1 = minInt(y1, tile.Y1)
	}
	if cfg.scissorOn {
		x0 = maxInt(x0, cfg.scissor[0])
		y0 = maxInt(y0, cfg.scissor[1])
		x1 = minInt(x1, cfg.scissor[2])
		y1 = minInt(y1, cfg.scissor[3])
	}
	if x0 >= x1 || y0 >= y1 {
		return coverageResult{pixels: pixels}
	}

	halfCenter := cfg.scale / 2
	for y := y0; y < y1; y++ {
		sampleY := int64(y)*cfg.scale + halfCenter
		for x := x0; x < x1; x++ {
			sampleX := int64(x)*cfg.scale + halfCenter
			if coversPixel(edges, sampleX, sampleY) {
				pixels = append(pixels, Coverage{X: x, Y: y})
			}
		}
	}

	return coverageResult{pixels: pixels}
}

func snapVertex(v Vertex, scale int64) fixedPoint {
	return fixedPoint{
		X: int64(math.Round(v.X * float64(scale))),
		Y: int64(math.Round(v.Y * float64(scale))),
	}
}

func crossArea2(a, b, c fixedPoint) int64 {
	return (b.X-a.X)*(c.Y-a.Y) - (b.Y-a.Y)*(c.X-a.X)
}

func newEdgeFunction(start, end fixedPoint) edgeFunction {
	return edgeFunction{
		start: start,
		end:   end,
		zeroAccept: end.Y > start.Y ||
			(end.Y == start.Y && end.X < start.X),
	}
}

func (e edgeFunction) value(x, y int64) int64 {
	return (e.end.X-e.start.X)*(y-e.start.Y) -
		(e.end.Y-e.start.Y)*(x-e.start.X)
}

func coversPixel(edges [3]edgeFunction, x, y int64) bool {
	for _, edge := range edges {
		value := edge.value(x, y)
		if value > 0 {
			continue
		}
		if value == 0 && edge.zeroAccept {
			continue
		}
		return false
	}
	return true
}

func trianglePixelRange(a, b, c fixedPoint, scale int64) (int, int, int, int, bool) {
	minX := minInt64(a.X, minInt64(b.X, c.X))
	maxX := maxInt64(a.X, maxInt64(b.X, c.X))
	minY := minInt64(a.Y, minInt64(b.Y, c.Y))
	maxY := maxInt64(a.Y, maxInt64(b.Y, c.Y))
	half := scale / 2

	x0 := ceilDivInt64(minX-half, scale)
	x1 := floorDivInt64(maxX-half, scale) + 1
	y0 := ceilDivInt64(minY-half, scale)
	y1 := floorDivInt64(maxY-half, scale) + 1

	if x0 > int64(maxIntValue) || x1 < int64(minIntValue) || y0 > int64(maxIntValue) || y1 < int64(minIntValue) {
		return 0, 0, 0, 0, false
	}
	return int(x0), int(y0), int(x1), int(y1), true
}

const (
	maxIntValue = int64(^uint(0) >> 1)
	minIntValue = -maxIntValue - 1
)

func floorDivInt64(a, b int64) int64 {
	quotient := a / b
	remainder := a % b
	if remainder != 0 && a < 0 {
		quotient--
	}
	return quotient
}

func ceilDivInt64(a, b int64) int64 {
	quotient := a / b
	remainder := a % b
	if remainder != 0 && a > 0 {
		quotient++
	}
	return quotient
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
