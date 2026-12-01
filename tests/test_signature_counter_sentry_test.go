package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-auth-02"
)

const testRPID = "https://rp.example"

func newSentry() *impl.CounterSentry {
	return impl.NewCounterSentry(testRPID)
}

func goodAssertion(credID string, count uint32) impl.Assertion {
	return impl.Assertion{
		CredentialID: credID,
		RPID:         testRPID,
		SignCount:    count,
		UserPresent:  true,
		UserVerified: true,
	}
}

func TestRegisterStoresHighWater(t *testing.T) {
	s := newSentry()
	if err := s.Register("cred-1", 7); err != nil {
		t.Fatalf("register: %v", err)
	}
	st, ok := s.Status("cred-1")
	if !ok {
		t.Fatal("cred-1 should be known after Register")
	}
	if st.HighWater != 7 {
		t.Fatalf("high water = %d, want 7", st.HighWater)
	}
	if st.Frozen {
		t.Fatal("fresh credential must not be frozen")
	}
	if st.Asserts != 0 {
		t.Fatalf("asserts = %d, want 0", st.Asserts)
	}
}

func TestRegisterRejectsDuplicate(t *testing.T) {
	s := newSentry()
	if err := s.Register("cred-1", 1); err != nil {
		t.Fatalf("first register: %v", err)
	}
	if err := s.Register("cred-1", 2); !errors.Is(err, impl.ErrCredentialExists) {
		t.Fatalf("want ErrCredentialExists, got %v", err)
	}
}

