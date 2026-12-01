package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-sys-17"
)

func testResolver(t *testing.T) *impl.MlsRangeResolver {
	t.Helper()
	r, err := impl.NewMlsRangeResolver([]string{"s0", "s1", "s2", "s3", "s5"}, 8)
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}
	return r
}

func TestNewResolverValidation(t *testing.T) {
	if _, err := impl.NewMlsRangeResolver(nil, 8); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("nil levels: want ErrInvalidInput, got %v", err)
	}
	if _, err := impl.NewMlsRangeResolver([]string{"s0"}, 0); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("zero max cats: want ErrInvalidInput, got %v", err)
	}
	if _, err := impl.NewMlsRangeResolver([]string{"s0", "s0"}, 8); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("duplicate levels: want ErrInvalidInput, got %v", err)
	}
	if _, err := impl.NewMlsRangeResolver([]string{"s0", ""}, 8); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty level: want ErrInvalidInput, got %v", err)
	}
	r := testResolver(t)
	levels := r.Levels()
	want := []string{"s0", "s1", "s2", "s3", "s5"}
	if len(levels) != len(want) {
		t.Fatalf("levels = %v, want %v", levels, want)
	}
	for i := range want {
		if levels[i] != want[i] {
			t.Fatalf("levels = %v, want %v", levels, want)
		}
	}
	levels[0] = "s9"
	if got := r.Levels()[0]; got != "s0" {
		t.Fatalf("levels leaked through return value: %q", got)
	}
}

func TestParseSingleLevel(t *testing.T) {
	r := testResolver(t)
	parsed, err := r.Parse("s1")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.Low != "s1" || parsed.High != "s1" {
		t.Fatalf("parsed = %+v, want s1-s1", parsed)
	}
	if len(parsed.LowCats) != 0 || len(parsed.HighCats) != 0 {
		t.Fatalf("categories = %v/%v, want empty", parsed.LowCats, parsed.HighCats)
	}
}

func TestParseRangeWithCategories(t *testing.T) {
	r := testResolver(t)
	parsed, err := r.Parse("s0-s2:c0,c1.c3")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.Low != "s0" || parsed.High != "s2" {
		t.Fatalf("levels = %q-%q, want s0-s2", parsed.Low, parsed.High)
	}
	if len(parsed.LowCats) != 2 || parsed.LowCats[0] != 0 || parsed.LowCats[1] != 1 {
		t.Fatalf("low cats = %v, want [0 1]", parsed.LowCats)
	}
	if len(parsed.HighCats) != 1 || parsed.HighCats[0] != 3 {
		t.Fatalf("high cats = %v, want [3]", parsed.HighCats)
	}
	single, err := r.Parse("s2:c4,c2")
	if err != nil {
		t.Fatalf("parse single with cats: %v", err)
	}
	if len(single.LowCats) != 2 || single.LowCats[0] != 2 || single.LowCats[1] != 4 {
		t.Fatalf("single low cats = %v, want sorted [2 4]", single.LowCats)
	}
	if len(single.HighCats) != 2 || single.HighCats[1] != 4 {
		t.Fatalf("single high cats = %v, want [2 4]", single.HighCats)
	}
}

func TestParseRejectsBadLabels(t *testing.T) {
	r := testResolver(t)
	if _, err := r.Parse("s9"); !errors.Is(err, impl.ErrUnknownLevel) {
		t.Fatalf("unknown level: want ErrUnknownLevel, got %v", err)
	}
	if _, err := r.Parse("s0-"); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("dangling dash: want ErrInvalidRange, got %v", err)
	}
	if _, err := r.Parse("s2-s0"); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("reversed levels: want ErrInvalidRange, got %v", err)
	}
	if _, err := r.Parse("s0:c8"); !errors.Is(err, impl.ErrUnknownCategory) {
		t.Fatalf("category out of range: want ErrUnknownCategory, got %v", err)
	}
	if _, err := r.Parse(""); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("empty label: want ErrInvalidRange, got %v", err)
	}
}

