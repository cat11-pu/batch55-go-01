package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-av-07"
)

func validConfig() impl.VbvConfig {
	return impl.VbvConfig{
		Capacity:        800,
		TargetPerFrame:  200,
		Lookahead:       2,
		BaseQ:           24,
		MaxQ:            30,
		LowerBound:      100,
		InitialFullness: 500,
	}
}

func newController(t *testing.T, cfg impl.VbvConfig) *impl.VbvBudgetController {
	t.Helper()
	c, err := impl.NewVbvBudgetController(cfg)
	if err != nil {
		t.Fatalf("new controller: %v", err)
	}
	return c
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	bad := []impl.VbvConfig{
		{Capacity: 0, TargetPerFrame: 200, Lookahead: 2, BaseQ: 24, MaxQ: 30, LowerBound: 10},
		{Capacity: 800, TargetPerFrame: 0, Lookahead: 2, BaseQ: 24, MaxQ: 30, LowerBound: 10},
		{Capacity: 800, TargetPerFrame: 200, Lookahead: 0, BaseQ: 24, MaxQ: 30, LowerBound: 10},
		{Capacity: 800, TargetPerFrame: 200, Lookahead: 2, BaseQ: 0, MaxQ: 30, LowerBound: 10},
		{Capacity: 800, TargetPerFrame: 200, Lookahead: 2, BaseQ: 24, MaxQ: 20, LowerBound: 10},
		{Capacity: 800, TargetPerFrame: 200, Lookahead: 2, BaseQ: 24, MaxQ: 30, LowerBound: 900},
		{Capacity: 800, TargetPerFrame: 200, Lookahead: 2, BaseQ: 24, MaxQ: 30, LowerBound: 10, InitialFullness: 900},
		{Capacity: 800, TargetPerFrame: 200, Lookahead: 2, BaseQ: 24, MaxQ: 30, LowerBound: 10, InitialFullness: -1},
	}
	for _, cfg := range bad {
		if _, err := impl.NewVbvBudgetController(cfg); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("cfg %+v: want ErrInvalidConfig, got %v", cfg, err)
		}
	}
	newController(t, validConfig())
}

func TestInitialState(t *testing.T) {
	c := newController(t, validConfig())
	if got := c.Fullness(); got != 500 {
		t.Fatalf("want fullness 500, got %d", got)
	}
	if got := c.FrameIndex(); got != 0 {
		t.Fatalf("want frame 0, got %d", got)
	}
	if c.Draining() {
		t.Fatal("new controller must not be draining")
	}
	if got := c.NextQ(); got != 24 {
		t.Fatalf("want base q 24, got %d", got)
	}
}

func TestPushNormalUpdatesFullness(t *testing.T) {
	c := newController(t, validConfig())
	if err := c.Push(150); err != nil {
		t.Fatalf("push: %v", err)
	}
	if got := c.Fullness(); got != 550 {
		t.Fatalf("want fullness 550, got %d", got)
	}
	if got := c.FrameIndex(); got != 1 {
		t.Fatalf("want frame 1, got %d", got)
	}
	if stats := c.Stats(); stats.Pushes != 1 || stats.Underflows != 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestPushClampsUnderflow(t *testing.T) {
	cfg := validConfig()
	cfg.InitialFullness = 100
	c := newController(t, cfg)
	if err := c.Push(500); err != nil {
		t.Fatalf("push: %v", err)
	}
	if got := c.Fullness(); got != 0 {
		t.Fatalf("want clamped fullness 0, got %d", got)
	}
	if got := c.Stats().Underflows; got != 1 {
		t.Fatalf("want 1 underflow, got %d", got)
	}
}

func TestPushClampsOverflow(t *testing.T) {
	cfg := validConfig()
	cfg.InitialFullness = 700
	c := newController(t, cfg)
	if err := c.Push(0); err != nil {
		t.Fatalf("push: %v", err)
	}
	if got := c.Fullness(); got != 800 {
		t.Fatalf("want clamped fullness 800, got %d", got)
	}
	if got := c.Stats().Overflows; got != 1 {
		t.Fatalf("want 1 overflow, got %d", got)
	}
}

func TestSetForecastValidation(t *testing.T) {
	c := newController(t, validConfig())
	if err := c.SetForecast([]int{200, 200, 200}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("too long: want ErrInvalidInput, got %v", err)
	}
	if err := c.SetForecast([]int{-1}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative: want ErrInvalidInput, got %v", err)
	}
	if err := c.SetForecast([]int{200, 200}); err != nil {
		t.Fatalf("valid forecast: %v", err)
	}
}

func TestProjectSeries(t *testing.T) {
	c := newController(t, validConfig())
	if err := c.SetForecast([]int{100, 300}); err != nil {
		t.Fatalf("forecast: %v", err)
	}
	series, err := c.Project()
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	want := []int{600, 500}
	if len(series) != len(want) {
		t.Fatalf("want %d points, got %d", len(want), len(series))
	}
	for i := range want {
		if series[i] != want[i] {
			t.Fatalf("point %d: want %d, got %d", i, want[i], series[i])
		}
	}
}

func TestSetTargetAffectsProjection(t *testing.T) {
	c := newController(t, validConfig())
	if err := c.SetTarget(100); err != nil {
		t.Fatalf("set target: %v", err)
	}
	if err := c.SetForecast([]int{50}); err != nil {
		t.Fatalf("forecast: %v", err)
	}
	series, err := c.Project()
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	if len(series) != 1 || series[0] != 550 {
		t.Fatalf("want projection [550], got %v", series)
	}
}

func TestNextQBaseWhenForecastMatchesTarget(t *testing.T) {
	c := newController(t, validConfig())
	if err := c.SetForecast([]int{200, 200}); err != nil {
		t.Fatalf("forecast: %v", err)
	}
	if got := c.NextQ(); got != 24 {
		t.Fatalf("want base q 24, got %d", got)
	}
}

func TestSetTargetValidationAndApply(t *testing.T) {
	c := newController(t, validConfig())
	if err := c.SetTarget(0); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("zero target: want ErrInvalidInput, got %v", err)
	}
	if err := c.SetTarget(-5); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative target: want ErrInvalidInput, got %v", err)
	}
	if err := c.SetTarget(100); err != nil {
		t.Fatalf("valid target: %v", err)
	}
	if err := c.Push(50); err != nil {
		t.Fatalf("push: %v", err)
	}
	if got := c.Fullness(); got != 550 {
		t.Fatalf("want fullness 550, got %d", got)
	}
}

