package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-net-11"
)

var baseTime = time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)

func newGuard() *impl.PasvGuard {
	return impl.NewPasvGuard(impl.PasvConfig{PortLow: 21000, PortHigh: 21003, TTL: 30 * time.Second})
}

func TestRequestAllocatesFromRange(t *testing.T) {
	g := newGuard()
	lease, err := g.Request("sess-1", "10.0.0.5", baseTime)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if lease.Port != 21000 {
		t.Fatalf("port = %d, want 21000", lease.Port)
	}
	if lease.ID != "lease-21000" {
		t.Fatalf("lease id = %q, want lease-21000", lease.ID)
	}
	if lease.Session != "sess-1" || lease.Peer != "10.0.0.5" {
		t.Fatalf("lease = %+v", lease)
	}
	if !lease.Expires.Equal(baseTime.Add(30 * time.Second)) {
		t.Fatalf("expires = %s, want %s", lease.Expires, baseTime.Add(30*time.Second))
	}
	if lease.Bound || lease.Renewals != 0 {
		t.Fatalf("fresh lease bound/renewals = %v/%d", lease.Bound, lease.Renewals)
	}
	st := g.Stats()
	if st.Leases != 1 || st.Sessions != 1 || st.Bound != 0 {
		t.Fatalf("stats = %+v", st)
	}
}

func TestRequestDistinctPorts(t *testing.T) {
	g := newGuard()
	first, err := g.Request("sess-1", "10.0.0.5", baseTime)
	if err != nil {
		t.Fatalf("first request: %v", err)
	}
	second, err := g.Request("sess-2", "10.0.0.6", baseTime)
	if err != nil {
		t.Fatalf("second request: %v", err)
	}
	if first.Port == second.Port {
		t.Fatalf("both sessions got port %d", first.Port)
	}
	if second.Port != 21001 {
		t.Fatalf("second port = %d, want 21001", second.Port)
	}
	if _, ok := g.Lookup(second.Port); !ok {
		t.Fatalf("lookup port %d failed", second.Port)
	}
	if got := g.Stats().Sessions; got != 2 {
		t.Fatalf("sessions = %d, want 2", got)
	}
}

func TestRequestRejectsMissingFields(t *testing.T) {
	g := newGuard()
	if _, err := g.Request("", "10.0.0.5", baseTime); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty session: want ErrInvalidInput, got %v", err)
	}
	if _, err := g.Request("sess-1", "", baseTime); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty peer: want ErrInvalidInput, got %v", err)
	}
	if got := g.Stats().Leases; got != 0 {
		t.Fatalf("leases = %d, want 0", got)
	}
}

func TestAcceptMarksBound(t *testing.T) {
	g := newGuard()
	lease, err := g.Request("sess-1", "10.0.0.5", baseTime)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if err := g.Accept(lease.ID, "10.0.0.5", baseTime.Add(time.Second)); err != nil {
		t.Fatalf("accept: %v", err)
	}
	stored, ok := g.Lookup(lease.Port)
	if !ok {
		t.Fatalf("lookup port %d failed", lease.Port)
	}
	if !stored.Bound {
		t.Fatal("lease should be bound after accept")
	}
	st := g.Stats()
	if st.Bound != 1 || st.Accepted != 1 {
		t.Fatalf("stats = %+v", st)
	}
}

func TestAcceptUnknownLease(t *testing.T) {
	g := newGuard()
	if err := g.Accept("lease-21999", "10.0.0.5", baseTime); !errors.Is(err, impl.ErrUnknownLease) {
		t.Fatalf("want ErrUnknownLease, got %v", err)
	}
}

func TestAcceptTwiceRejected(t *testing.T) {
	g := newGuard()
	lease, err := g.Request("sess-1", "10.0.0.5", baseTime)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if err := g.Accept(lease.ID, "10.0.0.5", baseTime); err != nil {
		t.Fatalf("first accept: %v", err)
	}
	if err := g.Accept(lease.ID, "10.0.0.5", baseTime.Add(time.Second)); !errors.Is(err, impl.ErrLeaseInUse) {
		t.Fatalf("second accept: want ErrLeaseInUse, got %v", err)
	}
}

func TestReleaseFreesPort(t *testing.T) {
	g := newGuard()
	first, err := g.Request("sess-1", "10.0.0.5", baseTime)
	if err != nil {
		t.Fatalf("first request: %v", err)
	}
	if _, err := g.Request("sess-2", "10.0.0.6", baseTime); err != nil {
		t.Fatalf("second request: %v", err)
	}
	if err := g.Release(first.ID); err != nil {
		t.Fatalf("release: %v", err)
	}
	if _, ok := g.Lookup(first.Port); ok {
		t.Fatalf("port %d should be free", first.Port)
	}
	again, err := g.Request("sess-3", "10.0.0.7", baseTime)
	if err != nil {
		t.Fatalf("third request: %v", err)
	}
	if again.Port != first.Port {
		t.Fatalf("reused port = %d, want %d", again.Port, first.Port)
	}
	if got := g.Stats().Leases; got != 2 {
		t.Fatalf("leases = %d, want 2", got)
	}
}

