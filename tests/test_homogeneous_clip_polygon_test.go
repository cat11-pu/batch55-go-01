package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch55-go-gfx-08"
)

func vertex(x, y, z, w, u, v float64) impl.Vertex {
	return impl.Vertex{
		Pos:   impl.Vec4{X: x, Y: y, Z: z, W: w},
		UV:    impl.Vec2{U: u, V: v},
		Color: [4]float64{0, 0, 0, 1},
	}
}

func near(v float64) bool {
	return math.Abs(v) < 1e-9
}

func TestClipTriangleInsideKeepsThree(t *testing.T) {
	c := impl.NewClipPolygon(impl.ClipConfig{})
	a := vertex(0, 0, 0.5, 1, 0, 0)
	b := vertex(1, 0, 0.5, 1, 1, 0)
	d := vertex(0, 1, 0.5, 1, 0, 1)
	ring, err := c.ClipTriangle(a, b, d)
	if err != nil {
		t.Fatalf("clip: %v", err)
	}
	if len(ring) != 3 {
		t.Fatalf("want 3 vertices, got %d", len(ring))
	}
	if !near(ring[0].Pos.X) || !near(ring[1].Pos.X-1) || !near(ring[2].Pos.Y-1) {
		t.Fatalf("vertex order changed: %+v", ring)
	}
}

func TestClipTriangleOutsideFar(t *testing.T) {
	c := impl.NewClipPolygon(impl.ClipConfig{})
	a := vertex(0, 0, 5, 1, 0, 0)
	b := vertex(1, 0, 5, 1, 1, 0)
	d := vertex(0, 1, 5, 1, 0, 1)
	ring, err := c.ClipTriangle(a, b, d)
	if err != nil {
		t.Fatalf("clip: %v", err)
	}
	if len(ring) != 0 {
		t.Fatalf("want empty ring, got %d", len(ring))
	}
}

func TestNearPlaneClipAddsVertex(t *testing.T) {
	c := impl.NewClipPolygon(impl.ClipConfig{})
	a := vertex(0, 0, 0.5, 1, 0, 0)
	b := vertex(0.4, 0.3, -2, 1, 2, 0)
	d := vertex(1, 0, 0.5, 1, 0, 2)
	ring, err := c.ClipTriangle(a, b, d)
	if err != nil {
		t.Fatalf("clip: %v", err)
	}
	if len(ring) != 4 {
		t.Fatalf("want 4 vertices, got %d", len(ring))
	}
}

func TestClipInterpolatesAttributes(t *testing.T) {
	c := impl.NewClipPolygon(impl.ClipConfig{})
	a := vertex(0, 0, 0.5, 1, 0, 0)
	b := vertex(0.4, 0.3, -2, 1, 2, 0)
	b.Color = [4]float64{1, 1, 1, 1}
	d := vertex(1, 0, 0.5, 1, 0, 2)
	ring, err := c.ClipTriangle(a, b, d)
	if err != nil {
		t.Fatalf("clip: %v", err)
	}
	if len(ring) != 4 {
		t.Fatalf("want 4 vertices, got %d", len(ring))
	}
	if !near(ring[1].UV.U-1.2) || !near(ring[1].UV.V) {
		t.Fatalf("want first intersection uv (1.2,0), got %+v", ring[1].UV)
	}
	if !near(ring[2].UV.U-1.2) || !near(ring[2].UV.V-0.8) {
		t.Fatalf("want second intersection uv (1.2,0.8), got %+v", ring[2].UV)
	}
	if !near(ring[1].Color[0] - 0.6) {
		t.Fatalf("want interpolated color 0.6, got %v", ring[1].Color[0])
	}
}

