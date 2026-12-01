package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-gfx-11"
)

func mustBuild(t *testing.T, m *impl.MipChain, w, h int, base []uint8) {
	t.Helper()
	if err := m.Build(w, h, base); err != nil {
		t.Fatalf("build %dx%d: %v", w, h, err)
	}
}

func solidBase(w, h int, value uint8) []uint8 {
	out := make([]uint8, w*h)
	for i := range out {
		out[i] = value
	}
	return out
}

func TestBuildRejectsInvalidSize(t *testing.T) {
	m := impl.NewMipChain(impl.ChainConfig{})
	for _, c := range [][2]int{{0, 4}, {4, 0}, {-2, 4}, {4, -3}} {
		if err := m.Build(c[0], c[1], make([]uint8, 16)); !errors.Is(err, impl.ErrInvalidSize) {
			t.Fatalf("%dx%d: want ErrInvalidSize, got %v", c[0], c[1], err)
		}
	}
	if got := m.ChainLength(); got != 0 {
		t.Fatalf("chain length after rejected builds = %d, want 0", got)
	}
}

func TestBuildRejectsShortBuffer(t *testing.T) {
	m := impl.NewMipChain(impl.ChainConfig{})
	if err := m.Build(4, 4, make([]uint8, 15)); !errors.Is(err, impl.ErrShortBuffer) {
		t.Fatalf("want ErrShortBuffer, got %v", err)
	}
	if err := m.Build(3, 3, make([]uint8, 8)); !errors.Is(err, impl.ErrShortBuffer) {
		t.Fatalf("want ErrShortBuffer for 3x3 with 8 texels, got %v", err)
	}
}

func TestLevelZeroEqualsBase(t *testing.T) {
	base := []uint8{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
	m := impl.NewMipChain(impl.ChainConfig{})
	mustBuild(t, m, 4, 4, base)
	got, err := m.Level(0)
	if err != nil {
		t.Fatalf("level 0: %v", err)
	}
	if !reflect.DeepEqual(got, base) {
		t.Fatalf("level 0 = %v, want %v", got, base)
	}
}

func TestChainLengthForSquare(t *testing.T) {
	m := impl.NewMipChain(impl.ChainConfig{})
	mustBuild(t, m, 8, 8, make([]uint8, 64))
	if got := m.ChainLength(); got != 4 {
		t.Fatalf("chain length = %d, want 4", got)
	}
	if w, h := m.BaseSize(); w != 8 || h != 8 {
		t.Fatalf("base size = %dx%d, want 8x8", w, h)
	}
}

func TestLevelSizesHalvePerLevel(t *testing.T) {
	m := impl.NewMipChain(impl.ChainConfig{})
	mustBuild(t, m, 16, 8, make([]uint8, 128))
	want := [][2]int{{16, 8}, {8, 4}, {4, 2}, {2, 1}, {1, 1}}
	if got := m.ChainLength(); got != len(want) {
		t.Fatalf("chain length = %d, want %d", got, len(want))
	}
	for i, size := range want {
		w, h, err := m.LevelSize(i)
		if err != nil {
			t.Fatalf("level %d size: %v", i, err)
		}
		if w != size[0] || h != size[1] {
			t.Fatalf("level %d size = %dx%d, want %dx%d", i, w, h, size[0], size[1])
		}
	}
}

func TestLinearAverageOfFourTexels(t *testing.T) {
	m := impl.NewMipChain(impl.ChainConfig{})
	mustBuild(t, m, 2, 2, []uint8{10, 20, 30, 40})
	got, err := m.Level(1)
	if err != nil {
		t.Fatalf("level 1: %v", err)
	}
	if len(got) != 1 || got[0] != 25 {
		t.Fatalf("2x2 average = %v, want [25]", got)
	}
}

func TestLevelCopyIsIndependent(t *testing.T) {
	m := impl.NewMipChain(impl.ChainConfig{})
	mustBuild(t, m, 4, 4, solidBase(4, 4, 7))
	got, err := m.Level(0)
	if err != nil {
		t.Fatalf("level 0: %v", err)
	}
	for i := range got {
		got[i] = 0
	}
	again, err := m.Level(0)
	if err != nil {
		t.Fatalf("level 0 reread: %v", err)
	}
	for i, v := range again {
		if v != 7 {
			t.Fatalf("texel %d changed to %d after mutating returned copy", i, v)
		}
	}
}

func TestLevelOutOfRangeReportsNoLevel(t *testing.T) {
	m := impl.NewMipChain(impl.ChainConfig{})
	mustBuild(t, m, 8, 8, make([]uint8, 64))
	for _, level := range []int{-1, 4, 9} {
		if _, err := m.Level(level); !errors.Is(err, impl.ErrNoLevel) {
			t.Fatalf("level %d: want ErrNoLevel, got %v", level, err)
		}
	}
}

func TestSampleLevelReadsSingleTexel(t *testing.T) {
	base := make([]uint8, 16)
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			base[y*4+x] = uint8(10 * (1 + 2*(y/2) + x/2))
		}
	}
	m := impl.NewMipChain(impl.ChainConfig{})
	mustBuild(t, m, 4, 4, base)
	got, err := m.SampleLevel(1, 1, 1)
	if err != nil {
		t.Fatalf("sample level 1: %v", err)
	}
	if got != 40 {
		t.Fatalf("sample(1,1,1) = %d, want 40", got)
	}
	if got, err := m.SampleLevel(0, 0, 0); err != nil || got != 10 {
		t.Fatalf("sample(0,0,0) = %d err=%v, want 10", got, err)
	}
}

