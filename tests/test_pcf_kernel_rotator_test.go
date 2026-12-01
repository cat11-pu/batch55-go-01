package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch55-go-gfx-17"
)

func uniformDepths(size int, depth float64) []float64 {
	out := make([]float64, size*size)
	for i := range out {
		out[i] = depth
	}
	return out
}

func smallKernel() []impl.Vec2 {
	return []impl.Vec2{{X: 0.1}, {X: -0.1}, {Y: 0.1}, {Y: -0.1}}
}

func newShadowFixture(t *testing.T, depth float64) *impl.PcfKernel {
	t.Helper()
	k := impl.NewPcfKernel(impl.PcfConfig{})
	if err := k.SetKernel(smallKernel()); err != nil {
		t.Fatalf("set kernel: %v", err)
	}
	if err := k.SetShadowMap(64, uniformDepths(64, depth)); err != nil {
		t.Fatalf("set shadow map: %v", err)
	}
	return k
}

func TestNewPcfDefaults(t *testing.T) {
	k := impl.NewPcfKernel(impl.PcfConfig{})
	if k.KernelSize() != 16 {
		t.Fatalf("kernel size = %d, want 16", k.KernelSize())
	}
	if math.Abs(k.BiasLimit()-0.01) > 1e-12 {
		t.Fatalf("bias limit = %v, want 0.01", k.BiasLimit())
	}
}

func TestSetKernelAccepts(t *testing.T) {
	k := impl.NewPcfKernel(impl.PcfConfig{})
	if err := k.SetKernel(smallKernel()); err != nil {
		t.Fatalf("valid kernel: %v", err)
	}
	if k.KernelSize() != 4 {
		t.Fatalf("kernel size = %d", k.KernelSize())
	}
}

func TestSetKernelRejectsEmpty(t *testing.T) {
	k := impl.NewPcfKernel(impl.PcfConfig{})
	if err := k.SetKernel(nil); !errors.Is(err, impl.ErrInvalidKernel) {
		t.Fatalf("want ErrInvalidKernel, got %v", err)
	}
}

func TestSetKernelRejectsOversize(t *testing.T) {
	k := impl.NewPcfKernel(impl.PcfConfig{})
	big := make([]impl.Vec2, 65)
	for i := range big {
		big[i] = impl.Vec2{X: 0.01 * float64(i)}
	}
	if err := k.SetKernel(big); !errors.Is(err, impl.ErrInvalidKernel) {
		t.Fatalf("want ErrInvalidKernel, got %v", err)
	}
}

func TestSetShadowMapRejectsMismatch(t *testing.T) {
	k := impl.NewPcfKernel(impl.PcfConfig{})
	if err := k.SetShadowMap(4, make([]float64, 15)); !errors.Is(err, impl.ErrInvalidShadowMap) {
		t.Fatalf("want ErrInvalidShadowMap, got %v", err)
	}
}

func TestSetShadowMapAccepts(t *testing.T) {
	k := impl.NewPcfKernel(impl.PcfConfig{})
	if err := k.SetShadowMap(64, uniformDepths(64, 0.5)); err != nil {
		t.Fatalf("valid map: %v", err)
	}
	if k.Size() != 64 {
		t.Fatalf("size = %d", k.Size())
	}
}

func TestRotateAtRangeAndVaries(t *testing.T) {
	k := impl.NewPcfKernel(impl.PcfConfig{})
	pts := [][2]int{{0, 0}, {3, 7}, {100, 200}, {-4, 9}, {15, 15}, {64, 128}}
	angles := make([]float64, len(pts))
	for i, p := range pts {
		a := k.RotateAt(p[0], p[1])
		if a < 0 || a >= 2*math.Pi {
			t.Fatalf("angle(%v) = %v out of range", p, a)
		}
		angles[i] = a
	}
	distinct := false
	for i := 1; i < len(angles); i++ {
		if angles[i] != angles[0] {
			distinct = true
			break
		}
	}
	if !distinct {
		t.Fatal("rotation angle should vary across pixels")
	}
}

