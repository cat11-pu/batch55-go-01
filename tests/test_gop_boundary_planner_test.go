package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch55-go-av-16"
)

func newPlanner(t *testing.T, cfg impl.PlannerConfig) *impl.GopBoundaryPlanner {
	t.Helper()
	p, err := impl.NewGopBoundaryPlanner(cfg)
	if err != nil {
		t.Fatalf("new planner: %v", err)
	}
	return p
}

func TestNewValidatesConfig(t *testing.T) {
	bad := []impl.PlannerConfig{
		{SegmentFrames: 0, Segments: 1, MinGop: 12, MaxGop: 300},
		{SegmentFrames: 600, Segments: 0, MinGop: 12, MaxGop: 300},
		{SegmentFrames: 600, Segments: 1, MinGop: 0, MaxGop: 300},
		{SegmentFrames: 600, Segments: 1, MinGop: 400, MaxGop: 300},
	}
	for _, cfg := range bad {
		if _, err := impl.NewGopBoundaryPlanner(cfg); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("cfg %+v: want ErrInvalidConfig, got %v", cfg, err)
		}
	}
	p := newPlanner(t, impl.PlannerConfig{SegmentFrames: 600, Segments: 1, MinGop: 12, MaxGop: 300})
	if p.TotalFrames() != 600 {
		t.Fatalf("total frames: want 600, got %d", p.TotalFrames())
	}
	got := p.Config()
	if got.SegmentFrames != 600 || got.Segments != 1 || got.MinGop != 12 || got.MaxGop != 300 {
		t.Fatalf("config round trip: %+v", got)
	}
}

func TestPlanWithoutCutsKeepsBoundaries(t *testing.T) {
	p := newPlanner(t, impl.PlannerConfig{SegmentFrames: 600, Segments: 1, MinGop: 12, MaxGop: 5000})
	result, err := p.Plan(nil)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(result.Keyframes) != 2 || result.Keyframes[0] != 0 || result.Keyframes[1] != 600 {
		t.Fatalf("boundaries only: %+v", result.Keyframes)
	}
	if result.Inserted != 0 || result.Ignored != 0 || len(result.Deferred) != 0 {
		t.Fatalf("result counters: %+v", result)
	}
}

func TestPlanMultiSegmentBoundaries(t *testing.T) {
	p := newPlanner(t, impl.PlannerConfig{SegmentFrames: 600, Segments: 3, MinGop: 12, MaxGop: 5000})
	result, err := p.Plan(nil)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	want := []int{0, 600, 1200, 1800}
	if len(result.Keyframes) != len(want) {
		t.Fatalf("keyframes: want %v, got %v", want, result.Keyframes)
	}
	for i := range want {
		if result.Keyframes[i] != want[i] {
			t.Fatalf("keyframes: want %v, got %v", want, result.Keyframes)
		}
	}
	if p.TotalFrames() != 1800 {
		t.Fatalf("total frames: want 1800, got %d", p.TotalFrames())
	}
	if p.SegmentOf(0) != 0 || p.SegmentOf(599) != 0 || p.SegmentOf(600) != 1 || p.SegmentOf(1200) != 2 || p.SegmentOf(1800) != 2 {
		t.Fatalf("segment index mismatch")
	}
	if p.SegmentOf(-1) != -1 || p.SegmentOf(1801) != -1 {
		t.Fatalf("out of range segment must be -1")
	}
}

