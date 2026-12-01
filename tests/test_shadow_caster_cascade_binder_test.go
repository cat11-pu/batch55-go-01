package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch55-go-gfx-04"
)

func cascadeFixture() []impl.Cascade {
	return []impl.Cascade{
		{Index: 0, X: impl.Span{Min: -8, Max: 0}, Y: impl.Span{Min: -8, Max: 8}, Depth: impl.Span{Min: -10, Max: 10}},
		{Index: 1, X: impl.Span{Min: 0, Max: 8}, Y: impl.Span{Min: -8, Max: 8}, Depth: impl.Span{Min: -10, Max: 10}},
	}
}

func casterFixture(key string, x0, x1, d0, d1 float64) impl.Caster {
	return impl.Caster{
		Key: key,
		Box: impl.Box3{
			X:     impl.Span{Min: x0, Max: x1},
			Y:     impl.Span{Min: -5, Max: 5},
			Depth: impl.Span{Min: d0, Max: d1},
		},
	}
}

func newBoundMap(t *testing.T) *impl.CasterCascadeMap {
	t.Helper()
	m := impl.NewCasterCascadeMap()
	if err := m.SetCascades(cascadeFixture()); err != nil {
		t.Fatalf("set cascades: %v", err)
	}
	return m
}

func TestNewCasterCascadeMapEmpty(t *testing.T) {
	m := impl.NewCasterCascadeMap()
	if got := m.Stats(); got != (impl.CascadeStats{}) {
		t.Fatalf("stats = %+v, want zero", got)
	}
	if got := m.Bindings(); len(got) != 0 {
		t.Fatalf("bindings = %+v, want empty", got)
	}
	if err := m.SetCascades(nil); err != nil {
		t.Fatalf("set empty cascades: %v", err)
	}
	if got := m.Cascades(); len(got) != 0 {
		t.Fatalf("cascades = %+v, want empty", got)
	}
}

func TestSetCascadesValidation(t *testing.T) {
	m := impl.NewCasterCascadeMap()
	bad := []impl.Cascade{
		{Index: 1, X: impl.Span{Min: -8, Max: 0}, Y: impl.Span{Min: -8, Max: 8}, Depth: impl.Span{Min: -10, Max: 10}},
	}
	if err := m.SetCascades(bad); !errors.Is(err, impl.ErrInvalidCascade) {
		t.Fatalf("index mismatch: want ErrInvalidCascade, got %v", err)
	}
	badRange := cascadeFixture()
	badRange[0].Y = impl.Span{Min: 4, Max: -4}
	if err := m.SetCascades(badRange); !errors.Is(err, impl.ErrInvalidCascade) {
		t.Fatalf("inverted range: want ErrInvalidCascade, got %v", err)
	}
	if err := m.SetCascades(cascadeFixture()); err != nil {
		t.Fatalf("valid: %v", err)
	}
	if got := len(m.Cascades()); got != 2 {
		t.Fatalf("cascades len = %d, want 2", got)
	}
}

func TestSubmitCasterValidation(t *testing.T) {
	m := newBoundMap(t)
	if _, err := m.SubmitCaster(impl.Caster{Key: ""}); !errors.Is(err, impl.ErrInvalidCaster) {
		t.Fatalf("empty key: want ErrInvalidCaster, got %v", err)
	}
	bad := casterFixture("a", 0, 0, 0, 0)
	bad.Box.Y = impl.Span{Min: 3, Max: -3}
	if _, err := m.SubmitCaster(bad); !errors.Is(err, impl.ErrInvalidCaster) {
		t.Fatalf("inverted box: want ErrInvalidCaster, got %v", err)
	}
	if _, err := m.SubmitCaster(casterFixture("a", -7, -1, -5, 5)); err != nil {
		t.Fatalf("valid: %v", err)
	}
}

func TestSubmitCasterBitmap(t *testing.T) {
	m := newBoundMap(t)
	mask, err := m.SubmitCaster(casterFixture("a", -7, -1, -5, 5))
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if mask != 1 {
		t.Fatalf("mask = %d, want 1", mask)
	}
}

func TestSubmitOutsideRejected(t *testing.T) {
	m := newBoundMap(t)
	if _, err := m.SubmitCaster(casterFixture("a", 20, 21, 0, 1)); !errors.Is(err, impl.ErrNotCovered) {
		t.Fatalf("want ErrNotCovered, got %v", err)
	}
	if got := m.Stats().Casters; got != 0 {
		t.Fatalf("casters = %d, want 0", got)
	}
}

