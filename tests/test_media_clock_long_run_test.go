package task

import (
	"errors"
	"math"
	"reflect"
	"testing"

	impl "gsb/batch55-go-av-03"
)

func TestInvalidConfigLeavesNoState(t *testing.T) {
	for _, cfg := range []impl.BridgeConfig{
		{WindowSize: 1, TickNanos: 1_000_000, JumpTicks: 10},
		{WindowSize: 8, TickNanos: 0, JumpTicks: 10},
		{WindowSize: 8, TickNanos: 1_000_000, JumpTicks: -1},
	} {
		b := impl.NewMediaClockBridge(cfg)
		if _, err := b.Observe(10, 20); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("observe with %+v: want ErrInvalidConfig, got %v", cfg, err)
		}
		if _, err := b.Reanchor(10, 20); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("reanchor with %+v: want ErrInvalidConfig, got %v", cfg, err)
		}
		if len(b.Anchors()) != 0 || b.Segment() != 0 {
			t.Fatalf("invalid config wrote state: anchors=%+v segment=%d", b.Anchors(), b.Segment())
		}
		if _, ok := b.LastPoint(); ok {
			t.Fatal("invalid config wrote a last point")
		}
		if got := b.Stats(); got != (impl.BridgeStats{}) {
			t.Fatalf("invalid config changed stats: %+v", got)
		}
	}
}

func TestWrapUsesSignedForwardStep(t *testing.T) {
	b := newBridge(4)
	firstRaw := uint32(0xffffff00)
	first, err := b.Observe(firstRaw, 10_000_000_000)
	if err != nil {
		t.Fatalf("first observe: %v", err)
	}

	secondRaw := uint32(0x100)
	secondHost := int64(10_512_000_000)
	second, err := b.Observe(secondRaw, secondHost)
	if err != nil {
		t.Fatalf("wrap observe: %v", err)
	}
	if got := second.Unwrapped - first.Unwrapped; got != 512 {
		t.Fatalf("wrap tick delta: want 512, got %d", got)
	}
	if got := second.HostNanos - first.HostNanos; got != 512_000_000 {
		t.Fatalf("wrap host delta: want 512000000, got %d", got)
	}
	if second.Segment != 1 || second.Seq != 2 {
		t.Fatalf("wrap must stay in segment 1, got %+v", second)
	}
	if got := b.Stats().Wraps; got != 1 {
		t.Fatalf("want one wrap, got %d", got)
	}
	if got := b.DriftRate(); math.Abs(got-1_000_000) > 1e-6 {
		t.Fatalf("want fitted wrap rate 1000000, got %v", got)
	}

	translated, err := b.Translate(0x200)
	if err != nil {
		t.Fatalf("translate after wrap: %v", err)
	}
	if want := int64(10_768_000_000); translated != want {
		t.Fatalf("translate after wrap: want %d, got %d", want, translated)
	}
	if _, err := b.Translate(0xffffffff); !errors.Is(err, impl.ErrTimestampRegression) {
		t.Fatalf("backward translate across wrap: want ErrTimestampRegression, got %v", err)
	}
}

func TestWindowEvictsOldestAndRefits(t *testing.T) {
	b := impl.NewMediaClockBridge(impl.BridgeConfig{
		WindowSize: 3,
		TickNanos:  1_000_000,
		JumpTicks:  10_000,
	})

	type observation struct {
		raw  uint32
		host int64
	}
	inputs := []observation{
		{1000, 0},
		{1100, 150_000_000},
		{1200, 300_000_000},
		{1300, 450_000_000},
		{1400, 600_000_000},
	}
	for _, in := range inputs {
		if _, err := b.Observe(in.raw, in.host); err != nil {
			t.Fatalf("observe %+v: %v", in, err)
		}
	}

	anchors := b.Anchors()
	if len(anchors) != 3 {
		t.Fatalf("window must stay at capacity: got %d anchors", len(anchors))
	}
	if got := []uint32{anchors[0].Raw, anchors[1].Raw, anchors[2].Raw}; !reflect.DeepEqual(got, []uint32{1200, 1300, 1400}) {
		t.Fatalf("unexpected remaining window: %v", got)
	}
	if got := []int{anchors[0].Seq, anchors[1].Seq, anchors[2].Seq}; !reflect.DeepEqual(got, []int{3, 4, 5}) {
		t.Fatalf("eviction order did not preserve sequence: %v", got)
	}
	if got := b.DriftRate(); math.Abs(got-1_500_000) > 1e-6 {
		t.Fatalf("want rate fitted from remaining window 1500000, got %v", got)
	}

	anchors[0].Raw = 0
	if got := b.Anchors()[0].Raw; got != 1200 {
		t.Fatalf("Anchors must return a copy, bridge changed to %d", got)
	}
}