func TestSampleLevelOutOfBounds(t *testing.T) {
	m := impl.NewMipChain(impl.ChainConfig{})
	mustBuild(t, m, 4, 4, solidBase(4, 4, 3))
	for _, c := range [][2]int{{4, 0}, {0, 4}, {-1, 0}, {0, -1}} {
		if _, err := m.SampleLevel(1, c[0], c[1]); !errors.Is(err, impl.ErrOutOfBounds) {
			t.Fatalf("sample(%d,%d): want ErrOutOfBounds, got %v", c[0], c[1], err)
		}
	}
}

func TestRebuildSameInputIsIdempotent(t *testing.T) {
	m := impl.NewMipChain(impl.ChainConfig{})
	base := solidBase(8, 8, 12)
	mustBuild(t, m, 8, 8, base)
	first := m.ChainLength()
	mustBuild(t, m, 8, 8, base)
	second := m.ChainLength()
	if first != 4 || second != 4 {
		t.Fatalf("chain length before/after rebuild = %d/%d, want 4/4", first, second)
	}
	st := m.Stats()
	if st.Builds != 2 {
		t.Fatalf("builds = %d, want 2", st.Builds)
	}
	if st.Levels != 4 {
		t.Fatalf("levels = %d, want 4", st.Levels)
	}
}

func TestGammaModeValidationAndQuery(t *testing.T) {
	m := impl.NewMipChain(impl.ChainConfig{})
	if got := m.Gamma(); got != impl.GammaLinear {
		t.Fatalf("default gamma = %v, want GammaLinear", got)
	}
	if err := m.SetGammaMode(impl.GammaMode(9)); !errors.Is(err, impl.ErrInvalidGamma) {
		t.Fatalf("want ErrInvalidGamma, got %v", err)
	}
	if got := m.Gamma(); got != impl.GammaLinear {
		t.Fatalf("gamma changed to %v after rejected set", got)
	}
	if err := m.SetGammaMode(impl.GammaSRGB); err != nil {
		t.Fatalf("set sRGB: %v", err)
	}
	if got := m.Gamma(); got != impl.GammaSRGB {
		t.Fatalf("gamma = %v, want GammaSRGB", got)
	}
}

func TestStatsCountTexelsAcrossLevels(t *testing.T) {
	m := impl.NewMipChain(impl.ChainConfig{})
	mustBuild(t, m, 4, 4, solidBase(4, 4, 1))
	st := m.Stats()
	if st.Texels != 21 {
		t.Fatalf("texels = %d, want 21", st.Texels)
	}
	if st.Resamples != 5 {
		t.Fatalf("resamples = %d, want 5", st.Resamples)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	m := impl.NewMipChain(impl.ChainConfig{Gamma: impl.GammaSRGB})
	mustBuild(t, m, 8, 4, solidBase(8, 4, 6))
	snap := m.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	m.Reset()
	if got := m.ChainLength(); got != 0 {
		t.Fatalf("chain length after reset = %d, want 0", got)
	}
	if err := m.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := m.ChainLength(); got != 4 {
		t.Fatalf("chain length after restore = %d, want 4", got)
	}
	got, err := m.Level(0)
	if err != nil {
		t.Fatalf("level 0 after restore: %v", err)
	}
	for i, v := range got {
		if v != 6 {
			t.Fatalf("texel %d = %d after restore, want 6", i, v)
		}
	}
	if g := m.Gamma(); g != impl.GammaSRGB {
		t.Fatalf("gamma after restore = %v, want GammaSRGB", g)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	m := impl.NewMipChain(impl.ChainConfig{})
	if err := m.Restore(impl.ChainSnapshot{Version: 2, Width: 2, Height: 2, Pixels: [][]uint8{{1, 2, 3, 4}}}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot, got %v", err)
	}
	if got := m.ChainLength(); got != 0 {
		t.Fatalf("chain length after rejected restore = %d, want 0", got)
	}
}
