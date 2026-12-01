package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-av-10"
)

func newGovernor(t *testing.T) *impl.DriftCorrectionGovernor {
	t.Helper()
	g, err := impl.NewDriftCorrectionGovernor(impl.DriftConfig{
		DeadbandMicros:   10000,
		MaxStepMicros:    40000,
		AudioLimitMicros: 20000,
		LockAfter:        2,
		LockFrames:       2,
	})
	if err != nil {
		t.Fatalf("new governor: %v", err)
	}
	return g
}

func report(t *testing.T, g *impl.DriftCorrectionGovernor, frame, drift int) impl.Decision {
	t.Helper()
	d, err := g.Report(frame, drift)
	if err != nil {
		t.Fatalf("report frame %d: %v", frame, err)
	}
	return d
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	bad := []impl.DriftConfig{
		{DeadbandMicros: -1, MaxStepMicros: 40000, AudioLimitMicros: 20000, LockAfter: 2, LockFrames: 2},
		{DeadbandMicros: 10000, MaxStepMicros: 0, AudioLimitMicros: 20000, LockAfter: 2, LockFrames: 2},
		{DeadbandMicros: 10000, MaxStepMicros: 40000, AudioLimitMicros: 5000, LockAfter: 2, LockFrames: 2},
		{DeadbandMicros: 10000, MaxStepMicros: 40000, AudioLimitMicros: 20000, LockAfter: -1, LockFrames: 2},
		{DeadbandMicros: 10000, MaxStepMicros: 40000, AudioLimitMicros: 20000, LockAfter: 2, LockFrames: -1},
	}
	for _, cfg := range bad {
		if _, err := impl.NewDriftCorrectionGovernor(cfg); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("cfg %+v: want ErrInvalidConfig, got %v", cfg, err)
		}
	}
	newGovernor(t)
}

func TestReportRejectsDuplicateFrame(t *testing.T) {
	g := newGovernor(t)
	report(t, g, 0, 30000)
	if _, err := g.Report(0, 30000); !errors.Is(err, impl.ErrDuplicateFrame) {
		t.Fatalf("want ErrDuplicateFrame, got %v", err)
	}
	if got := g.Stats().Duplicates; got != 1 {
		t.Fatalf("want 1 duplicate, got %d", got)
	}
}

func TestReportRejectsNegativeFrame(t *testing.T) {
	g := newGovernor(t)
	if _, err := g.Report(-1, 30000); !errors.Is(err, impl.ErrInvalidFrame) {
		t.Fatalf("want ErrInvalidFrame, got %v", err)
	}
}

func TestDeadbandSingleReportNone(t *testing.T) {
	g := newGovernor(t)
	d := report(t, g, 0, 8000)
	if d.Action != impl.ActionNone || d.AmountMicros != 0 {
		t.Fatalf("want no action, got %+v", d)
	}
	if got := g.Stats().DeadbandHits; got != 1 {
		t.Fatalf("want 1 deadband hit, got %d", got)
	}
}

func TestDropFramePositiveDrift(t *testing.T) {
	g := newGovernor(t)
	d := report(t, g, 0, 30000)
	if d.Action != impl.ActionDropFrame || d.AmountMicros != 30000 {
		t.Fatalf("want drop 30000us, got %+v", d)
	}
	if got := g.Stats().Drops; got != 1 {
		t.Fatalf("want 1 drop, got %d", got)
	}
}

func TestRepeatFrameNegativeDrift(t *testing.T) {
	g := newGovernor(t)
	d := report(t, g, 0, -30000)
	if d.Action != impl.ActionRepeatFrame || d.AmountMicros != 30000 {
		t.Fatalf("want repeat 30000us, got %+v", d)
	}
	if got := g.Stats().Repeats; got != 1 {
		t.Fatalf("want 1 repeat, got %d", got)
	}
}

func TestAudioAdjustSmallDrift(t *testing.T) {
	g := newGovernor(t)
	d := report(t, g, 0, 15000)
	if d.Action != impl.ActionAudioAdjust || d.AmountMicros != 15000 {
		t.Fatalf("want audio adjust 15000us, got %+v", d)
	}
	if got := g.Stats().AudioAdjusts; got != 1 {
		t.Fatalf("want 1 audio adjust, got %d", got)
	}
}

func TestDeadbandBoundaryInclusive(t *testing.T) {
	g := newGovernor(t)
	d := report(t, g, 0, 10000)
	if d.Action != impl.ActionNone {
		t.Fatalf("boundary must be inside deadband, got %+v", d)
	}
	d = report(t, g, 1, -10000)
	if d.Action != impl.ActionNone {
		t.Fatalf("negative boundary must be inside deadband, got %+v", d)
	}
}

func TestJustAboveDeadbandAudio(t *testing.T) {
	g := newGovernor(t)
	d := report(t, g, 0, 10001)
	if d.Action != impl.ActionAudioAdjust || d.AmountMicros != 10001 {
		t.Fatalf("want audio adjust 10001us, got %+v", d)
	}
}

