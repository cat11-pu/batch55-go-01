package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch55-go-av-06"
)

func ramp(n int, start, step float64) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = start + float64(i)*step
	}
	return out
}

func newBuffer(t *testing.T, capacity, preRoll int) *impl.ClipSpliceBuffer {
	t.Helper()
	b, err := impl.NewClipSpliceBuffer(impl.SpliceConfig{Capacity: capacity, PreRoll: preRoll})
	if err != nil {
		t.Fatalf("new buffer: %v", err)
	}
	return b
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	bad := []impl.SpliceConfig{
		{Capacity: 0, PreRoll: 0},
		{Capacity: 100, PreRoll: -1},
		{Capacity: 100, PreRoll: 101},
		{Capacity: 100, PreRoll: 0, Curve: impl.FadeCurve(9)},
	}
	for _, cfg := range bad {
		if _, err := impl.NewClipSpliceBuffer(cfg); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("cfg %+v: want ErrInvalidConfig, got %v", cfg, err)
		}
	}
	if _, err := impl.NewClipSpliceBuffer(impl.SpliceConfig{Capacity: 100, PreRoll: 10}); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
}

func TestAppendRejectsEmptyClip(t *testing.T) {
	b := newBuffer(t, 1000, 240)
	if err := b.Append(nil); !errors.Is(err, impl.ErrInvalidClip) {
		t.Fatalf("want ErrInvalidClip, got %v", err)
	}
	if got := b.Available(); got != 0 {
		t.Fatalf("want 0 available, got %d", got)
	}
	if got := b.Stats().Rejects; got != 1 {
		t.Fatalf("want 1 rejected clip, got %d", got)
	}
}

func TestAppendRejectsBeyondCapacity(t *testing.T) {
	b := newBuffer(t, 1000, 240)
	if err := b.Append(ramp(480, 0, 0.001)); err != nil {
		t.Fatalf("first append: %v", err)
	}
	if err := b.Append(ramp(480, 1, 0.001)); err != nil {
		t.Fatalf("second append: %v", err)
	}
	if got := b.Available(); got != 720 {
		t.Fatalf("want 720 available after junction, got %d", got)
	}
	if err := b.Append(ramp(500, 2, 0.001)); !errors.Is(err, impl.ErrCapacityExceeded) {
		t.Fatalf("want ErrCapacityExceeded, got %v", err)
	}
	if got := b.PendingClips(); got != 2 {
		t.Fatalf("want 2 pending clips, got %d", got)
	}
	if got := b.Stats().CapacityRejects; got != 1 {
		t.Fatalf("want 1 capacity rejection, got %d", got)
	}
}

func TestPullRejectsInvalidLength(t *testing.T) {
	b := newBuffer(t, 1000, 240)
	if _, err := b.Pull(0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero pull: want ErrInvalidRequest, got %v", err)
	}
	if _, err := b.Pull(-2); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative pull: want ErrInvalidRequest, got %v", err)
	}
	if _, err := b.Pull(10); !errors.Is(err, impl.ErrUnderrun) {
		t.Fatalf("empty pull: want ErrUnderrun, got %v", err)
	}
}

func TestPullHeadBeforeOverlap(t *testing.T) {
	b := newBuffer(t, 2000, 240)
	prev := ramp(480, 0, 0.001)
	if err := b.Append(prev); err != nil {
		t.Fatalf("append prev: %v", err)
	}
	if err := b.Append(ramp(480, 1, 0.001)); err != nil {
		t.Fatalf("append next: %v", err)
	}
	out, err := b.Pull(240)
	if err != nil {
		t.Fatalf("pull: %v", err)
	}
	for i := 0; i < 240; i++ {
		if math.Abs(out[i]-prev[i]) > 1e-12 {
			t.Fatalf("sample %d: want %v, got %v", i, prev[i], out[i])
		}
	}
	if got := b.PendingClips(); got != 2 {
		t.Fatalf("want 2 pending clips, got %d", got)
	}
	if got := b.ConsumedClips(); got != 0 {
		t.Fatalf("want 0 consumed clips, got %d", got)
	}
}

