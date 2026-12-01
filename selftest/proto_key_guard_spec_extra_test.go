// Package selftest 包含针对 README 中 11 条行为与硬约束的额外自查测试，
// 与交付的 tests/ 验收套件相互独立，避免与评分方注入的测试同包命名冲突。
package selftest

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch55-go-vuln-11"
)

const fullWidthProtoKey = "\uff3f\uff3fproto\uff3f\uff3f" // ＿＿proto＿＿

func cloneAnyForTest(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = cloneAnyForTest(item)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = cloneAnyForTest(item)
		}
		return out
	default:
		return value
	}
}

func assertNoProtectedKeyForTest(t *testing.T, value any) {
	t.Helper()
	switch typed := value.(type) {
	case map[string]any:
		for key, item := range typed {
			folded := impl.NewGuard(impl.GuardConfig{}).Fold(key)
			if folded == "__proto__" || folded == "constructor" || folded == "prototype" {
				t.Fatalf("protected key %q (folded %q) leaked into target", key, folded)
			}
			assertNoProtectedKeyForTest(t, item)
		}
	case []any:
		for _, item := range typed {
			assertNoProtectedKeyForTest(t, item)
		}
	}
}

func TestUID7137_FoldFullWidthObfuscation(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	cases := []struct {
		raw  string
		want string
	}{
		{fullWidthProtoKey, "__proto__"},
		{"\uff3f\uff3f\uff50\uff52\uff4f\uff54\uff4f\uff3f\uff3f", "__proto__"},               // ＿＿ｐｒｏｔｏ＿＿
		{"\uff30\uff52\uff4f\uff54\uff4f\uff54\uff59\uff50\uff45", "prototype"},               // ｐｒｏｔｏｔｙｐｅ（全角小写）
		{"\uff30\uff32\uff2f\uff34\uff2f\uff34\uff39\uff30\uff25", "prototype"},               // ＰＲＯＴＯＴＹＰＥ（全角大写）
		{"\uff23\uff2f\uff2e\uff33\uff34\uff32\uff35\uff23\uff34\uff2f\uff32", "constructor"}, // ＣＯＮＳＴＲＵＣＴＯＲ（全角大写）
		{"\uff23\uff2f\uff4e\uff33\uff54\uff52\uff55\uff43\uff54\uff4f\uff52", "constructor"}, // 全角大小写混用
		{"\u3000__proto__\u3000", "__proto__"},
		{"\uff21\uff44\uff4d\uff49\uff4e", "admin"}, // Ａｄｍｉｎ
		{"  Mixed Case  ", "mixed case"},
	}
	for _, tc := range cases {
		if got := g.Fold(tc.raw); got != tc.want {
			t.Errorf("Fold(%q) = %q, want %q", tc.raw, got, tc.want)
		}
		if !g.Protected(tc.raw) && tc.want != "admin" && tc.want != "mixed case" {
			t.Errorf("Protected(%q) = false after fold %q", tc.raw, tc.want)
		}
	}
}

func TestUID7137_MergeRejectsFullWidthProtoWithPath(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	dst := map[string]any{
		"service": "order-api",
		"nested":  map[string]any{"keep": true, "count": 7},
		"list":    []any{1, 2},
	}
	before := cloneAnyForTest(dst)
	src := map[string]any{
		"service":         "order-canary",
		"benign":          map[string]any{"x": 1},
		fullWidthProtoKey: map[string]any{"polluted": true},
	}
	err := g.Merge(dst, src)
	if !errors.Is(err, impl.ErrProtectedKey) {
		t.Fatalf("want ErrProtectedKey, got %v", err)
	}
	conflict, ok := g.LastConflict()
	if !ok {
		t.Fatal("LastConflict ok = false")
	}
	if conflict.Path != fullWidthProtoKey {
		t.Fatalf("conflict.Path = %q, want raw full-width key %q", conflict.Path, fullWidthProtoKey)
	}
	if conflict.Key != fullWidthProtoKey {
		t.Fatalf("conflict.Key = %q, want %q", conflict.Key, fullWidthProtoKey)
	}
	if !reflect.DeepEqual(dst, before) {
		t.Fatalf("target changed after rejected merge:\nbefore=%#v\nafter =%#v", before, dst)
	}
	if stats := g.Stats(); stats.Blocked != 1 || stats.Merges != 0 {
		t.Fatalf("stats = %+v, want Blocked=1 Merges=0", stats)
	}
	assertNoProtectedKeyForTest(t, dst)
}

