package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch55-go-sys-17"
)

func zzResolver(t *testing.T) *impl.MlsRangeResolver {
	t.Helper()
	r, err := impl.NewMlsRangeResolver(
		[]string{"s0", "s1", "s2", "s3", "s5"}, 8)
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}
	return r
}

func zzMustCompare(t *testing.T, r *impl.MlsRangeResolver, a, b, want string) {
	t.Helper()
	got, err := r.Compare(a, b)
	if err != nil {
		t.Fatalf("Compare(%q,%q) unexpected error: %v", a, b, err)
	}
	if got != want {
		t.Fatalf("Compare(%q,%q) = %q, want %q", a, b, got, want)
	}
}

func TestZZConstructorEdgeValidation(t *testing.T) {
	cases := []struct {
		name    string
		levels  []string
		maxCats int
	}{
		{"nil levels", nil, 8},
		{"empty levels", []string{}, 8},
		{"zero max cats", []string{"s0"}, 0},
		{"negative max cats", []string{"s0"}, -3},
		{"duplicate", []string{"s0", "s1", "s1"}, 8},
		{"empty name", []string{"s0", "  ", ""}, 8},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := impl.NewMlsRangeResolver(tc.levels, tc.maxCats); !errors.Is(err, impl.ErrInvalidInput) {
				t.Fatalf("want ErrInvalidInput, got %v", err)
			}
		})
	}

	r := zzResolver(t)
	got := r.Levels()
	if len(got) != 5 || got[4] != "s5" {
		t.Fatalf("Levels = %v", got)
	}
	got[0] = "mutated"
	if again := r.Levels(); again[0] != "s0" {
		t.Fatalf("Levels not a defensive copy: %v", again)
	}
}

func TestZZParseGrammarAndNormalization(t *testing.T) {
	r := zzResolver(t)

	p, err := r.Parse("s1")
	if err != nil {
		t.Fatal(err)
	}
	if p.Low != "s1" || p.High != "s1" || len(p.LowCats) != 0 || len(p.HighCats) != 0 {
		t.Fatalf("single = %+v", p)
	}

	p, err = r.Parse("s0-s2:c0,c1.c3")
	if err != nil {
		t.Fatal(err)
	}
	if p.Low != "s0" || p.High != "s2" ||
		fmt.Sprint(p.LowCats) != "[0 1]" || fmt.Sprint(p.HighCats) != "[3]" {
		t.Fatalf("dot range = %+v", p)
	}

	p, err = r.Parse("s2:c4,c2,c2")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(p.LowCats) != "[2 4]" || fmt.Sprint(p.HighCats) != "[2 4]" {
		t.Fatalf("single cats should mirror both ends sorted dedup: %+v", p)
	}

	p, err = r.Parse("s0-s2:c5,c5")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.LowCats) != 0 || fmt.Sprint(p.HighCats) != "[5]" {
		t.Fatalf("dotless range cats must be high-only dedup: %+v", p)
	}

	p, err = r.Parse("s0-s2:c3,c0,c0.c1,c3,c3")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(p.LowCats) != "[0 3]" || fmt.Sprint(p.HighCats) != "[1 3]" {
		t.Fatalf("segment dedup/sort = %+v", p)
	}
}

func TestZZParseErrorClasses(t *testing.T) {
	r := zzResolver(t)
	cases := []struct {
		label string
		want  error
	}{
		{"", impl.ErrInvalidRange},
		{"s0-", impl.ErrInvalidRange},
		{"-s0", impl.ErrInvalidRange},
		{"s2-s0", impl.ErrInvalidRange},
		{"s0-s1-s2", impl.ErrInvalidRange},
		{"s0:", impl.ErrInvalidRange},
		{"s0-s2:c0.", impl.ErrInvalidRange},
		{"s0-s2:.c1", impl.ErrInvalidRange},
		{"s0-s2:c0,,c1", impl.ErrInvalidRange},
		{"s0-s2:c,1", impl.ErrInvalidRange},
		{"s0-s2:cx", impl.ErrInvalidRange},
		{"s9", impl.ErrUnknownLevel},
		{"s0-s9", impl.ErrUnknownLevel},
		{"s9-s0", impl.ErrUnknownLevel},
		{"s0:c8", impl.ErrUnknownCategory},
		{"s0-s2:c0,c9", impl.ErrUnknownCategory},
		{"s5:c7", nil},
	}
	for _, tc := range cases {
		_, err := r.Parse(tc.label)
		if tc.want == nil {
			if err != nil {
				t.Fatalf("Parse(%q) unexpected error %v", tc.label, err)
			}
			continue
		}
		if !errors.Is(err, tc.want) {
			t.Fatalf("Parse(%q) err = %v, want %v", tc.label, err, tc.want)
		}
	}
}

