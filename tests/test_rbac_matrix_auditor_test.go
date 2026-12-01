package task

import (
	"errors"
	"reflect"
	"sort"
	"sync"
	"testing"

	impl "gsb/batch55-go-vuln-14"
)

func TestAddRoleRejectsEmptyName(t *testing.T) {
	m := impl.NewMatrix()
	if err := m.AddRole("", nil); !errors.Is(err, impl.ErrInvalidRole) {
		t.Fatalf("empty name: want ErrInvalidRole, got %v", err)
	}
	if err := m.AddRole("dev", []string{" "}); !errors.Is(err, impl.ErrInvalidRole) {
		t.Fatalf("blank parent: want ErrInvalidRole, got %v", err)
	}
}

func TestAddRoleRejectsDuplicate(t *testing.T) {
	m := impl.NewMatrix()
	if err := m.AddRole("dev", nil); err != nil {
		t.Fatalf("first add: %v", err)
	}
	if err := m.AddRole("dev", nil); !errors.Is(err, impl.ErrRoleExists) {
		t.Fatalf("duplicate add: want ErrRoleExists, got %v", err)
	}
}

func TestGrantRejectsUnknownRole(t *testing.T) {
	m := impl.NewMatrix()
	if err := m.AddRole("dev", nil); err != nil {
		t.Fatalf("add role: %v", err)
	}
	if err := m.Grant("ghost", "doc", "read"); !errors.Is(err, impl.ErrUnknownRole) {
		t.Fatalf("want ErrUnknownRole, got %v", err)
	}
}

func TestGrantRejectsEmptyPermission(t *testing.T) {
	m := impl.NewMatrix()
	if err := m.AddRole("dev", nil); err != nil {
		t.Fatalf("add role: %v", err)
	}
	if err := m.Grant("dev", "doc", ""); !errors.Is(err, impl.ErrInvalidPerm) {
		t.Fatalf("empty action: want ErrInvalidPerm, got %v", err)
	}
	if err := m.Deny("dev", "", "read"); !errors.Is(err, impl.ErrInvalidPerm) {
		t.Fatalf("empty resource: want ErrInvalidPerm, got %v", err)
	}
}

