package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-av-11"
)

func rgbFilter(id string) impl.FilterSpec {
	return impl.FilterSpec{ID: id, In: impl.PixelRGB24, Out: impl.PixelRGB24}
}

func newPlanner() *impl.FilterChainPlanner {
	return impl.NewFilterChainPlanner(impl.PlannerConfig{MaxFilters: 8, MaxChainNodes: 12, Width: 640, Height: 480})
}

func registerAll(t *testing.T, p *impl.FilterChainPlanner, specs ...impl.FilterSpec) {
	t.Helper()
	for _, s := range specs {
		if err := p.RegisterFilter(s); err != nil {
			t.Fatalf("register %s: %v", s.ID, err)
		}
	}
}

func TestRegisterFilterValidatesSpec(t *testing.T) {
	p := newPlanner()
	bad := []impl.FilterSpec{
		{ID: "", In: impl.PixelRGB24, Out: impl.PixelRGB24},
		{ID: "a", In: "", Out: impl.PixelRGB24},
		{ID: "b", In: impl.PixelRGB24, Out: ""},
		{ID: "c", In: impl.PixelRGB24, Out: impl.PixelRGB24, Width: -1},
	}
	for _, spec := range bad {
		if err := p.RegisterFilter(spec); !errors.Is(err, impl.ErrInvalidSpec) {
			t.Fatalf("spec %+v: want ErrInvalidSpec, got %v", spec, err)
		}
	}
	if err := p.RegisterFilter(rgbFilter("dup")); err != nil {
		t.Fatalf("first register: %v", err)
	}
	if err := p.RegisterFilter(rgbFilter("dup")); !errors.Is(err, impl.ErrDuplicateFilter) {
		t.Fatalf("want ErrDuplicateFilter, got %v", err)
	}
	if got := p.Stats().Rejected; got != len(bad)+1 {
		t.Fatalf("want %d rejected, got %d", len(bad)+1, got)
	}
}

func TestRegisterFilterLimit(t *testing.T) {
	p := impl.NewFilterChainPlanner(impl.PlannerConfig{MaxFilters: 2, MaxChainNodes: 8, Width: 320, Height: 240})
	registerAll(t, p, rgbFilter("a"), rgbFilter("b"))
	if err := p.RegisterFilter(rgbFilter("c")); !errors.Is(err, impl.ErrFilterLimit) {
		t.Fatalf("want ErrFilterLimit, got %v", err)
	}
}

func TestRegisterDefaultsDimensions(t *testing.T) {
	p := newPlanner()
	if err := p.RegisterFilter(impl.FilterSpec{ID: "a", In: impl.PixelRGB24, Out: impl.PixelRGB24}); err != nil {
		t.Fatalf("register: %v", err)
	}
	w, h, err := p.Dimensions("a")
	if err != nil {
		t.Fatalf("dimensions: %v", err)
	}
	if w != 640 || h != 480 {
		t.Fatalf("want default 640x480, got %dx%d", w, h)
	}
	if _, _, err := p.Dimensions("missing"); !errors.Is(err, impl.ErrUnknownFilter) {
		t.Fatalf("want ErrUnknownFilter, got %v", err)
	}
}

func TestFiltersReturnsCopy(t *testing.T) {
	p := newPlanner()
	registerAll(t, p, rgbFilter("a"), rgbFilter("b"))
	list := p.Filters()
	if len(list) != 2 || list[0].ID != "a" || list[1].ID != "b" {
		t.Fatalf("want filters [a b], got %+v", list)
	}
	list[0].ID = "hacked"
	if again := p.Filters(); again[0].ID != "a" {
		t.Fatalf("Filters must return a copy, got %+v", again)
	}
}

func TestCompileCompatibleChainOrder(t *testing.T) {
	p := newPlanner()
	registerAll(t, p,
		impl.FilterSpec{ID: "a", In: impl.PixelRGB24, Out: impl.PixelRGB24},
		impl.FilterSpec{ID: "b", In: impl.PixelRGB24, Out: impl.PixelYUV420P},
		impl.FilterSpec{ID: "c", In: impl.PixelYUV420P, Out: impl.PixelYUV420P},
	)
	plan, err := p.Compile([]string{"a", "b", "c"})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if plan.Revision != 1 || len(plan.Nodes) != 3 {
		t.Fatalf("want revision 1 with 3 nodes, got revision %d with %d nodes", plan.Revision, len(plan.Nodes))
	}
	for i, want := range []string{"a", "b", "c"} {
		node := plan.Nodes[i]
		if node.Position != i || node.FilterID != want || node.Kind != impl.NodeFilter {
			t.Fatalf("node %d: want position %d filter %q, got %+v", i, i, want, node)
		}
	}
	if plan.Nodes[1].Out != impl.PixelYUV420P || plan.Nodes[2].In != impl.PixelYUV420P {
		t.Fatalf("formats must stay chained, got %+v", plan.Nodes)
	}
	if s := p.Stats(); s.Compiles != 1 {
		t.Fatalf("want 1 compile, got %d", s.Compiles)
	}
}