func TestClipRingKeepsQuadOrder(t *testing.T) {
	c := impl.NewClipPolygon(impl.ClipConfig{})
	ring := []impl.Vertex{
		vertex(0, 0, 0.5, 1, 0, 0),
		vertex(1, 0, 0.5, 1, 1, 0),
		vertex(1, 1, 0.5, 1, 1, 1),
		vertex(0, 1, 0.5, 1, 0, 1),
	}
	out, err := c.ClipRing(ring)
	if err != nil {
		t.Fatalf("clip ring: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("want 4 vertices, got %d", len(out))
	}
	for i, want := range []float64{0, 1, 1, 0} {
		if !near(out[i].Pos.X - want) {
			t.Fatalf("order mismatch at %d: %+v", i, out)
		}
	}
}

func TestSetDepthRangeRejectsBadRange(t *testing.T) {
	c := impl.NewClipPolygon(impl.ClipConfig{})
	if err := c.SetDepthRange(0.2, 1); !errors.Is(err, impl.ErrInvalidDepthRange) {
		t.Fatalf("want ErrInvalidDepthRange, got %v", err)
	}
	if err := c.SetDepthRange(0, 1); err != nil {
		t.Fatalf("set 0..1: %v", err)
	}
	if err := c.SetDepthRange(-1, 1); err != nil {
		t.Fatalf("set -1..1: %v", err)
	}
}

func TestClipRingTooFewVertices(t *testing.T) {
	c := impl.NewClipPolygon(impl.ClipConfig{})
	ring := []impl.Vertex{vertex(0, 0, 0.5, 1, 0, 0), vertex(1, 0, 0.5, 1, 1, 0)}
	if _, err := c.ClipRing(ring); !errors.Is(err, impl.ErrTooFewVertices) {
		t.Fatalf("want ErrTooFewVertices, got %v", err)
	}
}

func TestClipTriangleDegenerate(t *testing.T) {
	c := impl.NewClipPolygon(impl.ClipConfig{})
	a := vertex(0.25, 0.25, 0.5, 1, 0, 0)
	if _, err := c.ClipTriangle(a, a, a); !errors.Is(err, impl.ErrDegenerate) {
		t.Fatalf("want ErrDegenerate, got %v", err)
	}
}

func TestWindingCounterClockwise(t *testing.T) {
	c := impl.NewClipPolygon(impl.ClipConfig{})
	ccw := []impl.Vertex{
		vertex(0, 0, 0.5, 1, 0, 0),
		vertex(1, 0, 0.5, 1, 1, 0),
		vertex(0, 1, 0.5, 1, 0, 1),
	}
	if got, err := c.WindingOf(ccw); err != nil || got != 1 {
		t.Fatalf("want 1, got %d err=%v", got, err)
	}
	cw := []impl.Vertex{ccw[2], ccw[1], ccw[0]}
	if got, err := c.WindingOf(cw); err != nil || got != -1 {
		t.Fatalf("want -1, got %d err=%v", got, err)
	}
}

func TestWindingAfterClipPreserved(t *testing.T) {
	c := impl.NewClipPolygon(impl.ClipConfig{})
	a := vertex(0, 0, 0.5, 1, 0, 0)
	b := vertex(1, 0, -2, 1, 1, 0)
	d := vertex(0, 1, 0.5, 1, 0, 1)
	ring, err := c.ClipTriangle(a, b, d)
	if err != nil {
		t.Fatalf("clip: %v", err)
	}
	if got, err := c.WindingOf(ring); err != nil || got != 1 {
		t.Fatalf("want 1, got %d err=%v", got, err)
	}
}

func TestAttributeAtMidpoint(t *testing.T) {
	c := impl.NewClipPolygon(impl.ClipConfig{})
	ring := []impl.Vertex{
		vertex(0, 0, 0.5, 1, 0, 0),
		vertex(1, 0, 0.5, 1, 4, 2),
		vertex(0, 1, 0.5, 1, 0, 1),
	}
	mid, err := c.AttributeAt(ring, 0, 0.5)
	if err != nil {
		t.Fatalf("attribute at: %v", err)
	}
	if !near(mid.UV.U-2) || !near(mid.UV.V-1) {
		t.Fatalf("want uv (2,1), got %+v", mid.UV)
	}
	if !near(mid.Pos.X - 0.5) {
		t.Fatalf("want x 0.5, got %v", mid.Pos.X)
	}
}

func TestAttributeAtRejectsBadParameter(t *testing.T) {
	c := impl.NewClipPolygon(impl.ClipConfig{})
	ring := []impl.Vertex{
		vertex(0, 0, 0.5, 1, 0, 0),
		vertex(1, 0, 0.5, 1, 1, 0),
		vertex(0, 1, 0.5, 1, 0, 1),
	}
	if _, err := c.AttributeAt(ring, 0, 1.5); !errors.Is(err, impl.ErrInvalidParameter) {
		t.Fatalf("want ErrInvalidParameter for t, got %v", err)
	}
	if _, err := c.AttributeAt(ring, 9, 0.5); !errors.Is(err, impl.ErrInvalidParameter) {
		t.Fatalf("want ErrInvalidParameter for edge, got %v", err)
	}
}

func TestVertexCountMatchesRing(t *testing.T) {
	c := impl.NewClipPolygon(impl.ClipConfig{})
	ring := []impl.Vertex{
		vertex(0, 0, 0.5, 1, 0, 0),
		vertex(1, 0, 0.5, 1, 1, 0),
		vertex(0, 1, 0.5, 1, 0, 1),
	}
	if got := c.VertexCount(ring); got != 3 {
		t.Fatalf("want 3, got %d", got)
	}
	if got := c.VertexCount(nil); got != 0 {
		t.Fatalf("want 0, got %d", got)
	}
}

func TestStatsCountsClips(t *testing.T) {
	c := impl.NewClipPolygon(impl.ClipConfig{})
	tri := []impl.Vertex{
		vertex(0, 0, 0.5, 1, 0, 0),
		vertex(1, 0, 0.5, 1, 1, 0),
		vertex(0, 1, 0.5, 1, 0, 1),
	}
	if _, err := c.ClipTriangle(tri[0], tri[1], tri[2]); err != nil {
		t.Fatalf("clip triangle: %v", err)
	}
	if _, err := c.ClipRing(tri); err != nil {
		t.Fatalf("clip ring: %v", err)
	}
	stats := c.Stats()
	if stats.TriangleClips != 1 || stats.RingClips != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if stats.MaxOutput != 3 {
		t.Fatalf("want MaxOutput 3, got %d", stats.MaxOutput)
	}
}

func TestResetClearsStats(t *testing.T) {
	c := impl.NewClipPolygon(impl.ClipConfig{})
	tri := []impl.Vertex{
		vertex(0, 0, 0.5, 1, 0, 0),
		vertex(1, 0, 0.5, 1, 1, 0),
		vertex(0, 1, 0.5, 1, 0, 1),
	}
	if _, err := c.ClipRing(tri); err != nil {
		t.Fatalf("clip ring: %v", err)
	}
	c.Reset()
	stats := c.Stats()
	if stats.TriangleClips != 0 || stats.RingClips != 0 || stats.MaxOutput != 0 || stats.Dropped != 0 {
		t.Fatalf("want zero stats, got %+v", stats)
	}
	if _, err := c.ClipTriangle(tri[0], tri[1], tri[2]); err != nil {
		t.Fatalf("clip after reset: %v", err)
	}
	if got := c.Stats().TriangleClips; got != 1 {
		t.Fatalf("want 1, got %d", got)
	}
}
