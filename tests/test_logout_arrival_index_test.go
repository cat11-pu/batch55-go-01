package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-auth-03"
)

const testIssuer = "https://idp.example"

func arrivalTime() time.Time {
	return time.Date(2026, 3, 3, 9, 0, 0, 0, time.UTC)
}

func newArrival(t *testing.T) *impl.LogoutArrival {
	t.Helper()
	l := impl.NewLogoutArrival(5 * time.Minute)
	if err := l.RegisterIssuer(testIssuer, arrivalTime()); err != nil {
		t.Fatalf("register issuer: %v", err)
	}
	return l
}

func logoutToken(jti, sid, sub string) impl.LogoutToken {
	return impl.LogoutToken{Issuer: testIssuer, JTI: jti, SID: sid, Sub: sub, IssuedAt: arrivalTime()}
}

func TestRegisterIssuerStores(t *testing.T) {
	l := impl.NewLogoutArrival(5 * time.Minute)
	now := arrivalTime()
	if err := l.RegisterIssuer(testIssuer, now); err != nil {
		t.Fatalf("register issuer: %v", err)
	}
	info, ok := l.Issuer(testIssuer)
	if !ok {
		t.Fatal("issuer should be known")
	}
	if !info.RegisteredAt.Equal(now) {
		t.Fatalf("registered at = %v, want %v", info.RegisteredAt, now)
	}
	if got := l.Stats().Issuers; got != 1 {
		t.Fatalf("issuers = %d, want 1", got)
	}
}

func TestRegisterIssuerRejectsDuplicate(t *testing.T) {
	l := newArrival(t)
	if err := l.RegisterIssuer(testIssuer, arrivalTime()); !errors.Is(err, impl.ErrDuplicateIssuer) {
		t.Fatalf("want ErrDuplicateIssuer, got %v", err)
	}
}

func TestRegisterIssuerRejectsEmpty(t *testing.T) {
	l := impl.NewLogoutArrival(5 * time.Minute)
	if err := l.RegisterIssuer("", arrivalTime()); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestStartSessionCreatesActive(t *testing.T) {
	l := newArrival(t)
	now := arrivalTime()
	if err := l.StartSession("sess-1", testIssuer, "a", "u", now); err != nil {
		t.Fatalf("start session: %v", err)
	}
	st, ok := l.SessionState("sess-1")
	if !ok {
		t.Fatal("sess-1 should exist")
	}
	if st.State != "active" {
		t.Fatalf("state = %q, want active", st.State)
	}
	if st.SID != "a" || st.Subject != "u" {
		t.Fatalf("session = %+v", st)
	}
}

func TestStartSessionRejectsDuplicate(t *testing.T) {
	l := newArrival(t)
	now := arrivalTime()
	if err := l.StartSession("sess-1", testIssuer, "a", "u", now); err != nil {
		t.Fatalf("first start: %v", err)
	}
	if err := l.StartSession("sess-1", testIssuer, "b", "u", now); !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("want ErrSessionExists, got %v", err)
	}
}

func TestStartSessionRejectsUnknownIssuer(t *testing.T) {
	l := impl.NewLogoutArrival(5 * time.Minute)
	err := l.StartSession("sess-1", testIssuer, "a", "u", arrivalTime())
	if !errors.Is(err, impl.ErrUnknownIssuer) {
		t.Fatalf("want ErrUnknownIssuer, got %v", err)
	}
}

func TestApplyRevokesBySID(t *testing.T) {
	l := newArrival(t)
	now := arrivalTime()
	if err := l.StartSession("s-1", testIssuer, "a", "u", now); err != nil {
		t.Fatalf("start session: %v", err)
	}
	res, err := l.Apply(logoutToken("J-1", "a", ""), now)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !res.Applied {
		t.Fatal("apply should be recorded")
	}
	if res.RevokedSessions != 1 {
		t.Fatalf("revoked sessions = %d, want 1", res.RevokedSessions)
	}
	if _, ok := l.Tombstone("sid:a"); !ok {
		t.Fatal("tombstone sid:a should exist")
	}
	st, _ := l.SessionState("s-1")
	if st.State != "revoked" {
		t.Fatalf("state = %q, want revoked", st.State)
	}
}

func TestApplyBySubjectRevokesAll(t *testing.T) {
	l := newArrival(t)
	now := arrivalTime()
	sessions := []struct {
		id, sid, subject string
	}{
		{"s-1", "a", "u"},
		{"s-2", "b", "u"},
		{"s-3", "c", "v"},
	}
	for _, s := range sessions {
		if err := l.StartSession(s.id, testIssuer, s.sid, s.subject, now); err != nil {
			t.Fatalf("start %s: %v", s.id, err)
		}
	}
	res, err := l.Apply(logoutToken("J-2", "", "u"), now)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if res.RevokedSessions != 2 {
		t.Fatalf("revoked sessions = %d, want 2", res.RevokedSessions)
	}
	for _, id := range []string{"s-1", "s-2"} {
		st, _ := l.SessionState(id)
		if st.State != "revoked" {
			t.Fatalf("%s state = %q, want revoked", id, st.State)
		}
	}
	if st, _ := l.SessionState("s-3"); st.State != "active" {
		t.Fatalf("s-3 state = %q, want active", st.State)
	}
}

