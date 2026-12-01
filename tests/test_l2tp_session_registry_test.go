package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-net-13"
)

var openedAt = time.Date(2026, 5, 12, 22, 30, 0, 0, time.UTC)

func newRegistry() *impl.TunnelRegistry {
	return impl.NewTunnelRegistry(impl.TunnelConfig{SessionIDHigh: 32, IdleTimeout: 60 * time.Second})
}

func openEstablished(t *testing.T, r *impl.TunnelRegistry, local, remote uint16) {
	t.Helper()
	if _, err := r.OpenTunnel(local, remote, openedAt); err != nil {
		t.Fatalf("open tunnel: %v", err)
	}
	if _, err := r.Advance(local); err != nil {
		t.Fatalf("advance to sccrp: %v", err)
	}
	if _, err := r.Advance(local); err != nil {
		t.Fatalf("advance to established: %v", err)
	}
}

func TestOpenTunnelRegisters(t *testing.T) {
	r := newRegistry()
	tun, err := r.OpenTunnel(100, 900, openedAt)
	if err != nil {
		t.Fatalf("open tunnel: %v", err)
	}
	if tun.Local != 100 || tun.Remote != 900 {
		t.Fatalf("tunnel ids = %d/%d", tun.Local, tun.Remote)
	}
	if tun.State != "sccrq" {
		t.Fatalf("state = %q, want sccrq", tun.State)
	}
	if tun.SessionLimit != 32 {
		t.Fatalf("session limit = %d, want 32", tun.SessionLimit)
	}
	if !tun.OpenedAt.Equal(openedAt) || !tun.LastActive.Equal(openedAt) {
		t.Fatalf("times = %s/%s", tun.OpenedAt, tun.LastActive)
	}
	if got := r.Stats().Tunnels; got != 1 {
		t.Fatalf("tunnels = %d, want 1", got)
	}
}

func TestOpenTunnelRejectsZeroIDs(t *testing.T) {
	r := newRegistry()
	if _, err := r.OpenTunnel(0, 900, openedAt); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("local 0: want ErrInvalidInput, got %v", err)
	}
	if _, err := r.OpenTunnel(100, 0, openedAt); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("remote 0: want ErrInvalidInput, got %v", err)
	}
	if got := r.Stats().Tunnels; got != 0 {
		t.Fatalf("tunnels = %d, want 0", got)
	}
}

func TestOpenTunnelRejectsDuplicateLocal(t *testing.T) {
	r := newRegistry()
	if _, err := r.OpenTunnel(100, 900, openedAt); err != nil {
		t.Fatalf("first tunnel: %v", err)
	}
	if _, err := r.OpenTunnel(100, 901, openedAt); !errors.Is(err, impl.ErrTunnelConflict) {
		t.Fatalf("want ErrTunnelConflict, got %v", err)
	}
}

func TestAdvanceHandshake(t *testing.T) {
	r := newRegistry()
	if _, err := r.OpenTunnel(100, 900, openedAt); err != nil {
		t.Fatalf("open tunnel: %v", err)
	}
	step, err := r.Advance(100)
	if err != nil {
		t.Fatalf("first advance: %v", err)
	}
	if step.State != "sccrp" {
		t.Fatalf("state = %q, want sccrp", step.State)
	}
	step, err = r.Advance(100)
	if err != nil {
		t.Fatalf("second advance: %v", err)
	}
	if step.State != "established" {
		t.Fatalf("state = %q, want established", step.State)
	}
	if _, err := r.Advance(100); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("third advance: want ErrInvalidState, got %v", err)
	}
}

func TestOpenSessionRequiresEstablished(t *testing.T) {
	r := newRegistry()
	if _, err := r.OpenTunnel(100, 900, openedAt); err != nil {
		t.Fatalf("open tunnel: %v", err)
	}
	if _, err := r.OpenSession(100, 1, 10); !errors.Is(err, impl.ErrTunnelNotEstablished) {
		t.Fatalf("want ErrTunnelNotEstablished, got %v", err)
	}
	if _, err := r.Advance(100); err != nil {
		t.Fatalf("advance: %v", err)
	}
	if _, err := r.OpenSession(100, 1, 10); !errors.Is(err, impl.ErrTunnelNotEstablished) {
		t.Fatalf("sccrp: want ErrTunnelNotEstablished, got %v", err)
	}
	if _, err := r.Advance(100); err != nil {
		t.Fatalf("advance: %v", err)
	}
	if _, err := r.OpenSession(100, 1, 10); err != nil {
		t.Fatalf("established: %v", err)
	}
}

func TestOpenSessionRegisters(t *testing.T) {
	r := newRegistry()
	openEstablished(t, r, 100, 900)
	sess, err := r.OpenSession(100, 1, 10)
	if err != nil {
		t.Fatalf("open session: %v", err)
	}
	if sess.Tunnel != 100 || sess.Local != 1 || sess.Remote != 10 {
		t.Fatalf("session = %+v", sess)
	}
	if got := r.Active(100); got != 1 {
		t.Fatalf("active = %d, want 1", got)
	}
	if got := len(r.Sessions(100)); got != 1 {
		t.Fatalf("sessions = %d, want 1", got)
	}
	if got := r.Stats().Sessions; got != 1 {
		t.Fatalf("stats sessions = %d, want 1", got)
	}
}