func TestCategorySetOperations(t *testing.T) {
	r := testResolver(t)
	union := r.UnionCategories([]int{3, 1, 1}, []int{2, 1})
	if len(union) != 3 || union[0] != 1 || union[1] != 2 || union[2] != 3 {
		t.Fatalf("union = %v, want [1 2 3]", union)
	}
	inter := r.IntersectCategories([]int{1, 2, 3}, []int{3, 4, 1})
	if len(inter) != 2 || inter[0] != 1 || inter[1] != 3 {
		t.Fatalf("intersect = %v, want [1 3]", inter)
	}
	diff := r.DiffCategories([]int{1, 2, 3}, []int{2})
	if len(diff) != 2 || diff[0] != 1 || diff[1] != 3 {
		t.Fatalf("diff = %v, want [1 3]", diff)
	}
}

func TestCompareEqualAndUnknowns(t *testing.T) {
	r := testResolver(t)
	rel, err := r.Compare("s1-s2", "s1-s2")
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if rel != impl.RelationEqual {
		t.Fatalf("relation = %q, want eq", rel)
	}
	if _, err := r.Compare("s9", "s1"); !errors.Is(err, impl.ErrUnknownLevel) {
		t.Fatalf("unknown level: want ErrUnknownLevel, got %v", err)
	}
}

func TestCompareDominates(t *testing.T) {
	r := testResolver(t)
	rel, err := r.Compare("s0-s3", "s0-s2")
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if rel != impl.RelationDom {
		t.Fatalf("relation = %q, want dom", rel)
	}
	if got := r.Stats().Compares; got != 1 {
		t.Fatalf("compares = %d, want 1", got)
	}
}

func TestCompareDominatedBy(t *testing.T) {
	r := testResolver(t)
	rel, err := r.Compare("s0-s1", "s0-s3")
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if rel != impl.RelationDomBy {
		t.Fatalf("relation = %q, want domby", rel)
	}
}

func TestParseRangeHighOnlyCategories(t *testing.T) {
	r := testResolver(t)
	parsed, err := r.Parse("s0-s2:c5")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.Low != "s0" || parsed.High != "s2" {
		t.Fatalf("levels = %q-%q, want s0-s2", parsed.Low, parsed.High)
	}
	if len(parsed.LowCats) != 0 {
		t.Fatalf("low cats = %v, want empty", parsed.LowCats)
	}
	if len(parsed.HighCats) != 1 || parsed.HighCats[0] != 5 {
		t.Fatalf("high cats = %v, want [5]", parsed.HighCats)
	}
}

func TestCovers(t *testing.T) {
	r := testResolver(t)
	ok, err := r.Covers("s0-s3", "s1-s2")
	if err != nil {
		t.Fatalf("covers: %v", err)
	}
	if !ok {
		t.Fatal("s0-s3 should cover s1-s2")
	}
	ok, err = r.Covers("s2", "s0-s3")
	if err != nil {
		t.Fatalf("covers: %v", err)
	}
	if ok {
		t.Fatal("s2 must not cover s0-s3")
	}
}

func TestAddRuleAndLookup(t *testing.T) {
	r := testResolver(t)
	if err := r.AddRule("init_t", "var_t", "file", "s0-s5"); err != nil {
		t.Fatalf("add rule: %v", err)
	}
	rule, ok := r.Rule("init_t", "var_t", "file")
	if !ok {
		t.Fatal("rule missing")
	}
	if rule.Range != "s0-s5" || rule.Version != 1 {
		t.Fatalf("rule = %+v, want range s0-s5 version 1", rule)
	}
	if _, ok := r.Rule("init_t", "var_t", "dir"); ok {
		t.Fatal("unexpected rule for other class")
	}
	if got := r.Stats().Rules; got != 1 {
		t.Fatalf("stats rules = %d, want 1", got)
	}
}

func TestRuleOverwriteKeepsHistory(t *testing.T) {
	r := testResolver(t)
	if err := r.AddRule("init_t", "var_t", "file", "s0-s2"); err != nil {
		t.Fatalf("add first: %v", err)
	}
	if err := r.AddRule("init_t", "var_t", "file", "s0-s5"); err != nil {
		t.Fatalf("add second: %v", err)
	}
	rule, ok := r.Rule("init_t", "var_t", "file")
	if !ok || rule.Range != "s0-s5" || rule.Version != 2 {
		t.Fatalf("rule = %+v ok=%v, want s0-s5 version 2", rule, ok)
	}
	history := r.RuleHistory("init_t", "var_t", "file")
	if len(history) != 2 {
		t.Fatalf("history = %v, want 2 versions", history)
	}
	if history[0].Range != "s0-s2" || history[0].Version != 1 {
		t.Fatalf("history[0] = %+v", history[0])
	}
	if history[1].Range != "s0-s5" || history[1].Version != 2 {
		t.Fatalf("history[1] = %+v", history[1])
	}
}

