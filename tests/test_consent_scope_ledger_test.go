package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-auth-08"
)

func grantRead(t *testing.T, l *impl.ConsentLedger, user, client string) {
	t.Helper()
	if _, err := l.Grant(user, client, []string{"read"}); err != nil {
		t.Fatalf("grant read: %v", err)
	}
}

func TestGrantCreatesRecordAndReturnsAdded(t *testing.T) {
	l := impl.NewConsentLedger()
	res, err := l.Grant("u1", "c1", []string{"write", "read"})
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	if len(res.Added) != 2 || res.Added[0] != "read" || res.Added[1] != "write" {
		t.Fatalf("added = %v, want [read write]", res.Added)
	}
	if len(res.Scopes) != 2 || res.Scopes[0] != "read" || res.Scopes[1] != "write" {
		t.Fatalf("scopes = %v, want [read write]", res.Scopes)
	}
	rec, ok := l.Record("u1", "c1")
	if !ok {
		t.Fatal("record should exist")
	}
	if len(rec.Scopes) != 2 || rec.Scopes[0] != "read" || rec.Scopes[1] != "write" {
		t.Fatalf("record scopes = %v, want [read write]", rec.Scopes)
	}
	if got := l.Stats().GrantCalls; got != 1 {
		t.Fatalf("grant calls = %d, want 1", got)
	}
}

func TestGrantMergesAndReportsOnlyNew(t *testing.T) {
	l := impl.NewConsentLedger()
	grantRead(t, l, "u1", "c1")
	res, err := l.Grant("u1", "c1", []string{"read", "write"})
	if err != nil {
		t.Fatalf("second grant: %v", err)
	}
	if len(res.Added) != 1 || res.Added[0] != "write" {
		t.Fatalf("added = %v, want [write]", res.Added)
	}
	got := l.Granted("u1", "c1")
	if len(got) != 2 || got[0] != "read" || got[1] != "write" {
		t.Fatalf("granted = %v, want [read write]", got)
	}
}

func TestGrantRejectsEmptyUserOrClient(t *testing.T) {
	l := impl.NewConsentLedger()
	if _, err := l.Grant("", "c1", []string{"read"}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty user = %v, want ErrInvalidInput", err)
	}
	if _, err := l.Grant("u1", "", []string{"read"}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty client = %v, want ErrInvalidInput", err)
	}
	if got := l.Count("u1"); got != 0 {
		t.Fatalf("count = %d, want 0", got)
	}
	if got := l.Stats().GrantCalls; got != 0 {
		t.Fatalf("grant calls = %d, want 0", got)
	}
}

func TestGrantNormalizesAndDedupesScopes(t *testing.T) {
	l := impl.NewConsentLedger()
	res, err := l.Grant("u1", "c1", []string{" Read ", "write", "read"})
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	if len(res.Added) != 2 || res.Added[0] != "read" || res.Added[1] != "write" {
		t.Fatalf("added = %v, want [read write]", res.Added)
	}
	got := l.Granted("u1", "c1")
	if len(got) != 2 || got[0] != "read" || got[1] != "write" {
		t.Fatalf("granted = %v, want [read write]", got)
	}
}

func TestGrantRejectsBlankScopeEntry(t *testing.T) {
	l := impl.NewConsentLedger()
	if _, err := l.Grant("u1", "c1", []string{"read", "   "}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("blank scope = %v, want ErrInvalidInput", err)
	}
	if got := l.Count("u1"); got != 0 {
		t.Fatalf("count = %d, want 0", got)
	}
}

func TestCheckReportsMissingSorted(t *testing.T) {
	l := impl.NewConsentLedger()
	grantRead(t, l, "u1", "c1")
	missing, err := l.Check("u1", "c1", []string{"write", "read", "admin"})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(missing) != 2 || missing[0] != "admin" || missing[1] != "write" {
		t.Fatalf("missing = %v, want [admin write]", missing)
	}
}

