package task

import (
	"errors"
	"math"
	"reflect"
	"testing"

	impl "gsb/batch55-go-gfx-02"
)

func newCompositor(w, h int, bg impl.Rgba) *impl.BlendLayer {
	return impl.NewBlendLayer(impl.BlendConfig{Width: w, Height: h, Background: bg})
}

func TestNewBlendLayerDefaults(t *testing.T) {
	b := impl.NewBlendLayer(impl.BlendConfig{})
	if got := b.LayerCount(); got != 0 {
		t.Fatalf("layer count = %d, want 0", got)
	}
	c, err := b.Composite()
	if err != nil {
		t.Fatalf("composite: %v", err)
	}
	if c.Width != 1 || c.Height != 1 {
		t.Fatalf("canvas = %dx%d, want 1x1", c.Width, c.Height)
	}
	if len(c.Pixels) != 1 || c.Pixels[0] != (impl.Rgba{}) {
		t.Fatalf("pixels = %v, want one black pixel", c.Pixels)
	}
}

func TestAddLayerSequentialIndices(t *testing.T) {
	b := newCompositor(1, 1, impl.Rgba{})
	specs := []impl.LayerSpec{
		{Mode: impl.ModeNormal, Opacity: 1, Visible: true, Fill: impl.Rgba{R: 10}},
		{Mode: impl.ModeMultiply, Opacity: 1, Visible: true, Fill: impl.Rgba{R: 20}},
		{Mode: impl.ModeScreen, Opacity: 1, Visible: true, Fill: impl.Rgba{R: 30}},
	}
	for i, spec := range specs {
		idx, err := b.AddLayer(spec)
		if err != nil {
			t.Fatalf("add %d: %v", i, err)
		}
		if idx != i {
			t.Fatalf("index = %d, want %d", idx, i)
		}
	}
	if got := b.LayerCount(); got != 3 {
		t.Fatalf("layer count = %d, want 3", got)
	}
}

func TestAddLayerRejectsInvalidMode(t *testing.T) {
	b := newCompositor(1, 1, impl.Rgba{})
	if _, err := b.AddLayer(impl.LayerSpec{Mode: impl.BlendMode(9), Opacity: 1, Visible: true}); !errors.Is(err, impl.ErrInvalidMode) {
		t.Fatalf("want ErrInvalidMode, got %v", err)
	}
	if got := b.LayerCount(); got != 0 {
		t.Fatalf("layer count = %d, want 0", got)
	}
}

func TestAddLayerRejectsInvalidOpacity(t *testing.T) {
	b := newCompositor(1, 1, impl.Rgba{})
	for _, opacity := range []float64{-0.1, 1.1, math.NaN()} {
		if _, err := b.AddLayer(impl.LayerSpec{Mode: impl.ModeNormal, Opacity: opacity, Visible: true}); !errors.Is(err, impl.ErrInvalidOpacity) {
			t.Fatalf("opacity %v: want ErrInvalidOpacity, got %v", opacity, err)
		}
	}
	if got := b.LayerCount(); got != 0 {
		t.Fatalf("layer count = %d, want 0", got)
	}
}

func TestSetLayerValidatesIndex(t *testing.T) {
	b := newCompositor(1, 1, impl.Rgba{})
	if err := b.SetLayer(3, impl.LayerSpec{Mode: impl.ModeNormal, Opacity: 1, Visible: true}); !errors.Is(err, impl.ErrLayerNotFound) {
		t.Fatalf("want ErrLayerNotFound, got %v", err)
	}
	if _, err := b.AddLayer(impl.LayerSpec{Mode: impl.ModeNormal, Opacity: 1, Visible: true, Fill: impl.Rgba{R: 5}}); err != nil {
		t.Fatalf("add: %v", err)
	}
	if err := b.SetLayer(0, impl.LayerSpec{Mode: impl.BlendMode(-1), Opacity: 1, Visible: true}); !errors.Is(err, impl.ErrInvalidMode) {
		t.Fatalf("want ErrInvalidMode, got %v", err)
	}
	stats := b.LayerStats()
	if len(stats) != 1 || stats[0].Mode != impl.ModeNormal {
		t.Fatalf("stats = %+v, want unchanged normal layer", stats)
	}
}

