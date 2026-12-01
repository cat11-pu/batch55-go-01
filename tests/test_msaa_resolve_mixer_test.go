package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch55-go-gfx-20"
)

func newMix(t *testing.T, w, h int) *impl.ResolveMix {
	t.Helper()
	r := impl.NewResolveMix(impl.ResolveConfig{SampleCount: 4})
	if err := r.SetExtent(w, h); err != nil {
		t.Fatalf("extent %dx%d: %v", w, h, err)
	}
	return r
}

func writeAll(t *testing.T, r *impl.ResolveMix, x, y int, samples []impl.Color) {
	t.Helper()
	for i, c := range samples {
		if err := r.WriteSample(x, y, i, c); err != nil {
			t.Fatalf("write sample %d: %v", i, err)
		}
	}
}

func sameColor(a, b impl.Color) bool {
	return math.Abs(a.R-b.R) <= 1e-12 && math.Abs(a.G-b.G) <= 1e-12 && math.Abs(a.B-b.B) <= 1e-12
}

func TestNewResolveDefaults(t *testing.T) {
	r := impl.NewResolveMix(impl.ResolveConfig{})
	if r.SampleCount() != 4 {
		t.Fatalf("sample count = %d, want 4", r.SampleCount())
	}
	if r.SRGB() {
		t.Fatal("sRGB should default to false")
	}
	if !sameColor(r.Background(), impl.Color{}) {
		t.Fatalf("background = %+v", r.Background())
	}
	if r.Stats() != (impl.ResolveStats{}) {
		t.Fatalf("stats = %+v", r.Stats())
	}
}

func TestSetExtentRejectsInvalid(t *testing.T) {
	r := impl.NewResolveMix(impl.ResolveConfig{SampleCount: 4})
	for _, e := range [][2]int{{0, 4}, {4, 0}, {-1, 4}, {9000, 4}} {
		if err := r.SetExtent(e[0], e[1]); !errors.Is(err, impl.ErrInvalidExtent) {
			t.Fatalf("extent %v: want ErrInvalidExtent, got %v", e, err)
		}
	}
}

func TestSetExtentAccepts(t *testing.T) {
	r := impl.NewResolveMix(impl.ResolveConfig{SampleCount: 4})
	if err := r.SetExtent(4, 4); err != nil {
		t.Fatalf("valid extent: %v", err)
	}
	if r.Stats().Pixels != 16 {
		t.Fatalf("pixels = %d, want 16", r.Stats().Pixels)
	}
}

func TestSetSampleCountValidation(t *testing.T) {
	r := impl.NewResolveMix(impl.ResolveConfig{})
	if err := r.SetSampleCount(8); err != nil {
		t.Fatalf("valid count: %v", err)
	}
	if r.SampleCount() != 8 {
		t.Fatalf("sample count = %d", r.SampleCount())
	}
	for _, bad := range []int{0, 3, 6} {
		if err := r.SetSampleCount(bad); !errors.Is(err, impl.ErrInvalidSampleCount) {
			t.Fatalf("count %d: want ErrInvalidSampleCount, got %v", bad, err)
		}
	}
}

func TestWriteSampleRejectsBadIndex(t *testing.T) {
	r := newMix(t, 4, 4)
	if err := r.WriteSample(0, 0, 4, impl.Color{}); !errors.Is(err, impl.ErrInvalidSample) {
		t.Fatalf("want ErrInvalidSample, got %v", err)
	}
}

func TestWriteSampleRejectsOutOfBounds(t *testing.T) {
	r := newMix(t, 4, 4)
	if err := r.WriteSample(4, 0, 0, impl.Color{}); !errors.Is(err, impl.ErrOutOfBounds) {
		t.Fatalf("want ErrOutOfBounds, got %v", err)
	}
	if err := r.WriteSample(0, -1, 0, impl.Color{}); !errors.Is(err, impl.ErrOutOfBounds) {
		t.Fatalf("negative y: want ErrOutOfBounds, got %v", err)
	}
}

func TestWriteSampleRejectsBadColor(t *testing.T) {
	r := newMix(t, 4, 4)
	if err := r.WriteSample(0, 0, 0, impl.Color{R: 1.5}); !errors.Is(err, impl.ErrInvalidColor) {
		t.Fatalf("want ErrInvalidColor, got %v", err)
	}
	if err := r.WriteSample(0, 0, 0, impl.Color{G: math.NaN()}); !errors.Is(err, impl.ErrInvalidColor) {
		t.Fatalf("NaN: want ErrInvalidColor, got %v", err)
	}
}

func TestMaskBits(t *testing.T) {
	r := newMix(t, 4, 4)
	if err := r.WriteSample(1, 1, 0, impl.Color{R: 1}); err != nil {
		t.Fatalf("write 0: %v", err)
	}
	if err := r.WriteSample(1, 1, 2, impl.Color{B: 1}); err != nil {
		t.Fatalf("write 2: %v", err)
	}
	mask, err := r.MaskOf(1, 1)
	if err != nil {
		t.Fatalf("mask: %v", err)
	}
	if mask != 0b0101 {
		t.Fatalf("mask = %04b, want 0101", mask)
	}
}