func TestZZCategorySetOperationsDedupSorted(t *testing.T) {
	r := zzResolver(t)
	if got := r.UnionCategories(nil, nil); len(got) != 0 {
		t.Fatalf("union nil = %v", got)
	}
	if got := r.UnionCategories([]int{9, 1, 1}, []int{2, 9, 0}); fmt.Sprint(got) != "[0 1 2 9]" {
		t.Fatalf("union = %v", got)
	}
	if got := r.IntersectCategories([]int{1, 1, 2, 3}, []int{3, 2, 2}); fmt.Sprint(got) != "[2 3]" {
		t.Fatalf("intersect = %v", got)
	}
	if got := r.DiffCategories([]int{1, 1, 2, 3}, []int{2}); fmt.Sprint(got) != "[1 3]" {
		t.Fatalf("diff = %v", got)
	}
	if got := r.DiffCategories([]int{4, 5}, []int{1, 2}); fmt.Sprint(got) != "[4 5]" {
		t.Fatalf("diff disjoint = %v", got)
	}
}

func TestZZCompareDecisionMatrix(t *testing.T) {
	r := zzResolver(t)
	// 级别端点交叉是本次迁移的核心缺陷场景。
	zzMustCompare(t, r, "s1-s2", "s0-s3", impl.RelationIncomp)
	zzMustCompare(t, r, "s0-s3", "s1-s2", impl.RelationIncomp)
	zzMustCompare(t, r, "s0-s5", "s1-s3", impl.RelationIncomp)
	zzMustCompare(t, r, "s1-s3", "s0-s5", impl.RelationIncomp)

	// 两端同步平移属于支配关系，不是交叉。
	zzMustCompare(t, r, "s0-s2", "s1-s3", impl.RelationDomBy)
	zzMustCompare(t, r, "s1-s3", "s0-s2", impl.RelationDom)

	// 端点同向不低于/不高于。
	zzMustCompare(t, r, "s0-s3", "s0-s2", impl.RelationDom)
	zzMustCompare(t, r, "s0-s5", "s0-s3", impl.RelationDom)
	zzMustCompare(t, r, "s0-s2", "s0-s2", impl.RelationEqual)
	zzMustCompare(t, r, "s0-s1", "s0-s3", impl.RelationDomBy)
	zzMustCompare(t, r, "s0-s3", "s0-s5", impl.RelationDomBy)
	zzMustCompare(t, r, "s2", "s2", impl.RelationEqual)
	zzMustCompare(t, r, "s2", "s1-s2", impl.RelationDom)
	zzMustCompare(t, r, "s1-s2", "s2", impl.RelationDomBy)

	// 两端级别相同：类别集合决定 dom/domby/eq/incomp。
	zzMustCompare(t, r, "s0-s2:c0,c1.c3", "s0-s2:c0,c1.c3", impl.RelationEqual)
	zzMustCompare(t, r, "s0-s2:c0,c1.c3", "s0-s2:c0.c3", impl.RelationDom)
	zzMustCompare(t, r, "s0-s2:c0.c3", "s0-s2:c0,c1.c3", impl.RelationDomBy)
	zzMustCompare(t, r, "s0-s2:c0", "s0-s2:c1", impl.RelationIncomp)
	zzMustCompare(t, r, "s1:c2,c4", "s1:c2", impl.RelationDom)
	zzMustCompare(t, r, "s1:c2", "s1:c2,c4", impl.RelationDomBy)
	zzMustCompare(t, r, "s0-s1:c0,c1.c0,c1", "s0-s1:c1,c2.c1,c2", impl.RelationIncomp)
	zzMustCompare(t, r, "s0-s2:c0,c1.c3", "s0-s2:c0.c4", impl.RelationIncomp)
	// 类别只在两端级别都相同时介入；端点级别不同时忽略类别。
	zzMustCompare(t, r, "s0-s2:c7", "s0-s3:c0", impl.RelationDomBy)

	if _, err := r.Compare("s9", "s0"); !errors.Is(err, impl.ErrUnknownLevel) {
		t.Fatalf("unknown level err = %v", err)
	}
	if _, err := r.Compare("s0", "s0:c8"); !errors.Is(err, impl.ErrUnknownCategory) {
		t.Fatalf("unknown cat err = %v", err)
	}
	if stats := r.Stats(); stats.Compares != 25 {
		t.Fatalf("Compares = %d, want 25 (every Compare invocation counts)", stats.Compares)
	}
}

