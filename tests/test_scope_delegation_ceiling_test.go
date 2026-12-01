package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch55-go-vuln-21"
)

func newCeiling(t *testing.T) *impl.ScopeCeiling {
	t.Helper()
	s := impl.NewScopeCeiling(impl.CeilingConfig{MaxGrants: 64})
	if err := s.RegisterClient("root-cli", []string{"orders:read", "orders:write"}); err != nil {
		t.Fatalf("register root client: %v", err)
	}
	if err := s.RegisterClient("child-cli", []string{"orders:read"}); err != nil {
		t.Fatalf("register child client: %v", err)
	}
	return s
}

func TestRegisterClientRejectsBadScope(t *testing.T) {
	s := impl.NewScopeCeiling(impl.CeilingConfig{})
	if err := s.RegisterClient("cli", []string{"orders"}); !errors.Is(err, impl.ErrInvalidScope) {
		t.Fatalf("missing action: want ErrInvalidScope, got %v", err)
	}
	if err := s.RegisterClient("cli", []string{"orders:publish"}); !errors.Is(err, impl.ErrInvalidScope) {
		t.Fatalf("unknown action: want ErrInvalidScope, got %v", err)
	}
}

func TestRegisterClientRejectsEmptyID(t *testing.T) {
	s := impl.NewScopeCeiling(impl.CeilingConfig{})
	if err := s.RegisterClient("  ", []string{"orders:read"}); !errors.Is(err, impl.ErrInvalidClient) {
		t.Fatalf("want ErrInvalidClient, got %v", err)
	}
}

func TestRegisterClientRejectsDuplicate(t *testing.T) {
	s := impl.NewScopeCeiling(impl.CeilingConfig{})
	if err := s.RegisterClient("cli", []string{"orders:read"}); err != nil {
		t.Fatalf("first: %v", err)
	}
	if err := s.RegisterClient("cli", []string{"orders:write"}); !errors.Is(err, impl.ErrClientExists) {
		t.Fatalf("want ErrClientExists, got %v", err)
	}
}

func TestGrantRootRejectsUnknownClient(t *testing.T) {
	s := impl.NewScopeCeiling(impl.CeilingConfig{})
	if _, err := s.GrantRoot("ghost", "alice", []string{"orders:read"}); !errors.Is(err, impl.ErrUnknownClient) {
		t.Fatalf("want ErrUnknownClient, got %v", err)
	}
}

func TestGrantRootRejectsEmptySubject(t *testing.T) {
	s := newCeiling(t)
	if _, err := s.GrantRoot("root-cli", " ", []string{"orders:read"}); !errors.Is(err, impl.ErrInvalidSubject) {
		t.Fatalf("want ErrInvalidSubject, got %v", err)
	}
}