func TestUnregister(t *testing.T) {
	m := newBoundMap(t)
	if _, err := m.SubmitCaster(casterFixture("a", -7, -1, -5, 5)); err != nil {
		t.Fatalf("submit: %v", err)
	}
	if err := m.Unregister("a"); err != nil {
		t.Fatalf("unregister: %v", err)
	}
	if err := m.Unregister("a"); !errors.Is(err, impl.ErrUnknownCaster) {
		t.Fatalf("want ErrUnknownCaster, got %v", err)
	}
	if got := m.Stats().Casters; got != 0 {
		t.Fatalf("casters = %d, want 0", got)
	}
}

func TestBindingsSorted(t *testing.T) {
	m := newBoundMap(t)
	for _, key := range []string{"b", "a"} {
		if _, err := m.SubmitCaster(casterFixture(key, -6, -2, -5, 5)); err != nil {
			t.Fatalf("submit %s: %v", key, err)
		}
	}
	bindings := m.Bindings()
	if len(bindings) != 2 {
		t.Fatalf("bindings len = %d, want 2", len(bindings))
	}
	if bindings[0].Cascade != 0 || !reflect.DeepEqual(bindings[0].Keys, []string{"a", "b"}) {
		t.Fatalf("cascade 0 = %+v, want keys a,b", bindings[0])
	}
	if bindings[1].Cascade != 1 || len(bindings[1].Keys) != 0 {
		t.Fatalf("cascade 1 = %+v, want empty", bindings[1])
	}
}

func TestPlanSortedByDepthAsc(t *testing.T) {
	m := newBoundMap(t)
	if _, err := m.SubmitCaster(casterFixture("b", -4, -2, -10, 5)); err != nil {
		t.Fatalf("submit b: %v", err)
	}
	if _, err := m.SubmitCaster(casterFixture("a", -5, -1, -10, -1)); err != nil {
		t.Fatalf("submit a: %v", err)
	}
	plan, err := m.Plan()
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan) != 2 {
		t.Fatalf("plan len = %d, want 2", len(plan))
	}
	if plan[0].Key != "a" || plan[1].Key != "b" {
		t.Fatalf("plan order = %v/%v, want a/b", plan[0].Key, plan[1].Key)
	}
	if plan[0].Cascade != 0 || plan[1].Cascade != 0 {
		t.Fatalf("cascades = %d/%d, want 0/0", plan[0].Cascade, plan[1].Cascade)
	}
}

func TestSetBudgetValidation(t *testing.T) {
	m := newBoundMap(t)
	if err := m.SetBudget(-1); !errors.Is(err, impl.ErrInvalidBudget) {
		t.Fatalf("want ErrInvalidBudget, got %v", err)
	}
	if err := m.SetBudget(0); err != nil {
		t.Fatalf("unlimited budget: %v", err)
	}
	if _, err := m.SubmitCaster(casterFixture("a", -5, -1, -5, 5)); err != nil {
		t.Fatalf("submit a: %v", err)
	}
	if _, err := m.SubmitCaster(casterFixture("b", -4, -2, -5, 6)); err != nil {
		t.Fatalf("submit b: %v", err)
	}
	plan, err := m.Plan()
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan) != 2 {
		t.Fatalf("plan len = %d, want 2", len(plan))
	}
}

func TestDroppedEmptyWhenBudgetSufficient(t *testing.T) {
	m := newBoundMap(t)
	if err := m.SetBudget(5); err != nil {
		t.Fatalf("budget: %v", err)
	}
	if _, err := m.SubmitCaster(casterFixture("a", -5, -1, -5, 5)); err != nil {
		t.Fatalf("submit a: %v", err)
	}
	if _, err := m.SubmitCaster(casterFixture("b", -4, -2, -5, 6)); err != nil {
		t.Fatalf("submit b: %v", err)
	}
	if _, err := m.Plan(); err != nil {
		t.Fatalf("plan: %v", err)
	}
	if got := m.Dropped(); len(got) != 0 {
		t.Fatalf("dropped = %v, want empty", got)
	}
}