func TestZZCoversLevelOnly(t *testing.T) {
	r := zzResolver(t)
	cases := []struct {
		outer, inner string
		want         bool
	}{
		{"s0-s3", "s1-s2", true},
		{"s0-s5", "s0-s5", true},
		{"s2", "s2", true},
		{"s2", "s0-s3", false},
		{"s0-s2", "s1-s3", false},
		{"s0-s3", "s1-s5", false},
		// 类别不参与包含判定。
		{"s0-s2:c0.c1", "s1:c5", true},
	}
	for _, tc := range cases {
		got, err := r.Covers(tc.outer, tc.inner)
		if err != nil {
			t.Fatalf("Covers(%q,%q): %v", tc.outer, tc.inner, err)
		}
		if got != tc.want {
			t.Fatalf("Covers(%q,%q) = %v want %v", tc.outer, tc.inner, got, tc.want)
		}
	}
	if _, err := r.Covers("s9", "s0"); !errors.Is(err, impl.ErrUnknownLevel) {
		t.Fatalf("covers unknown: %v", err)
	}
}

func TestZZRuleLifecycleAndStatsKeys(t *testing.T) {
	r := zzResolver(t)
	if err := r.AddRule("", "t", "c", "s0"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatal(err)
	}
	if err := r.AddRule("s", "", "c", "s0"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatal(err)
	}
	if err := r.AddRule("s", "t", "", "s0"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatal(err)
	}
	if err := r.AddRule("s", "t", "c", "s9"); !errors.Is(err, impl.ErrUnknownLevel) {
		t.Fatal(err)
	}
	if h := r.RuleHistory("s", "t", "c"); len(h) != 0 {
		t.Fatalf("rejected rules must not be recorded: %v", h)
	}

	mustAdd := func(key [3]string, rng string, version int) {
		t.Helper()
		if err := r.AddRule(key[0], key[1], key[2], rng); err != nil {
			t.Fatalf("AddRule %v %s: %v", key, rng, err)
		}
		rule, ok := r.Rule(key[0], key[1], key[2])
		if !ok || rule.Version != version || rule.Range != rng {
			t.Fatalf("Rule = %+v ok=%v want version %d range %s", rule, ok, version, rng)
		}
	}

	mustAdd([3]string{"init_t", "var_t", "file"}, "s0-s2", 1)
	mustAdd([3]string{"init_t", "var_t", "file"}, "s0-s5", 2)
	mustAdd([3]string{"app_t", "var_t", "dir"}, "s1", 1)

	history := r.RuleHistory("init_t", "var_t", "file")
	if len(history) != 2 || history[0].Range != "s0-s2" || history[1].Range != "s0-s5" {
		t.Fatalf("history = %+v", history)
	}
	history[0].Range = "mutated"
	if again := r.RuleHistory("init_t", "var_t", "file"); again[0].Range != "s0-s2" {
		t.Fatalf("history slice not defensive copy: %+v", again)
	}
	if _, ok := r.Rule("nope", "var_t", "file"); ok {
		t.Fatal("missing rule should be ok=false")
	}
	if stats := r.Stats(); stats.Rules != 2 || stats.Levels != 5 || stats.MaxCats != 8 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestZZResolveCoverageMatrix(t *testing.T) {
	r := zzResolver(t)
	if err := r.AddRule("login_t", "session_t", "file", "s0-s5"); err != nil {
		t.Fatal(err)
	}
	if err := r.AddRule("app_t", "session_t", "file", "s1"); err != nil {
		t.Fatal(err)
	}

	type row struct {
		key              [3]string
		process, request string
		wantRange        string
		wantHit          bool
		wantErr          error
	}
	rows := []row{
		{[3]string{"login_t", "session_t", "file"}, "s1", "s2", "s0-s5", true, nil},
		{[3]string{"login_t", "session_t", "file"}, "s1-s2", "s0-s3", "s0-s5", true, nil},
		{[3]string{"login_t", "session_t", "file"}, "s2", "s3", "s0-s5", true, nil},
		{[3]string{"app_t", "session_t", "file"}, "s1", "s2", "s1", false, nil},
		{[3]string{"app_t", "session_t", "file"}, "s1-s2", "s0-s3", "s1", false, nil},
		{[3]string{"ghost_t", "session_t", "file"}, "s1", "s2", "", false, nil},
		{[3]string{"login_t", "session_t", "file"}, "s9", "s2", "", false, impl.ErrUnknownLevel},
		{[3]string{"login_t", "session_t", "file"}, "s1", "s0:c8", "", false, impl.ErrUnknownCategory},
	}
	for _, tc := range rows {
		rng, hit, err := r.Resolve(tc.key[0], tc.key[1], tc.key[2], tc.process, tc.request)
		if tc.wantErr != nil {
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Resolve %+v err=%v want %v", tc, err, tc.wantErr)
			}
			continue
		}
		if err != nil {
			t.Fatalf("Resolve %+v unexpected err %v", tc, err)
		}
		if rng != tc.wantRange || hit != tc.wantHit {
			t.Fatalf("Resolve %s/%s => (%q,%v), want (%q,%v)",
				tc.process, tc.request, rng, hit, tc.wantRange, tc.wantHit)
		}
	}
	if stats := r.Stats(); stats.Resolves != 8 {
		t.Fatalf("Resolves = %d want 8 (calls incl. error calls)", stats.Resolves)
	}
}

