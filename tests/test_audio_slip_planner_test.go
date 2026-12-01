package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-av-09"
)

func newPlanner(t *testing.T) *impl.SlipPlanner {
	t.Helper()
	p, err := impl.NewSlipPlanner(impl.SlipConfig{NominalRate: 48000, WindowSamples: 48000, MaxSlipsPerWindow: 100})
	if err != nil {
		t.Fatalf("new planner: %v", err)
	}
	return p
}

func observeSecond(t *testing.T, p *impl.SlipPlanner, device, host int64) {
	t.Helper()
	if err := p.Observe(device, host); err != nil {
		t.Fatalf("observe %d@%d: %v", device, host, err)
	}
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	for _, cfg := range []impl.SlipConfig{
		{NominalRate: 0, WindowSamples: 48000, MaxSlipsPerWindow: 10},
		{NominalRate: 48000, WindowSamples: 0, MaxSlipsPerWindow: 10},
		{NominalRate: 48000, WindowSamples: 48000, MaxSlipsPerWindow: 0},
	} {
		if _, err := impl.NewSlipPlanner(cfg); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("cfg %+v: want ErrInvalidConfig, got %v", cfg, err)
		}
	}
	newPlanner(t)
}

func TestObserveRejectsBadOrder(t *testing.T) {
	p := newPlanner(t)
	observeSecond(t, p, 0, 0)
	if err := p.Observe(-1, 1); !errors.Is(err, impl.ErrInvalidObservation) {
		t.Fatalf("negative device: want ErrInvalidObservation, got %v", err)
	}
	if err := p.Observe(0, -1); !errors.Is(err, impl.ErrInvalidObservation) {
		t.Fatalf("negative host: want ErrInvalidObservation, got %v", err)
	}
	if err := p.Observe(10, 0); !errors.Is(err, impl.ErrObservationOrder) {
		t.Fatalf("duplicate host: want ErrObservationOrder, got %v", err)
	}
	if err := p.Observe(10, 1); err != nil {
		t.Fatalf("valid observation: %v", err)
	}
}

func TestEstimateNeedsTwoObservations(t *testing.T) {
	p := newPlanner(t)
	if _, err := p.EstimatePPM(); !errors.Is(err, impl.ErrInsufficientObservations) {
		t.Fatalf("empty: want ErrInsufficientObservations, got %v", err)
	}
	observeSecond(t, p, 0, 0)
	if _, err := p.EstimatePPM(); !errors.Is(err, impl.ErrInsufficientObservations) {
		t.Fatalf("single: want ErrInsufficientObservations, got %v", err)
	}
}

func TestEstimatePositivePPM(t *testing.T) {
	p := newPlanner(t)
	observeSecond(t, p, 0, 0)
	observeSecond(t, p, 48006, 1_000_000_000)
	ppm, err := p.EstimatePPM()
	if err != nil {
		t.Fatalf("estimate: %v", err)
	}
	if ppm != 125 {
		t.Fatalf("want 125 ppm, got %d", ppm)
	}
}

func TestEstimateNegativePPM(t *testing.T) {
	p := newPlanner(t)
	observeSecond(t, p, 0, 0)
	observeSecond(t, p, 47994, 1_000_000_000)
	ppm, err := p.EstimatePPM()
	if err != nil {
		t.Fatalf("estimate: %v", err)
	}
	if ppm != -125 {
		t.Fatalf("want -125 ppm, got %d", ppm)
	}
}

func TestPlanZeroPPMNoSlips(t *testing.T) {
	p := newPlanner(t)
	observeSecond(t, p, 0, 0)
	observeSecond(t, p, 48000, 1_000_000_000)
	plan, err := p.PlanWindow()
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.PPM != 0 {
		t.Fatalf("want 0 ppm, got %d", plan.PPM)
	}
	if plan.Count != 0 || plan.Kind != impl.SlipNone {
		t.Fatalf("want no slips, got %+v", plan)
	}
}

func TestPlanPositiveDrops(t *testing.T) {
	p := newPlanner(t)
	observeSecond(t, p, 0, 0)
	observeSecond(t, p, 48006, 1_000_000_000)
	plan, err := p.PlanWindow()
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.Count != 6 || plan.Kind != impl.SlipDrop {
		t.Fatalf("want 6 drops, got %+v", plan)
	}
	if len(plan.Positions) != 6 {
		t.Fatalf("want 6 positions, got %d", len(plan.Positions))
	}
	if got := p.Stats().SlipsDropped; got != 6 {
		t.Fatalf("want 6 dropped, got %d", got)
	}
}

func TestPlanNegativeInserts(t *testing.T) {
	p := newPlanner(t)
	observeSecond(t, p, 0, 0)
	observeSecond(t, p, 47994, 1_000_000_000)
	plan, err := p.PlanWindow()
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.Count != 6 || plan.Kind != impl.SlipInsert {
		t.Fatalf("want 6 inserts, got %+v", plan)
	}
	if len(plan.Positions) != 6 {
		t.Fatalf("want 6 positions, got %d", len(plan.Positions))
	}
	if got := p.Stats().SlipsInserted; got != 6 {
		t.Fatalf("want 6 inserted, got %d", got)
	}
}

