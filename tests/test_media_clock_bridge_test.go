package task

import (
	"errors"
	"math"
	"reflect"
	"testing"

	impl "gsb/batch55-go-av-03"
)

func newBridge(window int) *impl.MediaClockBridge {
	return impl.NewMediaClockBridge(impl.BridgeConfig{
		WindowSize: window,
		TickNanos:  1_000_000,
		JumpTicks:  10_000,
	})
}

func TestObserveFirstAnchor(t *testing.T) {
	b := newBridge(8)
	p, err := b.Observe(1000, 5_000_000)
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if p.Seq != 1 || p.Segment != 1 || p.Raw != 1000 || p.Unwrapped != 1000 {
		t.Fatalf("unexpected first point: %+v", p)
	}
	if p.HostNanos != 5_000_000 {
		t.Fatalf("first observation must map to its host time, got %d", p.HostNanos)
	}
	if b.DriftRate() != 1_000_000 {
		t.Fatalf("single anchor must use nominal tick, got %v", b.DriftRate())
	}
	if got := b.Anchors(); len(got) != 1 || got[0].Raw != 1000 || got[0].HostNanos != 5_000_000 {
		t.Fatalf("unexpected anchors: %+v", got)
	}
}

func TestObserveRejectsRegression(t *testing.T) {
	b := newBridge(8)
	if _, err := b.Observe(2000, 0); err != nil {
		t.Fatalf("first observe: %v", err)
	}
	if _, err := b.Observe(1500, 1_000); !errors.Is(err, impl.ErrTimestampRegression) {
		t.Fatalf("want ErrTimestampRegression, got %v", err)
	}
	if got := b.Anchors(); len(got) != 1 {
		t.Fatalf("rejected observation must not append anchors, got %d", len(got))
	}
	if got := b.Stats().Observations; got != 1 {
		t.Fatalf("want 1 counted observation, got %d", got)
	}
}

func TestObserveRejectsDuplicateTimestamp(t *testing.T) {
	b := newBridge(8)
	if _, err := b.Observe(2000, 0); err != nil {
		t.Fatalf("first observe: %v", err)
	}
	if _, err := b.Observe(2000, 1_000_000); !errors.Is(err, impl.ErrTimestampRegression) {
		t.Fatalf("want ErrTimestampRegression for duplicate timestamp, got %v", err)
	}
}

func TestObserveRejectsInvalidConfig(t *testing.T) {
	cases := []impl.BridgeConfig{
		{WindowSize: 1, TickNanos: 1_000_000, JumpTicks: 10},
		{WindowSize: 8, TickNanos: 0, JumpTicks: 10},
		{WindowSize: 8, TickNanos: 1_000_000, JumpTicks: 0},
	}
	for i, cfg := range cases {
		b := impl.NewMediaClockBridge(cfg)
		if _, err := b.Observe(10, 10); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("case %d: want ErrInvalidConfig, got %v", i, err)
		}
	}
}

func TestObserveTracksDrift(t *testing.T) {
	b := newBridge(8)
	if _, err := b.Observe(0, 0); err != nil {
		t.Fatalf("first observe: %v", err)
	}
	if _, err := b.Observe(1000, 2_000_000); err != nil {
		t.Fatalf("second observe: %v", err)
	}
	if got := b.DriftRate(); math.Abs(got-2000) > 1e-6 {
		t.Fatalf("want drift 2000 ns/tick, got %v", got)
	}
}

func TestTranslateUsesFittedSlope(t *testing.T) {
	b := newBridge(8)
	if _, err := b.Observe(0, 0); err != nil {
		t.Fatalf("first observe: %v", err)
	}
	if _, err := b.Observe(1000, 2_000_000); err != nil {
		t.Fatalf("second observe: %v", err)
	}
	got, err := b.Translate(1500)
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	if got != 3_000_000 {
		t.Fatalf("want 3000000, got %d", got)
	}
}

func TestTranslateRejectsNoAnchor(t *testing.T) {
	b := newBridge(8)
	if _, err := b.Translate(100); !errors.Is(err, impl.ErrNoAnchor) {
		t.Fatalf("want ErrNoAnchor, got %v", err)
	}
	if _, ok := b.LastPoint(); ok {
		t.Fatal("fresh bridge must not expose a last point")
	}
	if len(b.Anchors()) != 0 {
		t.Fatalf("fresh bridge must not have anchors, got %d", len(b.Anchors()))
	}
}

func TestTranslateRejectsBackward(t *testing.T) {
	b := newBridge(8)
	if _, err := b.Observe(5000, 5_000_000); err != nil {
		t.Fatalf("observe: %v", err)
	}
	if _, err := b.Translate(4000); !errors.Is(err, impl.ErrTimestampRegression) {
		t.Fatalf("want ErrTimestampRegression, got %v", err)
	}
}

func TestLastPointReturnsLatest(t *testing.T) {
	b := newBridge(8)
	inputs := [][2]int64{{0, 0}, {500, 500_000}, {1000, 1_000_000}}
	for _, in := range inputs {
		if _, err := b.Observe(uint32(in[0]), in[1]); err != nil {
			t.Fatalf("observe %v: %v", in, err)
		}
	}
	p, ok := b.LastPoint()
	if !ok {
		t.Fatal("want a last point")
	}
	if p.Seq != 3 || p.Raw != 1000 || p.HostNanos != 1_000_000 || p.Segment != 1 {
		t.Fatalf("unexpected last point: %+v", p)
	}
}

