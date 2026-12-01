package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-gfx-07"
)

func earlyDraw(id string, depth float64, write bool, fn string) impl.DrawState {
	return impl.DrawState{
		ID:         id,
		Depth:      depth,
		DepthTest:  true,
		DepthWrite: write,
		DepthFunc:  fn,
	}
}

func TestSubmitRejectsEmptyID(t *testing.T) {
	e := impl.NewEarlyZSegment(impl.SegmentConfig{ClearDepth: 1})
	if err := e.Submit(earlyDraw("", 0.5, true, "less")); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestSubmitRejectsDuplicateID(t *testing.T) {
	e := impl.NewEarlyZSegment(impl.SegmentConfig{ClearDepth: 1})
	if err := e.Submit(earlyDraw("a", 0.5, true, "less")); err != nil {
		t.Fatalf("first submit: %v", err)
	}
	if err := e.Submit(earlyDraw("a", 0.2, true, "less")); !errors.Is(err, impl.ErrDuplicateDraw) {
		t.Fatalf("want ErrDuplicateDraw, got %v", err)
	}
}

func TestSubmitRejectsUnknownDepthFunc(t *testing.T) {
	e := impl.NewEarlyZSegment(impl.SegmentConfig{ClearDepth: 1})
	if err := e.Submit(earlyDraw("a", 0.5, true, "almost")); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestSubmitRejectsDepthOutOfRange(t *testing.T) {
	e := impl.NewEarlyZSegment(impl.SegmentConfig{ClearDepth: 1})
	if err := e.Submit(earlyDraw("a", 1.5, true, "less")); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for 1.5, got %v", err)
	}
	if err := e.Submit(earlyDraw("b", -0.1, true, "less")); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for -0.1, got %v", err)
	}
}

func TestSubmitEnforcesCapacity(t *testing.T) {
	e := impl.NewEarlyZSegment(impl.SegmentConfig{MaxDraws: 2, ClearDepth: 1})
	if err := e.Submit(earlyDraw("a", 0.1, true, "less")); err != nil {
		t.Fatalf("submit a: %v", err)
	}
	if err := e.Submit(earlyDraw("b", 0.2, true, "less")); err != nil {
		t.Fatalf("submit b: %v", err)
	}
	if err := e.Submit(earlyDraw("c", 0.3, true, "less")); !errors.Is(err, impl.ErrCapacityExceeded) {
		t.Fatalf("want ErrCapacityExceeded, got %v", err)
	}
	if got := e.Count(); got != 2 {
		t.Fatalf("want Count 2, got %d", got)
	}
}

func TestCompileMergesSameKey(t *testing.T) {
	e := impl.NewEarlyZSegment(impl.SegmentConfig{ClearDepth: 1})
	if err := e.Submit(earlyDraw("a", 0.8, true, "less")); err != nil {
		t.Fatalf("submit a: %v", err)
	}
	if err := e.Submit(earlyDraw("c", 0.5, true, "less")); err != nil {
		t.Fatalf("submit c: %v", err)
	}
	plan, err := e.Compile()
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(plan.Segments) != 1 {
		t.Fatalf("want 1 segment, got %d", len(plan.Segments))
	}
	draws := plan.Segments[0].Draws
	if len(draws) != 2 || draws[0] != "c" || draws[1] != "a" {
		t.Fatalf("want [c a], got %v", draws)
	}
	if plan.Segments[0].MinDepth != 0.5 {
		t.Fatalf("want MinDepth 0.5, got %v", plan.Segments[0].MinDepth)
	}
}

func TestCompileSeparatesDifferentFuncs(t *testing.T) {
	e := impl.NewEarlyZSegment(impl.SegmentConfig{ClearDepth: 1})
	if err := e.Submit(earlyDraw("d", 0.1, true, "lequal")); err != nil {
		t.Fatalf("submit d: %v", err)
	}
	if err := e.Submit(earlyDraw("e", 0.9, true, "less")); err != nil {
		t.Fatalf("submit e: %v", err)
	}
	plan, err := e.Compile()
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(plan.Segments) != 2 {
		t.Fatalf("want 2 segments, got %d", len(plan.Segments))
	}
	if plan.Segments[0].Key.DepthFunc != "lequal" || plan.Segments[1].Key.DepthFunc != "less" {
		t.Fatalf("unexpected segment order: %+v", plan.Segments)
	}
}

func TestCompileSortsByDepth(t *testing.T) {
	e := impl.NewEarlyZSegment(impl.SegmentConfig{ClearDepth: 1})
	for _, draw := range []impl.DrawState{
		earlyDraw("a", 0.9, true, "less"),
		earlyDraw("b", 0.2, true, "less"),
		earlyDraw("c", 0.5, true, "less"),
	} {
		if err := e.Submit(draw); err != nil {
			t.Fatalf("submit %s: %v", draw.ID, err)
		}
	}
	plan, err := e.Compile()
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(plan.Segments) != 1 {
		t.Fatalf("want 1 segment, got %d", len(plan.Segments))
	}
	draws := plan.Segments[0].Draws
	want := []string{"b", "c", "a"}
	for i := range want {
		if draws[i] != want[i] {
			t.Fatalf("want %v, got %v", want, draws)
		}
	}
}