func TestApplyUnknownIssuer(t *testing.T) {
	l := newArrival(t)
	token := impl.LogoutToken{Issuer: "https://other.example", JTI: "J-1", SID: "a"}
	if _, err := l.Apply(token, arrivalTime()); !errors.Is(err, impl.ErrUnknownIssuer) {
		t.Fatalf("want ErrUnknownIssuer, got %v", err)
	}
}

func TestApplyRejectsMissingKeys(t *testing.T) {
	l := newArrival(t)
	now := arrivalTime()
	if _, err := l.Apply(impl.LogoutToken{Issuer: testIssuer, SID: "a"}, now); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("missing jti: want ErrInvalidInput, got %v", err)
	}
	if _, err := l.Apply(impl.LogoutToken{Issuer: testIssuer, JTI: "J-1"}, now); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("missing sid/sub: want ErrInvalidInput, got %v", err)
	}
}

func TestApplyRecordsAudit(t *testing.T) {
	l := newArrival(t)
	now := arrivalTime()
	if err := l.StartSession("s-1", testIssuer, "a", "u", now); err != nil {
		t.Fatalf("start session: %v", err)
	}
	if _, err := l.Apply(logoutToken("J-3", "a", ""), now); err != nil {
		t.Fatalf("apply: %v", err)
	}
	audit := l.Audit()
	if len(audit) != 1 {
		t.Fatalf("audit entries = %d, want 1", len(audit))
	}
	if audit[0].JTI != "J-3" {
		t.Fatalf("audit jti = %q, want J-3", audit[0].JTI)
	}
	if len(audit[0].Tombstones) != 1 || audit[0].Tombstones[0] != "sid:a" {
		t.Fatalf("audit tombstones = %v, want [sid:a]", audit[0].Tombstones)
	}
}

func TestTombstoneRecordedAt(t *testing.T) {
	l := newArrival(t)
	now := arrivalTime()
	if err := l.StartSession("s-1", testIssuer, "a", "u", now); err != nil {
		t.Fatalf("start session: %v", err)
	}
	if _, err := l.Apply(logoutToken("J-4", "a", ""), now); err != nil {
		t.Fatalf("apply: %v", err)
	}
	info, ok := l.Tombstone("sid:a")
	if !ok {
		t.Fatal("tombstone should exist")
	}
	if !info.RecordedAt.Equal(now) {
		t.Fatalf("recorded at = %v, want %v", info.RecordedAt, now)
	}
}

func TestPruneRemovesExpired(t *testing.T) {
	l := impl.NewLogoutArrival(time.Minute)
	now := arrivalTime()
	if err := l.RegisterIssuer(testIssuer, now); err != nil {
		t.Fatalf("register issuer: %v", err)
	}
	if err := l.StartSession("s-1", testIssuer, "a", "u", now); err != nil {
		t.Fatalf("start session: %v", err)
	}
	if _, err := l.Apply(logoutToken("J-5", "a", ""), now); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if got := l.Prune(now.Add(2 * time.Minute)); got != 1 {
		t.Fatalf("pruned = %d, want 1", got)
	}
	if _, ok := l.Tombstone("sid:a"); ok {
		t.Fatal("expired tombstone should be gone")
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	l := newArrival(t)
	now := arrivalTime()
	if err := l.StartSession("s-1", testIssuer, "a", "u", now); err != nil {
		t.Fatalf("start session: %v", err)
	}
	if _, err := l.Apply(logoutToken("J-6", "a", ""), now); err != nil {
		t.Fatalf("apply: %v", err)
	}
	snap := l.Snapshot()
	restored := impl.NewLogoutArrival(5 * time.Minute)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	st, ok := restored.SessionState("s-1")
	if !ok || st.State != "revoked" {
		t.Fatalf("session after restore = %+v, ok=%v", st, ok)
	}
	if _, ok := restored.Tombstone("sid:a"); !ok {
		t.Fatal("tombstone should survive restore")
	}
	if len(restored.Audit()) != 1 {
		t.Fatalf("audit after restore = %d, want 1", len(restored.Audit()))
	}
	if restored.Stats() != l.Stats() {
		t.Fatalf("stats after restore = %+v, want %+v", restored.Stats(), l.Stats())
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	l := impl.NewLogoutArrival(time.Minute)
	snap := impl.ArrivalSnapshot{Version: 99, Retention: time.Minute}
	if err := l.Restore(snap); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