func TestUID7137_MergeRejectsProtectedInsideArray(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})

	srcFirst := map[string]any{"items": []any{
		map[string]any{"name": "gray-svc", "port": 8080},
	}}
	srcFirst["items"].([]any)[0].(map[string]any)["__proto__"] = map[string]any{"polluted": true}
	paths := g.Paths(srcFirst)
	wantPaths := []string{
		"items",
		"items[0]",
		"items[0].__proto__",
		"items[0].__proto__.polluted",
		"items[0].name",
		"items[0].port",
	}
	if !reflect.DeepEqual(paths, wantPaths) {
		t.Fatalf("paths = %v\nwant %v", paths, wantPaths)
	}
	dst := map[string]any{"items": []any{map[string]any{"name": "old"}}}
	before := cloneAnyForTest(dst)
	if err := g.Merge(dst, srcFirst); !errors.Is(err, impl.ErrProtectedKey) {
		t.Fatalf("array-element proto: want ErrProtectedKey, got %v", err)
	}
	if conflict, ok := g.LastConflict(); !ok || conflict.Path != "items[0].__proto__" {
		t.Fatalf("conflict = %+v ok=%v, want items[0].__proto__", conflict, ok)
	}
	if !reflect.DeepEqual(dst, before) {
		t.Fatalf("dst changed: before=%#v after=%#v", before, dst)
	}

	// 数组第二个元素里的 constructor 同样必须命中且路径带下标。
	srcSecond := map[string]any{"rows": []any{
		"raw",
		map[string]any{"constructor": 1},
	}}
	if err := g.Merge(map[string]any{}, srcSecond); !errors.Is(err, impl.ErrProtectedKey) {
		t.Fatalf("rows[1].constructor: want ErrProtectedKey, got %v", err)
	}
	if conflict, ok := g.LastConflict(); !ok || conflict.Path != "rows[1].constructor" {
		t.Fatalf("conflict = %+v ok=%v, want rows[1].constructor", conflict, ok)
	}
}

func TestUID7137_FailedMergePreservesNestedIdentity(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	nested := map[string]any{"keep": "me", "count": 3}
	arr := []any{map[string]any{"id": 1}}
	dst := map[string]any{"nested": nested, "arr": arr, "scalar": "v"}
	nestedPtr := reflect.ValueOf(dst["nested"]).Pointer()
	arrPtr := reflect.ValueOf(dst["arr"]).Pointer()

	src := map[string]any{
		"scalar":    "overwritten",
		"nested":    map[string]any{"count": 99, "new": true},
		"arr":       []any{9, 9},
		"prototype": map[string]any{"x": 1},
	}
	if err := g.Merge(dst, src); !errors.Is(err, impl.ErrProtectedKey) {
		t.Fatalf("want ErrProtectedKey, got %v", err)
	}
	if reflect.ValueOf(dst["nested"]).Pointer() != nestedPtr {
		t.Fatal("existing nested map was replaced/corrupted on failed merge")
	}
	if reflect.ValueOf(dst["arr"]).Pointer() != arrPtr {
		t.Fatal("existing array was replaced on failed merge")
	}
	if !reflect.DeepEqual(dst["nested"], map[string]any{"keep": "me", "count": 3}) {
		t.Fatalf("nested mutated: %#v", dst["nested"])
	}
	if !reflect.DeepEqual(dst["arr"], []any{map[string]any{"id": 1}}) {
		t.Fatalf("array mutated: %#v", dst["arr"])
	}
	if dst["scalar"] != "v" {
		t.Fatalf("scalar mutated: %v", dst["scalar"])
	}
}

