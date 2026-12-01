package task

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	impl "gsb/batch55-go-av-10"
)

func newExtraGovernor(t *testing.T, lockAfter, lockFrames int) *impl.DriftCorrectionGovernor {
	t.Helper()
	g, err := impl.NewDriftCorrectionGovernor(impl.DriftConfig{
		DeadbandMicros:   10000,
		MaxStepMicros:    40000,
		AudioLimitMicros: 20000,
		LockAfter:        lockAfter,
		LockFrames:       lockFrames,
	})
	if err != nil {
		t.Fatalf("new governor: %v", err)
	}
	return g
}

func TestDeadbandNeverIntegrates(t *testing.T) {
	g := newExtraGovernor(t, 100, 2)
	for frame := 0; frame < 50; frame++ {
		d := report(t, g, frame, 8000)
		if d.Action != impl.ActionNone || d.AmountMicros != 0 || d.RemainingMicros != 0 {
			t.Fatalf("frame %d: want no action, got %+v", frame, d)
		}
	}
	if got := g.Stats().DeadbandHits; got != 50 {
		t.Fatalf("want 50 deadband hits, got %d", got)
	}
	if got := g.RemainingMicros(); got != 0 {
		t.Fatalf("deadband must not accumulate remaining, got %d", got)
	}
}

func TestMaxStepCarriesRemainingAndStopsAtZero(t *testing.T) {
	g := newExtraGovernor(t, 100, 2)
	wantAmounts := []int{40000, 40000, 40000, 0}
	wantRemaining := []int{80000, 40000, 0, 0}
	wantActions := []impl.DriftAction{
		impl.ActionDropFrame,
		impl.ActionDropFrame,
		impl.ActionDropFrame,
		impl.ActionNone,
	}
	for i := range wantAmounts {
		d := report(t, g, i, 120000)
		if d.Action != wantActions[i] || d.AmountMicros != wantAmounts[i] || d.RemainingMicros != wantRemaining[i] {
			t.Fatalf("frame %d: got %+v", i, d)
		}
	}
}

func TestRemainingGrowsOnlyByIncrease(t *testing.T) {
	g := newExtraGovernor(t, 100, 2)
	if d := report(t, g, 0, 50000); d.AmountMicros != 40000 || d.RemainingMicros != 10000 {
		t.Fatalf("frame 0: got %+v", d)
	}
	if d := report(t, g, 1, 80000); d.AmountMicros != 40000 || d.RemainingMicros != 0 {
		t.Fatalf("frame 1 must add only the 30ms delta: got %+v", d)
	}
	if d := report(t, g, 2, 80000); d.Action != impl.ActionNone || d.RemainingMicros != 0 {
		t.Fatalf("frame 2: got %+v", d)
	}
}

func TestLockFramesAreConsumedAndFramesStayDecided(t *testing.T) {
	g := newExtraGovernor(t, 2, 2)
	d0 := report(t, g, 0, 30000)
	d1 := report(t, g, 1, 60000)
	if d0.Locked || d1.Locked {
		t.Fatalf("lock must start after the triggering action: %+v %+v", d0, d1)
	}
	if !g.Locked() {
		t.Fatal("want locked after two same-direction actions")
	}
	for frame := 2; frame <= 3; frame++ {
		d := report(t, g, frame, 60000)
		if !d.Locked || d.Action != impl.ActionNone || d.AmountMicros != 0 {
			t.Fatalf("frame %d: got %+v", frame, d)
		}
	}
	d4 := report(t, g, 4, 90000)
	if d4.Locked || d4.Action != impl.ActionDropFrame {
		t.Fatalf("frame 4 must resume action: %+v", d4)
	}
	if _, err := g.Report(2, 60000); !errors.Is(err, impl.ErrDuplicateFrame) {
		t.Fatalf("locked frame must remain decided, got %v", err)
	}
	history := g.History()
	if len(history) != 5 {
		t.Fatalf("want 5 history entries, got %d", len(history))
	}
	for i, d := range history {
		if d.Frame != i {
			t.Fatalf("history[%d] frame = %d, want %d", i, d.Frame, i)
		}
	}
}

func TestSnapshotAndRestoreDoNotAliasAndPreserveLock(t *testing.T) {
	g := newExtraGovernor(t, 2, 2)
	report(t, g, 0, 30000)
	report(t, g, 1, 60000)
	snap := g.Snapshot()

	snap.Decided[0] = 99
	snap.History[0].Action = impl.ActionNone
	if g.History()[0].Action != impl.ActionDropFrame {
		t.Fatal("snapshot history aliases governor history")
	}
	if _, err := g.Report(0, 30000); !errors.Is(err, impl.ErrDuplicateFrame) {
		t.Fatal("snapshot mutation changed decided frames")
	}

	restored := newExtraGovernor(t, 2, 2)
	if err := restored.Restore(g.Snapshot()); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !restored.Locked() {
		t.Fatal("restored lock state must be preserved")
	}
	if d := report(t, restored, 2, 60000); !d.Locked || d.Action != impl.ActionNone {
		t.Fatalf("restored locked frame: %+v", d)
	}
}

func TestConcurrentReportDecidesFrameOnce(t *testing.T) {
	g := newExtraGovernor(t, 100, 2)
	const workers = 16
	start := make(chan struct{})
	var successes atomic.Int32
	var duplicates atomic.Int32
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			<-start
			_, err := g.Report(7, 30000)
			switch {
			case err == nil:
				successes.Add(1)
			case errors.Is(err, impl.ErrDuplicateFrame):
				duplicates.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if got := successes.Load(); got != 1 {
		t.Fatalf("want one successful report, got %d", got)
	}
	if got := duplicates.Load(); got != workers-1 {
		t.Fatalf("want %d duplicates, got %d", workers-1, got)
	}
	if got := g.Stats().Reports; got != 1 {
		t.Fatalf("want one accepted report, got %d", got)
	}
	history := g.History()
	if len(history) != 1 || history[0].Frame != 7 {
		t.Fatalf("unexpected history: %+v", history)
	}
}

func TestSetDeadbandValidation(t *testing.T) {
	g := newExtraGovernor(t, 100, 2)
	if err := g.SetDeadband(-1); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("negative deadband: got %v", err)
	}
	if err := g.SetDeadband(20001); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("deadband above audio limit: got %v", err)
	}
	if err := g.SetDeadband(5000); err != nil {
		t.Fatalf("valid deadband: %v", err)
	}
	d := report(t, g, 0, 8000)
	if d.Action != impl.ActionAudioAdjust || d.AmountMicros != 8000 {
		t.Fatalf("want audio adjust after lowered deadband, got %+v", d)
	}
}
