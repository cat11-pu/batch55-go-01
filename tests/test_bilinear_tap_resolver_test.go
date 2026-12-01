package task

import (
	"errors"
	"math"
	"sync"
	"testing"

	impl "gsb/batch55-go-gfx-03"
)

func near(a, b float64) bool { return math.Abs(a-b) <= 1e-9 }

func TestNewTapQuadHonorsFilterConfig(t *testing.T) {
	q := impl.NewTapQuad(impl.SamplerConfig{Filter: impl.FilterBilinear})
	if got := q.Filter(); got != impl.FilterBilinear {
		t.Fatalf("filter = %v, want bilinear", got)
	}
}

func TestRegisterTextureValidation(t *testing.T) {
	q := impl.NewTapQuad(impl.SamplerConfig{})
	if err := q.RegisterTexture("", 4, 4, false); !errors.Is(err, impl.ErrInvalidTexture) {
		t.Fatalf("empty id: want ErrInvalidTexture, got %v", err)
	}
	if err := q.RegisterTexture("a", 0, 4, false); !errors.Is(err, impl.ErrInvalidTexture) {
		t.Fatalf("zero width: want ErrInvalidTexture, got %v", err)
	}
	if err := q.RegisterTexture("a", 4, -1, false); !errors.Is(err, impl.ErrInvalidTexture) {
		t.Fatalf("negative height: want ErrInvalidTexture, got %v", err)
	}
	if err := q.RegisterTexture("a", 4, 4, false); err != nil {
		t.Fatalf("valid register: %v", err)
	}
	if err := q.RegisterTexture("a", 4, 4, false); !errors.Is(err, impl.ErrTextureExists) {
		t.Fatalf("duplicate: want ErrTextureExists, got %v", err)
	}
}

func TestResolveUnknownTexture(t *testing.T) {
	q := impl.NewTapQuad(impl.SamplerConfig{})
	if _, err := q.Resolve("missing", 0.5, 0.5); !errors.Is(err, impl.ErrUnknownTexture) {
		t.Fatalf("resolve: want ErrUnknownTexture, got %v", err)
	}
	if _, _, err := q.ResolveNearest("missing", 0.5, 0.5); !errors.Is(err, impl.ErrUnknownTexture) {
		t.Fatalf("nearest: want ErrUnknownTexture, got %v", err)
	}
	if err := q.SetTexel("missing", 0, 0, impl.Rgba{}); !errors.Is(err, impl.ErrUnknownTexture) {
		t.Fatalf("set texel: want ErrUnknownTexture, got %v", err)
	}
}

func TestSetTexelValidation(t *testing.T) {
	q := impl.NewTapQuad(impl.SamplerConfig{})
	if err := q.RegisterTexture("a", 4, 2, false); err != nil {
		t.Fatalf("register: %v", err)
	}
	want := impl.Rgba{R: 11, G: 22, B: 33, A: 44}
	if err := q.SetTexel("a", 1, 1, want); err != nil {
		t.Fatalf("set texel: %v", err)
	}
	got, err := q.TexelValue("a", 1, 1)
	if err != nil || got != want {
		t.Fatalf("texel = %+v err=%v, want %+v", got, err, want)
	}
	for _, xy := range [][2]int{{4, 0}, {0, 2}, {-1, 0}} {
		if err := q.SetTexel("a", xy[0], xy[1], want); !errors.Is(err, impl.ErrTexelOutOfRange) {
			t.Fatalf("texel %v: want ErrTexelOutOfRange, got %v", xy, err)
		}
	}
}

func TestTextureSize(t *testing.T) {
	q := impl.NewTapQuad(impl.SamplerConfig{})
	if err := q.RegisterTexture("a", 4, 2, false); err != nil {
		t.Fatalf("register: %v", err)
	}
	w, h, err := q.TextureSize("a")
	if err != nil || w != 4 || h != 2 {
		t.Fatalf("size = %dx%d err=%v, want 4x2", w, h, err)
	}
	if _, _, err := q.TextureSize("missing"); !errors.Is(err, impl.ErrUnknownTexture) {
		t.Fatalf("missing: want ErrUnknownTexture, got %v", err)
	}
}

func TestResolveNearestCenters(t *testing.T) {
	q := impl.NewTapQuad(impl.SamplerConfig{})
	if err := q.RegisterTexture("a", 4, 2, false); err != nil {
		t.Fatalf("register: %v", err)
	}
	x, y, err := q.ResolveNearest("a", 0.625, 0.75)
	if err != nil || x != 2 || y != 1 {
		t.Fatalf("nearest = (%d,%d) err=%v, want (2,1)", x, y, err)
	}
	x, y, err = q.ResolveNearest("a", 0.1, 0.1)
	if err != nil || x != 0 || y != 0 {
		t.Fatalf("nearest = (%d,%d) err=%v, want (0,0)", x, y, err)
	}
}