func TestJumpIsolatesSegmentDrift(t *testing.T) {
	b := impl.NewMediaClockBridge(impl.BridgeConfig{
		WindowSize: 8,
		TickNanos:  1_000_000,
		JumpTicks:  1000,
	})

	for _, in := range [][2]int64{{0, 0}, {1000, 2_000_000_000}, {2000, 4_000_000_000}} {
		if _, err := b.Observe(uint32(in[0]), in[1]); err != nil {
			t.Fatalf("segment 1 observe %v: %v", in, err)
		}
	}
	if got := b.DriftRate(); math.Abs(got-2_000_000) > 1e-6 {
		t.Fatalf("segment 1 drift: want 2000000, got %v", got)
	}

	jump, err := b.Observe(100_000, 20_000_000_000)
	if err != nil {
		t.Fatalf("jump observe: %v", err)
	}
	if jump.Segment != 2 || len(b.Anchors()) != 1 {
		t.Fatalf("jump must start a one-anchor segment: point=%+v anchors=%+v", jump, b.Anchors())
	}
	if got := b.DriftRate(); math.Abs(got-1_000_000) > 1e-6 {
		t.Fatalf("jump must use nominal tick, got drift %v", got)
	}

	next, err := b.Observe(101_000, 21_250_000_000)
	if err != nil {
		t.Fatalf("segment 2 observe: %v", err)
	}
	if next.Segment != 2 {
		t.Fatalf("want segment 2, got %+v", next)
	}
	if got := b.DriftRate(); math.Abs(got-1_250_000) > 1e-6 {
		t.Fatalf("segment 2 drift must come only from its anchors, got %v", got)
	}
}

func TestReanchorIsolatesSegmentDrift(t *testing.T) {
	b := impl.NewMediaClockBridge(impl.BridgeConfig{
		WindowSize: 8,
		TickNanos:  1_000_000,
		JumpTicks:  10_000,
	})
	if _, err := b.Observe(0, 0); err != nil {
		t.Fatalf("first observe: %v", err)
	}
	if _, err := b.Observe(1000, 2_000_000_000); err != nil {
		t.Fatalf("second observe: %v", err)
	}
	if got := b.DriftRate(); math.Abs(got-2_000_000) > 1e-6 {
		t.Fatalf("pre-reanchor drift: want 2000000, got %v", got)
	}

	point, err := b.Reanchor(9000, 9_000_000_000)
	if err != nil {
		t.Fatalf("reanchor: %v", err)
	}
	if point.Segment != 2 || point.DriftRate != 1_000_000 {
		t.Fatalf("reanchor must start with nominal drift: %+v", point)
	}
	if got := b.DriftRate(); got != 1_000_000 {
		t.Fatalf("reanchor leaked prior drift: got %v", got)
	}

	if _, err := b.Observe(9500, 9_625_000_000); err != nil {
		t.Fatalf("observe after reanchor: %v", err)
	}
	if got := b.DriftRate(); math.Abs(got-1_250_000) > 1e-6 {
		t.Fatalf("new segment must fit only its own anchors, got %v", got)
	}
}

func TestSnapshotContinuesWrapAcrossRestart(t *testing.T) {
	b := newBridge(3)
	for _, in := range [][2]int64{
		{int64(0xffffff00), 0},
		{int64(0x100), 512_000_000},
		{int64(0x200), 768_000_000},
	} {
		if _, err := b.Observe(uint32(in[0]), in[1]); err != nil {
			t.Fatalf("observe %v: %v", in, err)
		}
	}

	snap := b.Snapshot()
	restored := newBridge(3)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !reflect.DeepEqual(restored.Anchors(), b.Anchors()) {
		t.Fatalf("anchor window changed across restore")
	}
	if restored.Segment() != b.Segment() || restored.DriftRate() != b.DriftRate() {
		t.Fatalf("segment/drift changed across restore: %+v %v", restored.Snapshot(), restored.DriftRate())
	}

	wantTranslate, err := b.Translate(0x400)
	if err != nil {
		t.Fatalf("translate before restore: %v", err)
	}
	gotTranslate, err := restored.Translate(0x400)
	if err != nil {
		t.Fatalf("translate after restore: %v", err)
	}
	if gotTranslate != wantTranslate {
		t.Fatalf("translation changed across restore: want %d, got %d", wantTranslate, gotTranslate)
	}

	continued, err := restored.Observe(0x300, 1_024_000_000)
	if err != nil {
		t.Fatalf("observe after restore: %v", err)
	}
	if continued.Segment != 1 || continued.Unwrapped <= snap.Anchors[len(snap.Anchors)-1].Unwrapped {
		t.Fatalf("restored bridge did not continue the unwrapped segment: %+v", continued)
	}
}

func TestLongRunTimeline(t *testing.T) {
	wrap := newBridge(3)
	for _, in := range [][2]int64{
		{int64(0xfffffe00), 9_999_744_000},
		{int64(0xffffff00), 10_000_000_000},
		{int64(0x100), 10_512_000_000},
		{int64(0x200), 10_768_000_000},
	} {
		if _, err := wrap.Observe(uint32(in[0]), in[1]); err != nil {
			t.Fatalf("wrap timeline %v: %v", in, err)
		}
	}
	t.Logf("wrap timeline: anchors=%+v drift=%.0f", wrap.Anchors(), wrap.DriftRate())

	window := newBridge(3)
	for _, in := range [][2]int64{
		{1000, 0},
		{1100, 150_000_000},
		{1200, 300_000_000},
		{1300, 450_000_000},
		{1400, 600_000_000},
		{1500, 750_000_000},
	} {
		if _, err := window.Observe(uint32(in[0]), in[1]); err != nil {
			t.Fatalf("window timeline %v: %v", in, err)
		}
	}
	t.Logf("window timeline: anchors=%+v drift=%.0f", window.Anchors(), window.DriftRate())
}