func TestAddRuleValidation(t *testing.T) {
	r := testResolver(t)
	if err := r.AddRule("", "var_t", "file", "s0-s5"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty source: want ErrInvalidInput, got %v", err)
	}
	if err := r.AddRule("init_t", "", "file", "s0-s5"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty target: want ErrInvalidInput, got %v", err)
	}
	if err := r.AddRule("init_t", "var_t", "", "s0-s5"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty class: want ErrInvalidInput, got %v", err)
	}
	if err := r.AddRule("init_t", "var_t", "file", "s9"); !errors.Is(err, impl.ErrUnknownLevel) {
		t.Fatalf("bad range: want ErrUnknownLevel, got %v", err)
	}
	if got := len(r.RuleHistory("init_t", "var_t", "file")); got != 0 {
		t.Fatalf("history after rejected rules = %d, want 0", got)
	}
}

func TestResolveHitsWhenRuleCovers(t *testing.T) {
	r := testResolver(t)
	if err := r.AddRule("init_t", "var_t", "file", "s0-s5"); err != nil {
		t.Fatalf("add rule: %v", err)
	}
	rng, ok, err := r.Resolve("init_t", "var_t", "file", "s1", "s2")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if !ok || rng != "s0-s5" {
		t.Fatalf("resolve = %q ok=%v, want s0-s5 true", rng, ok)
	}
	if _, ok, err := r.Resolve("init_t", "var_t", "file", "s2", "s3"); err != nil || !ok {
		t.Fatalf("resolve s2->s3: ok=%v err=%v", ok, err)
	}
	if _, ok, err := r.Resolve("missing_t", "var_t", "file", "s1", "s2"); err != nil || ok {
		t.Fatalf("missing rule: ok=%v err=%v, want false", ok, err)
	}
	if err := r.AddRule("app_t", "var_t", "file", "s1"); err != nil {
		t.Fatalf("add narrow rule: %v", err)
	}
	if _, ok, err := r.Resolve("app_t", "var_t", "file", "s1", "s2"); err != nil || ok {
		t.Fatalf("narrow rule must not cover s2: ok=%v err=%v", ok, err)
	}
	if got := r.Stats().Resolves; got != 4 {
		t.Fatalf("resolves = %d, want 4", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	r := testResolver(t)
	if err := r.AddRule("init_t", "var_t", "file", "s0-s2"); err != nil {
		t.Fatalf("add first: %v", err)
	}
	if err := r.AddRule("init_t", "var_t", "file", "s0-s3"); err != nil {
		t.Fatalf("add second: %v", err)
	}
	if err := r.AddRule("app_t", "var_t", "dir", "s1"); err != nil {
		t.Fatalf("add third: %v", err)
	}
	snap := r.Snapshot()
	if snap.Version != 1 || snap.MaxCats != 8 {
		t.Fatalf("snapshot = %+v", snap)
	}
	restored, err := impl.NewMlsRangeResolver([]string{"s0", "s1", "s2", "s3", "s5"}, 8)
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	rule, ok := restored.Rule("init_t", "var_t", "file")
	if !ok || rule.Range != "s0-s3" || rule.Version != 2 {
		t.Fatalf("restored rule = %+v ok=%v", rule, ok)
	}
	if got := len(restored.RuleHistory("init_t", "var_t", "file")); got != 2 {
		t.Fatalf("restored history = %d, want 2", got)
	}
	rel, err := restored.Compare("s0-s3", "s0-s2")
	if err != nil || rel != impl.RelationDom {
		t.Fatalf("compare after restore = %q err=%v", rel, err)
	}
	if err := restored.Restore(impl.MlsRangeSnapshot{Version: 9}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("bad version: want ErrInvalidInput, got %v", err)
	}
	if got := len(restored.RuleHistory("init_t", "var_t", "file")); got != 2 {
		t.Fatalf("history after failed restore = %d, want 2", got)
	}
}
