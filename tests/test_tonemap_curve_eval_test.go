package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch55-go-gfx-16"
)

func mapOne(t *testing.T, c *impl.ToneCurve, r, g, b float64) impl.Vec3 {
	t.Helper()
	v, err := c.Map(r, g, b)
	if err != nil {
		t.Fatalf("map(%v,%v,%v): %v", r, g, b, err)
	}
	return v
}

func near(a, b float64) bool { return math.Abs(a-b) <= 1e-9 }

func TestNewToneCurveDefaults(t *testing.T) {
	c := impl.NewToneCurve(impl.CurveConfig{})
	if c.Operator() != "filmic" {
		t.Fatalf("operator = %q, want filmic", c.Operator())
	}
	if !near(c.Exposure(), 1) {
		t.Fatalf("exposure = %v, want 1", c.Exposure())
	}
	if !near(c.WhitePoint(), 4) {
		t.Fatalf("white point = %v, want 4", c.WhitePoint())
	}
}

func TestSetOperatorRejectsUnknown(t *testing.T) {
	c := impl.NewToneCurve(impl.CurveConfig{})
	if err := c.SetOperator("reinhard"); !errors.Is(err, impl.ErrUnknownOperator) {
		t.Fatalf("want ErrUnknownOperator, got %v", err)
	}
	if c.Operator() != "filmic" {
		t.Fatalf("operator changed to %q", c.Operator())
	}
}

func TestSetExposureValidation(t *testing.T) {
	c := impl.NewToneCurve(impl.CurveConfig{})
	for _, bad := range []float64{0, -1, math.NaN()} {
		if err := c.SetExposure(bad); !errors.Is(err, impl.ErrInvalidExposure) {
			t.Fatalf("exposure %v: want ErrInvalidExposure, got %v", bad, err)
		}
	}
	if err := c.SetExposure(2.5); err != nil {
		t.Fatalf("valid exposure: %v", err)
	}
	if !near(c.Exposure(), 2.5) {
		t.Fatalf("exposure = %v", c.Exposure())
	}
}

func TestSetWhitePointValidation(t *testing.T) {
	c := impl.NewToneCurve(impl.CurveConfig{})
	for _, bad := range []float64{1, 0.5, math.Inf(1)} {
		if err := c.SetWhitePoint(bad); !errors.Is(err, impl.ErrInvalidWhitePoint) {
			t.Fatalf("white point %v: want ErrInvalidWhitePoint, got %v", bad, err)
		}
	}
	if err := c.SetWhitePoint(8); err != nil {
		t.Fatalf("valid white point: %v", err)
	}
	if !near(c.WhitePoint(), 8) {
		t.Fatalf("white point = %v", c.WhitePoint())
	}
}

func TestMapShadowSegmentIsLinear(t *testing.T) {
	c := impl.NewToneCurve(impl.CurveConfig{})
	got := mapOne(t, c, 0.1, 0.125, 0.25)
	if !near(got.R, 0.1) || !near(got.G, 0.125) || !near(got.B, 0.25) {
		t.Fatalf("shadow segment = %+v", got)
	}
}

func TestMapMidSegmentRational(t *testing.T) {
	c := impl.NewToneCurve(impl.CurveConfig{})
	got := mapOne(t, c, 0.5, 0.5, 0.5)
	if !near(got.R, 0.42441860465116277) {
		t.Fatalf("mid segment R = %.17f", got.R)
	}
	one := mapOne(t, c, 1, 1, 1)
	if !near(one.R, 0.5760869565217391) {
		t.Fatalf("mid segment at 1 = %.17f", one.R)
	}
}

func TestMapAtWhitePoint(t *testing.T) {
	c := impl.NewToneCurve(impl.CurveConfig{})
	got := mapOne(t, c, 4, 4, 4)
	if !near(got.R, 0.75) || !near(got.G, 0.75) || !near(got.B, 0.75) {
		t.Fatalf("at white point = %+v", got)
	}
}

func TestMapBatchMatchesSingle(t *testing.T) {
	c := impl.NewToneCurve(impl.CurveConfig{})
	in := []impl.Vec3{{R: 0.1}, {R: 0.5}, {R: 1}}
	got, err := c.MapBatch(in)
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("len = %d", len(got))
	}
	for i, v := range in {
		want := mapOne(t, c, v.R, v.G, v.B) // stats double-counted here, not asserted
		if !near(got[i].R, want.R) {
			t.Fatalf("element %d = %v, want %v", i, got[i], want)
		}
	}
}