func TestRemoveLayerKeepsOrder(t *testing.T) {
	b := newCompositor(1, 1, impl.Rgba{})
	modes := []impl.BlendMode{impl.ModeNormal, impl.ModeMultiply, impl.ModeScreen}
	for _, mode := range modes {
		if _, err := b.AddLayer(impl.LayerSpec{Mode: mode, Opacity: 1, Visible: true}); err != nil {
			t.Fatalf("add %v: %v", mode, err)
		}
	}
	if err := b.RemoveLayer(0); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if got := b.LayerCount(); got != 2 {
		t.Fatalf("layer count = %d, want 2", got)
	}
	stats := b.LayerStats()
	if len(stats) != 2 || stats[0].Mode != impl.ModeMultiply || stats[1].Mode != impl.ModeScreen {
		t.Fatalf("stats = %+v, want multiply then screen", stats)
	}
	if err := b.RemoveLayer(5); !errors.Is(err, impl.ErrLayerNotFound) {
		t.Fatalf("want ErrLayerNotFound, got %v", err)
	}
}

func TestNormalOpaqueReplacesBackground(t *testing.T) {
	b := newCompositor(1, 1, impl.Rgba{R: 10, G: 20, B: 30})
	if _, err := b.AddLayer(impl.LayerSpec{Mode: impl.ModeNormal, Opacity: 1, Visible: true, Fill: impl.Rgba{R: 200, G: 100, B: 50}}); err != nil {
		t.Fatalf("add: %v", err)
	}
	c, err := b.Composite()
	if err != nil {
		t.Fatalf("composite: %v", err)
	}
	if c.Pixels[0] != (impl.Rgba{R: 200, G: 100, B: 50}) {
		t.Fatalf("pixel = %+v", c.Pixels[0])
	}
}

func TestMultiplyOpaqueBlend(t *testing.T) {
	b := newCompositor(1, 1, impl.Rgba{R: 100, G: 100, B: 100})
	if _, err := b.AddLayer(impl.LayerSpec{Mode: impl.ModeMultiply, Opacity: 1, Visible: true, Fill: impl.Rgba{R: 200, G: 200, B: 200}}); err != nil {
		t.Fatalf("add: %v", err)
	}
	c, err := b.Composite()
	if err != nil {
		t.Fatalf("composite: %v", err)
	}
	if c.Pixels[0] != (impl.Rgba{R: 78, G: 78, B: 78}) {
		t.Fatalf("pixel = %+v, want 78", c.Pixels[0])
	}
}

func TestScreenOpaqueBlend(t *testing.T) {
	b := newCompositor(1, 1, impl.Rgba{R: 100, G: 100, B: 100})
	if _, err := b.AddLayer(impl.LayerSpec{Mode: impl.ModeScreen, Opacity: 1, Visible: true, Fill: impl.Rgba{R: 50, G: 50, B: 50}}); err != nil {
		t.Fatalf("add: %v", err)
	}
	c, err := b.Composite()
	if err != nil {
		t.Fatalf("composite: %v", err)
	}
	if c.Pixels[0] != (impl.Rgba{R: 130, G: 130, B: 130}) {
		t.Fatalf("pixel = %+v, want 130", c.Pixels[0])
	}
}

func TestOverlayUsesDestinationHalf(t *testing.T) {
	low := newCompositor(1, 1, impl.Rgba{R: 100, G: 100, B: 100})
	if _, err := low.AddLayer(impl.LayerSpec{Mode: impl.ModeOverlay, Opacity: 1, Visible: true, Fill: impl.Rgba{R: 180, G: 180, B: 180}}); err != nil {
		t.Fatalf("add low: %v", err)
	}
	c, err := low.Composite()
	if err != nil {
		t.Fatalf("low composite: %v", err)
	}
	if c.Pixels[0] != (impl.Rgba{R: 141, G: 141, B: 141}) {
		t.Fatalf("low pixel = %+v, want 141", c.Pixels[0])
	}
	high := newCompositor(1, 1, impl.Rgba{R: 200, G: 200, B: 200})
	if _, err := high.AddLayer(impl.LayerSpec{Mode: impl.ModeOverlay, Opacity: 1, Visible: true, Fill: impl.Rgba{R: 100, G: 100, B: 100}}); err != nil {
		t.Fatalf("add high: %v", err)
	}
	c, err = high.Composite()
	if err != nil {
		t.Fatalf("high composite: %v", err)
	}
	if c.Pixels[0] != (impl.Rgba{R: 188, G: 188, B: 188}) {
		t.Fatalf("high pixel = %+v, want 188", c.Pixels[0])
	}
}

func TestTopLayerWinsInOrder(t *testing.T) {
	b := newCompositor(1, 1, impl.Rgba{})
	fills := []uint8{10, 20, 30}
	for _, v := range fills {
		if _, err := b.AddLayer(impl.LayerSpec{Mode: impl.ModeNormal, Opacity: 1, Visible: true, Fill: impl.Rgba{R: v, G: v, B: v}}); err != nil {
			t.Fatalf("add %d: %v", v, err)
		}
	}
	c, err := b.Composite()
	if err != nil {
		t.Fatalf("composite: %v", err)
	}
	if c.Pixels[0] != (impl.Rgba{R: 30, G: 30, B: 30}) {
		t.Fatalf("pixel = %+v, want last layer", c.Pixels[0])
	}
}

