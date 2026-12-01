package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-sys-11"
)

var sudoBase = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

func newSudoCache(t *testing.T, cfg impl.SudoConfig) *impl.SudoTimestampCache {
	t.Helper()
	return impl.NewSudoTimestampCache(cfg)
}

func standardSudoCache(t *testing.T) *impl.SudoTimestampCache {
	t.Helper()
	return newSudoCache(t, impl.SudoConfig{Timeout: 10 * time.Minute, MaxFailures: 2, Lockout: 5 * time.Minute})
}

func grantSudo(t *testing.T, c *impl.SudoTimestampCache, user string, tty string, now time.Time) {
	t.Helper()
	if err := c.Grant(user, tty, now); err != nil {
		t.Fatalf("grant %s/%s: %v", user, tty, err)
	}
}

func TestGrantThenCheckHit(t *testing.T) {
	c := standardSudoCache(t)
	grantSudo(t, c, "alice", "tty1", sudoBase)
	if err := c.Check("alice", "tty1", sudoBase.Add(time.Minute)); err != nil {
		t.Fatalf("check: %v", err)
	}
	stats := c.Stats()
	if stats.Grants != 1 || stats.Checks != 1 || stats.Hits != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestCheckUnknownCredential(t *testing.T) {
	c := standardSudoCache(t)
	if err := c.Check("bob", "tty1", sudoBase); !errors.Is(err, impl.ErrNoCredential) {
		t.Fatalf("want ErrNoCredential, got %v", err)
	}
	if got := c.Stats().Misses; got != 1 {
		t.Fatalf("misses = %d, want 1", got)
	}
}

func TestCheckExpiredAtBoundary(t *testing.T) {
	c := standardSudoCache(t)
	grantSudo(t, c, "alice", "tty1", sudoBase)
	if err := c.Check("alice", "tty1", sudoBase.Add(10*time.Minute)); !errors.Is(err, impl.ErrExpired) {
		t.Fatalf("want ErrExpired, got %v", err)
	}
	stats := c.Stats()
	if stats.Misses != 1 || stats.Expired != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if got := c.Credentials(); got != 0 {
		t.Fatalf("credentials = %d, want 0", got)
	}
}

func TestTimeoutZeroRequiresAuth(t *testing.T) {
	c := newSudoCache(t, impl.SudoConfig{Timeout: 0, MaxFailures: 3, Lockout: time.Minute})
	if err := c.Grant("alice", "tty1", sudoBase); !errors.Is(err, impl.ErrCacheDisabled) {
		t.Fatalf("grant: want ErrCacheDisabled, got %v", err)
	}
	if err := c.Check("alice", "tty1", sudoBase); !errors.Is(err, impl.ErrNoCredential) {
		t.Fatalf("check: want ErrNoCredential, got %v", err)
	}
	if got := c.Credentials(); got != 0 {
		t.Fatalf("credentials = %d, want 0", got)
	}
}

func TestGrantRejectsEmptyArgs(t *testing.T) {
	c := standardSudoCache(t)
	if err := c.Grant("", "tty1", sudoBase); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty user: want ErrInvalidInput, got %v", err)
	}
	if err := c.Grant("alice", "", sudoBase); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty tty: want ErrInvalidInput, got %v", err)
	}
	if err := c.Check("", "tty1", sudoBase); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("check empty user: want ErrInvalidInput, got %v", err)
	}
}

func TestGrantNoAuthReturnsNotRequired(t *testing.T) {
	c := standardSudoCache(t)
	if err := c.SetNoAuth("root"); err != nil {
		t.Fatalf("set noauth: %v", err)
	}
	if err := c.Grant("root", "tty1", sudoBase); !errors.Is(err, impl.ErrNotRequired) {
		t.Fatalf("want ErrNotRequired, got %v", err)
	}
	if got := c.Credentials(); got != 0 {
		t.Fatalf("credentials = %d, want 0", got)
	}
}

func TestNoAuthCheckPasses(t *testing.T) {
	c := standardSudoCache(t)
	if err := c.SetNoAuth("root"); err != nil {
		t.Fatalf("set noauth: %v", err)
	}
	if err := c.Check("root", "tty1", sudoBase); err != nil {
		t.Fatalf("noauth check: %v", err)
	}
	if err := c.Check("root", "tty2", sudoBase.Add(time.Minute)); err != nil {
		t.Fatalf("noauth check tty2: %v", err)
	}
	if got := c.Stats().NoAuthPasses; got != 2 {
		t.Fatalf("noauth passes = %d, want 2", got)
	}
}