func TestRegisterRejectsEmptyID(t *testing.T) {
	s := newSentry()
	if err := s.Register("", 1); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestVerifyUnknownCredential(t *testing.T) {
	s := newSentry()
	if err := s.Verify(goodAssertion("cred-404", 3)); !errors.Is(err, impl.ErrUnknownCredential) {
		t.Fatalf("want ErrUnknownCredential, got %v", err)
	}
}

func TestVerifyRPIDMismatch(t *testing.T) {
	s := newSentry()
	if err := s.Register("cred-1", 1); err != nil {
		t.Fatalf("register: %v", err)
	}
	a := goodAssertion("cred-1", 3)
	a.RPID = "https://other.example"
	if err := s.Verify(a); !errors.Is(err, impl.ErrRPIDMismatch) {
		t.Fatalf("want ErrRPIDMismatch, got %v", err)
	}
	if hw, _ := s.HighWater("cred-1"); hw != 1 {
		t.Fatalf("high water = %d, want 1", hw)
	}
}

func TestVerifyAdvancesHighWater(t *testing.T) {
	s := newSentry()
	if err := s.Register("cred-1", 5); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := s.Verify(goodAssertion("cred-1", 9)); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if hw, _ := s.HighWater("cred-1"); hw != 9 {
		t.Fatalf("high water = %d, want 9", hw)
	}
	st, _ := s.Status("cred-1")
	if st.Asserts != 1 {
		t.Fatalf("asserts = %d, want 1", st.Asserts)
	}
}

func TestVerifyEqualCounterRegresses(t *testing.T) {
	s := newSentry()
	if err := s.Register("cred-1", 5); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := s.Verify(goodAssertion("cred-1", 9)); err != nil {
		t.Fatalf("first verify: %v", err)
	}
	if err := s.Verify(goodAssertion("cred-1", 9)); !errors.Is(err, impl.ErrCounterRegressed) {
		t.Fatalf("second verify: want ErrCounterRegressed, got %v", err)
	}
	st, _ := s.Status("cred-1")
	if !st.Frozen {
		t.Fatal("credential should be frozen after equal counter")
	}
}

func TestVerifyLowerCounterRegresses(t *testing.T) {
	s := newSentry()
	if err := s.Register("cred-1", 9); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := s.Verify(goodAssertion("cred-1", 4)); !errors.Is(err, impl.ErrCounterRegressed) {
		t.Fatalf("want ErrCounterRegressed, got %v", err)
	}
	if hw, _ := s.HighWater("cred-1"); hw != 9 {
		t.Fatalf("high water = %d, want 9", hw)
	}
}

func TestFreezeUnknownCredential(t *testing.T) {
	s := newSentry()
	if err := s.Freeze("cred-404", "manual"); !errors.Is(err, impl.ErrUnknownCredential) {
		t.Fatalf("want ErrUnknownCredential, got %v", err)
	}
}

func TestFreezeSetsReasonAndStatus(t *testing.T) {
	s := newSentry()
	if err := s.Register("cred-1", 2); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := s.Freeze("cred-1", "manual review"); err != nil {
		t.Fatalf("freeze: %v", err)
	}
	st, _ := s.Status("cred-1")
	if !st.Frozen {
		t.Fatal("credential should be frozen")
	}
	if st.Reason != "manual review" {
		t.Fatalf("reason = %q, want %q", st.Reason, "manual review")
	}
	if got := s.FreezeReason("cred-1"); got != "manual review" {
		t.Fatalf("freeze reason = %q, want %q", got, "manual review")
	}
}

func TestUnfreezeKeepsHighWater(t *testing.T) {
	s := newSentry()
	if err := s.Register("cred-1", 5); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := s.Verify(goodAssertion("cred-1", 9)); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := s.Freeze("cred-1", "manual review"); err != nil {
		t.Fatalf("freeze: %v", err)
	}
	if err := s.Unfreeze("cred-1"); err != nil {
		t.Fatalf("unfreeze: %v", err)
	}
	st, _ := s.Status("cred-1")
	if st.Frozen {
		t.Fatal("credential should not be frozen after Unfreeze")
	}
	if st.HighWater != 9 {
		t.Fatalf("high water = %d, want 9", st.HighWater)
	}
	if err := s.Verify(goodAssertion("cred-1", 12)); err != nil {
		t.Fatalf("verify after unfreeze: %v", err)
	}
}

func TestFrozenCount(t *testing.T) {
	s := newSentry()
	for _, id := range []string{"cred-1", "cred-2", "cred-3"} {
		if err := s.Register(id, 1); err != nil {
			t.Fatalf("register %s: %v", id, err)
		}
	}
	if err := s.Freeze("cred-1", "manual review"); err != nil {
		t.Fatalf("freeze cred-1: %v", err)
	}
	if err := s.Freeze("cred-3", "manual review"); err != nil {
		t.Fatalf("freeze cred-3: %v", err)
	}
	if got := s.FrozenCount(); got != 2 {
		t.Fatalf("frozen count = %d, want 2", got)
	}
}

func TestRemoveCredential(t *testing.T) {
	s := newSentry()
	if err := s.Register("cred-1", 1); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := s.Remove("cred-1"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, ok := s.Status("cred-1"); ok {
		t.Fatal("cred-1 should be gone after Remove")
	}
	if err := s.Verify(goodAssertion("cred-1", 5)); !errors.Is(err, impl.ErrUnknownCredential) {
		t.Fatalf("want ErrUnknownCredential after remove, got %v", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	s := newSentry()
	if err := s.Register("cred-1", 3); err != nil {
		t.Fatalf("register cred-1: %v", err)
	}
	if err := s.Verify(goodAssertion("cred-1", 5)); err != nil {
		t.Fatalf("verify cred-1: %v", err)
	}
	if err := s.Register("cred-2", 1); err != nil {
		t.Fatalf("register cred-2: %v", err)
	}
	if err := s.Freeze("cred-2", "manual review"); err != nil {
		t.Fatalf("freeze cred-2: %v", err)
	}
	snap := s.Snapshot()
	restored := impl.NewCounterSentry(testRPID)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	st1, ok := restored.Status("cred-1")
	if !ok || st1.HighWater != 5 || st1.Asserts != 1 {
		t.Fatalf("cred-1 after restore = %+v, ok=%v", st1, ok)
	}
	st2, ok := restored.Status("cred-2")
	if !ok || !st2.Frozen || st2.Reason != "manual review" {
		t.Fatalf("cred-2 after restore = %+v, ok=%v", st2, ok)
	}
	if got := restored.FrozenCount(); got != 1 {
		t.Fatalf("frozen count = %d, want 1", got)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	s := newSentry()
	snap := impl.SentrySnapshot{Version: 99, RPID: testRPID}
	if err := s.Restore(snap); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