func TestJumpStartsNewSegment(t *testing.T) {
	b := impl.NewMediaClockBridge(impl.BridgeConfig{WindowSize: 8, TickNanos: 1_000_000, JumpTicks: 1000})
	if _, err := b.Observe(0, 0); err != nil {
		t.Fatalf("first observe: %v", err)
	}
	p, err := b.Observe(5000, 5_000_000_000)
	if err != nil {
		t.Fatalf("jump observe: %v", err)
	}
	if p.Segment != 2 || p.HostNanos != 5_000_000_000 {
		t.Fatalf("jump must re-anchor on the arrival time, got %+v", p)
	}
	if got := b.Anchors(); len(got) != 1 || got[0].Raw != 5000 {
		t.Fatalf("jump must reset the anchor window, got %+v", got)
	}
	if stats := b.Stats(); stats.Jumps != 1 || stats.Segments != 2 {
		t.Fatalf("unexpected stats after jump: %+v", stats)
	}
}

func TestReanchorClearsWindow(t *testing.T) {
	b := newBridge(8)
	if _, err := b.Observe(1000, 1_000_000); err != nil {
		t.Fatalf("first observe: %v", err)
	}
	if _, err := b.Observe(2000, 2_000_000); err != nil {
		t.Fatalf("second observe: %v", err)
	}
	p, err := b.Reanchor(9000, 9_000_000)
	if err != nil {
		t.Fatalf("reanchor: %v", err)
	}
	if p.Segment != 2 || p.HostNanos != 9_000_000 || p.Seq != 3 {
		t.Fatalf("unexpected reanchor point: %+v", p)
	}
	if got := b.Anchors(); len(got) != 1 || got[0].Raw != 9000 {
		t.Fatalf("reanchor must keep only the new anchor, got %+v", got)
	}
	if got := b.Segment(); got != 2 {
		t.Fatalf("want segment 2, got %d", got)
	}
}

func TestStatsCountsObservations(t *testing.T) {
	b := newBridge(8)
	for _, ts := range []uint32{100, 200, 300} {
		if _, err := b.Observe(ts, int64(ts)*1_000_000); err != nil {
			t.Fatalf("observe %d: %v", ts, err)
		}
	}
	stats := b.Stats()
	if stats.Observations != 3 || stats.Jumps != 0 || stats.Segments != 1 || stats.Wraps != 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestResetClearsState(t *testing.T) {
	b := newBridge(8)
	if _, err := b.Observe(1000, 1_000_000); err != nil {
		t.Fatalf("observe: %v", err)
	}
	if err := b.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if _, err := b.Translate(1000); !errors.Is(err, impl.ErrNoAnchor) {
		t.Fatalf("want ErrNoAnchor after reset, got %v", err)
	}
	if len(b.Anchors()) != 0 || b.Segment() != 0 {
		t.Fatalf("reset must clear anchors and segment, got %d anchors segment %d", len(b.Anchors()), b.Segment())
	}
	if stats := b.Stats(); stats.Observations != 0 || stats.Segments != 0 {
		t.Fatalf("reset must clear stats, got %+v", stats)
	}
	p, err := b.Observe(100, 100_000)
	if err != nil {
		t.Fatalf("observe after reset: %v", err)
	}
	if p.Seq != 1 || p.Segment != 1 {
		t.Fatalf("want a fresh run after reset, got %+v", p)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	b := newBridge(8)
	for _, in := range [][2]int64{{0, 0}, {500, 500_000}, {1000, 1_000_000}} {
		if _, err := b.Observe(uint32(in[0]), in[1]); err != nil {
			t.Fatalf("observe %v: %v", in, err)
		}
	}
	wantTranslate, err := b.Translate(1500)
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	snap := b.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("want snapshot version 1, got %d", snap.Version)
	}
	restored := newBridge(8)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !reflect.DeepEqual(restored.Anchors(), b.Anchors()) {
		t.Fatalf("anchor mismatch after restore: %+v vs %+v", restored.Anchors(), b.Anchors())
	}
	if math.Abs(restored.DriftRate()-b.DriftRate()) > 1e-9 {
		t.Fatalf("drift mismatch after restore: %v vs %v", restored.DriftRate(), b.DriftRate())
	}
	gotTranslate, err := restored.Translate(1500)
	if err != nil {
		t.Fatalf("translate after restore: %v", err)
	}
	if gotTranslate != wantTranslate {
		t.Fatalf("translate mismatch after restore: %d vs %d", gotTranslate, wantTranslate)
	}
	other := impl.NewMediaClockBridge(impl.BridgeConfig{WindowSize: 4, TickNanos: 1_000_000, JumpTicks: 10_000})
	if err := other.Restore(snap); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("config mismatch: want ErrSnapshotMismatch, got %v", err)
	}
	bad := snap
	bad.Version = 2
	if err := restored.Restore(bad); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("bad version: want ErrSnapshotMismatch, got %v", err)
	}
}

func TestTranslateDoesNotAnchor(t *testing.T) {
	b := newBridge(8)
	if _, err := b.Observe(0, 0); err != nil {
		t.Fatalf("first observe: %v", err)
	}
	if _, err := b.Observe(1000, 1_000_000); err != nil {
		t.Fatalf("second observe: %v", err)
	}
	before := len(b.Anchors())
	for _, ts := range []uint32{1100, 1200} {
		if _, err := b.Translate(ts); err != nil {
			t.Fatalf("translate %d: %v", ts, err)
		}
	}
	if got := len(b.Anchors()); got != before {
		t.Fatalf("translate must not append anchors, got %d before and %d after", before, got)
	}
	if got := b.Stats().Observations; got != 2 {
		t.Fatalf("translate must not count observations, got %d", got)
	}
}
