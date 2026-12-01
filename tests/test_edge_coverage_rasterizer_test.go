package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch55-go-gfx-01"
)

func sampleTriangle() impl.Triangle {
	return impl.Triangle{
		A: impl.Vertex{X: 0, Y: 0},
		B: impl.Vertex{X: 4, Y: 0},
		C: impl.Vertex{X: 0, Y: 4},
	}
}

func TestNewSpanCoverageDefaults(t *testing.T) {
	s := impl.NewSpanCoverage(impl.RasterConfig{})
	if got := s.Subpixel(); got != 4 {
		t.Fatalf("subpixel = %d, want 4", got)
	}
	if _, on := s.Scissor(); on {
		t.Fatal("scissor should be off after construction")
	}
}

func TestSetSubpixelValidation(t *testing.T) {
	s := impl.NewSpanCoverage(impl.RasterConfig{})
	for _, bad := range []int{-1, 0, 9} {
		if err := s.SetSubpixel(bad); !errors.Is(err, impl.ErrInvalidSubpixel) {
			t.Fatalf("bits %d: want ErrInvalidSubpixel, got %v", bad, err)
		}
	}
	if got := s.Subpixel(); got != 4 {
		t.Fatalf("subpixel changed to %d after rejected set", got)
	}
	if err := s.SetSubpixel(3); err != nil {
		t.Fatalf("valid set: %v", err)
	}
	if got := s.Subpixel(); got != 3 {
		t.Fatalf("subpixel = %d, want 3", got)
	}
}

func TestSetScissorValidation(t *testing.T) {
	s := impl.NewSpanCoverage(impl.RasterConfig{})
	if err := s.SetScissor(5, 0, 5, 4); !errors.Is(err, impl.ErrInvalidScissor) {
		t.Fatalf("want ErrInvalidScissor, got %v", err)
	}
	if _, on := s.Scissor(); on {
		t.Fatal("scissor should stay off after rejected set")
	}
	if err := s.SetScissor(0, 0, 4, 4); err != nil {
		t.Fatalf("valid scissor: %v", err)
	}
	got, on := s.Scissor()
	if !on || got != [4]int{0, 0, 4, 4} {
		t.Fatalf("scissor = %v on=%v", got, on)
	}
	s.ClearScissor()
	if _, on := s.Scissor(); on {
		t.Fatal("scissor should be off after ClearScissor")
	}
}

func TestCoverageCountSimpleTriangle(t *testing.T) {
	s := impl.NewSpanCoverage(impl.RasterConfig{})
	tri := sampleTriangle()
	if got := s.Count(tri); got != 10 {
		t.Fatalf("count = %d, want 10", got)
	}
	cov, err := s.Coverage(tri)
	if err != nil {
		t.Fatalf("coverage: %v", err)
	}
	if len(cov) != 10 {
		t.Fatalf("coverage len = %d, want 10", len(cov))
	}
}

func TestCoverageRowMajorOrder(t *testing.T) {
	s := impl.NewSpanCoverage(impl.RasterConfig{})
	cov, err := s.Coverage(sampleTriangle())
	if err != nil {
		t.Fatalf("coverage: %v", err)
	}
	want := []impl.Coverage{
		{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 2, Y: 0}, {X: 3, Y: 0},
		{X: 0, Y: 1}, {X: 1, Y: 1}, {X: 2, Y: 1},
		{X: 0, Y: 2}, {X: 1, Y: 2},
		{X: 0, Y: 3},
	}
	if !reflect.DeepEqual(cov, want) {
		t.Fatalf("coverage order = %v, want %v", cov, want)
	}
}

func TestReverseWindingSamePixels(t *testing.T) {
	s := impl.NewSpanCoverage(impl.RasterConfig{})
	ccw := sampleTriangle()
	cw := impl.Triangle{A: ccw.A, B: ccw.C, C: ccw.B}
	a, err := s.Coverage(ccw)
	if err != nil {
		t.Fatalf("ccw: %v", err)
	}
	b, err := s.Coverage(cw)
	if err != nil {
		t.Fatalf("cw: %v", err)
	}
	if len(a) != 10 || len(b) != 10 {
		t.Fatalf("lens = %d/%d, want 10/10", len(a), len(b))
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("winding changed coverage: %v vs %v", a, b)
	}
}

func TestRasterizeTileClips(t *testing.T) {
	s := impl.NewSpanCoverage(impl.RasterConfig{})
	cov, err := s.Rasterize(sampleTriangle(), impl.Tile{X0: 1, Y0: 0, X1: 3, Y1: 2})
	if err != nil {
		t.Fatalf("rasterize: %v", err)
	}
	want := []impl.Coverage{{X: 1, Y: 0}, {X: 2, Y: 0}, {X: 1, Y: 1}, {X: 2, Y: 1}}
	if !reflect.DeepEqual(cov, want) {
		t.Fatalf("tile coverage = %v, want %v", cov, want)
	}
}

func TestRasterizeInvalidTile(t *testing.T) {
	s := impl.NewSpanCoverage(impl.RasterConfig{})
	for _, tile := range []impl.Tile{{X0: 0, Y0: 0, X1: 0, Y1: 4}, {X0: 2, Y0: 0, X1: 1, Y1: 4}} {
		if _, err := s.Rasterize(sampleTriangle(), tile); !errors.Is(err, impl.ErrInvalidTile) {
			t.Fatalf("tile %+v: want ErrInvalidTile, got %v", tile, err)
		}
	}
}