func TestMapBatchEmptyIsNonNil(t *testing.T) {
	c := impl.NewToneCurve(impl.CurveConfig{})
	got, err := c.MapBatch(nil)
	if err != nil {
		t.Fatalf("empty batch: %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("empty batch = %#v", got)
	}
	if c.Stats() != (impl.CurveStats{}) {
		t.Fatalf("stats changed: %+v", c.Stats())
	}
}

func TestMapRejectsNaN(t *testing.T) {
	c := impl.NewToneCurve(impl.CurveConfig{})
	if _, err := c.Map(math.NaN(), 0, 0); !errors.Is(err, impl.ErrNaNInput) {
		t.Fatalf("want ErrNaNInput, got %v", err)
	}
	st := c.Stats()
	if st.Rejected != 1 || st.Mapped != 0 {
		t.Fatalf("stats = %+v", st)
	}
}

func TestMapBatchRejectsNaNWithoutPartial(t *testing.T) {
	c := impl.NewToneCurve(impl.CurveConfig{})
	_, err := c.MapBatch([]impl.Vec3{{R: 0.2}, {R: math.NaN()}, {R: 0.3}})
	if !errors.Is(err, impl.ErrNaNInput) {
		t.Fatalf("want ErrNaNInput, got %v", err)
	}
	st := c.Stats()
	if st.Mapped != 0 || st.Rejected != 1 {
		t.Fatalf("stats = %+v", st)
	}
}

func TestIsMonotonic(t *testing.T) {
	c := impl.NewToneCurve(impl.CurveConfig{})
	if !c.IsMonotonic(64) {
		t.Fatal("curve should be monotonic with 64 samples")
	}
	if c.IsMonotonic(1) {
		t.Fatal("samples < 2 should report false")
	}
}

func TestStatsCountsMapped(t *testing.T) {
	c := impl.NewToneCurve(impl.CurveConfig{})
	mapOne(t, c, 0.1, 0.2, 0.3)
	mapOne(t, c, 0.4, 0.5, 0.6)
	if _, err := c.MapBatch([]impl.Vec3{{R: 0.1}, {R: 0.2}, {R: 0.3}}); err != nil {
		t.Fatalf("batch: %v", err)
	}
	st := c.Stats()
	if st.Mapped != 5 || st.Clamped != 0 || st.Rejected != 0 {
		t.Fatalf("stats = %+v", st)
	}
}

func TestSnapshotRestore(t *testing.T) {
	c := impl.NewToneCurve(impl.CurveConfig{})
	if err := c.SetExposure(2); err != nil {
		t.Fatalf("exposure: %v", err)
	}
	if err := c.SetWhitePoint(8); err != nil {
		t.Fatalf("white point: %v", err)
	}
	snap := c.Snapshot()
	if snap.Version != 1 || !near(snap.Exposure, 2) || !near(snap.WhitePoint, 8) || snap.Operator != "filmic" {
		t.Fatalf("snapshot = %+v", snap)
	}
	other := impl.NewToneCurve(impl.CurveConfig{})
	if err := other.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !near(other.Exposure(), 2) || !near(other.WhitePoint(), 8) {
		t.Fatalf("restored exposure=%v white=%v", other.Exposure(), other.WhitePoint())
	}
	if err := other.Restore(impl.CurveSnapshot{Version: 2}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot, got %v", err)
	}
}

func TestResetKeepsConfig(t *testing.T) {
	c := impl.NewToneCurve(impl.CurveConfig{})
	mapOne(t, c, 0.5, 0.5, 0.5)
	c.Reset()
	if c.Stats() != (impl.CurveStats{}) {
		t.Fatalf("stats after reset = %+v", c.Stats())
	}
	if c.Operator() != "filmic" || !near(c.Exposure(), 1) || !near(c.WhitePoint(), 4) {
		t.Fatalf("config changed: op=%q exp=%v white=%v", c.Operator(), c.Exposure(), c.WhitePoint())
	}
}