func TestCompositeRectClipsToCanvas(t *testing.T) {
	b := newCompositor(4, 4, impl.Rgba{R: 7, G: 8, B: 9})
	if _, err := b.AddLayer(impl.LayerSpec{Mode: impl.ModeNormal, Opacity: 1, Visible: true, Fill: impl.Rgba{R: 1, G: 2, B: 3}}); err != nil {
		t.Fatalf("add: %v", err)
	}
	c, err := b.CompositeRect(impl.Rect{X0: 2, Y0: 2, X1: 6, Y1: 6})
	if err != nil {
		t.Fatalf("rect composite: %v", err)
	}
	if c.Width != 2 || c.Height != 2 {
		t.Fatalf("canvas = %dx%d, want 2x2", c.Width, c.Height)
	}
	want := []impl.Rgba{{R: 1, G: 2, B: 3}, {R: 1, G: 2, B: 3}, {R: 1, G: 2, B: 3}, {R: 1, G: 2, B: 3}}
	if !reflect.DeepEqual(c.Pixels, want) {
		t.Fatalf("pixels = %v", c.Pixels)
	}
	stats := b.LayerStats()
	if len(stats) != 1 || stats[0].Contributions != 4 {
		t.Fatalf("stats = %+v, want 4 contributions", stats)
	}
}

func TestCompositeRectEmptyRejected(t *testing.T) {
	b := newCompositor(4, 4, impl.Rgba{})
	if _, err := b.CompositeRect(impl.Rect{X0: 5, Y0: 5, X1: 6, Y1: 6}); !errors.Is(err, impl.ErrEmptyRect) {
		t.Fatalf("outside rect: want ErrEmptyRect, got %v", err)
	}
	if _, err := b.CompositeRect(impl.Rect{X0: 2, Y0: 2, X1: 2, Y1: 4}); !errors.Is(err, impl.ErrEmptyRect) {
		t.Fatalf("inverted rect: want ErrEmptyRect, got %v", err)
	}
}

func TestResetRestoresBackground(t *testing.T) {
	bg := impl.Rgba{R: 4, G: 5, B: 6}
	b := newCompositor(1, 1, bg)
	if _, err := b.AddLayer(impl.LayerSpec{Mode: impl.ModeNormal, Opacity: 1, Visible: true, Fill: impl.Rgba{R: 9}}); err != nil {
		t.Fatalf("add: %v", err)
	}
	if _, err := b.Composite(); err != nil {
		t.Fatalf("composite: %v", err)
	}
	if err := b.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if got := b.LayerCount(); got != 0 {
		t.Fatalf("layer count = %d, want 0", got)
	}
	c, err := b.Composite()
	if err != nil {
		t.Fatalf("composite after reset: %v", err)
	}
	if c.Pixels[0] != bg {
		t.Fatalf("pixel = %+v, want background", c.Pixels[0])
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	b := newCompositor(2, 1, impl.Rgba{R: 3, G: 3, B: 3})
	if _, err := b.AddLayer(impl.LayerSpec{Mode: impl.ModeMultiply, Opacity: 1, Visible: true, Fill: impl.Rgba{R: 100, G: 100, B: 100}}); err != nil {
		t.Fatalf("add 1: %v", err)
	}
	if _, err := b.AddLayer(impl.LayerSpec{Mode: impl.ModeScreen, Opacity: 1, Visible: true, Fill: impl.Rgba{R: 50, G: 50, B: 50}}); err != nil {
		t.Fatalf("add 2: %v", err)
	}
	before, err := b.Composite()
	if err != nil {
		t.Fatalf("composite: %v", err)
	}
	st, err := b.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if st.Version != 1 || len(st.Layers) != 2 {
		t.Fatalf("snapshot = %+v", st)
	}
	if err := b.RemoveLayer(0); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := b.Composite(); err != nil {
		t.Fatalf("mutated composite: %v", err)
	}
	if err := b.Restore(st); err != nil {
		t.Fatalf("restore: %v", err)
	}
	after, err := b.Composite()
	if err != nil {
		t.Fatalf("composite after restore: %v", err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("canvas changed after restore: %v vs %v", before, after)
	}
	stats := b.LayerStats()
	if len(stats) != 2 || stats[0].Mode != impl.ModeMultiply || stats[1].Mode != impl.ModeScreen {
		t.Fatalf("stats = %+v", stats)
	}
	bad := st
	bad.Version = 2
	if err := b.Restore(bad); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot, got %v", err)
	}
}