func TestScissorClipsCoverage(t *testing.T) {
	s := impl.NewSpanCoverage(impl.RasterConfig{})
	if err := s.SetScissor(2, 0, 4, 4); err != nil {
		t.Fatalf("scissor: %v", err)
	}
	if got := s.Count(sampleTriangle()); got != 3 {
		t.Fatalf("count = %d, want 3", got)
	}
	cov, err := s.Coverage(sampleTriangle())
	if err != nil {
		t.Fatalf("coverage: %v", err)
	}
	want := []impl.Coverage{{X: 2, Y: 0}, {X: 3, Y: 0}, {X: 2, Y: 1}}
	if !reflect.DeepEqual(cov, want) {
		t.Fatalf("scissored coverage = %v, want %v", cov, want)
	}
}

func TestZeroAreaTriangleDiscarded(t *testing.T) {
	s := impl.NewSpanCoverage(impl.RasterConfig{})
	tri := impl.Triangle{
		A: impl.Vertex{X: 0, Y: 0},
		B: impl.Vertex{X: 2, Y: 2},
		C: impl.Vertex{X: 4, Y: 4},
	}
	cov, err := s.Coverage(tri)
	if err != nil {
		t.Fatalf("coverage: %v", err)
	}
	if len(cov) != 0 {
		t.Fatalf("degenerate coverage len = %d, want 0", len(cov))
	}
	st := s.Stats()
	if st.Discarded != 1 || st.Triangles != 0 || st.Pixels != 0 {
		t.Fatalf("stats = %+v, want discarded 1 only", st)
	}
}

func TestStatsAccumulateAndReset(t *testing.T) {
	s := impl.NewSpanCoverage(impl.RasterConfig{})
	tri := sampleTriangle()
	if _, err := s.Coverage(tri); err != nil {
		t.Fatalf("first: %v", err)
	}
	if _, err := s.Coverage(tri); err != nil {
		t.Fatalf("second: %v", err)
	}
	_ = s.Count(tri)
	st := s.Stats()
	if st.Triangles != 2 || st.Pixels != 20 {
		t.Fatalf("stats = %+v, want triangles 2 pixels 20", st)
	}
	if err := s.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if got := s.Stats(); got != (impl.RasterStats{}) {
		t.Fatalf("stats after reset = %+v", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	s := impl.NewSpanCoverage(impl.RasterConfig{})
	if err := s.SetSubpixel(3); err != nil {
		t.Fatalf("subpixel: %v", err)
	}
	if err := s.SetScissor(0, 0, 3, 3); err != nil {
		t.Fatalf("scissor: %v", err)
	}
	if _, err := s.Coverage(sampleTriangle()); err != nil {
		t.Fatalf("coverage: %v", err)
	}
	st, err := s.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if st.Version != 1 || st.SubpixelBits != 3 || !st.ScissorOn {
		t.Fatalf("snapshot = %+v", st)
	}
	_ = s.SetSubpixel(6)
	s.ClearScissor()
	_ = s.Reset()
	if err := s.Restore(st); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := s.Subpixel(); got != 3 {
		t.Fatalf("subpixel after restore = %d", got)
	}
	box, on := s.Scissor()
	if !on || box != [4]int{0, 0, 3, 3} {
		t.Fatalf("scissor after restore = %v on=%v", box, on)
	}
	if got := s.Stats(); got.Triangles != 1 || got.Pixels != 8 {
		t.Fatalf("stats after restore = %+v", got)
	}
	bad := st
	bad.Version = 2
	if err := s.Restore(bad); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot, got %v", err)
	}
}

func TestTileMaskBits(t *testing.T) {
	s := impl.NewSpanCoverage(impl.RasterConfig{})
	tri := impl.Triangle{
		A: impl.Vertex{X: 8, Y: 8},
		B: impl.Vertex{X: 10, Y: 8},
		C: impl.Vertex{X: 8, Y: 10},
	}
	mask := s.TileMask(tri, 2, 2)
	if len(mask) != 1 {
		t.Fatalf("mask len = %d, want 1", len(mask))
	}
	if mask[0] != 8 {
		t.Fatalf("mask[0] = %d, want 8", mask[0])
	}
	small := s.TileMask(tri, 1, 1)
	if len(small) != 1 || small[0] != 0 {
		t.Fatalf("single tile mask = %v, want [0]", small)
	}
}

func TestTileMaskInvalidGrid(t *testing.T) {
	s := impl.NewSpanCoverage(impl.RasterConfig{})
	if got := s.TileMask(sampleTriangle(), 0, 2); got != nil {
		t.Fatalf("tilesX 0 mask = %v, want nil", got)
	}
	if got := s.TileMask(sampleTriangle(), 2, 0); got != nil {
		t.Fatalf("tilesY 0 mask = %v, want nil", got)
	}
	if got := s.TileMask(sampleTriangle(), 1, 1); got == nil {
		t.Fatal("valid grid mask is nil")
	}
}

func TestConcurrentCoverageConsistent(t *testing.T) {
	s := impl.NewSpanCoverage(impl.RasterConfig{})
	tri := sampleTriangle()
	var wg sync.WaitGroup
	counts := make([]int, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			cov, err := s.Coverage(tri)
			if err != nil {
				return
			}
			counts[idx] = len(cov)
		}(i)
	}
	wg.Wait()
	for i, n := range counts {
		if n != 10 {
			t.Fatalf("goroutine %d coverage = %d, want 10", i, n)
		}
	}
	st := s.Stats()
	if st.Triangles != 8 || st.Pixels != 80 {
		t.Fatalf("stats = %+v, want triangles 8 pixels 80", st)
	}
}