func TestJunctionShrinksStreamLength(t *testing.T) {
	b := newBuffer(t, 2000, 240)
	if err := b.Append(ramp(480, 0, 0.001)); err != nil {
		t.Fatalf("append prev: %v", err)
	}
	if err := b.Append(ramp(480, 1, 0.001)); err != nil {
		t.Fatalf("append next: %v", err)
	}
	if got := b.Available(); got != 720 {
		t.Fatalf("want 720 available, got %d", got)
	}
	out, err := b.Pull(720)
	if err != nil {
		t.Fatalf("pull 720: %v", err)
	}
	if len(out) != 720 {
		t.Fatalf("want 720 samples, got %d", len(out))
	}
	if _, err := b.Pull(1); !errors.Is(err, impl.ErrUnderrun) {
		t.Fatalf("after stream: want ErrUnderrun, got %v", err)
	}
	if got := b.Stats().PulledSamples; got != 720 {
		t.Fatalf("want 720 pulled samples, got %d", got)
	}
	if got := b.ConsumedClips(); got != 2 {
		t.Fatalf("want 2 consumed clips, got %d", got)
	}
}

func TestPullTailAfterOverlap(t *testing.T) {
	b := newBuffer(t, 2000, 240)
	next := ramp(480, 1, 0.001)
	if err := b.Append(ramp(480, 0, 0.001)); err != nil {
		t.Fatalf("append prev: %v", err)
	}
	if err := b.Append(next); err != nil {
		t.Fatalf("append next: %v", err)
	}
	out, err := b.Pull(720)
	if err != nil {
		t.Fatalf("pull: %v", err)
	}
	for i := 0; i < 240; i++ {
		got := out[480+i]
		want := next[240+i]
		if math.Abs(got-want) > 1e-12 {
			t.Fatalf("tail sample %d: want %v, got %v", i, want, got)
		}
	}
}

func TestZeroPreRollConcatenates(t *testing.T) {
	b := newBuffer(t, 2000, 0)
	prev := ramp(480, 0, 0.001)
	next := ramp(480, 1, 0.001)
	if err := b.Append(prev); err != nil {
		t.Fatalf("append prev: %v", err)
	}
	if err := b.Append(next); err != nil {
		t.Fatalf("append next: %v", err)
	}
	if got := b.Available(); got != 960 {
		t.Fatalf("want 960 available, got %d", got)
	}
	out, err := b.Pull(960)
	if err != nil {
		t.Fatalf("pull: %v", err)
	}
	if out[479] != prev[479] || out[480] != next[0] {
		t.Fatalf("hard splice mismatch: %v %v %v %v", out[479], prev[479], out[480], next[0])
	}
}

func TestSetPreRollAffectsPendingJunction(t *testing.T) {
	b := newBuffer(t, 2000, 240)
	if err := b.Append(ramp(480, 0, 0.001)); err != nil {
		t.Fatalf("append prev: %v", err)
	}
	if err := b.SetPreRoll(120); err != nil {
		t.Fatalf("set preroll: %v", err)
	}
	if err := b.Append(ramp(480, 1, 0.001)); err != nil {
		t.Fatalf("append next: %v", err)
	}
	if got := b.Available(); got != 840 {
		t.Fatalf("want 840 available, got %d", got)
	}
}

func TestSetPreRollValidation(t *testing.T) {
	b := newBuffer(t, 1000, 240)
	if err := b.SetPreRoll(-1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative: want ErrInvalidRequest, got %v", err)
	}
	if err := b.SetPreRoll(1001); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("above capacity: want ErrInvalidRequest, got %v", err)
	}
	if err := b.SetPreRoll(120); err != nil {
		t.Fatalf("valid preroll: %v", err)
	}
}

func TestSetCurveValidation(t *testing.T) {
	b := newBuffer(t, 2000, 240)
	if err := b.SetCurve(impl.FadeCurve(7)); !errors.Is(err, impl.ErrInvalidCurve) {
		t.Fatalf("want ErrInvalidCurve, got %v", err)
	}
	if err := b.SetCurve(impl.CurveSqrtRamp); err != nil {
		t.Fatalf("sqrt ramp: %v", err)
	}
	if err := b.Append(ramp(480, 0, 0.001)); err != nil {
		t.Fatalf("append prev: %v", err)
	}
	if err := b.Append(ramp(480, 1, 0.001)); err != nil {
		t.Fatalf("append next: %v", err)
	}
	out, err := b.Pull(720)
	if err != nil {
		t.Fatalf("pull: %v", err)
	}
	if len(out) != 720 {
		t.Fatalf("want 720 samples, got %d", len(out))
	}
}

