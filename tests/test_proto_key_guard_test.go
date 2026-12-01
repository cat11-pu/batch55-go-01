package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-vuln-11"
)

func TestDefaultProtected(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	for _, key := range []string{"__proto__", "constructor", "prototype"} {
		if !g.Protected(key) {
			t.Fatalf("%q should be protected", key)
		}
	}
	if g.Protected("name") {
		t.Fatal("name should not be protected")
	}
}

func TestExtraProtected(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{Extra: []string{"_class"}})
	if !g.Protected("_class") {
		t.Fatal("_class should be protected")
	}
	if g.Protected("class") {
		t.Fatal("class should not be protected")
	}
}

func TestFoldNormalizesCase(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	if got := g.Fold("USERNAME"); got != "username" {
		t.Fatalf("fold = %q, want username", got)
	}
	if got := g.Fold("  Role "); got != "role" {
		t.Fatalf("fold with spaces = %q, want role", got)
	}
}

func TestPathsFlatAndNested(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	src := map[string]any{"b": map[string]any{"c": 2}, "a": 1}
	got := g.Paths(src)
	want := []string{"a", "b", "b.c"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("paths = %v, want %v", got, want)
	}
}

func TestPathsArrayElements(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	src := map[string]any{"items": []any{map[string]any{"name": "x"}, "raw"}}
	got := g.Paths(src)
	want := []string{"items", "items[0]", "items[0].name", "items[1]"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("paths = %v, want %v", got, want)
	}
}

func TestMergeOverwritesScalar(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	dst := map[string]any{"a": 1}
	if err := g.Merge(dst, map[string]any{"a": 2}); err != nil {
		t.Fatalf("merge: %v", err)
	}
	if dst["a"] != 2 {
		t.Fatalf("a = %v, want 2", dst["a"])
	}
	stats := g.Stats()
	if stats.Merges != 1 || stats.Paths != 1 || stats.Blocked != 0 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestMergeNestedMaps(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	dst := map[string]any{"b": map[string]any{"c": 2}}
	if err := g.Merge(dst, map[string]any{"b": map[string]any{"d": 3}}); err != nil {
		t.Fatalf("merge: %v", err)
	}
	nested, ok := dst["b"].(map[string]any)
	if !ok {
		t.Fatalf("b = %T, want map", dst["b"])
	}
	if nested["c"] != 2 || nested["d"] != 3 {
		t.Fatalf("nested = %v", nested)
	}
}

func TestMergeReplacesArray(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	dst := map[string]any{"list": []any{1, 2}}
	if err := g.Merge(dst, map[string]any{"list": []any{3}}); err != nil {
		t.Fatalf("merge: %v", err)
	}
	list, ok := dst["list"].([]any)
	if !ok || len(list) != 1 || list[0] != 3 {
		t.Fatalf("list = %v", dst["list"])
	}
}

func TestMergeRejectsTopLevelProtected(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	dst := map[string]any{"a": 1}
	err := g.Merge(dst, map[string]any{"__proto__": map[string]any{"polluted": true}})
	if !errors.Is(err, impl.ErrProtectedKey) {
		t.Fatalf("want ErrProtectedKey, got %v", err)
	}
	conflict, ok := g.LastConflict()
	if !ok || conflict.Path != "__proto__" {
		t.Fatalf("conflict = %+v ok=%v", conflict, ok)
	}
	if got := g.Stats().Blocked; got != 1 {
		t.Fatalf("blocked = %d, want 1", got)
	}
}

func TestMergeRejectsConstructor(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	dst := map[string]any{"a": 1}
	err := g.Merge(dst, map[string]any{"constructor": map[string]any{"x": 1}})
	if !errors.Is(err, impl.ErrProtectedKey) {
		t.Fatalf("want ErrProtectedKey, got %v", err)
	}
}

func TestMergeIdempotent(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	dst := map[string]any{"a": 1, "b": map[string]any{"c": 2}}
	src := map[string]any{"a": 9, "b": map[string]any{"d": 3}}
	if err := g.Merge(dst, src); err != nil {
		t.Fatalf("first merge: %v", err)
	}
	once := map[string]any{"a": 9, "b": map[string]any{"c": 2, "d": 3}}
	if err := g.Merge(dst, src); err != nil {
		t.Fatalf("second merge: %v", err)
	}
	if !reflect.DeepEqual(dst, once) {
		t.Fatalf("dst = %v, want %v", dst, once)
	}
}

func TestMergeRejectsNilMaps(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	if err := g.Merge(nil, map[string]any{"a": 1}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("nil dst: want ErrInvalidInput, got %v", err)
	}
	if err := g.Merge(map[string]any{}, nil); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("nil src: want ErrInvalidInput, got %v", err)
	}
}

func TestSetProtected(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	if err := g.SetProtected("__defineGetter__"); err != nil {
		t.Fatalf("set protected: %v", err)
	}
	if !g.Protected("__defineGetter__") {
		t.Fatal("__defineGetter__ should be protected")
	}
	if err := g.SetProtected(""); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty key: want ErrInvalidInput, got %v", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	dst := map[string]any{"a": 1, "b": map[string]any{"c": 2}}
	snap, err := g.Snapshot(dst)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("version = %d, want 1", snap.Version)
	}
	dst["a"] = 99
	dst["b"].(map[string]any)["c"] = 42
	if err := g.Restore(dst, snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	want := map[string]any{"a": 1, "b": map[string]any{"c": 2}}
	if !reflect.DeepEqual(dst, want) {
		t.Fatalf("dst after restore = %v, want %v", dst, want)
	}
	if err := g.Restore(dst, impl.MergeState{Version: 5}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("bad version: want ErrInvalidInput, got %v", err)
	}
}

func TestStatsPathsCount(t *testing.T) {
	g := impl.NewGuard(impl.GuardConfig{})
	dst := map[string]any{}
	src := map[string]any{"a": map[string]any{"b": 1}, "c": 2}
	if err := g.Merge(dst, src); err != nil {
		t.Fatalf("merge: %v", err)
	}
	if got := g.Stats().Paths; got != 3 {
		t.Fatalf("paths = %d, want 3", got)
	}
}