func TestCompileEmptyChain(t *testing.T) {
	p := newPlanner()
	if _, err := p.Compile(nil); !errors.Is(err, impl.ErrEmptyChain) {
		t.Fatalf("want ErrEmptyChain, got %v", err)
	}
	if _, err := p.Compile([]string{}); !errors.Is(err, impl.ErrEmptyChain) {
		t.Fatalf("want ErrEmptyChain, got %v", err)
	}
}

func TestCompileUnknownFilter(t *testing.T) {
	p := newPlanner()
	registerAll(t, p, rgbFilter("a"))
	if _, err := p.Compile([]string{"a", "ghost"}); !errors.Is(err, impl.ErrUnknownFilter) {
		t.Fatalf("want ErrUnknownFilter, got %v", err)
	}
	if _, ok := p.CurrentPlan(); ok {
		t.Fatal("failed compile must not store a plan")
	}
}

func TestCompileChainTooLong(t *testing.T) {
	p := impl.NewFilterChainPlanner(impl.PlannerConfig{MaxFilters: 8, MaxChainNodes: 2, Width: 640, Height: 480})
	registerAll(t, p, rgbFilter("a"), rgbFilter("b"), rgbFilter("c"))
	if _, err := p.Compile([]string{"a", "b", "c"}); !errors.Is(err, impl.ErrChainTooLong) {
		t.Fatalf("want ErrChainTooLong, got %v", err)
	}
	if _, ok := p.CurrentPlan(); ok {
		t.Fatal("rejected chain must not be stored")
	}
}

func TestChainLengthDoesNotStorePlan(t *testing.T) {
	p := newPlanner()
	registerAll(t, p, rgbFilter("a"), rgbFilter("b"))
	n, err := p.ChainLength([]string{"a", "b"})
	if err != nil {
		t.Fatalf("chain length: %v", err)
	}
	if n != 2 {
		t.Fatalf("want 2 nodes, got %d", n)
	}
	if _, ok := p.CurrentPlan(); ok {
		t.Fatal("ChainLength must not store a plan")
	}
	if s := p.Stats(); s.Compiles != 0 {
		t.Fatalf("ChainLength must not count as a compile, got %d", s.Compiles)
	}
}

func TestCurrentPlanCopy(t *testing.T) {
	p := newPlanner()
	registerAll(t, p, rgbFilter("a"), rgbFilter("b"))
	if _, err := p.Compile([]string{"a", "b"}); err != nil {
		t.Fatalf("compile: %v", err)
	}
	plan, ok := p.CurrentPlan()
	if !ok || len(plan.Nodes) != 2 {
		t.Fatalf("want stored plan with 2 nodes, got ok=%v plan=%+v", ok, plan)
	}
	plan.Nodes[0].FilterID = "hacked"
	again, _ := p.CurrentPlan()
	if again.Nodes[0].FilterID != "a" {
		t.Fatalf("CurrentPlan must return a copy, got %+v", again.Nodes)
	}
}

func TestResizeRebuildsNode(t *testing.T) {
	p := newPlanner()
	registerAll(t, p,
		impl.FilterSpec{ID: "a", In: impl.PixelRGB24, Out: impl.PixelRGB24},
		impl.FilterSpec{ID: "b", In: impl.PixelRGB24, Out: impl.PixelYUV420P},
		impl.FilterSpec{ID: "c", In: impl.PixelYUV420P, Out: impl.PixelYUV420P},
	)
	if _, err := p.Compile([]string{"a", "b", "c"}); err != nil {
		t.Fatalf("compile: %v", err)
	}
	res, err := p.Resize("b", 1920, 1080)
	if err != nil {
		t.Fatalf("resize: %v", err)
	}
	if res.Revision != 2 || res.RebuiltID != "b" || len(res.Nodes) != 3 {
		t.Fatalf("unexpected rebuild result: %+v", res)
	}
	w, h, err := p.Dimensions("b")
	if err != nil || w != 1920 || h != 1080 {
		t.Fatalf("want b at 1920x1080, got %dx%d err=%v", w, h, err)
	}
	plan, ok := p.CurrentPlan()
	if !ok || plan.Revision != 2 || len(plan.Nodes) != 3 {
		t.Fatalf("current plan not refreshed: ok=%v plan=%+v", ok, plan)
	}
	if s := p.Stats(); s.Rebuilds != 1 {
		t.Fatalf("want 1 rebuild, got %d", s.Rebuilds)
	}
}