func TestResolveTexelCenterWeights(t *testing.T) {
	q := impl.NewTapQuad(impl.SamplerConfig{})
	if err := q.RegisterTexture("a", 4, 4, false); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := q.SetFilter(impl.FilterBilinear); err != nil {
		t.Fatalf("filter: %v", err)
	}
	res, err := q.Resolve("a", 0.625, 0.625)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if !near(res.Weights[0], 1) || !near(res.Weights[1], 0) || !near(res.Weights[2], 0) || !near(res.Weights[3], 0) {
		t.Fatalf("weights = %v, want [1 0 0 0]", res.Weights)
	}
	if res.Texels[0].X != 2 || res.Texels[0].Y != 2 {
		t.Fatalf("first texel = %+v, want (2,2)", res.Texels[0])
	}
}

func TestResolveBilinearHalfWeights(t *testing.T) {
	q := impl.NewTapQuad(impl.SamplerConfig{})
	if err := q.RegisterTexture("a", 4, 4, false); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := q.SetFilter(impl.FilterBilinear); err != nil {
		t.Fatalf("filter: %v", err)
	}
	texels := []struct {
		x, y int
		v    uint8
	}{
		{1, 1, 0}, {2, 1, 255}, {1, 2, 255}, {2, 2, 0},
	}
	for _, tx := range texels {
		if err := q.SetTexel("a", tx.x, tx.y, impl.Rgba{R: tx.v}); err != nil {
			t.Fatalf("set texel: %v", err)
		}
	}
	res, err := q.Resolve("a", 0.5, 0.5)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	for i, w := range res.Weights {
		if !near(w, 0.25) {
			t.Fatalf("weight[%d] = %v, want 0.25", i, w)
		}
	}
	if !near(res.Linear[0], 0.5) {
		t.Fatalf("linear red = %v, want 0.5", res.Linear[0])
	}
	want := [4][2]int{{1, 1}, {2, 1}, {1, 2}, {2, 2}}
	for i, xy := range want {
		if res.Texels[i].X != xy[0] || res.Texels[i].Y != xy[1] {
			t.Fatalf("texel[%d] = (%d,%d), want %v", i, res.Texels[i].X, res.Texels[i].Y, xy)
		}
	}
}

func TestRepeatWrapsRightEdge(t *testing.T) {
	q := impl.NewTapQuad(impl.SamplerConfig{})
	if err := q.RegisterTexture("a", 4, 1, false); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := q.SetFilter(impl.FilterBilinear); err != nil {
		t.Fatalf("filter: %v", err)
	}
	res, err := q.Resolve("a", 1.1, 0.5)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Texels[0].X != 3 || res.Texels[1].X != 0 {
		t.Fatalf("tap x = %d/%d, want 3/0", res.Texels[0].X, res.Texels[1].X)
	}
	if !near(res.Weights[0], 0.1) || !near(res.Weights[1], 0.9) {
		t.Fatalf("weights = %v, want 0.1/0.9", res.Weights)
	}
}

func TestMirrorReflects(t *testing.T) {
	q := impl.NewTapQuad(impl.SamplerConfig{})
	if err := q.RegisterTexture("a", 4, 1, false); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := q.SetSampler("a", impl.WrapMirror, [4]uint8{}); err != nil {
		t.Fatalf("sampler: %v", err)
	}
	if err := q.SetFilter(impl.FilterBilinear); err != nil {
		t.Fatalf("filter: %v", err)
	}
	res, err := q.Resolve("a", 1.2, 0.5)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Texels[0].X != 3 || res.Texels[1].X != 2 {
		t.Fatalf("tap x = %d/%d, want 3/2", res.Texels[0].X, res.Texels[1].X)
	}
	if !near(res.Weights[0], 0.7) || !near(res.Weights[1], 0.3) {
		t.Fatalf("weights = %v, want 0.7/0.3", res.Weights)
	}
}

func TestSetFilterValidation(t *testing.T) {
	q := impl.NewTapQuad(impl.SamplerConfig{})
	if err := q.SetFilter(impl.FilterMode(7)); !errors.Is(err, impl.ErrInvalidFilter) {
		t.Fatalf("want ErrInvalidFilter, got %v", err)
	}
	if err := q.SetFilter(impl.FilterBilinear); err != nil {
		t.Fatalf("valid filter: %v", err)
	}
	if got := q.Filter(); got != impl.FilterBilinear {
		t.Fatalf("filter = %v", got)
	}
}

