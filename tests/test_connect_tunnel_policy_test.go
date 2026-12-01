package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-net-04"
)

var tunnelTick = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func newArbiter() *impl.TunnelArbiter {
	return impl.NewTunnelArbiter(impl.TunnelConfig{
		AllowedPorts: []int{443, 8443},
		ACL: map[string][]string{
			"alice": {"*.corp.example", "api.partner.example"},
			"bob":   {"*.corp.example"},
		},
		DenyCIDRs:      []string{"10.0.0.0/8"},
		AllowLiteralIP: false,
		MaxPerUser:     5,
		IdleTimeout:    5 * time.Minute,
	})
}

func mustGrant(t *testing.T, a *impl.TunnelArbiter, user, authority string) impl.TunnelGrant {
	t.Helper()
	grant, err := a.Grant(user, authority, tunnelTick)
	if err != nil {
		t.Fatalf("grant %s %s: %v", user, authority, err)
	}
	return grant
}

func TestGrantReturnsPendingTunnel(t *testing.T) {
	a := newArbiter()
	grant := mustGrant(t, a, "alice", "api.corp.example:443")
	if grant.ID != "t1" || grant.State != "pending" || grant.Host != "api.corp.example" || grant.Port != 443 {
		t.Fatalf("grant = %+v", grant)
	}
	if got := a.Active("alice"); got != 0 {
		t.Fatalf("active = %d, want 0 for pending tunnel", got)
	}
	stats := a.Stats()
	if stats.Granted != 1 || stats.Allocated != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestResolveHookEstablishesTunnel(t *testing.T) {
	a := newArbiter()
	grant := mustGrant(t, a, "alice", "api.corp.example:443")
	if err := a.ResolveHook("api.corp.example:443", []string{"192.0.2.10"}); err != nil {
		t.Fatalf("resolve hook: %v", err)
	}
	view, err := a.Inspect(grant.ID)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if view.State != "established" {
		t.Fatalf("state = %q, want established", view.State)
	}
	if got := a.Active("alice"); got != 1 {
		t.Fatalf("active = %d, want 1", got)
	}
	if stats := a.Stats(); stats.Resolved != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestPortDenied(t *testing.T) {
	a := newArbiter()
	if _, err := a.Grant("alice", "api.corp.example:80", tunnelTick); !errors.Is(err, impl.ErrPortDenied) {
		t.Fatalf("grant = %v, want ErrPortDenied", err)
	}
	if stats := a.Stats(); stats.Allocated != 0 || stats.Granted != 0 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestInvalidAuthorityRejected(t *testing.T) {
	a := newArbiter()
	if _, err := a.Grant("alice", "api.corp.example", tunnelTick); !errors.Is(err, impl.ErrInvalidAuthority) {
		t.Fatalf("no port = %v, want ErrInvalidAuthority", err)
	}
	if _, err := a.Grant("alice", "api.corp.example:0", tunnelTick); !errors.Is(err, impl.ErrInvalidAuthority) {
		t.Fatalf("zero port = %v, want ErrInvalidAuthority", err)
	}
}

func TestLiteralIPDenied(t *testing.T) {
	a := newArbiter()
	if _, err := a.Grant("alice", "192.0.2.10:443", tunnelTick); !errors.Is(err, impl.ErrLiteralIPDenied) {
		t.Fatalf("grant = %v, want ErrLiteralIPDenied", err)
	}
}

func TestUnknownSubjectRejected(t *testing.T) {
	a := newArbiter()
	if _, err := a.Grant("mallory", "api.corp.example:443", tunnelTick); !errors.Is(err, impl.ErrUserNotAllowed) {
		t.Fatalf("grant = %v, want ErrUserNotAllowed", err)
	}
}

func TestTargetOutsideACLRejected(t *testing.T) {
	a := newArbiter()
	if _, err := a.Grant("alice", "evil.example:443", tunnelTick); !errors.Is(err, impl.ErrTargetNotAllowed) {
		t.Fatalf("grant = %v, want ErrTargetNotAllowed", err)
	}
}

func TestWildcardACLRequiresSubdomain(t *testing.T) {
	a := newArbiter()
	if _, err := a.Grant("alice", "a.b.corp.example:443", tunnelTick); err != nil {
		t.Fatalf("subdomain grant: %v", err)
	}
	if _, err := a.Grant("alice", "corp.example:443", tunnelTick); !errors.Is(err, impl.ErrTargetNotAllowed) {
		t.Fatalf("apex grant = %v, want ErrTargetNotAllowed", err)
	}
}

func TestReleaseFreesSlot(t *testing.T) {
	a := newArbiter()
	grant := mustGrant(t, a, "alice", "api.corp.example:443")
	if err := a.ResolveHook("api.corp.example:443", []string{"192.0.2.10"}); err != nil {
		t.Fatalf("resolve hook: %v", err)
	}
	if err := a.Release(grant.ID); err != nil {
		t.Fatalf("release: %v", err)
	}
	if got := a.Active("alice"); got != 0 {
		t.Fatalf("active = %d, want 0", got)
	}
	if stats := a.Stats(); stats.Allocated != 0 || stats.Released != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if err := a.Release(grant.ID); !errors.Is(err, impl.ErrUnknownTunnel) {
		t.Fatalf("second release = %v, want ErrUnknownTunnel", err)
	}
}

func TestTunnelIDNeverReused(t *testing.T) {
	a := newArbiter()
	first := mustGrant(t, a, "alice", "api.corp.example:443")
	if err := a.ResolveHook("api.corp.example:443", []string{"192.0.2.10"}); err != nil {
		t.Fatalf("resolve hook: %v", err)
	}
	if err := a.Release(first.ID); err != nil {
		t.Fatalf("release: %v", err)
	}
	second := mustGrant(t, a, "alice", "api.corp.example:443")
	if second.ID == first.ID || second.ID != "t2" {
		t.Fatalf("ids = %q then %q, want t1 then t2", first.ID, second.ID)
	}
	if stats := a.Stats(); stats.Allocated != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestRevalidatePendingAndEstablished(t *testing.T) {
	a := newArbiter()
	grant := mustGrant(t, a, "alice", "api.corp.example:443")
	if err := a.Revalidate(grant.ID); !errors.Is(err, impl.ErrTunnelNotReady) {
		t.Fatalf("pending revalidate = %v, want ErrTunnelNotReady", err)
	}
	if err := a.ResolveHook("api.corp.example:443", []string{"192.0.2.10"}); err != nil {
		t.Fatalf("resolve hook: %v", err)
	}
	if err := a.Revalidate(grant.ID); err != nil {
		t.Fatalf("established revalidate: %v", err)
	}
}

func TestSetACLRevokesOnRevalidate(t *testing.T) {
	a := newArbiter()
	grant := mustGrant(t, a, "alice", "api.corp.example:443")
	if err := a.ResolveHook("api.corp.example:443", []string{"192.0.2.10"}); err != nil {
		t.Fatalf("resolve hook: %v", err)
	}
	if err := a.SetACL("alice", []string{"*.other.example"}); err != nil {
		t.Fatalf("set acl: %v", err)
	}
	if err := a.Revalidate(grant.ID); !errors.Is(err, impl.ErrGrantRevoked) {
		t.Fatalf("revalidate = %v, want ErrGrantRevoked", err)
	}
	if got := a.Active("alice"); got != 0 {
		t.Fatalf("active = %d, want 0", got)
	}
	if _, err := a.Inspect(grant.ID); !errors.Is(err, impl.ErrUnknownTunnel) {
		t.Fatalf("inspect revoked = %v, want ErrUnknownTunnel", err)
	}
	if stats := a.Stats(); stats.Revoked != 1 || stats.Allocated != 0 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestSweepIdleReclaimsExpiredTunnel(t *testing.T) {
	a := newArbiter()
	grant := mustGrant(t, a, "alice", "api.corp.example:443")
	if err := a.ResolveHook("api.corp.example:443", []string{"192.0.2.10"}); err != nil {
		t.Fatalf("resolve hook: %v", err)
	}
	if ids := a.SweepIdle(tunnelTick.Add(4*time.Minute + 59*time.Second)); len(ids) != 0 {
		t.Fatalf("early sweep = %v, want empty", ids)
	}
	ids := a.SweepIdle(tunnelTick.Add(5*time.Minute + time.Second))
	if len(ids) != 1 || ids[0] != grant.ID {
		t.Fatalf("sweep = %v, want [%s]", ids, grant.ID)
	}
	if got := a.Active("alice"); got != 0 {
		t.Fatalf("active = %d, want 0", got)
	}
	if stats := a.Stats(); stats.Swept != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestSnapshotRestoreKeepsTunnels(t *testing.T) {
	a := newArbiter()
	grant := mustGrant(t, a, "alice", "api.corp.example:443")
	if err := a.ResolveHook("api.corp.example:443", []string{"192.0.2.10"}); err != nil {
		t.Fatalf("resolve hook: %v", err)
	}
	state, err := a.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	a.Reset()
	if got := a.Active("alice"); got != 0 {
		t.Fatalf("active after reset = %d, want 0", got)
	}
	if err := a.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	view, err := a.Inspect(grant.ID)
	if err != nil || view.State != "established" {
		t.Fatalf("inspect after restore = %+v, %v", view, err)
	}
	if got := a.Active("alice"); got != 1 {
		t.Fatalf("active = %d, want 1", got)
	}
	state.Version = 9
	if err := a.Restore(state); !errors.Is(err, impl.ErrSnapshotVersion) {
		t.Fatalf("restore = %v, want ErrSnapshotVersion", err)
	}
	if got := a.Active("alice"); got != 1 {
		t.Fatalf("active after rejected restore = %d, want 1", got)
	}
}

func TestStatsAndReset(t *testing.T) {
	a := newArbiter()
	grant := mustGrant(t, a, "alice", "api.corp.example:443")
	if err := a.ResolveHook("api.corp.example:443", []string{"192.0.2.10"}); err != nil {
		t.Fatalf("resolve hook: %v", err)
	}
	if err := a.Release(grant.ID); err != nil {
		t.Fatalf("release: %v", err)
	}
	stats := a.Stats()
	if stats.Granted != 1 || stats.Resolved != 1 || stats.Released != 1 || stats.Allocated != 0 {
		t.Fatalf("stats = %+v", stats)
	}
	a.Reset()
	if stats := a.Stats(); stats != (impl.TunnelStats{}) {
		t.Fatalf("reset stats = %+v", stats)
	}
	if got := a.Active("alice"); got != 0 {
		t.Fatalf("active = %d, want 0", got)
	}
	fresh := mustGrant(t, a, "alice", "api.corp.example:443")
	if fresh.ID != "t1" {
		t.Fatalf("fresh id = %q, want t1 after reset", fresh.ID)
	}
}