func TestConsumedClipsReported(t *testing.T) {
	b := newBuffer(t, 2000, 240)
	if err := b.Append(ramp(480, 0, 0.001)); err != nil {
		t.Fatalf("append prev: %v", err)
	}
	if err := b.Append(ramp(480, 1, 0.001)); err != nil {
		t.Fatalf("append next: %v", err)
	}
	if _, err := b.Pull(240); err != nil {
		t.Fatalf("pull head: %v", err)
	}
	if got := b.ConsumedClips(); got != 0 {
		t.Fatalf("want 0 consumed, got %d", got)
	}
	if _, err := b.Pull(240); err != nil {
		t.Fatalf("pull through junction: %v", err)
	}
	if got := b.ConsumedClips(); got != 1 {
		t.Fatalf("want 1 consumed, got %d", got)
	}
	if got := b.PendingClips(); got != 1 {
		t.Fatalf("want 1 pending, got %d", got)
	}
	if got := b.Stats().OverlapSamples; got != 240 {
		t.Fatalf("want 240 overlap samples, got %d", got)
	}
	if _, err := b.Pull(240); err != nil {
		t.Fatalf("pull tail: %v", err)
	}
	if got := b.ConsumedClips(); got != 2 {
		t.Fatalf("want 2 consumed, got %d", got)
	}
}

func TestSnapshotRestoreContinuesStream(t *testing.T) {
	prev := ramp(480, 0, 0.001)
	next := ramp(480, 1, 0.001)

	whole := newBuffer(t, 2000, 240)
	if err := whole.Append(prev); err != nil {
		t.Fatalf("append prev: %v", err)
	}
	if err := whole.Append(next); err != nil {
		t.Fatalf("append next: %v", err)
	}
	want, err := whole.Pull(720)
	if err != nil {
		t.Fatalf("pull reference: %v", err)
	}

	first := newBuffer(t, 2000, 240)
	if err := first.Append(prev); err != nil {
		t.Fatalf("append prev: %v", err)
	}
	if err := first.Append(next); err != nil {
		t.Fatalf("append next: %v", err)
	}
	head, err := first.Pull(300)
	if err != nil {
		t.Fatalf("pull head: %v", err)
	}
	snap := first.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("want snapshot version 1, got %d", snap.Version)
	}

	second := newBuffer(t, 2000, 240)
	if err := second.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := second.PendingClips(); got != 2 {
		t.Fatalf("restored pending: want 2, got %d", got)
	}
	tail, err := second.Pull(420)
	if err != nil {
		t.Fatalf("pull tail: %v", err)
	}
	got := append(head, tail...)
	if len(got) != len(want) {
		t.Fatalf("want %d samples, got %d", len(want), len(got))
	}
	for i := range want {
		if math.Abs(got[i]-want[i]) > 1e-9 {
			t.Fatalf("sample %d: want %v, got %v", i, want[i], got[i])
		}
	}
}

func TestRestoreRejectsMismatch(t *testing.T) {
	b := newBuffer(t, 2000, 240)
	if err := b.Append(ramp(480, 0, 0.001)); err != nil {
		t.Fatalf("append: %v", err)
	}
	snap := b.Snapshot()
	other := newBuffer(t, 1000, 240)
	if err := other.Restore(snap); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("config mismatch: want ErrSnapshotMismatch, got %v", err)
	}
	bad := snap
	bad.Version = 2
	if err := b.Restore(bad); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("version mismatch: want ErrSnapshotMismatch, got %v", err)
	}
}

func TestResetClearsState(t *testing.T) {
	b := newBuffer(t, 2000, 240)
	if err := b.Append(ramp(480, 0, 0.001)); err != nil {
		t.Fatalf("append: %v", err)
	}
	if _, err := b.Pull(100); err != nil {
		t.Fatalf("pull: %v", err)
	}
	if err := b.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if got := b.Available(); got != 0 {
		t.Fatalf("want 0 available after reset, got %d", got)
	}
	if got := b.PendingClips(); got != 0 {
		t.Fatalf("want 0 pending after reset, got %d", got)
	}
	if got := b.ConsumedClips(); got != 0 {
		t.Fatalf("want 0 consumed after reset, got %d", got)
	}
	if stats := b.Stats(); stats != (impl.SpliceStats{}) {
		t.Fatalf("want empty stats, got %+v", stats)
	}
	if err := b.Append(ramp(480, 2, 0.001)); err != nil {
		t.Fatalf("append after reset: %v", err)
	}
	if got := b.Available(); got != 480 {
		t.Fatalf("want 480 available after reset append, got %d", got)
	}
}