func TestStatsBoundPairs(t *testing.T) {
	m := newBoundMap(t)
	if _, err := m.SubmitCaster(casterFixture("a", -5, -1, -5, 5)); err != nil {
		t.Fatalf("submit a: %v", err)
	}
	if _, err := m.SubmitCaster(casterFixture("b", 1, 3, -5, 5)); err != nil {
		t.Fatalf("submit b: %v", err)
	}
	st := m.Stats()
	if st.Cascades != 2 || st.Casters != 2 || st.Bound != 2 {
		t.Fatalf("stats = %+v, want 2/2/2", st)
	}
}

func TestCascadesReplacementRecomputes(t *testing.T) {
	m := newBoundMap(t)
	mask, err := m.SubmitCaster(casterFixture("k", 1, 3, -5, 5))
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if mask != 2 {
		t.Fatalf("mask = %d, want 2", mask)
	}
	if err := m.SetCascades([]impl.Cascade{{
		Index: 0,
		X:     impl.Span{Min: -8, Max: 8},
		Y:     impl.Span{Min: -8, Max: 8},
		Depth: impl.Span{Min: -10, Max: 10},
	}}); err != nil {
		t.Fatalf("replace cascades: %v", err)
	}
	bindings := m.Bindings()
	if len(bindings) != 1 || !reflect.DeepEqual(bindings[0].Keys, []string{"k"}) {
		t.Fatalf("bindings after replace = %+v", bindings)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	m := newBoundMap(t)
	if _, err := m.SubmitCaster(casterFixture("a", -5, -1, -10, -1)); err != nil {
		t.Fatalf("submit a: %v", err)
	}
	if _, err := m.SubmitCaster(casterFixture("b", 1, 3, -10, 5)); err != nil {
		t.Fatalf("submit b: %v", err)
	}
	if err := m.SetBudget(3); err != nil {
		t.Fatalf("budget: %v", err)
	}
	before := m.Bindings()
	st, err := m.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if st.Version != 1 || len(st.Cascades) != 2 || len(st.Casters) != 2 || st.Budget != 3 {
		t.Fatalf("snapshot = %+v", st)
	}
	if err := m.Unregister("a"); err != nil {
		t.Fatalf("unregister: %v", err)
	}
	if err := m.SetCascades(nil); err != nil {
		t.Fatalf("clear cascades: %v", err)
	}
	if err := m.Restore(st); err != nil {
		t.Fatalf("restore: %v", err)
	}
	after := m.Bindings()
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("bindings changed after restore: %+v vs %+v", before, after)
	}
	if got := m.Stats(); got.Bound != 2 || got.Casters != 2 {
		t.Fatalf("stats after restore = %+v", got)
	}
	bad := st
	bad.Version = 2
	if err := m.Restore(bad); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot, got %v", err)
	}
}

func TestConcurrentBindingsConsistent(t *testing.T) {
	m := newBoundMap(t)
	for _, key := range []string{"a", "b", "c"} {
		if _, err := m.SubmitCaster(casterFixture(key, -6, -2, -5, 5)); err != nil {
			t.Fatalf("submit %s: %v", key, err)
		}
	}
	results := make([][]string, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			bindings := m.Bindings()
			if len(bindings) == 0 {
				return
			}
			results[idx] = append([]string(nil), bindings[0].Keys...)
		}(i)
	}
	wg.Wait()
	for i, keys := range results {
		if !reflect.DeepEqual(keys, []string{"a", "b", "c"}) {
			t.Fatalf("goroutine %d keys = %v", i, keys)
		}
	}
}

func TestRestoreValidation(t *testing.T) {
	m := newBoundMap(t)
	st, err := m.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	badCascade := st
	badCascade.Cascades = []impl.Cascade{{
		Index: 3,
		X:     impl.Span{Min: -1, Max: 1},
		Y:     impl.Span{Min: -1, Max: 1},
		Depth: impl.Span{Min: -1, Max: 1},
	}}
	if err := m.Restore(badCascade); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("bad cascade: want ErrInvalidSnapshot, got %v", err)
	}
	badBudget := st
	badBudget.Budget = -2
	if err := m.Restore(badBudget); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("bad budget: want ErrInvalidSnapshot, got %v", err)
	}
	if got := m.Stats().Cascades; got != 2 {
		t.Fatalf("cascades after rejected restores = %d, want 2", got)
	}
}