func TestPlanRejectsNegativeCut(t *testing.T) {
	p := newPlanner(t, impl.PlannerConfig{SegmentFrames: 600, Segments: 1, MinGop: 12, MaxGop: 5000})
	if _, err := p.Plan([]int{-3}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
	if p.KeyframeCount() != 0 || p.IsKeyframe(0) {
		t.Fatalf("rejected plan must not alter state: count=%d", p.KeyframeCount())
	}
	if p.Stats().Plans != 0 {
		t.Fatalf("rejected plan must not count: %+v", p.Stats())
	}
}

func TestPlanAcceptsSceneCut(t *testing.T) {
	p := newPlanner(t, impl.PlannerConfig{SegmentFrames: 1200, Segments: 1, MinGop: 12, MaxGop: 5000})
	result, err := p.Plan([]int{100})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	want := []int{0, 100, 1200}
	if len(result.Keyframes) != len(want) {
		t.Fatalf("keyframes: want %v, got %v", want, result.Keyframes)
	}
	for i := range want {
		if result.Keyframes[i] != want[i] {
			t.Fatalf("keyframes: want %v, got %v", want, result.Keyframes)
		}
	}
	if result.Inserted != 0 || len(result.Deferred) != 0 {
		t.Fatalf("accepted cut needs no shift: %+v", result)
	}
}

func TestPlanSortsAndDedupesCuts(t *testing.T) {
	p := newPlanner(t, impl.PlannerConfig{SegmentFrames: 2000, Segments: 1, MinGop: 100, MaxGop: 5000})
	result, err := p.Plan([]int{400, 100, 400})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	want := []int{0, 100, 400, 2000}
	if len(result.Keyframes) != len(want) {
		t.Fatalf("keyframes: want %v, got %v", want, result.Keyframes)
	}
	for i := range want {
		if result.Keyframes[i] != want[i] {
			t.Fatalf("keyframes: want %v, got %v", want, result.Keyframes)
		}
	}
	if result.Inserted != 0 || len(result.Deferred) != 0 {
		t.Fatalf("sorted cuts need no extra keyframes: %+v", result)
	}
}

func TestPlanIgnoresOutOfRangeCuts(t *testing.T) {
	p := newPlanner(t, impl.PlannerConfig{SegmentFrames: 600, Segments: 1, MinGop: 12, MaxGop: 5000})
	result, err := p.Plan([]int{601, 700, 900})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(result.Keyframes) != 2 || result.Keyframes[0] != 0 || result.Keyframes[1] != 600 {
		t.Fatalf("only boundaries expected, got %+v", result.Keyframes)
	}
	if result.Ignored != 3 {
		t.Fatalf("ignored: want 3, got %d", result.Ignored)
	}
}

func TestPlanMergesCutOnBoundary(t *testing.T) {
	p := newPlanner(t, impl.PlannerConfig{SegmentFrames: 600, Segments: 2, MinGop: 12, MaxGop: 5000})
	result, err := p.Plan([]int{600, 0, 1200})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	want := []int{0, 600, 1200}
	if len(result.Keyframes) != len(want) {
		t.Fatalf("keyframes: want %v, got %v", want, result.Keyframes)
	}
	for i := range want {
		if result.Keyframes[i] != want[i] {
			t.Fatalf("keyframes: want %v, got %v", want, result.Keyframes)
		}
	}
	if result.Inserted != 0 || result.Ignored != 0 || len(result.Deferred) != 0 {
		t.Fatalf("cuts on boundaries must merge: %+v", result)
	}
}

func TestPlanFillsTwoMaxIntervals(t *testing.T) {
	p := newPlanner(t, impl.PlannerConfig{SegmentFrames: 600, Segments: 1, MinGop: 12, MaxGop: 200})
	result, err := p.Plan(nil)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	want := []int{0, 200, 400, 600}
	if len(result.Keyframes) != len(want) {
		t.Fatalf("keyframes: want %v, got %v", want, result.Keyframes)
	}
	for i := range want {
		if result.Keyframes[i] != want[i] {
			t.Fatalf("keyframes: want %v, got %v", want, result.Keyframes)
		}
	}
	if result.Inserted != 2 {
		t.Fatalf("inserted: want 2, got %d", result.Inserted)
	}
}

func TestPlanFillsLongSegment(t *testing.T) {
	p := newPlanner(t, impl.PlannerConfig{SegmentFrames: 1500, Segments: 1, MinGop: 12, MaxGop: 500})
	result, err := p.Plan(nil)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	want := []int{0, 500, 1000, 1500}
	if len(result.Keyframes) != len(want) {
		t.Fatalf("keyframes: want %v, got %v", want, result.Keyframes)
	}
	for i := range want {
		if result.Keyframes[i] != want[i] {
			t.Fatalf("keyframes: want %v, got %v", want, result.Keyframes)
		}
	}
	if result.Inserted != 2 {
		t.Fatalf("inserted: want 2, got %d", result.Inserted)
	}
}

func TestKeyframeQueries(t *testing.T) {
	p := newPlanner(t, impl.PlannerConfig{SegmentFrames: 600, Segments: 1, MinGop: 12, MaxGop: 200})
	if _, err := p.Plan(nil); err != nil {
		t.Fatalf("plan: %v", err)
	}
	if !p.IsKeyframe(0) || !p.IsKeyframe(200) || !p.IsKeyframe(600) {
		t.Fatalf("expected keyframes 0/200/600")
	}
	if p.IsKeyframe(250) || p.IsKeyframe(-1) || p.IsKeyframe(601) {
		t.Fatalf("unexpected keyframe hit")
	}
	if prev, ok := p.PreviousKeyframe(250); !ok || prev != 200 {
		t.Fatalf("previous of 250: %d %v", prev, ok)
	}
	if next, ok := p.NextKeyframe(250); !ok || next != 400 {
		t.Fatalf("next of 250: %d %v", next, ok)
	}
	if prev, ok := p.PreviousKeyframe(200); !ok || prev != 200 {
		t.Fatalf("previous of keyframe: %d %v", prev, ok)
	}
	if next, ok := p.NextKeyframe(600); !ok || next != 600 {
		t.Fatalf("next of last: %d %v", next, ok)
	}
	if _, ok := p.PreviousKeyframe(-5); ok {
		t.Fatal("previous below range must be false")
	}
	if _, ok := p.NextKeyframe(700); ok {
		t.Fatal("next above range must be false")
	}
}

func TestQueriesBeforePlanAndAfterReset(t *testing.T) {
	p := newPlanner(t, impl.PlannerConfig{SegmentFrames: 600, Segments: 1, MinGop: 12, MaxGop: 5000})
	if len(p.Keyframes()) != 0 || p.KeyframeCount() != 0 || p.IsKeyframe(0) {
		t.Fatalf("fresh planner must have no plan")
	}
	if len(p.DeferredCuts()) != 0 || p.InsertedCount() != 0 {
		t.Fatalf("fresh counters must be empty")
	}
	if p.Stats().Plans != 0 {
		t.Fatalf("fresh stats: %+v", p.Stats())
	}
	if _, err := p.Plan([]int{300}); err != nil {
		t.Fatalf("plan: %v", err)
	}
	if p.KeyframeCount() != 3 || !p.IsKeyframe(300) {
		t.Fatalf("plan not applied: count=%d", p.KeyframeCount())
	}
	if err := p.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if p.KeyframeCount() != 0 || p.IsKeyframe(300) || p.Stats().Plans != 0 {
		t.Fatalf("reset must clear plan and stats")
	}
	if p.TotalFrames() != 600 || p.Config().MaxGop != 5000 {
		t.Fatalf("reset must keep config")
	}
}

func TestKeyframesAndConfigAreCopies(t *testing.T) {
	p := newPlanner(t, impl.PlannerConfig{SegmentFrames: 600, Segments: 1, MinGop: 12, MaxGop: 5000})
	if _, err := p.Plan([]int{300}); err != nil {
		t.Fatalf("plan: %v", err)
	}
	frames := p.Keyframes()
	frames[0] = 999
	if p.Keyframes()[0] != 0 || !p.IsKeyframe(0) {
		t.Fatalf("Keyframes must return a copy")
	}
	cfg := p.Config()
	cfg.SegmentFrames = 1
	if p.Config().SegmentFrames != 600 || p.TotalFrames() != 600 {
		t.Fatalf("Config must return a copy")
	}
}

func TestSnapshotRestore(t *testing.T) {
	p := newPlanner(t, impl.PlannerConfig{SegmentFrames: 600, Segments: 1, MinGop: 12, MaxGop: 5000})
	if _, err := p.Plan([]int{300}); err != nil {
		t.Fatalf("plan: %v", err)
	}
	snap := p.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("version: want 1, got %d", snap.Version)
	}
	q := newPlanner(t, impl.PlannerConfig{SegmentFrames: 600, Segments: 1, MinGop: 12, MaxGop: 5000})
	if err := q.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if q.KeyframeCount() != 3 || !q.IsKeyframe(300) || q.Stats().Plans != 1 {
		t.Fatalf("restored planner mismatch: count=%d stats=%+v", q.KeyframeCount(), q.Stats())
	}
	before := q.Keyframes()
	if err := q.Restore(impl.PlannerSnapshot{Version: 2}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("bad version: want ErrInvalidSnapshot, got %v", err)
	}
	bad := impl.PlannerSnapshot{Version: 1, State: impl.PlannerState{Planned: true, Keyframes: []int{600, 0}}}
	if err := q.Restore(bad); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("unsorted keyframes: want ErrInvalidSnapshot, got %v", err)
	}
	after := q.Keyframes()
	if len(after) != len(before) || after[0] != before[0] || after[1] != before[1] || after[2] != before[2] {
		t.Fatalf("failed restore must keep state: before=%v after=%v", before, after)
	}
}

func TestConcurrentPlans(t *testing.T) {
	p := newPlanner(t, impl.PlannerConfig{SegmentFrames: 600, Segments: 1, MinGop: 12, MaxGop: 5000})
	sets := [][]int{{100}, {200}, {300}, {400}, {500}, {150}, {250}, {350}}
	var wg sync.WaitGroup
	for _, cuts := range sets {
		wg.Add(1)
		go func(cuts []int) {
			defer wg.Done()
			if _, err := p.Plan(cuts); err != nil {
				t.Errorf("plan: %v", err)
			}
		}(cuts)
	}
	wg.Wait()
	frames := p.Keyframes()
	if len(frames) != p.KeyframeCount() || len(frames) != 3 {
		t.Fatalf("frames=%v count=%d", frames, p.KeyframeCount())
	}
	if frames[0] != 0 || frames[2] != 600 {
		t.Fatalf("boundaries must survive concurrent plans: %v", frames)
	}
	if frames[1] <= 0 || frames[1] >= 600 {
		t.Fatalf("middle keyframe out of range: %v", frames)
	}
	if p.Stats().Plans != len(sets) {
		t.Fatalf("plans: want %d, got %d", len(sets), p.Stats().Plans)
	}
}