func TestCheckAllGrantedReturnsEmpty(t *testing.T) {
	l := impl.NewConsentLedger()
	grantRead(t, l, "u1", "c1")
	missing, err := l.Check("u1", "c1", []string{"read"})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(missing) != 0 {
		t.Fatalf("missing = %v, want empty", missing)
	}
}

func TestCheckWithoutRecordReportsAll(t *testing.T) {
	l := impl.NewConsentLedger()
	missing, err := l.Check("u1", "c1", []string{"write", "read"})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(missing) != 2 || missing[0] != "read" || missing[1] != "write" {
		t.Fatalf("missing = %v, want [read write]", missing)
	}
}

func TestRevokeScopeUnknownScopeRejected(t *testing.T) {
	l := impl.NewConsentLedger()
	grantRead(t, l, "u1", "c1")
	if err := l.RevokeScope("u1", "c1", "admin"); !errors.Is(err, impl.ErrNotGranted) {
		t.Fatalf("revoke unknown scope = %v, want ErrNotGranted", err)
	}
}

func TestRevokeScopeUnknownRecordRejected(t *testing.T) {
	l := impl.NewConsentLedger()
	if err := l.RevokeScope("u1", "c1", "read"); !errors.Is(err, impl.ErrNotGranted) {
		t.Fatalf("revoke without record = %v, want ErrNotGranted", err)
	}
}

func TestRevokeAllClearsRecord(t *testing.T) {
	l := impl.NewConsentLedger()
	if _, err := l.Grant("u1", "c1", []string{"read", "write"}); err != nil {
		t.Fatalf("grant: %v", err)
	}
	if err := l.RevokeAll("u1", "c1"); err != nil {
		t.Fatalf("revoke all: %v", err)
	}
	if got := l.Count("u1"); got != 0 {
		t.Fatalf("count = %d, want 0", got)
	}
	if got := len(l.Granted("u1", "c1")); got != 0 {
		t.Fatalf("granted = %d items, want 0", got)
	}
	missing, err := l.Check("u1", "c1", []string{"read"})
	if err != nil {
		t.Fatalf("check after revoke: %v", err)
	}
	if len(missing) != 1 || missing[0] != "read" {
		t.Fatalf("missing = %v, want [read]", missing)
	}
	if got := l.Stats().Revocations; got != 1 {
		t.Fatalf("revocations = %d, want 1", got)
	}
}

func TestRevokeAllUnknownRecordRejected(t *testing.T) {
	l := impl.NewConsentLedger()
	if err := l.RevokeAll("u1", "c1"); !errors.Is(err, impl.ErrNotGranted) {
		t.Fatalf("revoke all without record = %v, want ErrNotGranted", err)
	}
}

func TestClientsSorted(t *testing.T) {
	l := impl.NewConsentLedger()
	grantRead(t, l, "u1", "zeta")
	grantRead(t, l, "u1", "alpha")
	clients := l.Clients("u1")
	if len(clients) != 2 || clients[0] != "alpha" || clients[1] != "zeta" {
		t.Fatalf("clients = %v, want [alpha zeta]", clients)
	}
	if got := l.Count("u1"); got != 2 {
		t.Fatalf("count = %d, want 2", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	l := impl.NewConsentLedger()
	grantRead(t, l, "u1", "c1")
	if _, err := l.Grant("u1", "c2", []string{"write"}); err != nil {
		t.Fatalf("grant c2: %v", err)
	}
	snap := l.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewConsentLedger()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	rec, ok := restored.Record("u1", "c1")
	if !ok || len(rec.Scopes) != 1 || rec.Scopes[0] != "read" {
		t.Fatalf("record after restore = %+v/%v, want read", rec, ok)
	}
	got := restored.Granted("u1", "c2")
	if len(got) != 1 || got[0] != "write" {
		t.Fatalf("granted c2 after restore = %v, want [write]", got)
	}
	if got := restored.Stats().Records; got != 2 {
		t.Fatalf("records after restore = %d, want 2", got)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	l := impl.NewConsentLedger()
	if err := l.Restore(impl.LedgerSnapshot{Version: 99}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("restore = %v, want ErrInvalidInput", err)
	}
}