func TestResizeErrors(t *testing.T) {
	p := newPlanner()
	registerAll(t, p, rgbFilter("a"))
	if _, err := p.Resize("a", 100, 100); !errors.Is(err, impl.ErrNoPlan) {
		t.Fatalf("no plan: want ErrNoPlan, got %v", err)
	}
	if _, err := p.Compile([]string{"a"}); err != nil {
		t.Fatalf("compile: %v", err)
	}
	if _, err := p.Resize("ghost", 100, 100); !errors.Is(err, impl.ErrNotInChain) {
		t.Fatalf("not in chain: want ErrNotInChain, got %v", err)
	}
	if _, err := p.Resize("a", 0, 100); !errors.Is(err, impl.ErrInvalidSize) {
		t.Fatalf("bad size: want ErrInvalidSize, got %v", err)
	}
}

func TestUnregisterFilter(t *testing.T) {
	p := newPlanner()
	registerAll(t, p, rgbFilter("a"), rgbFilter("b"))
	if err := p.UnregisterFilter("b"); err != nil {
		t.Fatalf("unregister: %v", err)
	}
	if _, err := p.Compile([]string{"a", "b"}); !errors.Is(err, impl.ErrUnknownFilter) {
		t.Fatalf("want ErrUnknownFilter after removal, got %v", err)
	}
	if err := p.UnregisterFilter("b"); !errors.Is(err, impl.ErrUnknownFilter) {
		t.Fatalf("second unregister: want ErrUnknownFilter, got %v", err)
	}
}

func TestResetKeepsFilters(t *testing.T) {
	p := newPlanner()
	registerAll(t, p, rgbFilter("a"))
	if _, err := p.Compile([]string{"a"}); err != nil {
		t.Fatalf("compile: %v", err)
	}
	if err := p.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if _, ok := p.CurrentPlan(); ok {
		t.Fatal("reset must clear the current plan")
	}
	if len(p.Filters()) != 1 {
		t.Fatalf("reset must keep registrations, got %+v", p.Filters())
	}
	plan, err := p.Compile([]string{"a"})
	if err != nil {
		t.Fatalf("compile after reset: %v", err)
	}
	if plan.Revision <= 1 {
		t.Fatalf("revision must keep increasing, got %d", plan.Revision)
	}
}

func TestSnapshotRestore(t *testing.T) {
	p := newPlanner()
	registerAll(t, p, rgbFilter("a"), rgbFilter("b"))
	plan, err := p.Compile([]string{"a", "b"})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	snap := p.Snapshot()
	if snap.Version != 1 || !snap.HasPlan {
		t.Fatalf("unexpected snapshot header: %+v", snap)
	}
	maxID := 0
	for _, n := range plan.Nodes {
		if n.InstanceID > maxID {
			maxID = n.InstanceID
		}
	}
	next := newPlanner()
	if err := next.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !reflect.DeepEqual(next.Filters(), p.Filters()) {
		t.Fatalf("filters differ after restore: %+v vs %+v", next.Filters(), p.Filters())
	}
	restored, ok := next.CurrentPlan()
	if !ok || !reflect.DeepEqual(restored, plan) {
		t.Fatalf("plan differ after restore: %+v", restored)
	}
	more, err := next.Compile([]string{"a", "b"})
	if err != nil {
		t.Fatalf("compile after restore: %v", err)
	}
	if more.Revision <= plan.Revision {
		t.Fatalf("revision must continue after restore, got %d then %d", plan.Revision, more.Revision)
	}
	for _, n := range more.Nodes {
		if n.InstanceID <= maxID {
			t.Fatalf("instance ids must continue after restore, got %d (previous max %d)", n.InstanceID, maxID)
		}
	}
	bad := snap
	bad.Version = 2
	if err := next.Restore(bad); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("bad version: want ErrSnapshotMismatch, got %v", err)
	}
	other := impl.NewFilterChainPlanner(impl.PlannerConfig{MaxFilters: 9, MaxChainNodes: 12, Width: 640, Height: 480})
	if err := other.Restore(snap); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("config mismatch: want ErrSnapshotMismatch, got %v", err)
	}
}
