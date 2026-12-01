package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch55-go-gfx-10"
)

func lodConfig() impl.LodConfig {
	return impl.LodConfig{BaseWidth: 10, BaseHeight: 6, MaxLevel: 3}
}

func lodClose(got, want float64) bool {
	return math.Abs(got-want) < 1e-9
}

func TestResolveFractionWeights(t *testing.T) {
	l := impl.NewLodBlend(lodConfig())
	sample, err := l.Resolve(1.5, impl.UV{U: 0.5, V: 0.5})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if sample.Level != 1 || sample.NextLevel != 2 {
		t.Fatalf("want levels 1/2, got %d/%d", sample.Level, sample.NextLevel)
	}
	if !lodClose(sample.Weights[0], 0.5) || !lodClose(sample.Weights[1], 0.5) {
		t.Fatalf("want weights (0.5,0.5), got %v", sample.Weights)
	}
}

func TestResolveQuarterFraction(t *testing.T) {
	l := impl.NewLodBlend(lodConfig())
	sample, err := l.Resolve(2.25, impl.UV{U: 0.5, V: 0.5})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if sample.Level != 2 {
		t.Fatalf("want level 2, got %d", sample.Level)
	}
	if !lodClose(sample.Weights[0], 0.75) || !lodClose(sample.Weights[1], 0.25) {
		t.Fatalf("want weights (0.75,0.25), got %v", sample.Weights)
	}
}

func TestResolveClampsAboveMax(t *testing.T) {
	l := impl.NewLodBlend(lodConfig())
	sample, err := l.Resolve(5.0, impl.UV{U: 0.5, V: 0.5})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if sample.Level != 3 || !sample.Clamped {
		t.Fatalf("want level 3 clamped, got %+v", sample)
	}
	if sample.NextLevel != 3 {
		t.Fatalf("want NextLevel 3, got %d", sample.NextLevel)
	}
}

func TestResolveClampsBelowZero(t *testing.T) {
	l := impl.NewLodBlend(lodConfig())
	sample, err := l.Resolve(-1, impl.UV{U: 0.5, V: 0.5})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if sample.Level != 0 || !sample.Clamped {
		t.Fatalf("want level 0 clamped, got %+v", sample)
	}
}

func TestResolveRejectsNaN(t *testing.T) {
	l := impl.NewLodBlend(lodConfig())
	if _, err := l.Resolve(math.NaN(), impl.UV{U: 0.5, V: 0.5}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestResolveRejectsUVOutOfRange(t *testing.T) {
	l := impl.NewLodBlend(lodConfig())
	if _, err := l.Resolve(1.5, impl.UV{U: 1.2, V: 0.5}); !errors.Is(err, impl.ErrInvalidUV) {
		t.Fatalf("want ErrInvalidUV, got %v", err)
	}
}

func TestLevelSizeHalves(t *testing.T) {
	l := impl.NewLodBlend(lodConfig())
	cases := []struct{ level, w, h int }{
		{0, 10, 6},
		{1, 5, 3},
		{2, 2, 1},
	}
	for _, c := range cases {
		w, h, err := l.LevelSize(c.level)
		if err != nil {
			t.Fatalf("level %d: %v", c.level, err)
		}
		if w != c.w || h != c.h {
			t.Fatalf("level %d want %dx%d, got %dx%d", c.level, c.w, c.h, w, h)
		}
	}
}

func TestLevelSizeRejectsOutOfRange(t *testing.T) {
	l := impl.NewLodBlend(lodConfig())
	if _, _, err := l.LevelSize(4); !errors.Is(err, impl.ErrInvalidLevel) {
		t.Fatalf("want ErrInvalidLevel for 4, got %v", err)
	}
	if _, _, err := l.LevelSize(-1); !errors.Is(err, impl.ErrInvalidLevel) {
		t.Fatalf("want ErrInvalidLevel for -1, got %v", err)
	}
}

func TestSetMaxLevelRejectsNegative(t *testing.T) {
	l := impl.NewLodBlend(lodConfig())
	if err := l.SetMaxLevel(-1); !errors.Is(err, impl.ErrInvalidLevel) {
		t.Fatalf("want ErrInvalidLevel, got %v", err)
	}
}

func TestSetBiasRejectsNonFinite(t *testing.T) {
	l := impl.NewLodBlend(lodConfig())
	if err := l.SetBias(math.NaN()); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for NaN, got %v", err)
	}
	if err := l.SetBias(math.Inf(1)); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for Inf, got %v", err)
	}
}

func TestWeightsFraction(t *testing.T) {
	l := impl.NewLodBlend(lodConfig())
	weights, err := l.Weights(2.8)
	if err != nil {
		t.Fatalf("weights: %v", err)
	}
	if !lodClose(weights[0], 0.2) || !lodClose(weights[1], 0.8) {
		t.Fatalf("want (0.2,0.8), got %v", weights)
	}
}

func TestWeightsSumToOne(t *testing.T) {
	l := impl.NewLodBlend(lodConfig())
	for _, lod := range []float64{0.3, 1.7, 2.05} {
		weights, err := l.Weights(lod)
		if err != nil {
			t.Fatalf("weights %v: %v", lod, err)
		}
		if !lodClose(weights[0]+weights[1], 1) {
			t.Fatalf("lod %v weights do not sum to 1: %v", lod, weights)
		}
	}
}

func TestStatsCounts(t *testing.T) {
	l := impl.NewLodBlend(lodConfig())
	uv := impl.UV{U: 0.5, V: 0.5}
	for _, lod := range []float64{2.5, 3.5, 1.0} {
		if _, err := l.Resolve(lod, uv); err != nil {
			t.Fatalf("resolve %v: %v", lod, err)
		}
	}
	stats := l.Stats()
	if stats.Resolves != 3 || stats.Clamped != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestSnapshotRestore(t *testing.T) {
	l := impl.NewLodBlend(lodConfig())
	if err := l.SetMaxLevel(2); err != nil {
		t.Fatalf("set max level: %v", err)
	}
	uv := impl.UV{U: 0.5, V: 0.5}
	before, err := l.Resolve(1.5, uv)
	if err != nil {
		t.Fatalf("resolve before: %v", err)
	}
	st, err := l.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := impl.NewLodBlend(impl.LodConfig{})
	if err := restored.Restore(st); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Levels(); got != 3 {
		t.Fatalf("want Levels 3, got %d", got)
	}
	after, err := restored.Resolve(1.5, uv)
	if err != nil {
		t.Fatalf("resolve after: %v", err)
	}
	if after.Level != before.Level || after.NextLevel != before.NextLevel {
		t.Fatalf("want %+v, got %+v", before, after)
	}
	if err := restored.Restore(impl.LodState{Version: 2}); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("want ErrInvalidState, got %v", err)
	}
}

func TestLevelsCount(t *testing.T) {
	l := impl.NewLodBlend(lodConfig())
	if got := l.Levels(); got != 4 {
		t.Fatalf("want 4, got %d", got)
	}
}