func TestReleaseUnknownLease(t *testing.T) {
	g := newGuard()
	if err := g.Release("lease-21003"); !errors.Is(err, impl.ErrUnknownLease) {
		t.Fatalf("want ErrUnknownLease, got %v", err)
	}
}

func TestRenewExtendsExpiry(t *testing.T) {
	g := newGuard()
	lease, err := g.Request("sess-1", "10.0.0.5", baseTime)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	renewAt := baseTime.Add(10 * time.Second)
	if err := g.Renew(lease.ID, renewAt); err != nil {
		t.Fatalf("renew: %v", err)
	}
	stored, ok := g.Lease(lease.ID)
	if !ok {
		t.Fatalf("lease %q disappeared", lease.ID)
	}
	if !stored.Expires.Equal(renewAt.Add(30 * time.Second)) {
		t.Fatalf("expires = %s, want %s", stored.Expires, renewAt.Add(30*time.Second))
	}
	if stored.Renewals != 1 {
		t.Fatalf("renewals = %d, want 1", stored.Renewals)
	}
	if got := g.Stats().Leases; got != 1 {
		t.Fatalf("leases = %d, want 1", got)
	}
}

func TestRenewExpiredLease(t *testing.T) {
	g := newGuard()
	lease, err := g.Request("sess-1", "10.0.0.5", baseTime)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if err := g.Renew(lease.ID, baseTime.Add(31*time.Second)); !errors.Is(err, impl.ErrLeaseExpired) {
		t.Fatalf("want ErrLeaseExpired, got %v", err)
	}
}

func TestAcceptExpiredLease(t *testing.T) {
	g := newGuard()
	lease, err := g.Request("sess-1", "10.0.0.5", baseTime)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if err := g.Accept(lease.ID, "10.0.0.5", baseTime.Add(30*time.Second)); !errors.Is(err, impl.ErrLeaseExpired) {
		t.Fatalf("want ErrLeaseExpired, got %v", err)
	}
	if got := g.Stats().Rejected; got != 1 {
		t.Fatalf("rejected = %d, want 1", got)
	}
}

func TestExpireReclaimsLeases(t *testing.T) {
	g := newGuard()
	if _, err := g.Request("sess-1", "10.0.0.5", baseTime); err != nil {
		t.Fatalf("first request: %v", err)
	}
	if _, err := g.Request("sess-2", "10.0.0.6", baseTime); err != nil {
		t.Fatalf("second request: %v", err)
	}
	if got := g.Expire(baseTime.Add(29 * time.Second)); got != 0 {
		t.Fatalf("early expire = %d, want 0", got)
	}
	if got := g.Expire(baseTime.Add(30 * time.Second)); got != 2 {
		t.Fatalf("expire = %d, want 2", got)
	}
	if got := g.Stats().Leases; got != 0 {
		t.Fatalf("leases = %d, want 0", got)
	}
	if got := g.Stats().Expired; got != 2 {
		t.Fatalf("expired = %d, want 2", got)
	}
	if _, ok := g.Lookup(21000); ok {
		t.Fatal("expired port should not resolve")
	}
}

func TestLookupByPort(t *testing.T) {
	g := newGuard()
	lease, err := g.Request("sess-1", "10.0.0.5", baseTime)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	found, ok := g.Lookup(lease.Port)
	if !ok {
		t.Fatalf("lookup port %d failed", lease.Port)
	}
	if found.ID != lease.ID {
		t.Fatalf("lease id = %q, want %q", found.ID, lease.ID)
	}
	if _, ok := g.Lookup(21999); ok {
		t.Fatal("unknown port should not resolve")
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	g := newGuard()
	lease, err := g.Request("sess-1", "10.0.0.5", baseTime)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if err := g.Accept(lease.ID, "10.0.0.5", baseTime.Add(time.Second)); err != nil {
		t.Fatalf("accept: %v", err)
	}
	snap, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := newGuard()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	stored, ok := restored.Lease(lease.ID)
	if !ok {
		t.Fatalf("lease %q missing after restore", lease.ID)
	}
	if !stored.Bound || !stored.Expires.Equal(lease.Expires) {
		t.Fatalf("restored lease = %+v", stored)
	}
	if got := restored.Stats().Accepted; got != 1 {
		t.Fatalf("accepted = %d, want 1", got)
	}
	next, err := restored.Request("sess-2", "10.0.0.6", baseTime)
	if err != nil {
		t.Fatalf("request after restore: %v", err)
	}
	if next.Port != 21001 {
		t.Fatalf("port after restore = %d, want 21001", next.Port)
	}
}

func TestRestoreRejectsBadConfig(t *testing.T) {
	g := newGuard()
	if err := g.Restore(impl.PasvState{Version: 99}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 99: want ErrInvalidInput, got %v", err)
	}
	snap, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	snap.Config.TTL = 90 * time.Second
	if err := g.Restore(snap); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("changed ttl: want ErrInvalidInput, got %v", err)
	}
}