func TestUID7137_SetProtectedAtomicAndIdempotent(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{Extra: []string{"", "   ", "\u3000", "  _Extra  "}})
	if !g.Protected("_Extra") {
		t.Fatal("folded+trimmed Extra key _Extra must be protected")
	}
	if g.Protected("extra") {
		t.Fatal("bare extra must not match _Extra")
	}

	if err := g.SetProtected("dup_key", "DUP_KEY"); err != nil {
		t.Fatalf("duplicate registration should be idempotent: %v", err)
	}
	if !g.Protected("dup_key") || !g.Protected("DUP_KEY") {
		t.Fatal("dup_key must be protected in folded form")
	}

	err := g.SetProtected("will_add", "", "will_also_add")
	if !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty key in batch: want ErrInvalidInput, got %v", err)
	}
	if g.Protected("will_add") || g.Protected("will_also_add") {
		t.Fatal("SetProtected must be atomic: no keys may be appended after an empty entry")
	}
	if err := g.SetProtected("\u3000"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("full-width-space-only key: want ErrInvalidInput, got %v", err)
	}
}

func TestUID7137_SnapshotCountsAndJSONRestart(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	dst := map[string]any{"a": 1, "b": map[string]any{"c": 2}}
	if err := g.Merge(dst, map[string]any{"a": 2}); err != nil {
		t.Fatal(err)
	}
	if err := g.Merge(dst, map[string]any{"b": map[string]any{"d": 3}}); err != nil {
		t.Fatal(err)
	}
	if err := g.Merge(dst, map[string]any{"__proto__": 1}); !errors.Is(err, impl.ErrProtectedKey) {
		t.Fatalf("block setup: %v", err)
	}
	snap, err := g.Snapshot(dst)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 || snap.Merges != 2 || snap.Conflicts != 1 {
		t.Fatalf("snapshot meta = %+v", snap)
	}
	if snap.Data["a"] != 2 {
		t.Fatalf("snapshot data = %#v", snap.Data)
	}

	// 深拷贝隔离：改动目标不影响快照。
	dst["a"] = 99
	dst["b"].(map[string]any)["c"] = 42
	if snap.Data["a"] != 2 || snap.Data["b"].(map[string]any)["c"] != 2 {
		t.Fatal("snapshot Data is not a deep copy")
	}

	if err := g.Restore(dst, snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	want := map[string]any{"a": 2, "b": map[string]any{"c": 2, "d": 3}}
	if !reflect.DeepEqual(dst, want) {
		t.Fatalf("restored dst = %#v, want %#v", dst, want)
	}
	if stats := g.Stats(); stats.Merges != 2 || stats.Blocked != 1 {
		t.Fatalf("counts not restored: %+v", stats)
	}

	// 跨重启：快照经 JSON 持久化后由全新看守恢复到全新目标。
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	var loaded impl.MergeState
	if err := json.Unmarshal(raw, &loaded); err != nil {
		t.Fatal(err)
	}
	g2 := impl.NewGuard(impl.GuardConfig{Extra: []string{"_class"}})
	dst2 := map[string]any{}
	if err := g2.Restore(dst2, loaded); err != nil {
		t.Fatalf("cross-restart restore: %v", err)
	}
	left, _ := json.Marshal(dst2)
	right, _ := json.Marshal(want)
	if string(left) != string(right) {
		t.Fatalf("cross-restart data = %s, want %s", left, right)
	}
	if stats := g2.Stats(); stats.Merges != 2 || stats.Blocked != 1 {
		t.Fatalf("cross-restart counts = %+v", stats)
	}
	if !g2.Protected("_class") {
		t.Fatal("new guard keeps its own Extra protected set after restore")
	}

	if err := g.Restore(nil, snap); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("Restore nil dst: want ErrInvalidInput, got %v", err)
	}
	if err := g.Restore(dst, impl.MergeState{Version: 2}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("Restore bad version: want ErrInvalidInput, got %v", err)
	}
	if _, err := g.Snapshot(nil); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("Snapshot nil dst: want ErrInvalidInput, got %v", err)
	}
}