func TestResolveFullCoverageAverage(t *testing.T) {
	r := newMix(t, 1, 1)
	writeAll(t, r, 0, 0, []impl.Color{
		{R: 0, G: 1, B: 0},
		{R: 0.2, G: 1, B: 0},
		{R: 0.4, G: 1, B: 0},
		{R: 0.6, G: 1, B: 0},
	})
	got, err := r.ResolvePixel(0, 0)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if !sameColor(got, (impl.Color{R: 0.3, G: 1, B: 0})) {
		t.Fatalf("resolved = %+v, want {0.3 1 0}", got)
	}
	again, err := r.ResolvePixel(0, 0)
	if err != nil {
		t.Fatalf("resolve again: %v", err)
	}
	if !sameColor(again, got) {
		t.Fatalf("repeat resolve changed: %+v vs %+v", again, got)
	}
	if mask, _ := r.MaskOf(0, 0); mask != 0b1111 {
		t.Fatalf("mask cleared after resolve: %04b", mask)
	}
}

func TestResolveOverwritesSample(t *testing.T) {
	r := newMix(t, 1, 1)
	writeAll(t, r, 0, 0, []impl.Color{
		{R: 1}, {R: 1}, {R: 1}, {R: 1},
	})
	if err := r.WriteSample(0, 0, 0, impl.Color{B: 1}); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	got, err := r.ResolvePixel(0, 0)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if !sameColor(got, (impl.Color{R: 0.75, B: 0.25})) {
		t.Fatalf("resolved = %+v, want {0.75 0 0.25}", got)
	}
}

func TestResolveRectRowMajor(t *testing.T) {
	r := newMix(t, 2, 2)
	for k := 0; k < 4; k++ {
		c := impl.Color{R: 0.2 * float64(k)}
		writeAll(t, r, k%2, k/2, []impl.Color{c, c, c, c})
	}
	got, err := r.ResolveRect(0, 0, 2, 2)
	if err != nil {
		t.Fatalf("resolve rect: %v", err)
	}
	if len(got) != 4 {
		t.Fatalf("len = %d", len(got))
	}
	for k := 0; k < 4; k++ {
		if math.Abs(got[k].R-0.2*float64(k)) > 1e-12 {
			t.Fatalf("pixel %d = %+v", k, got[k])
		}
	}
}

func TestResolveRectRejectsInvalid(t *testing.T) {
	r := newMix(t, 2, 2)
	for _, rect := range [][4]int{{0, 0, 0, 0}, {1, 0, 1, 2}, {0, 0, 3, 2}, {-1, 0, 2, 2}} {
		if _, err := r.ResolveRect(rect[0], rect[1], rect[2], rect[3]); !errors.Is(err, impl.ErrInvalidRect) {
			t.Fatalf("rect %v: want ErrInvalidRect, got %v", rect, err)
		}
	}
}

func TestSRGBToggle(t *testing.T) {
	r := impl.NewResolveMix(impl.ResolveConfig{})
	r.SetSRGB(true)
	if !r.SRGB() {
		t.Fatal("sRGB should be on")
	}
	r.SetSRGB(false)
	if r.SRGB() {
		t.Fatal("sRGB should be off")
	}
}

func TestClearResetsMasksAndStats(t *testing.T) {
	r := newMix(t, 4, 4)
	writeAll(t, r, 0, 0, []impl.Color{{R: 1}, {G: 1}, {B: 1}, {R: 0.5}})
	if _, err := r.ResolvePixel(0, 0); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	r.Clear()
	mask, err := r.MaskOf(0, 0)
	if err != nil {
		t.Fatalf("mask: %v", err)
	}
	if mask != 0 {
		t.Fatalf("mask after clear = %04b", mask)
	}
	st := r.Stats()
	if st.Samples != 0 || st.Resolved != 0 || st.BackgroundHits != 0 {
		t.Fatalf("stats after clear = %+v", st)
	}
	if st.Pixels != 16 {
		t.Fatalf("pixels = %d", st.Pixels)
	}
}

func TestStatsCountsWritesAndResolves(t *testing.T) {
	r := newMix(t, 2, 2)
	c := impl.Color{R: 0.5, G: 0.5, B: 0.5}
	writeAll(t, r, 0, 0, []impl.Color{c, c, c, c})
	writeAll(t, r, 1, 0, []impl.Color{c, c, c, c})
	if _, err := r.ResolvePixel(0, 0); err != nil {
		t.Fatalf("resolve first: %v", err)
	}
	if _, err := r.ResolvePixel(1, 0); err != nil {
		t.Fatalf("resolve second: %v", err)
	}
	st := r.Stats()
	if st.Pixels != 4 || st.Samples != 8 || st.Resolved != 2 || st.BackgroundHits != 0 {
		t.Fatalf("stats = %+v", st)
	}
}