func TestAccessors(t *testing.T) {
	g := newGovernor(t)
	report(t, g, 0, -30000)
	if got := g.CurrentDrift(); got != -30000 {
		t.Fatalf("want current drift -30000, got %d", got)
	}
	if got := g.RemainingMicros(); got != 0 {
		t.Fatalf("want remaining 0, got %d", got)
	}
	if g.Locked() {
		t.Fatal("must not be locked")
	}
	if last := g.LastDecision(); last.Action != impl.ActionRepeatFrame || last.AmountMicros != 30000 {
		t.Fatalf("unexpected last decision: %+v", last)
	}
	if got := len(g.History()); got != 1 {
		t.Fatalf("want 1 decision, got %d", got)
	}
}

func TestLockAfterConsecutiveDrops(t *testing.T) {
	g := newGovernor(t)
	if d := report(t, g, 0, 30000); d.Action != impl.ActionDropFrame {
		t.Fatalf("frame 0: want drop, got %+v", d)
	}
	if d := report(t, g, 1, 60000); d.Action != impl.ActionDropFrame {
		t.Fatalf("frame 1: want drop, got %+v", d)
	}
	if !g.Locked() {
		t.Fatal("want lock after two same-direction drops")
	}
	d := report(t, g, 2, 90000)
	if !d.Locked || d.Action != impl.ActionNone {
		t.Fatalf("frame 2 must be locked, got %+v", d)
	}
	d = report(t, g, 3, 90000)
	if !d.Locked || d.Action != impl.ActionNone {
		t.Fatalf("frame 3 must be locked, got %+v", d)
	}
	d = report(t, g, 4, 90000)
	if d.Locked || d.Action != impl.ActionDropFrame {
		t.Fatalf("frame 4 must resume drops, got %+v", d)
	}
}

func TestLockResetsOnDirectionChange(t *testing.T) {
	g := newGovernor(t)
	report(t, g, 0, 30000)
	report(t, g, 1, -30000)
	d := report(t, g, 2, 30000)
	if d.Locked {
		t.Fatalf("direction change must reset lock counting, got %+v", d)
	}
	if d.Action != impl.ActionDropFrame {
		t.Fatalf("want drop, got %+v", d)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	g := newGovernor(t)
	report(t, g, 0, 30000)
	report(t, g, 1, 8000)
	report(t, g, 2, 15000)
	snap := g.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("want snapshot version 1, got %d", snap.Version)
	}
	restored := newGovernor(t)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.CurrentDrift(); got != 15000 {
		t.Fatalf("want restored drift 15000, got %d", got)
	}
	if got := restored.Stats().Reports; got != 3 {
		t.Fatalf("want 3 restored reports, got %d", got)
	}
	if got := len(restored.History()); got != 3 {
		t.Fatalf("want 3 restored decisions, got %d", got)
	}
	if _, err := restored.Report(0, 8000); !errors.Is(err, impl.ErrDuplicateFrame) {
		t.Fatalf("restored duplicate: want ErrDuplicateFrame, got %v", err)
	}
	if d := report(t, restored, 3, 16000); d.Action != impl.ActionAudioAdjust {
		t.Fatalf("restored continue: want audio adjust, got %+v", d)
	}
}

func TestRestoreRejectsMismatch(t *testing.T) {
	g := newGovernor(t)
	report(t, g, 0, 30000)
	snap := g.Snapshot()
	bad := snap
	bad.Version = 2
	if err := g.Restore(bad); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("version: want ErrSnapshotMismatch, got %v", err)
	}
	other, err := impl.NewDriftCorrectionGovernor(impl.DriftConfig{
		DeadbandMicros:   5000,
		MaxStepMicros:    40000,
		AudioLimitMicros: 20000,
		LockAfter:        2,
		LockFrames:       2,
	})
	if err != nil {
		t.Fatalf("other governor: %v", err)
	}
	if err := other.Restore(snap); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("config: want ErrSnapshotMismatch, got %v", err)
	}
}

func TestStatsAndReset(t *testing.T) {
	g := newGovernor(t)
	report(t, g, 0, 30000)
	report(t, g, 1, -30000)
	report(t, g, 2, 15000)
	report(t, g, 3, 9000)
	stats := g.Stats()
	if stats.Reports != 4 || stats.Drops != 1 || stats.Repeats != 1 || stats.AudioAdjusts != 1 || stats.DeadbandHits != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if err := g.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if stats := g.Stats(); stats != (impl.DriftStats{}) {
		t.Fatalf("want empty stats after reset, got %+v", stats)
	}
	if got := g.CurrentDrift(); got != 0 {
		t.Fatalf("want zero drift after reset, got %d", got)
	}
	if got := len(g.History()); got != 0 {
		t.Fatalf("want empty history after reset, got %d", got)
	}
	if d := report(t, g, 0, 30000); d.Action != impl.ActionDropFrame {
		t.Fatalf("want drop after reset, got %+v", d)
	}
}