func TestPlanAdvancesWindowAndConsumesObservations(t *testing.T) {
	p := newPlanner(t)
	observeSecond(t, p, 0, 0)
	observeSecond(t, p, 48006, 1_000_000_000)
	if _, err := p.PlanWindow(); err != nil {
		t.Fatalf("plan: %v", err)
	}
	if got := p.WindowIndex(); got != 1 {
		t.Fatalf("want window index 1, got %d", got)
	}
	if got := p.PendingObservations(); got != 0 {
		t.Fatalf("want 0 pending observations, got %d", got)
	}
	if got := p.Stats().Windows; got != 1 {
		t.Fatalf("want 1 window, got %d", got)
	}
}

func TestHotSwapCountsSwap(t *testing.T) {
	p := newPlanner(t)
	observeSecond(t, p, 0, 0)
	observeSecond(t, p, 48006, 1_000_000_000)
	if err := p.HotSwap(); err != nil {
		t.Fatalf("hot swap: %v", err)
	}
	if got := p.Stats().Swaps; got != 1 {
		t.Fatalf("want 1 swap, got %d", got)
	}
}

func TestPlanWindowNeedsObservations(t *testing.T) {
	p := newPlanner(t)
	if _, err := p.PlanWindow(); !errors.Is(err, impl.ErrInsufficientObservations) {
		t.Fatalf("empty: want ErrInsufficientObservations, got %v", err)
	}
	observeSecond(t, p, 0, 0)
	if _, err := p.PlanWindow(); !errors.Is(err, impl.ErrInsufficientObservations) {
		t.Fatalf("single: want ErrInsufficientObservations, got %v", err)
	}
	observeSecond(t, p, 48000, 1_000_000_000)
	if _, err := p.PlanWindow(); err != nil {
		t.Fatalf("two observations: %v", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	p := newPlanner(t)
	observeSecond(t, p, 0, 0)
	observeSecond(t, p, 48006, 1_000_000_000)
	if _, err := p.PlanWindow(); err != nil {
		t.Fatalf("first plan: %v", err)
	}
	observeSecond(t, p, 96012, 2_000_000_000)
	snap := p.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("want snapshot version 1, got %d", snap.Version)
	}
	restored := newPlanner(t)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.WindowIndex(); got != 1 {
		t.Fatalf("want restored window index 1, got %d", got)
	}
	if got := restored.PendingObservations(); got != 1 {
		t.Fatalf("want 1 restored observation, got %d", got)
	}
	if got := restored.Stats().SlipsDropped; got != 6 {
		t.Fatalf("want 6 restored drops, got %d", got)
	}
	plan, err := restored.PlanWindow()
	if err != nil {
		t.Fatalf("restored plan: %v", err)
	}
	if plan.Window != 1 || plan.PPM != 125 {
		t.Fatalf("unexpected restored plan: %+v", plan)
	}
	if got := restored.WindowIndex(); got != 2 {
		t.Fatalf("want window index 2, got %d", got)
	}
}

func TestRestoreRejectsSnapshotMismatch(t *testing.T) {
	p := newPlanner(t)
	observeSecond(t, p, 0, 0)
	observeSecond(t, p, 48006, 1_000_000_000)
	snap := p.Snapshot()
	bad := snap
	bad.Version = 2
	if err := p.Restore(bad); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("version: want ErrSnapshotMismatch, got %v", err)
	}
	other, err := impl.NewSlipPlanner(impl.SlipConfig{NominalRate: 44100, WindowSamples: 48000, MaxSlipsPerWindow: 100})
	if err != nil {
		t.Fatalf("other planner: %v", err)
	}
	if err := other.Restore(snap); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("config: want ErrSnapshotMismatch, got %v", err)
	}
}

func TestSecondWindowAcceptsSingleNewObservation(t *testing.T) {
	p := newPlanner(t)
	observeSecond(t, p, 0, 0)
	observeSecond(t, p, 48006, 1_000_000_000)
	if _, err := p.PlanWindow(); err != nil {
		t.Fatalf("first plan: %v", err)
	}
	observeSecond(t, p, 96012, 2_000_000_000)
	plan, err := p.PlanWindow()
	if err != nil {
		t.Fatalf("second plan: %v", err)
	}
	if plan.Window != 1 {
		t.Fatalf("want window 1, got %d", plan.Window)
	}
	if got := p.PendingObservations(); got != 0 {
		t.Fatalf("want 0 pending after second plan, got %d", got)
	}
	if got := p.WindowIndex(); got != 2 {
		t.Fatalf("want window index 2, got %d", got)
	}
}

func TestStatsAndReset(t *testing.T) {
	p := newPlanner(t)
	observeSecond(t, p, 0, 0)
	observeSecond(t, p, 48006, 1_000_000_000)
	if _, err := p.PlanWindow(); err != nil {
		t.Fatalf("plan: %v", err)
	}
	stats := p.Stats()
	if stats.Observations != 2 || stats.Windows != 1 || stats.SlipsDropped != 6 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if err := p.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if stats := p.Stats(); stats != (impl.SlipStats{}) {
		t.Fatalf("want empty stats after reset, got %+v", stats)
	}
	if got := p.WindowIndex(); got != 0 {
		t.Fatalf("want window 0 after reset, got %d", got)
	}
	if got := p.RemainderMicro(); got != 0 {
		t.Fatalf("want zero remainder after reset, got %d", got)
	}
	if _, err := p.EstimatePPM(); !errors.Is(err, impl.ErrInsufficientObservations) {
		t.Fatalf("want insufficient after reset, got %v", err)
	}
	observeSecond(t, p, 0, 0)
	observeSecond(t, p, 48000, 1_000_000_000)
	if ppm, err := p.EstimatePPM(); err != nil || ppm != 0 {
		t.Fatalf("estimate after reset: ppm=%d err=%v", ppm, err)
	}
}