func TestGrantRootRejectsEscalation(t *testing.T) {
	s := newCeiling(t)
	if err := s.RegisterClient("read-cli", []string{"orders:read"}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := s.GrantRoot("read-cli", "alice", []string{"billing:read"}); !errors.Is(err, impl.ErrScopeEscalation) {
		t.Fatalf("want ErrScopeEscalation, got %v", err)
	}
}

func TestDelegateRejectsUnknownParent(t *testing.T) {
	s := newCeiling(t)
	if _, err := s.Delegate("grant-999", "child-cli", "bob", []string{"orders:read"}, false); !errors.Is(err, impl.ErrUnknownGrant) {
		t.Fatalf("want ErrUnknownGrant, got %v", err)
	}
}

func TestDelegateRejectsNoDelegate(t *testing.T) {
	s := newCeiling(t)
	root, err := s.GrantRoot("root-cli", "alice", []string{"orders:read"})
	if err != nil {
		t.Fatalf("root: %v", err)
	}
	child, err := s.Delegate(root, "child-cli", "bob", []string{"orders:read"}, false)
	if err != nil {
		t.Fatalf("delegate: %v", err)
	}
	if _, err := s.Delegate(child, "child-cli", "carol", []string{"orders:read"}, false); !errors.Is(err, impl.ErrDelegationDenied) {
		t.Fatalf("want ErrDelegationDenied, got %v", err)
	}
}

func TestDelegateRejectsChildBeyondParent(t *testing.T) {
	s := newCeiling(t)
	root, err := s.GrantRoot("root-cli", "alice", []string{"orders:read"})
	if err != nil {
		t.Fatalf("root: %v", err)
	}
	if _, err := s.Delegate(root, "root-cli", "bob", []string{"billing:read"}, false); !errors.Is(err, impl.ErrScopeEscalation) {
		t.Fatalf("want ErrScopeEscalation, got %v", err)
	}
}

func TestDelegateCreatesChild(t *testing.T) {
	s := newCeiling(t)
	root, err := s.GrantRoot("root-cli", "alice", []string{"orders:read"})
	if err != nil {
		t.Fatalf("root: %v", err)
	}
	child, err := s.Delegate(root, "child-cli", "bob", []string{"orders:read"}, false)
	if err != nil {
		t.Fatalf("delegate: %v", err)
	}
	got, err := s.Scopes(child)
	if err != nil {
		t.Fatalf("scopes: %v", err)
	}
	if !reflect.DeepEqual(got, []string{"orders:read"}) {
		t.Fatalf("want [orders:read], got %v", got)
	}
	if err := s.Check(child, "orders:read"); err != nil {
		t.Fatalf("check read: %v", err)
	}
	if err := s.Check(child, "billing:read"); !errors.Is(err, impl.ErrScopeDenied) {
		t.Fatalf("want ErrScopeDenied, got %v", err)
	}
}

func TestRevokeCascades(t *testing.T) {
	s := newCeiling(t)
	root, err := s.GrantRoot("root-cli", "alice", []string{"orders:read"})
	if err != nil {
		t.Fatalf("root: %v", err)
	}
	child, err := s.Delegate(root, "child-cli", "bob", []string{"orders:read"}, true)
	if err != nil {
		t.Fatalf("child: %v", err)
	}
	if _, err := s.Delegate(child, "child-cli", "carol", []string{"orders:read"}, false); err != nil {
		t.Fatalf("grandchild: %v", err)
	}
	if n := s.Revoke(root); n != 3 {
		t.Fatalf("want 3 revoked, got %d", n)
	}
	if err := s.Check(child, "orders:read"); !errors.Is(err, impl.ErrGrantRevoked) {
		t.Fatalf("want ErrGrantRevoked, got %v", err)
	}
	if n := s.Revoke(root); n != 0 {
		t.Fatalf("second revoke must not double count, got %d", n)
	}
	st := s.Stats()
	if st.Revoked != 3 || st.Active != 0 {
		t.Fatalf("unexpected stats %+v", st)
	}
}

func TestStepUpAddsWithinCeiling(t *testing.T) {
	s := newCeiling(t)
	root, err := s.GrantRoot("root-cli", "alice", []string{"orders:read"})
	if err != nil {
		t.Fatalf("root: %v", err)
	}
	if err := s.StepUp(root, []string{"orders:write"}, []string{"orders:write"}); err != nil {
		t.Fatalf("step up: %v", err)
	}
	got, err := s.Scopes(root)
	if err != nil {
		t.Fatalf("scopes: %v", err)
	}
	if !reflect.DeepEqual(got, []string{"orders:read", "orders:write"}) {
		t.Fatalf("want read+write, got %v", got)
	}
	if err := s.StepUp(root, []string{"orders:write"}, []string{"orders:write"}); err != nil {
		t.Fatalf("idempotent step up: %v", err)
	}
	if st := s.Stats(); st.StepUps != 1 {
		t.Fatalf("want 1 applied step up, got %+v", st)
	}
}

func TestStepUpRejectsUnknownGrant(t *testing.T) {
	s := newCeiling(t)
	if err := s.StepUp("grant-999", []string{"orders:read"}, []string{"orders:read"}); !errors.Is(err, impl.ErrUnknownGrant) {
		t.Fatalf("want ErrUnknownGrant, got %v", err)
	}
}

func TestSnapshotRestoreAndVersionGuard(t *testing.T) {
	s := newCeiling(t)
	root, err := s.GrantRoot("root-cli", "alice", []string{"orders:read"})
	if err != nil {
		t.Fatalf("root: %v", err)
	}
	child, err := s.Delegate(root, "child-cli", "bob", []string{"orders:read"}, true)
	if err != nil {
		t.Fatalf("child: %v", err)
	}
	st, err := s.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if st.Version != 1 {
		t.Fatalf("want version 1, got %d", st.Version)
	}
	other := impl.NewScopeCeiling(impl.CeilingConfig{MaxGrants: 64})
	if err := other.Restore(st); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !reflect.DeepEqual(other.Stats(), s.Stats()) {
		t.Fatalf("stats mismatch: %+v vs %+v", other.Stats(), s.Stats())
	}
	got, err := other.Scopes(child)
	if err != nil || !reflect.DeepEqual(got, []string{"orders:read"}) {
		t.Fatalf("restored scopes: %v err=%v", got, err)
	}
	if err := other.Restore(impl.CeilingState{Version: 2}); !errors.Is(err, impl.ErrStateMismatch) {
		t.Fatalf("want ErrStateMismatch, got %v", err)
	}
}

func TestConcurrentStepUps(t *testing.T) {
	s := impl.NewScopeCeiling(impl.CeilingConfig{MaxGrants: 64})
	scopes := make([]string, 0, 10)
	for i := 0; i < 10; i++ {
		scopes = append(scopes, "svc"+string(rune('0'+i))+":read")
	}
	if err := s.RegisterClient("bulk", scopes); err != nil {
		t.Fatalf("register: %v", err)
	}
	root, err := s.GrantRoot("bulk", "alice", scopes[:1])
	if err != nil {
		t.Fatalf("root: %v", err)
	}
	var wg sync.WaitGroup
	for i := 1; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := s.StepUp(root, []string{scopes[i]}, []string{scopes[i]}); err != nil {
				t.Errorf("step up %d: %v", i, err)
			}
		}(i)
	}
	wg.Wait()
	got, err := s.Scopes(root)
	if err != nil {
		t.Fatalf("scopes: %v", err)
	}
	if len(got) != 10 {
		t.Fatalf("want 10 scopes, got %d: %v", len(got), got)
	}
	if st := s.Stats(); st.StepUps != 9 {
		t.Fatalf("want 9 step ups, got %+v", st)
	}
}
