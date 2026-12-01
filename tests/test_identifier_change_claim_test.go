package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-auth-14"
)

const (
	claimAccount  = "acct-1"
	claimOldIdent = "old@example.com"
	claimNewIdent = "new@example.com"
	claimOldCode  = "code-old"
	claimNewCode  = "code-new"
)

type claimClock struct {
	mu sync.Mutex
	at time.Time
}

func (c *claimClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *claimClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.at = c.at.Add(d)
	c.mu.Unlock()
}

type claimFixture struct {
	claim *impl.ChangeClaim
	clock *claimClock
}

func newClaimFixture(t *testing.T) *claimFixture {
	t.Helper()
	clock := &claimClock{at: time.Date(2026, 4, 4, 11, 0, 0, 0, time.UTC)}
	c := impl.NewChangeClaim(impl.ClaimConfig{ClaimTTL: 10 * time.Minute, Clock: clock.Now})
	if err := c.RegisterAccount(claimAccount, claimOldIdent, claimOldCode); err != nil {
		t.Fatalf("register account: %v", err)
	}
	if err := c.SetCode(claimNewIdent, claimNewCode); err != nil {
		t.Fatalf("set new code: %v", err)
	}
	return &claimFixture{claim: c, clock: clock}
}

func TestRegisterAccountStoresIdentifier(t *testing.T) {
	f := newClaimFixture(t)
	identifier, ok := f.claim.IdentifierFor(claimAccount)
	if !ok || identifier != claimOldIdent {
		t.Fatalf("identifier = %q ok=%v, want %q", identifier, ok, claimOldIdent)
	}
}

func TestRegisterAccountRejectsDuplicate(t *testing.T) {
	f := newClaimFixture(t)
	if err := f.claim.RegisterAccount(claimAccount, "other@example.com", "code-x"); !errors.Is(err, impl.ErrAccountExists) {
		t.Fatalf("want ErrAccountExists, got %v", err)
	}
}

func TestRegisterAccountRejectsTakenIdentifier(t *testing.T) {
	f := newClaimFixture(t)
	if err := f.claim.RegisterAccount("acct-2", claimOldIdent, "code-2"); !errors.Is(err, impl.ErrIdentifierTaken) {
		t.Fatalf("want ErrIdentifierTaken, got %v", err)
	}
}

func TestRequestCreatesPendingClaim(t *testing.T) {
	f := newClaimFixture(t)
	id, err := f.claim.Request(claimAccount, claimNewIdent)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if id == "" {
		t.Fatal("claim id is empty")
	}
	pending, ok := f.claim.Pending(claimAccount)
	if !ok {
		t.Fatal("pending claim missing")
	}
	if pending.ID != id || pending.OldIdentifier != claimOldIdent || pending.NewIdentifier != claimNewIdent {
		t.Fatalf("pending = %+v", pending)
	}
	if pending.OldConfirmed || pending.NewConfirmed {
		t.Fatalf("fresh claim = %+v, want both sides unconfirmed", pending)
	}
	if pending.State != "pending" {
		t.Fatalf("state = %q, want pending", pending.State)
	}
}

func TestRequestUnknownAccount(t *testing.T) {
	f := newClaimFixture(t)
	if _, err := f.claim.Request("acct-404", claimNewIdent); !errors.Is(err, impl.ErrUnknownAccount) {
		t.Fatalf("want ErrUnknownAccount, got %v", err)
	}
}

func TestRequestSameIdentifier(t *testing.T) {
	f := newClaimFixture(t)
	if _, err := f.claim.Request(claimAccount, claimOldIdent); !errors.Is(err, impl.ErrSameIdentifier) {
		t.Fatalf("want ErrSameIdentifier, got %v", err)
	}
}

func TestConfirmOldWithWrongCode(t *testing.T) {
	f := newClaimFixture(t)
	id, err := f.claim.Request(claimAccount, claimNewIdent)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if err := f.claim.ConfirmOld(id, "wrong-code"); !errors.Is(err, impl.ErrProofInvalid) {
		t.Fatalf("want ErrProofInvalid, got %v", err)
	}
	stored, ok := f.claim.Claim(id)
	if !ok || stored.OldConfirmed {
		t.Fatalf("claim = %+v ok=%v, old side must stay unconfirmed", stored, ok)
	}
}