func TestTailCollectsAlphaAndBlend(t *testing.T) {
	e := impl.NewEarlyZSegment(impl.SegmentConfig{ClearDepth: 1})
	alpha := earlyDraw("s1", 0.2, true, "less")
	alpha.AlphaTest = true
	if err := e.Submit(alpha); err != nil {
		t.Fatalf("submit alpha: %v", err)
	}
	blend := earlyDraw("s2", 0.9, true, "less")
	blend.Blend = true
	if err := e.Submit(blend); err != nil {
		t.Fatalf("submit blend: %v", err)
	}
	plan, err := e.Compile()
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(plan.Segments) != 0 {
		t.Fatalf("want no segments, got %d", len(plan.Segments))
	}
	tail := e.Tail()
	if len(tail) != 2 || tail[0] != "s1" || tail[1] != "s2" {
		t.Fatalf("want [s1 s2], got %v", tail)
	}
}

func TestNoDepthTestGoesTail(t *testing.T) {
	e := impl.NewEarlyZSegment(impl.SegmentConfig{ClearDepth: 1})
	noTest := impl.DrawState{ID: "x", Depth: 0.4, DepthTest: false, DepthFunc: "less"}
	if err := e.Submit(noTest); err != nil {
		t.Fatalf("submit: %v", err)
	}
	plan, err := e.Compile()
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(plan.Segments) != 0 || len(plan.Tail) != 1 || plan.Tail[0] != "x" {
		t.Fatalf("want tail [x], got segments=%v tail=%v", plan.Segments, plan.Tail)
	}
}

func TestSimulateWritesNearerDepth(t *testing.T) {
	e := impl.NewEarlyZSegment(impl.SegmentConfig{ClearDepth: 1})
	if err := e.Submit(earlyDraw("p", 0.5, true, "less")); err != nil {
		t.Fatalf("submit: %v", err)
	}
	depth, err := e.Simulate()
	if err != nil {
		t.Fatalf("simulate: %v", err)
	}
	if depth != 0.5 {
		t.Fatalf("want 0.5, got %v", depth)
	}
}

func TestSimulateRespectsDepthFunc(t *testing.T) {
	e := impl.NewEarlyZSegment(impl.SegmentConfig{ClearDepth: 0.2})
	if err := e.Submit(earlyDraw("q", 0.3, true, "greater")); err != nil {
		t.Fatalf("submit q: %v", err)
	}
	if err := e.Submit(earlyDraw("r", 0.9, true, "greater")); err != nil {
		t.Fatalf("submit r: %v", err)
	}
	depth, err := e.Simulate()
	if err != nil {
		t.Fatalf("simulate: %v", err)
	}
	if depth != 0.9 {
		t.Fatalf("want 0.9, got %v", depth)
	}
}

func TestExplainAlphaDraw(t *testing.T) {
	e := impl.NewEarlyZSegment(impl.SegmentConfig{ClearDepth: 1})
	alpha := earlyDraw("s1", 0.2, true, "less")
	alpha.AlphaTest = true
	if err := e.Submit(alpha); err != nil {
		t.Fatalf("submit alpha: %v", err)
	}
	if err := e.Submit(earlyDraw("n", 0.5, true, "less")); err != nil {
		t.Fatalf("submit n: %v", err)
	}
	explain, err := e.Explain("s1")
	if err != nil {
		t.Fatalf("explain s1: %v", err)
	}
	if explain.Early || explain.Reason != "alpha" || explain.Segment != -1 {
		t.Fatalf("unexpected explanation: %+v", explain)
	}
	if _, err := e.Explain("ghost"); !errors.Is(err, impl.ErrUnknownDraw) {
		t.Fatalf("want ErrUnknownDraw, got %v", err)
	}
}

func TestCompileIdempotentAndInvalidatedBySubmit(t *testing.T) {
	e := impl.NewEarlyZSegment(impl.SegmentConfig{ClearDepth: 1})
	if err := e.Submit(earlyDraw("a", 0.5, true, "less")); err != nil {
		t.Fatalf("submit a: %v", err)
	}
	first := e.Plan()
	if first.Total != 1 || len(first.Segments) != 1 {
		t.Fatalf("want 1 draw in 1 segment, got %+v", first)
	}
	second := e.Plan()
	if len(second.Segments) != 1 || second.Segments[0].Draws[0] != "a" {
		t.Fatalf("recompile mismatch: %+v", second)
	}
	if err := e.Submit(earlyDraw("b", 0.1, true, "less")); err != nil {
		t.Fatalf("submit b: %v", err)
	}
	third := e.Plan()
	if third.Total != 2 {
		t.Fatalf("want Total 2, got %d", third.Total)
	}
}

func TestSnapshotRestore(t *testing.T) {
	e := impl.NewEarlyZSegment(impl.SegmentConfig{ClearDepth: 1})
	if err := e.Submit(earlyDraw("a", 0.5, true, "less")); err != nil {
		t.Fatalf("submit a: %v", err)
	}
	if err := e.Submit(earlyDraw("b", 0.2, true, "less")); err != nil {
		t.Fatalf("submit b: %v", err)
	}
	st, err := e.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := impl.NewEarlyZSegment(impl.SegmentConfig{ClearDepth: 1})
	if err := restored.Restore(st); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Count(); got != 2 {
		t.Fatalf("want Count 2, got %d", got)
	}
	plan, err := restored.Compile()
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if plan.Total != 2 || plan.Segments[0].Draws[0] != "b" {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	if err := restored.Restore(impl.SegmentState{Version: 2}); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("want ErrInvalidState, got %v", err)
	}
}