func TestOpenSessionRejectsDuplicateLocal(t *testing.T) {
	r := newRegistry()
	openEstablished(t, r, 100, 900)
	if _, err := r.OpenSession(100, 1, 10); err != nil {
		t.Fatalf("first session: %v", err)
	}
	if _, err := r.OpenSession(100, 1, 11); !errors.Is(err, impl.ErrSessionConflict) {
		t.Fatalf("want ErrSessionConflict, got %v", err)
	}
}

func TestOpenSessionRejectsOutOfRange(t *testing.T) {
	r := newRegistry()
	openEstablished(t, r, 100, 900)
	if _, err := r.OpenSession(100, 1, 33); !errors.Is(err, impl.ErrSessionOwnerMismatch) {
		t.Fatalf("want ErrSessionOwnerMismatch, got %v", err)
	}
	if got := r.Active(100); got != 0 {
		t.Fatalf("active = %d, want 0", got)
	}
}

func TestKeepaliveUnknownTunnel(t *testing.T) {
	r := newRegistry()
	if err := r.Keepalive(404, openedAt); !errors.Is(err, impl.ErrUnknownTunnel) {
		t.Fatalf("want ErrUnknownTunnel, got %v", err)
	}
}

func TestKeepaliveRequiresEstablished(t *testing.T) {
	r := newRegistry()
	if _, err := r.OpenTunnel(100, 900, openedAt); err != nil {
		t.Fatalf("open tunnel: %v", err)
	}
	if err := r.Keepalive(100, openedAt.Add(time.Second)); !errors.Is(err, impl.ErrTunnelNotEstablished) {
		t.Fatalf("want ErrTunnelNotEstablished, got %v", err)
	}
}

func TestKeepaliveUpdatesActivity(t *testing.T) {
	r := newRegistry()
	openEstablished(t, r, 100, 900)
	if _, err := r.OpenSession(100, 1, 10); err != nil {
		t.Fatalf("open session: %v", err)
	}
	aliveAt := openedAt.Add(20 * time.Second)
	if err := r.Keepalive(100, aliveAt); err != nil {
		t.Fatalf("keepalive: %v", err)
	}
	tun, ok := r.Tunnel(100)
	if !ok {
		t.Fatal("tunnel disappeared")
	}
	if !tun.LastActive.Equal(aliveAt) {
		t.Fatalf("last active = %s, want %s", tun.LastActive, aliveAt)
	}
	if tun.Keepalives != 1 {
		t.Fatalf("keepalives = %d, want 1", tun.Keepalives)
	}
}

func TestCloseSession(t *testing.T) {
	r := newRegistry()
	openEstablished(t, r, 100, 900)
	if _, err := r.OpenSession(100, 1, 10); err != nil {
		t.Fatalf("open session: %v", err)
	}
	if err := r.CloseSession(100, 1); err != nil {
		t.Fatalf("close session: %v", err)
	}
	if got := r.Active(100); got != 0 {
		t.Fatalf("active = %d, want 0", got)
	}
	if err := r.CloseSession(100, 1); !errors.Is(err, impl.ErrUnknownSession) {
		t.Fatalf("second close: want ErrUnknownSession, got %v", err)
	}
	if err := r.CloseSession(404, 1); !errors.Is(err, impl.ErrUnknownTunnel) {
		t.Fatalf("unknown tunnel: want ErrUnknownTunnel, got %v", err)
	}
}

func TestCloseTunnelCascades(t *testing.T) {
	r := newRegistry()
	openEstablished(t, r, 100, 900)
	if _, err := r.OpenSession(100, 1, 10); err != nil {
		t.Fatalf("first session: %v", err)
	}
	if _, err := r.OpenSession(100, 2, 11); err != nil {
		t.Fatalf("second session: %v", err)
	}
	if err := r.CloseTunnel(100); err != nil {
		t.Fatalf("close tunnel: %v", err)
	}
	if got := r.Active(100); got != 0 {
		t.Fatalf("active = %d, want 0", got)
	}
	if _, ok := r.Tunnel(100); ok {
		t.Fatal("closed tunnel should not resolve")
	}
	st := r.Stats()
	if st.Sessions != 0 || st.Tunnels != 0 || st.Closed != 1 {
		t.Fatalf("stats = %+v", st)
	}
	if err := r.CloseTunnel(100); !errors.Is(err, impl.ErrTunnelClosed) {
		t.Fatalf("second close: want ErrTunnelClosed, got %v", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	r := newRegistry()
	openEstablished(t, r, 100, 900)
	if _, err := r.OpenSession(100, 1, 10); err != nil {
		t.Fatalf("open session: %v", err)
	}
	snap, err := r.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := newRegistry()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	tun, ok := restored.Tunnel(100)
	if !ok {
		t.Fatal("tunnel missing after restore")
	}
	if tun.State != "established" || tun.Remote != 900 {
		t.Fatalf("tunnel = %+v", tun)
	}
	if got := restored.Active(100); got != 1 {
		t.Fatalf("active = %d, want 1", got)
	}
	if err := restored.Keepalive(100, openedAt.Add(5*time.Second)); err != nil {
		t.Fatalf("keepalive after restore: %v", err)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	r := newRegistry()
	if err := r.Restore(impl.RegistryState{Version: 5}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