func TestMarkEndIdempotent(t *testing.T) {
	c := newController(t, validConfig())
	if err := c.MarkEnd(); err != nil {
		t.Fatalf("first mark: %v", err)
	}
	if err := c.MarkEnd(); err != nil {
		t.Fatalf("second mark: %v", err)
	}
	if !c.Draining() {
		t.Fatal("want draining")
	}
	if got := c.Stats().Drains; got != 1 {
		t.Fatalf("want 1 drain mark, got %d", got)
	}
}

func TestPushAfterEndCountsEndFrames(t *testing.T) {
	c := newController(t, validConfig())
	if err := c.MarkEnd(); err != nil {
		t.Fatalf("mark end: %v", err)
	}
	if err := c.Push(0); err != nil {
		t.Fatalf("push 0: %v", err)
	}
	if err := c.Push(10); err != nil {
		t.Fatalf("push 10: %v", err)
	}
	stats := c.Stats()
	if stats.EndFrames != 2 {
		t.Fatalf("want 2 end frames, got %d", stats.EndFrames)
	}
	if stats.Pushes != 2 {
		t.Fatalf("want 2 pushes, got %d", stats.Pushes)
	}
	if got := c.FrameIndex(); got != 2 {
		t.Fatalf("want frame 2, got %d", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	c := newController(t, validConfig())
	if err := c.Push(150); err != nil {
		t.Fatalf("push: %v", err)
	}
	if err := c.SetForecast([]int{100, 100}); err != nil {
		t.Fatalf("forecast: %v", err)
	}
	if err := c.MarkEnd(); err != nil {
		t.Fatalf("mark end: %v", err)
	}
	snap := c.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("want snapshot version 1, got %d", snap.Version)
	}
	restored := newController(t, validConfig())
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Fullness(); got != 550 {
		t.Fatalf("want restored fullness 550, got %d", got)
	}
	if got := restored.FrameIndex(); got != 1 {
		t.Fatalf("want restored frame 1, got %d", got)
	}
	if !restored.Draining() {
		t.Fatal("want restored draining state")
	}
	series, err := restored.Project()
	if err != nil {
		t.Fatalf("restored project: %v", err)
	}
	want := []int{350, 150}
	if len(series) != 2 || series[0] != want[0] || series[1] != want[1] {
		t.Fatalf("want %v, got %v", want, series)
	}
	if got := restored.Stats().Pushes; got != 1 {
		t.Fatalf("want 1 restored push, got %d", got)
	}
}

func TestRestoreRejectsMismatch(t *testing.T) {
	c := newController(t, validConfig())
	if err := c.Push(150); err != nil {
		t.Fatalf("push: %v", err)
	}
	snap := c.Snapshot()
	bad := snap
	bad.Version = 2
	if err := c.Restore(bad); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("version: want ErrSnapshotMismatch, got %v", err)
	}
	if err := c.Restore(impl.VbvSnapshot{}); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("zero snapshot: want ErrSnapshotMismatch, got %v", err)
	}
	otherCfg := validConfig()
	otherCfg.Capacity = 1600
	other := newController(t, otherCfg)
	if err := other.Restore(snap); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("config: want ErrSnapshotMismatch, got %v", err)
	}
}

func TestResetClearsState(t *testing.T) {
	c := newController(t, validConfig())
	if err := c.Push(150); err != nil {
		t.Fatalf("push: %v", err)
	}
	if err := c.SetForecast([]int{100, 100}); err != nil {
		t.Fatalf("forecast: %v", err)
	}
	if err := c.MarkEnd(); err != nil {
		t.Fatalf("mark end: %v", err)
	}
	if err := c.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if got := c.Fullness(); got != 500 {
		t.Fatalf("want fullness 500, got %d", got)
	}
	if got := c.FrameIndex(); got != 0 {
		t.Fatalf("want frame 0, got %d", got)
	}
	if c.Draining() {
		t.Fatal("reset must clear draining")
	}
	series, err := c.Project()
	if err != nil {
		t.Fatalf("project after reset: %v", err)
	}
	if len(series) != 0 {
		t.Fatalf("want empty forecast, got %v", series)
	}
	if stats := c.Stats(); stats != (impl.VbvStats{}) {
		t.Fatalf("want empty stats, got %+v", stats)
	}
	if got := c.NextQ(); got != 24 {
		t.Fatalf("want base q after reset, got %d", got)
	}
}