func TestZZSnapshotJSONCrossProcessRoundTrip(t *testing.T) {
	r := zzResolver(t)
	if err := r.AddRule("init_t", "var_t", "file", "s0-s2"); err != nil {
		t.Fatal(err)
	}
	if err := r.AddRule("init_t", "var_t", "file", "s0-s5"); err != nil {
		t.Fatal(err)
	}
	if err := r.AddRule("login_t", "session_t", "file", "s0-s2:c0,c1.c3"); err != nil {
		t.Fatal(err)
	}

	beforeCompare, err := r.Compare("s1-s2", "s0-s3")
	if err != nil {
		t.Fatal(err)
	}
	beforeResolve, beforeHit, err := r.Resolve("init_t", "var_t", "file", "s1-s2", "s0-s3")
	if err != nil {
		t.Fatal(err)
	}

	// 模拟跨进程：快照 JSON 序列化到字节再反序列化进新结构。
	data, err := json.Marshal(r.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	var wire impl.MlsRangeSnapshot
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Version != 1 || len(wire.Rules) != 3 {
		t.Fatalf("wire snapshot = %+v rules=%d", wire, len(wire.Rules))
	}

	restored, err := impl.NewMlsRangeResolver(wire.Levels, wire.MaxCats)
	if err != nil {
		t.Fatal(err)
	}
	if err := restored.Restore(wire); err != nil {
		t.Fatalf("restore from json: %v", err)
	}

	afterCompare, err := restored.Compare("s1-s2", "s0-s3")
	if err != nil {
		t.Fatal(err)
	}
	if afterCompare != beforeCompare || afterCompare != impl.RelationIncomp {
		t.Fatalf("compare drift: before=%q after=%q", beforeCompare, afterCompare)
	}
	afterResolve, afterHit, err := restored.Resolve("init_t", "var_t", "file", "s1-s2", "s0-s3")
	if err != nil {
		t.Fatal(err)
	}
	if afterResolve != beforeResolve || afterHit != beforeHit || !afterHit {
		t.Fatalf("resolve drift: before=(%q,%v) after=(%q,%v)",
			beforeResolve, beforeHit, afterResolve, afterHit)
	}
	hist := restored.RuleHistory("init_t", "var_t", "file")
	if len(hist) != 2 || hist[1].Version != 2 || hist[1].Range != "s0-s5" {
		t.Fatalf("restored history = %+v", hist)
	}
	loginRule, ok := restored.Rule("login_t", "session_t", "file")
	if !ok || loginRule.Range != "s0-s2:c0,c1.c3" || loginRule.Version != 1 {
		t.Fatalf("restored login rule = %+v ok=%v", loginRule, ok)
	}
}

func TestZZRestoreValidationIsAtomic(t *testing.T) {
	r := zzResolver(t)
	if err := r.AddRule("init_t", "var_t", "file", "s0-s2"); err != nil {
		t.Fatal(err)
	}
	good := r.Snapshot()

	// 错误版本：拒绝且状态不变。
	if err := r.Restore(impl.MlsRangeSnapshot{Version: 9}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("bad version err = %v", err)
	}
	if rule, ok := r.Rule("init_t", "var_t", "file"); !ok || rule.Range != "s0-s2" {
		t.Fatalf("state changed after bad version restore: %+v ok=%v", rule, ok)
	}

	// 非法级别表：拒绝且状态不变。
	badLevels := good
	badLevels.Levels = []string{"s0", "s0"}
	if !errors.Is(r.Restore(badLevels), impl.ErrInvalidInput) {
		t.Fatal("duplicate levels snapshot should be rejected")
	}

	// 规则区间越界类别：按解析错误拒绝且状态不变。
	badRule := good
	badRule.Rules = append([]impl.TransitionRule(nil), good.Rules...)
	badRule.Rules[0].Range = "s0:c9"
	if !errors.Is(r.Restore(badRule), impl.ErrUnknownCategory) {
		t.Fatalf("bad rule range restore err = %v", r.Restore(badRule))
	}
	if hist := r.RuleHistory("init_t", "var_t", "file"); len(hist) != 1 || hist[0].Range != "s0-s2" {
		t.Fatalf("state changed after failed restore: %+v", hist)
	}

	// 规则键字段为空：ErrInvalidInput。
	emptyKey := good
	emptyKey.Rules = []impl.TransitionRule{{SourceType: "", TargetType: "t", Class: "c", Range: "s0", Version: 1}}
	if !errors.Is(r.Restore(emptyKey), impl.ErrInvalidInput) {
		t.Fatal("empty key snapshot should be rejected")
	}

	// 合法快照可以整体替换级别表与规则。
	custom := impl.MlsRangeSnapshot{
		Version: 1,
		Levels:  []string{"l0", "l1", "l2"},
		MaxCats: 4,
		Rules: []impl.TransitionRule{
			{SourceType: "a", TargetType: "b", Class: "f", Range: "l0-l2:c0.c3", Version: 1},
		},
	}
	if err := r.Restore(custom); err != nil {
		t.Fatalf("restore custom: %v", err)
	}
	if got := r.Levels(); fmt.Sprint(got) != "[l0 l1 l2]" {
		t.Fatalf("levels after restore = %v", got)
	}
	if rel, err := r.Compare("l0-l2:c0.c3", "l0-l2:c0.c3"); err != nil || rel != impl.RelationEqual {
		t.Fatalf("compare on restored table = %q %v", rel, err)
	}
	if _, err := r.Parse("s0"); !errors.Is(err, impl.ErrUnknownLevel) {
		t.Fatalf("old level should be gone after table swap, got %v", err)
	}
	if _, ok, err := r.Resolve("a", "b", "f", "l1", "l2"); err != nil || !ok {
		t.Fatalf("resolve on restored rules: ok=%v err=%v", ok, err)
	}
}

func TestZZConcurrentAccess(t *testing.T) {
	r := zzResolver(t)
	if err := r.AddRule("k", "t", "c", "s0-s5"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				_, _ = r.Parse("s0-s3:c0,c1.c3")
				_, _ = r.Compare("s1-s2", "s0-s3")
				_, _ = r.Covers("s0-s5", "s1-s2")
				_ = r.Levels()
				_ = r.Stats()
				_ = r.Snapshot()
				_, _, _ = r.Resolve("k", "t", "c", "s1", "s2")
				_ = r.UnionCategories([]int{1, 2}, []int{2, 3})
				if i%10 == 0 {
					top := []int{2, 3, 5}[i%3]
					_ = r.AddRule(fmt.Sprintf("src%d", g%4), "t", "c", fmt.Sprintf("s0-s%d", top))
				}
				_, _ = r.Rule("k", "t", "c")
				_ = r.RuleHistory("k", "t", "c")
			}
		}(g)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			snap := r.Snapshot()
			if err := r.Restore(snap); err != nil {
				t.Errorf("concurrent restore: %v", err)
				return
			}
		}
	}()
	wg.Wait()
	snap := r.Snapshot()
	if err := r.Restore(snap); err != nil {
		t.Fatalf("restore after concurrency: %v", err)
	}
}