func TestConfirmNewWithWrongCode(t *testing.T) {
	f := newClaimFixture(t)
	id, err := f.claim.Request(claimAccount, claimNewIdent)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if err := f.claim.ConfirmNew(id, "wrong-code"); !errors.Is(err, impl.ErrProofInvalid) {
		t.Fatalf("want ErrProofInvalid, got %v", err)
	}
	stored, ok := f.claim.Claim(id)
	if !ok || stored.NewConfirmed {
		t.Fatalf("claim = %+v ok=%v, new side must stay unconfirmed", stored, ok)
	}
}

func TestConfirmBothAppliesChange(t *testing.T) {
	f := newClaimFixture(t)
	id, err := f.claim.Request(claimAccount, claimNewIdent)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if err := f.claim.ConfirmOld(id, claimOldCode); err != nil {
		t.Fatalf("confirm old: %v", err)
	}
	if err := f.claim.ConfirmNew(id, claimNewCode); err != nil {
		t.Fatalf("confirm new: %v", err)
	}
	identifier, ok := f.claim.IdentifierFor(claimAccount)
	if !ok || identifier != claimNewIdent {
		t.Fatalf("identifier = %q ok=%v, want %q", identifier, ok, claimNewIdent)
	}
	if _, ok := f.claim.Pending(claimAccount); ok {
		t.Fatal("pending claim should be cleared")
	}
	stored, _ := f.claim.Claim(id)
	if stored.State != "applied" {
		t.Fatalf("state = %q, want applied", stored.State)
	}
}

func TestLoginWithCurrentIdentifier(t *testing.T) {
	f := newClaimFixture(t)
	account, err := f.claim.Login(claimOldIdent, claimOldCode)
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if account != claimAccount {
		t.Fatalf("account = %q, want %q", account, claimAccount)
	}
}

func TestLoginWrongCode(t *testing.T) {
	f := newClaimFixture(t)
	if _, err := f.claim.Login(claimOldIdent, "bad-code"); !errors.Is(err, impl.ErrProofInvalid) {
		t.Fatalf("want ErrProofInvalid, got %v", err)
	}
}

func TestCancelAllowsReRequest(t *testing.T) {
	f := newClaimFixture(t)
	first, err := f.claim.Request(claimAccount, claimNewIdent)
	if err != nil {
		t.Fatalf("first request: %v", err)
	}
	if err := f.claim.Cancel(first); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if _, ok := f.claim.Pending(claimAccount); ok {
		t.Fatal("pending claim should be cleared by cancel")
	}
	second, err := f.claim.Request(claimAccount, claimNewIdent)
	if err != nil {
		t.Fatalf("second request: %v", err)
	}
	if second == first {
		t.Fatalf("claim id %q reused after cancel", second)
	}
}

func TestSweepExpiresClaim(t *testing.T) {
	f := newClaimFixture(t)
	if _, err := f.claim.Request(claimAccount, claimNewIdent); err != nil {
		t.Fatalf("request: %v", err)
	}
	f.clock.Advance(11 * time.Minute)
	if got := f.claim.Sweep(); got != 1 {
		t.Fatalf("swept = %d, want 1", got)
	}
	if _, ok := f.claim.Pending(claimAccount); ok {
		t.Fatal("expired claim should be cleared")
	}
	identifier, _ := f.claim.IdentifierFor(claimAccount)
	if identifier != claimOldIdent {
		t.Fatalf("identifier = %q, want %q", identifier, claimOldIdent)
	}
}

func TestSnapshotRestoreKeepsPending(t *testing.T) {
	f := newClaimFixture(t)
	id, err := f.claim.Request(claimAccount, claimNewIdent)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if err := f.claim.ConfirmOld(id, claimOldCode); err != nil {
		t.Fatalf("confirm old: %v", err)
	}
	snap := f.claim.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewChangeClaim(impl.ClaimConfig{ClaimTTL: 10 * time.Minute, Clock: f.clock.Now})
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if err := restored.ConfirmNew(id, claimNewCode); err != nil {
		t.Fatalf("confirm new after restore: %v", err)
	}
	identifier, ok := restored.IdentifierFor(claimAccount)
	if !ok || identifier != claimNewIdent {
		t.Fatalf("identifier = %q ok=%v, want %q", identifier, ok, claimNewIdent)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	f := newClaimFixture(t)
	if err := f.claim.Restore(impl.ClaimSnapshot{Version: 5}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
