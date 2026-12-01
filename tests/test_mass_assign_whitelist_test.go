package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-vuln-12"
)

func basePolicy() impl.Policy {
	return impl.Policy{
		Create:   []string{"title", "body", "role", "profile.name", "profile.tags"},
		Update:   []string{"title", "body", "role", "profile.name", "profile.tags"},
		ReadOnly: []string{"role"},
	}
}

func TestNewGrantLoadsPolicy(t *testing.T) {
	g := impl.NewGrant(basePolicy())
	if !g.Assignable(impl.Create, "title") {
		t.Fatal("title should be assignable in create mode")
	}
	if !g.Assignable(impl.Update, "profile.name") {
		t.Fatal("profile.name should be assignable in update mode")
	}
	want := []string{"body", "profile.name", "profile.tags", "role", "title"}
	if got := g.Paths(impl.Create); !reflect.DeepEqual(got, want) {
		t.Fatalf("paths = %v, want %v", got, want)
	}
}

func TestAssignableRejectsUnregistered(t *testing.T) {
	g := impl.NewGrant(basePolicy())
	if !g.Assignable(impl.Create, "title") {
		t.Fatal("title should be assignable")
	}
	if g.Assignable(impl.Create, "salary") {
		t.Fatal("salary should not be assignable")
	}
}

func TestAssignableRejectsWrongSegment(t *testing.T) {
	g := impl.NewGrant(basePolicy())
	if !g.Assignable(impl.Update, "profile.name") {
		t.Fatal("profile.name should be assignable")
	}
	if g.Assignable(impl.Update, "profile.age") {
		t.Fatal("profile.age should not be assignable")
	}
}

func TestRegisterAddsPath(t *testing.T) {
	g := impl.NewGrant(basePolicy())
	if err := g.Register(impl.Create, "nickname", false); err != nil {
		t.Fatalf("register: %v", err)
	}
	if !g.Assignable(impl.Create, "nickname") {
		t.Fatal("nickname should be assignable after register")
	}
	if g.Assignable(impl.Update, "nickname") {
		t.Fatal("nickname should not leak into update mode")
	}
}

func TestRegisterLastWins(t *testing.T) {
	g := impl.NewGrant(impl.Policy{Update: []string{"role"}})
	if err := g.Register(impl.Update, "role", false); err != nil {
		t.Fatalf("first register: %v", err)
	}
	if err := g.Register(impl.Update, "role", true); err != nil {
		t.Fatalf("second register: %v", err)
	}
	if !g.ReadOnly("role") {
		t.Fatal("role should be read only after the last registration")
	}
	if got := len(g.Paths(impl.Update)); got != 1 {
		t.Fatalf("update paths = %d, want 1", got)
	}
}

func TestRegisterRejectsInvalid(t *testing.T) {
	g := impl.NewGrant(basePolicy())
	if err := g.Register(impl.Mode(9), "title", false); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("bad mode: want ErrInvalidInput, got %v", err)
	}
	for _, path := range []string{"", ".a", "a..b", "a."} {
		if err := g.Register(impl.Create, path, false); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("path %q: want ErrInvalidInput, got %v", path, err)
		}
	}
}

func TestRegisterRejectsWildcard(t *testing.T) {
	g := impl.NewGrant(basePolicy())
	if err := g.Register(impl.Create, "*", false); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("star: want ErrInvalidInput, got %v", err)
	}
	if err := g.Register(impl.Create, "profile.*", false); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("profile.*: want ErrInvalidInput, got %v", err)
	}
}

func TestCheckPassesRegisteredFields(t *testing.T) {
	g := impl.NewGrant(basePolicy())
	reject, err := g.Check(impl.Create, []string{"title", "body"})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(reject.Unknown) != 0 || len(reject.ReadOnly) != 0 {
		t.Fatalf("reject = %+v", reject)
	}
}

func TestCheckReportsUnknown(t *testing.T) {
	g := impl.NewGrant(basePolicy())
	reject, err := g.Check(impl.Update, []string{"salary"})
	if !errors.Is(err, impl.ErrUnknownField) {
		t.Fatalf("want ErrUnknownField, got %v", err)
	}
	if !reflect.DeepEqual(reject.Unknown, []string{"salary"}) {
		t.Fatalf("unknown = %v", reject.Unknown)
	}
	if len(reject.ReadOnly) != 0 {
		t.Fatalf("read only = %v, want empty", reject.ReadOnly)
	}
}

func TestCheckReportsReadOnly(t *testing.T) {
	g := impl.NewGrant(basePolicy())
	reject, err := g.Check(impl.Update, []string{"role"})
	if !errors.Is(err, impl.ErrFieldReadOnly) {
		t.Fatalf("want ErrFieldReadOnly, got %v", err)
	}
	if !reflect.DeepEqual(reject.ReadOnly, []string{"role"}) {
		t.Fatalf("read only = %v", reject.ReadOnly)
	}
	if len(reject.Unknown) != 0 {
		t.Fatalf("unknown = %v, want empty", reject.Unknown)
	}
}

func TestCheckDedupesInput(t *testing.T) {
	g := impl.NewGrant(basePolicy())
	reject, err := g.Check(impl.Update, []string{"salary", "salary"})
	if !errors.Is(err, impl.ErrUnknownField) {
		t.Fatalf("want ErrUnknownField, got %v", err)
	}
	if !reflect.DeepEqual(reject.Unknown, []string{"salary"}) {
		t.Fatalf("unknown = %v, want one entry", reject.Unknown)
	}
}

func TestIndexPathMatchesCollection(t *testing.T) {
	g := impl.NewGrant(basePolicy())
	reject, err := g.Check(impl.Create, []string{"profile.tags.0"})
	if err != nil {
		t.Fatalf("check index path: %v", err)
	}
	if len(reject.Unknown) != 0 || len(reject.ReadOnly) != 0 {
		t.Fatalf("reject = %+v", reject)
	}
}

func TestUnknownHelper(t *testing.T) {
	g := impl.NewGrant(basePolicy())
	got := g.Unknown([]string{"salary", "title", "salary"})
	if !reflect.DeepEqual(got, []string{"salary"}) {
		t.Fatalf("unknown = %v, want [salary]", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	g := impl.NewGrant(basePolicy())
	if err := g.Register(impl.Create, "nickname", false); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := g.Check(impl.Create, []string{"title"}); err != nil {
		t.Fatalf("check: %v", err)
	}
	snap, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 || snap.Checks != 1 {
		t.Fatalf("snapshot = %+v", snap)
	}
	restored := impl.NewGrant(impl.Policy{})
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !restored.Assignable(impl.Create, "nickname") {
		t.Fatal("nickname should survive restore")
	}
	if err := restored.Restore(impl.GrantState{Version: 3}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("bad version: want ErrInvalidInput, got %v", err)
	}
}

func TestStatsCounts(t *testing.T) {
	g := impl.NewGrant(basePolicy())
	if _, err := g.Check(impl.Create, []string{"title"}); err != nil {
		t.Fatalf("passing check: %v", err)
	}
	if _, err := g.Check(impl.Create, []string{"salary"}); !errors.Is(err, impl.ErrUnknownField) {
		t.Fatalf("rejecting check: %v", err)
	}
	stats := g.Stats()
	if stats.Checks != 2 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.CreatePaths != 5 || stats.UpdatePaths != 5 {
		t.Fatalf("path counts = %d/%d, want 5/5", stats.CreatePaths, stats.UpdatePaths)
	}
}