func TestUID7137_PathsDeepOrdering(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	src := map[string]any{
		"z": []any{map[string]any{"b": 1, "a": 2}},
		"a": map[string]any{"y": 1, "x": 2},
		"m": "s",
	}
	want := []string{
		"a", "a.x", "a.y",
		"m",
		"z", "z[0]", "z[0].a", "z[0].b",
	}
	if got := g.Paths(src); !reflect.DeepEqual(got, want) {
		t.Fatalf("paths = %v\nwant %v", got, want)
	}
	if g.Stats().Paths != len(want) {
		t.Fatalf("Stats.Paths = %d, want %d (direct Paths expansion)", g.Stats().Paths, len(want))
	}
}

func TestUID7137_MergeCopiesInsertedContainers(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	srcNested := map[string]any{"d": 3}
	srcArr := []any{1, 2}
	dst := map[string]any{}
	src := map[string]any{"b": srcNested, "list": srcArr}
	if err := g.Merge(dst, src); err != nil {
		t.Fatal(err)
	}
	srcNested["d"] = 999
	srcArr[0] = 999
	if dst["b"].(map[string]any)["d"] != 3 {
		t.Fatal("dst nested map aliases source map")
	}
	if dst["list"].([]any)[0] != 1 {
		t.Fatal("dst array aliases source slice")
	}
}

func TestUID7137_ConcurrentMergesSameTarget(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	dst := map[string]any{"counter": 0, "nested": map[string]any{"keep": "v"}}

	const workers = 24
	const iterations = 50
	var wg sync.WaitGroup
	var attempts int64
	var mu sync.Mutex

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				kind := (worker + i) % 4
				var src map[string]any
				switch kind {
				case 0:
					src = map[string]any{"counter": i, "nested": map[string]any{"tick": i}}
				case 1:
					src = map[string]any{"__proto__": map[string]any{"polluted": true}}
				case 2:
					src = map[string]any{fullWidthProtoKey: map[string]any{"p": 1}}
				case 3:
					src = map[string]any{"items": []any{
						map[string]any{"name": "ok"},
						map[string]any{"constructor": map[string]any{"x": 1}},
					}}
				}
				err := g.Merge(dst, src)
				mu.Lock()
				attempts++
				mu.Unlock()
				if kind == 0 {
					if err != nil {
						t.Errorf("valid merge failed: %v", err)
						return
					}
				} else if !errors.Is(err, impl.ErrProtectedKey) {
					t.Errorf("poisoned merge kind %d got err %v", kind, err)
					return
				}
				_ = g.Stats()
				_, _ = g.LastConflict()
				_ = g.Protected("constructor")
				_ = g.Paths(src)
			}
		}(w)
	}

	// 并发运行期追加保护键，与合并共用同一把锁。
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			_ = g.SetProtected(fmt.Sprintf("extra_%d", i))
		}
	}()

	wg.Wait()

	stats := g.Stats()
	if stats.Merges+stats.Blocked != int(attempts) {
		t.Fatalf("accounting mismatch: merges=%d blocked=%d attempts=%d", stats.Merges, stats.Blocked, attempts)
	}
	assertNoProtectedKeyForTest(t, dst)
	nested := dst["nested"].(map[string]any)
	if nested["keep"] != "v" {
		t.Fatalf("pre-existing nested key lost: %#v", nested)
	}
}

func TestUID7137_LastConflictFalseInitially(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	if conflict, ok := g.LastConflict(); ok || conflict != (impl.Conflict{}) {
		t.Fatalf("fresh guard LastConflict = %+v, %v", conflict, ok)
	}
	if stats := g.Stats(); stats != (impl.GuardStats{}) {
		t.Fatalf("fresh stats = %+v, want zero", stats)
	}
}