func TestFailCountsAndLockout(t *testing.T) {
	c := standardSudoCache(t)
	if err := c.Fail("alice", "tty1", sudoBase); err != nil {
		t.Fatalf("fail 1: %v", err)
	}
	if c.LockedOut("alice", "tty1", sudoBase) {
		t.Fatal("must not lock after one failure")
	}
	if err := c.Fail("alice", "tty1", sudoBase.Add(time.Second)); err != nil {
		t.Fatalf("fail 2: %v", err)
	}
	if !c.LockedOut("alice", "tty1", sudoBase.Add(2*time.Second)) {
		t.Fatal("must lock after reaching MaxFailures")
	}
	stats := c.Stats()
	if stats.Failures != 2 || stats.Lockouts != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestFailRevokesCredential(t *testing.T) {
	c := standardSudoCache(t)
	grantSudo(t, c, "alice", "tty1", sudoBase)
	if err := c.Fail("alice", "tty1", sudoBase.Add(time.Minute)); err != nil {
		t.Fatalf("fail: %v", err)
	}
	if _, ok := c.Expiry("alice", "tty1"); ok {
		t.Fatal("credential should be revoked after failure")
	}
	if got := c.Credentials(); got != 0 {
		t.Fatalf("credentials = %d, want 0", got)
	}
	if got := c.Stats().Revoked; got != 1 {
		t.Fatalf("revoked = %d, want 1", got)
	}
}

func TestLockoutExpires(t *testing.T) {
	c := newSudoCache(t, impl.SudoConfig{Timeout: time.Minute, MaxFailures: 1, Lockout: 5 * time.Minute})
	if err := c.Fail("alice", "tty1", sudoBase); err != nil {
		t.Fatalf("fail: %v", err)
	}
	if !c.LockedOut("alice", "tty1", sudoBase.Add(4*time.Minute)) {
		t.Fatal("lockout should still be active")
	}
	if c.LockedOut("alice", "tty1", sudoBase.Add(5*time.Minute)) {
		t.Fatal("lockout should end at the boundary")
	}
}

func TestRevokeCredential(t *testing.T) {
	c := standardSudoCache(t)
	grantSudo(t, c, "alice", "tty1", sudoBase)
	if err := c.Revoke("alice", "tty1"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if err := c.Check("alice", "tty1", sudoBase); !errors.Is(err, impl.ErrNoCredential) {
		t.Fatalf("check after revoke: want ErrNoCredential, got %v", err)
	}
	if err := c.Revoke("alice", "tty1"); !errors.Is(err, impl.ErrNoCredential) {
		t.Fatalf("second revoke: want ErrNoCredential, got %v", err)
	}
	if got := c.Stats().Revoked; got != 1 {
		t.Fatalf("revoked = %d, want 1", got)
	}
}

func TestPurgeExpired(t *testing.T) {
	c := standardSudoCache(t)
	grantSudo(t, c, "alice", "tty1", sudoBase)
	grantSudo(t, c, "bob", "tty1", sudoBase)
	if got := c.PurgeExpired(sudoBase.Add(9 * time.Minute)); got != 0 {
		t.Fatalf("purged = %d, want 0", got)
	}
	if got := c.PurgeExpired(sudoBase.Add(10 * time.Minute)); got != 2 {
		t.Fatalf("purged = %d, want 2", got)
	}
	if got := c.Credentials(); got != 0 {
		t.Fatalf("credentials = %d, want 0", got)
	}
	if got := c.Stats().Expired; got != 2 {
		t.Fatalf("expired = %d, want 2", got)
	}
}

func TestCredentialsCount(t *testing.T) {
	c := standardSudoCache(t)
	grantSudo(t, c, "alice", "tty1", sudoBase)
	grantSudo(t, c, "bob", "tty1", sudoBase)
	if got := c.Credentials(); got != 2 {
		t.Fatalf("credentials = %d, want 2", got)
	}
	grantSudo(t, c, "alice", "tty1", sudoBase.Add(time.Minute))
	if got := c.Credentials(); got != 2 {
		t.Fatalf("credentials after refresh = %d, want 2", got)
	}
	if expiry, ok := c.Expiry("alice", "tty1"); !ok || !expiry.Equal(sudoBase.Add(11*time.Minute)) {
		t.Fatalf("expiry = %v, %v", expiry, ok)
	}
}

func TestSnapshotRestore(t *testing.T) {
	c := standardSudoCache(t)
	grantSudo(t, c, "alice", "tty1", sudoBase)
	if err := c.SetNoAuth("ops"); err != nil {
		t.Fatalf("set noauth: %v", err)
	}
	if err := c.Fail("bob", "tty1", sudoBase); err != nil {
		t.Fatalf("fail bob: %v", err)
	}
	state, err := c.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Version != 1 {
		t.Fatalf("version = %d, want 1", state.Version)
	}
	q := standardSudoCache(t)
	if err := q.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	expiry, ok := q.Expiry("alice", "tty1")
	if !ok || !expiry.Equal(sudoBase.Add(10*time.Minute)) {
		t.Fatalf("restored expiry = %v, %v", expiry, ok)
	}
	if !q.IsNoAuth("ops") {
		t.Fatal("noauth user lost after restore")
	}
	if q.LockedOut("bob", "tty1", sudoBase) {
		t.Fatal("bob must not be locked with one failure")
	}
	if err := q.Check("alice", "tty1", sudoBase.Add(time.Minute)); err != nil {
		t.Fatalf("check after restore: %v", err)
	}
	stats := q.Stats()
	if stats.Grants != 1 || stats.Failures != 1 {
		t.Fatalf("restored stats = %+v", stats)
	}
}

func TestRestoreRejectsBadVersion(t *testing.T) {
	c := standardSudoCache(t)
	if err := c.Restore(impl.SudoState{Version: 3}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