func TestDepthBiasAtNormalIncidence(t *testing.T) {
	k := impl.NewPcfKernel(impl.PcfConfig{})
	if got := k.DepthBias(1); math.Abs(got-0.0005) > 1e-12 {
		t.Fatalf("bias at n.l=1 = %v, want 0.0005", got)
	}
}

func TestDepthBiasGrowsWithSlope(t *testing.T) {
	k := impl.NewPcfKernel(impl.PcfConfig{})
	b10 := k.DepthBias(1.0)
	b09 := k.DepthBias(0.9)
	b08 := k.DepthBias(0.8)
	if !(b08 > b09 && b09 > b10) {
		t.Fatalf("bias not increasing: 1.0=%v 0.9=%v 0.8=%v", b10, b09, b08)
	}
	if math.Abs(b08-0.002) > 1e-9 {
		t.Fatalf("bias at n.l=0.8 = %v, want 0.002", b08)
	}
}

func TestSetBiasLimitValidation(t *testing.T) {
	k := impl.NewPcfKernel(impl.PcfConfig{})
	for _, bad := range []float64{0, -0.5, math.NaN()} {
		if err := k.SetBiasLimit(bad); !errors.Is(err, impl.ErrInvalidBiasLimit) {
			t.Fatalf("limit %v: want ErrInvalidBiasLimit, got %v", bad, err)
		}
	}
	if err := k.SetBiasLimit(0.02); err != nil {
		t.Fatalf("valid limit: %v", err)
	}
	if math.Abs(k.BiasLimit()-0.02) > 1e-12 {
		t.Fatalf("bias limit = %v", k.BiasLimit())
	}
}

func TestVisibilityFullyLit(t *testing.T) {
	k := newShadowFixture(t, 1.0)
	v, err := k.Visibility(32, 32, 0.5, 1.0)
	if err != nil {
		t.Fatalf("visibility: %v", err)
	}
	if math.Abs(v-1) > 1e-12 {
		t.Fatalf("visibility = %v, want 1", v)
	}
}

func TestVisibilityFullyShadowed(t *testing.T) {
	k := newShadowFixture(t, 0.2)
	v, err := k.Visibility(32, 32, 0.5, 1.0)
	if err != nil {
		t.Fatalf("visibility: %v", err)
	}
	if math.Abs(v) > 1e-12 {
		t.Fatalf("visibility = %v, want 0", v)
	}
}

func TestVisibilityUsesBias(t *testing.T) {
	k := newShadowFixture(t, 0.5006)
	lit, err := k.Visibility(32, 32, 0.5009, 1.0)
	if err != nil {
		t.Fatalf("visibility lit: %v", err)
	}
	if math.Abs(lit-1) > 1e-12 {
		t.Fatalf("near surface should be lit, got %v", lit)
	}
	dark, err := k.Visibility(32, 32, 0.5015, 1.0)
	if err != nil {
		t.Fatalf("visibility dark: %v", err)
	}
	if math.Abs(dark) > 1e-12 {
		t.Fatalf("far surface should be shadowed, got %v", dark)
	}
}

func TestStatsCountsQueriesAndTaps(t *testing.T) {
	k := newShadowFixture(t, 1.0)
	if _, err := k.Visibility(32, 32, 0.5, 1.0); err != nil {
		t.Fatalf("visibility: %v", err)
	}
	st := k.Stats()
	if st.Queries != 1 || st.Taps != 4 || st.OffMap != 0 {
		t.Fatalf("stats = %+v", st)
	}
}

func TestResetKeepsKernel(t *testing.T) {
	k := newShadowFixture(t, 1.0)
	if _, err := k.Visibility(32, 32, 0.5, 1.0); err != nil {
		t.Fatalf("visibility: %v", err)
	}
	k.Reset()
	if k.Stats() != (impl.PcfStats{}) {
		t.Fatalf("stats after reset = %+v", k.Stats())
	}
	if k.KernelSize() != 4 {
		t.Fatalf("kernel size after reset = %d", k.KernelSize())
	}
}