func TestSetSamplerValidation(t *testing.T) {
	q := impl.NewTapQuad(impl.SamplerConfig{})
	if err := q.SetSampler("missing", impl.WrapRepeat, [4]uint8{}); !errors.Is(err, impl.ErrUnknownTexture) {
		t.Fatalf("want ErrUnknownTexture, got %v", err)
	}
	if err := q.RegisterTexture("a", 4, 4, false); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := q.SetSampler("a", impl.WrapMode(9), [4]uint8{}); !errors.Is(err, impl.ErrInvalidWrap) {
		t.Fatalf("want ErrInvalidWrap, got %v", err)
	}
	if err := q.SetSampler("a", impl.WrapMirror, [4]uint8{1, 2, 3, 4}); err != nil {
		t.Fatalf("valid sampler: %v", err)
	}
}

func TestStatsCounts(t *testing.T) {
	q := impl.NewTapQuad(impl.SamplerConfig{})
	if err := q.RegisterTexture("a", 4, 4, false); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := q.Resolve("a", 0.5, 0.5); err != nil {
		t.Fatalf("resolve 1: %v", err)
	}
	if _, err := q.Resolve("a", 0.25, 0.25); err != nil {
		t.Fatalf("resolve 2: %v", err)
	}
	if _, _, err := q.ResolveNearest("a", 0.5, 0.5); err != nil {
		t.Fatalf("nearest: %v", err)
	}
	st := q.Stats("a")
	if st.Resolves != 2 || st.Nearest != 1 {
		t.Fatalf("stats = %+v, want resolves 2 nearest 1", st)
	}
	if err := q.ResetStats(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if got := q.Stats("a"); got != (impl.TapStats{}) {
		t.Fatalf("stats after reset = %+v", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	q := impl.NewTapQuad(impl.SamplerConfig{})
	if err := q.RegisterTexture("a", 2, 2, false); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := q.SetTexel("a", 1, 1, impl.Rgba{R: 200, G: 10, B: 20, A: 255}); err != nil {
		t.Fatalf("texel: %v", err)
	}
	if err := q.SetSampler("a", impl.WrapMirror, [4]uint8{9, 8, 7, 6}); err != nil {
		t.Fatalf("sampler: %v", err)
	}
	if err := q.SetFilter(impl.FilterBilinear); err != nil {
		t.Fatalf("filter: %v", err)
	}
	if _, err := q.Resolve("a", 0.5, 0.5); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	st, err := q.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if st.Version != 1 || len(st.Textures) != 1 || st.Textures[0].ID != "a" {
		t.Fatalf("snapshot = %+v", st)
	}
	_ = q.SetTexel("a", 1, 1, impl.Rgba{})
	_ = q.SetFilter(impl.FilterNearest)
	_ = q.ResetStats()
	if err := q.Restore(st); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := q.Filter(); got != impl.FilterBilinear {
		t.Fatalf("filter after restore = %v", got)
	}
	val, err := q.TexelValue("a", 1, 1)
	if err != nil || val.R != 200 || val.A != 255 {
		t.Fatalf("texel after restore = %+v err=%v", val, err)
	}
	if w, h, err := q.TextureSize("a"); err != nil || w != 2 || h != 2 {
		t.Fatalf("size after restore = %dx%d err=%v", w, h, err)
	}
	if got := q.Stats("a"); got.Resolves != 1 {
		t.Fatalf("stats after restore = %+v, want resolves 1", got)
	}
	bad := st
	bad.Version = 3
	if err := q.Restore(bad); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot, got %v", err)
	}
}

func TestConcurrentResolveConsistent(t *testing.T) {
	q := impl.NewTapQuad(impl.SamplerConfig{})
	if err := q.RegisterTexture("a", 4, 4, false); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := q.SetFilter(impl.FilterBilinear); err != nil {
		t.Fatalf("filter: %v", err)
	}
	for _, tx := range []struct {
		x, y int
		v    uint8
	}{{1, 1, 0}, {2, 1, 255}, {1, 2, 255}, {2, 2, 0}} {
		if err := q.SetTexel("a", tx.x, tx.y, impl.Rgba{R: tx.v}); err != nil {
			t.Fatalf("texel: %v", err)
		}
	}
	values := make([]float64, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			res, err := q.Resolve("a", 0.5, 0.5)
			if err != nil {
				return
			}
			values[idx] = res.Linear[0]
		}(i)
	}
	wg.Wait()
	for i, v := range values {
		if !near(v, 0.5) {
			t.Fatalf("goroutine %d linear = %v, want 0.5", i, v)
		}
	}
	if got := q.Stats("a"); got.Resolves != 8 {
		t.Fatalf("resolves = %d, want 8", got.Resolves)
	}
}