func TestEffectiveReturnsDirectGrantsSorted(t *testing.T) {
	m := impl.NewMatrix()
	if err := m.AddRole("dev", nil); err != nil {
		t.Fatalf("add role: %v", err)
	}
	if err := m.Grant("dev", "repo", "write"); err != nil {
		t.Fatalf("grant repo: %v", err)
	}
	if err := m.Grant("dev", "doc", "read"); err != nil {
		t.Fatalf("grant doc: %v", err)
	}
	got, err := m.Effective(impl.Subject{Name: "alice", Roles: []string{"dev"}})
	if err != nil {
		t.Fatalf("effective: %v", err)
	}
	want := []impl.Perm{{Resource: "doc", Action: "read"}, {Resource: "repo", Action: "write"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("want %v, got %v", want, got)
	}
}

func TestEffectiveRejectsUnknownSubjectRole(t *testing.T) {
	m := impl.NewMatrix()
	_, err := m.Effective(impl.Subject{Name: "bob", Roles: []string{"missing"}})
	if !errors.Is(err, impl.ErrUnknownRole) {
		t.Fatalf("want ErrUnknownRole, got %v", err)
	}
}

func TestEffectiveIncludesInheritedGrant(t *testing.T) {
	m := impl.NewMatrix()
	if err := m.AddRole("base", nil); err != nil {
		t.Fatalf("add base: %v", err)
	}
	if err := m.AddRole("dev", []string{"base"}); err != nil {
		t.Fatalf("add dev: %v", err)
	}
	if err := m.Grant("base", "doc", "read"); err != nil {
		t.Fatalf("grant: %v", err)
	}
	got, err := m.Effective(impl.Subject{Name: "alice", Roles: []string{"dev"}})
	if err != nil {
		t.Fatalf("effective: %v", err)
	}
	if len(got) != 1 || got[0] != (impl.Perm{Resource: "doc", Action: "read"}) {
		t.Fatalf("want inherited doc:read, got %v", got)
	}
}

func TestDenyInSameRoleOverridesGrant(t *testing.T) {
	m := impl.NewMatrix()
	if err := m.AddRole("dev", nil); err != nil {
		t.Fatalf("add dev: %v", err)
	}
	if err := m.Grant("dev", "doc", "read"); err != nil {
		t.Fatalf("grant: %v", err)
	}
	if err := m.Deny("dev", "doc", "read"); err != nil {
		t.Fatalf("deny: %v", err)
	}
	if err := m.Grant("dev", "repo", "read"); err != nil {
		t.Fatalf("grant repo: %v", err)
	}
	got, err := m.Effective(impl.Subject{Name: "alice", Roles: []string{"dev"}})
	if err != nil {
		t.Fatalf("effective: %v", err)
	}
	want := []impl.Perm{{Resource: "repo", Action: "read"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("want %v, got %v", want, got)
	}
}

func TestInheritedReturnsOnlyAncestorPerms(t *testing.T) {
	m := impl.NewMatrix()
	if err := m.AddRole("base", nil); err != nil {
		t.Fatalf("add base: %v", err)
	}
	if err := m.AddRole("dev", []string{"base"}); err != nil {
		t.Fatalf("add dev: %v", err)
	}
	if err := m.Grant("base", "doc", "read"); err != nil {
		t.Fatalf("grant base: %v", err)
	}
	if err := m.Grant("dev", "repo", "write"); err != nil {
		t.Fatalf("grant dev: %v", err)
	}
	got := m.Inherited(impl.Subject{Name: "alice", Roles: []string{"dev"}})
	want := []impl.Perm{{Resource: "doc", Action: "read"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("want %v, got %v", want, got)
	}
}

func TestConflictsReportsInheritedOnly(t *testing.T) {
	m := impl.NewMatrix()
	if err := m.AddRole("base", nil); err != nil {
		t.Fatalf("add base: %v", err)
	}
	if err := m.AddRole("dev", []string{"base"}); err != nil {
		t.Fatalf("add dev: %v", err)
	}
	if err := m.Grant("base", "doc", "read"); err != nil {
		t.Fatalf("grant base: %v", err)
	}
	if err := m.Grant("dev", "repo", "write"); err != nil {
		t.Fatalf("grant dev: %v", err)
	}
	if _, err := m.Effective(impl.Subject{Name: "alice", Roles: []string{"dev"}}); err != nil {
		t.Fatalf("effective: %v", err)
	}
	got := m.Conflicts()
	want := []impl.Conflict{{Subject: "alice", Resource: "doc", Action: "read"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("want %v, got %v", want, got)
	}
}

func TestStatsCountsRolesGrantsDenies(t *testing.T) {
	m := impl.NewMatrix()
	if err := m.AddRole("base", nil); err != nil {
		t.Fatalf("add base: %v", err)
	}
	if err := m.AddRole("dev", []string{"base"}); err != nil {
		t.Fatalf("add dev: %v", err)
	}
	if err := m.Grant("base", "doc", "read"); err != nil {
		t.Fatalf("grant base: %v", err)
	}
	if err := m.Grant("base", "doc", "read"); err != nil {
		t.Fatalf("grant base repeat: %v", err)
	}
	if err := m.Grant("dev", "repo", "write"); err != nil {
		t.Fatalf("grant dev: %v", err)
	}
	if err := m.Deny("dev", "repo", "delete"); err != nil {
		t.Fatalf("deny dev: %v", err)
	}
	st := m.Stats()
	if st.Roles != 2 || st.Grants != 2 || st.Denies != 1 {
		t.Fatalf("want roles=2 grants=2 denies=1, got %+v", st)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	m := impl.NewMatrix()
	if err := m.AddRole("base", nil); err != nil {
		t.Fatalf("add base: %v", err)
	}
	if err := m.AddRole("dev", []string{"base"}); err != nil {
		t.Fatalf("add dev: %v", err)
	}
	if err := m.Grant("base", "doc", "read"); err != nil {
		t.Fatalf("grant: %v", err)
	}
	st, err := m.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if st.Version != 1 {
		t.Fatalf("want version 1, got %d", st.Version)
	}
	restored := impl.NewMatrix()
	if err := restored.Restore(st); err != nil {
		t.Fatalf("restore: %v", err)
	}
	got, err := restored.Effective(impl.Subject{Name: "alice", Roles: []string{"dev"}})
	if err != nil {
		t.Fatalf("effective after restore: %v", err)
	}
	want := []impl.Perm{{Resource: "doc", Action: "read"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("want %v, got %v", want, got)
	}
}

func TestRestoreRejectsVersionMismatch(t *testing.T) {
	m := impl.NewMatrix()
	if err := m.Restore(impl.MatrixState{Version: 2}); !errors.Is(err, impl.ErrStateMismatch) {
		t.Fatalf("want ErrStateMismatch, got %v", err)
	}
}

func TestRolesSorted(t *testing.T) {
	m := impl.NewMatrix()
	for _, name := range []string{"zeta", "alpha", "mid"} {
		if err := m.AddRole(name, nil); err != nil {
			t.Fatalf("add %s: %v", name, err)
		}
	}
	got := m.Roles()
	want := []string{"alpha", "mid", "zeta"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("want %v, got %v", want, got)
	}
	if !m.HasRole("alpha") || m.HasRole("nope") {
		t.Fatal("HasRole mismatch")
	}
}

func TestConcurrentGrantsVisible(t *testing.T) {
	m := impl.NewMatrix()
	if err := m.AddRole("dev", nil); err != nil {
		t.Fatalf("add dev: %v", err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := m.Grant("dev", "res", string(rune('a'+i))); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent grant: %v", err)
	}
	got, err := m.Effective(impl.Subject{Name: "alice", Roles: []string{"dev"}})
	if err != nil {
		t.Fatalf("effective: %v", err)
	}
	if len(got) != 20 {
		t.Fatalf("want 20 perms, got %d: %v", len(got), got)
	}
	actions := make([]string, 0, len(got))
	for _, p := range got {
		actions = append(actions, p.Action)
	}
	if !sort.StringsAreSorted(actions) {
		t.Fatalf("effective perms not sorted: %v", got)
	}
	if st := m.Stats(); st.Grants != 20 {
		t.Fatalf("want 20 grants, got %d", st.Grants)
	}
}
