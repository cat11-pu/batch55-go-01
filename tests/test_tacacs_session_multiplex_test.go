package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-net-21"
)

func newMux(t *testing.T, cfg impl.MuxConfig) *impl.TacacsMux {
	t.Helper()
	if cfg.MaxSessions == 0 {
		cfg.MaxSessions = 8
	}
	if cfg.MaxBody == 0 {
		cfg.MaxBody = 256
	}
	if cfg.MaxInteractions == 0 {
		cfg.MaxInteractions = 4
	}
	return impl.NewTacacsMux(cfg)
}

func mustOpen(t *testing.T, m *impl.TacacsMux, user string, flags int) impl.SessionID {
	t.Helper()
	sid, err := m.OpenSession(user, flags)
	if err != nil {
		t.Fatalf("open session %q: %v", user, err)
	}
	return sid
}

func TestOpenSessionAllocatesDistinctIDs(t *testing.T) {
	m := newMux(t, impl.MuxConfig{MaxSessions: 4})
	first := mustOpen(t, m, "alice", impl.FlagAuthor)
	second := mustOpen(t, m, "bob", impl.FlagAcct)
	if first == 0 || second == 0 {
		t.Fatalf("session ids must be non-zero: %d %d", first, second)
	}
	if first == second {
		t.Fatalf("session ids must be distinct: %d", first)
	}
	if got := m.Active(); got != 2 {
		t.Fatalf("active = %d, want 2", got)
	}
	stats := m.Stats()
	if stats.Opened != 2 || stats.Sessions != 2 {
		t.Fatalf("stats = %+v, want opened=2 sessions=2", stats)
	}
}

func TestOpenSessionRejectsEmptyUser(t *testing.T) {
	m := newMux(t, impl.MuxConfig{})
	if _, err := m.OpenSession("", impl.FlagAuthor); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestOpenSessionEnforcesSessionLimit(t *testing.T) {
	m := newMux(t, impl.MuxConfig{MaxSessions: 2})
	mustOpen(t, m, "alice", impl.FlagAuthor)
	mustOpen(t, m, "bob", impl.FlagAuthor)
	if _, err := m.OpenSession("carol", impl.FlagAuthor); !errors.Is(err, impl.ErrTooManySessions) {
		t.Fatalf("want ErrTooManySessions, got %v", err)
	}
	if got := m.Active(); got != 2 {
		t.Fatalf("active = %d, want 2", got)
	}
}

func TestOpenSessionRejectsInvalidFlags(t *testing.T) {
	m := newMux(t, impl.MuxConfig{})
	if _, err := m.OpenSession("alice", 0); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("flags=0: want ErrInvalidInput, got %v", err)
	}
	if _, err := m.OpenSession("alice", 0x80); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("flags=0x80: want ErrInvalidInput, got %v", err)
	}
}

func TestSendRejectsUnknownSession(t *testing.T) {
	m := newMux(t, impl.MuxConfig{})
	if _, err := m.Send(impl.SessionID(99), 1, []byte("x")); !errors.Is(err, impl.ErrNoSession) {
		t.Fatalf("want ErrNoSession, got %v", err)
	}
}

func TestSendRejectsClosedSession(t *testing.T) {
	m := newMux(t, impl.MuxConfig{})
	sid := mustOpen(t, m, "alice", impl.FlagAuthor)
	if _, err := m.Send(sid, 1, []byte("x")); err != nil {
		t.Fatalf("send: %v", err)
	}
	if err := m.CloseSession(sid); err != nil {
		t.Fatalf("close: %v", err)
	}
	if got := m.Active(); got != 0 {
		t.Fatalf("active = %d, want 0", got)
	}
	if got := m.Stats().Closed; got != 1 {
		t.Fatalf("closed = %d, want 1", got)
	}
	if err := m.CloseSession(sid); !errors.Is(err, impl.ErrSessionClosed) {
		t.Fatalf("second close: want ErrSessionClosed, got %v", err)
	}
	if err := m.CloseSession(impl.SessionID(77)); !errors.Is(err, impl.ErrNoSession) {
		t.Fatalf("close unknown: want ErrNoSession, got %v", err)
	}
	if _, err := m.Send(sid, 2, []byte("x")); !errors.Is(err, impl.ErrSessionClosed) {
		t.Fatalf("send after close: want ErrSessionClosed, got %v", err)
	}
}

func TestSendRequiresIncreasingSeq(t *testing.T) {
	m := newMux(t, impl.MuxConfig{})
	sid := mustOpen(t, m, "alice", impl.FlagAuthor)
	if _, err := m.Send(sid, 3, []byte("x")); err != nil {
		t.Fatalf("send seq 3: %v", err)
	}
	if _, err := m.Send(sid, 3, []byte("x")); !errors.Is(err, impl.ErrSeqRegression) {
		t.Fatalf("repeat seq 3: want ErrSeqRegression, got %v", err)
	}
	if _, err := m.Send(sid, 2, []byte("x")); !errors.Is(err, impl.ErrSeqRegression) {
		t.Fatalf("seq 2: want ErrSeqRegression, got %v", err)
	}
	if _, err := m.Send(sid, 4, []byte("x")); err != nil {
		t.Fatalf("send seq 4: %v", err)
	}
}

func TestSendRejectsOversizedBody(t *testing.T) {
	m := newMux(t, impl.MuxConfig{MaxBody: 8})
	sid := mustOpen(t, m, "alice", impl.FlagAuthor)
	if _, err := m.Send(sid, 1, make([]byte, 9)); !errors.Is(err, impl.ErrBodyTooLarge) {
		t.Fatalf("want ErrBodyTooLarge, got %v", err)
	}
}

func TestSendEnforcesInteractionLimit(t *testing.T) {
	m := newMux(t, impl.MuxConfig{MaxInteractions: 2})
	sid := mustOpen(t, m, "alice", impl.FlagAuthor)
	if _, err := m.Send(sid, 1, []byte("a")); err != nil {
		t.Fatalf("send 1: %v", err)
	}
	if _, err := m.Send(sid, 2, []byte("b")); err != nil {
		t.Fatalf("send 2: %v", err)
	}
	if _, err := m.Send(sid, 3, []byte("c")); !errors.Is(err, impl.ErrTooManyInteractions) {
		t.Fatalf("send 3: want ErrTooManyInteractions, got %v", err)
	}
	delivery, err := m.OnResponse(sid, 2, impl.StatusOK, []byte("done"))
	if err != nil {
		t.Fatalf("response: %v", err)
	}
	if !delivery.Final {
		t.Fatalf("delivery must be final: %+v", delivery)
	}
	if _, err := m.Send(sid, 4, []byte("d")); err != nil {
		t.Fatalf("send after response: %v", err)
	}
}

func TestSendAssignsMonotonicRequestIDs(t *testing.T) {
	m := newMux(t, impl.MuxConfig{})
	first := mustOpen(t, m, "alice", impl.FlagAuthor)
	second := mustOpen(t, m, "bob", impl.FlagAcct)
	id1, err := m.Send(first, 1, []byte("a"))
	if err != nil {
		t.Fatalf("send 1: %v", err)
	}
	id2, err := m.Send(second, 1, []byte("b"))
	if err != nil {
		t.Fatalf("send 2: %v", err)
	}
	id3, err := m.Send(first, 2, []byte("c"))
	if err != nil {
		t.Fatalf("send 3: %v", err)
	}
	if id1 == 0 || !(id1 < id2 && id2 < id3) {
		t.Fatalf("request ids not increasing: %d %d %d", id1, id2, id3)
	}
	if got := m.Stats().Sent; got != 3 {
		t.Fatalf("sent = %d, want 3", got)
	}
}

func TestOnResponseDeliversFinalBody(t *testing.T) {
	m := newMux(t, impl.MuxConfig{})
	sid := mustOpen(t, m, "alice", impl.FlagAuthor)
	reqID, err := m.Send(sid, 1, []byte("request"))
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if err := m.FrameHeader(7); err != nil {
		t.Fatalf("frame header: %v", err)
	}
	delivery, err := m.OnResponse(sid, 1, impl.StatusOK, []byte("payload"))
	if err != nil {
		t.Fatalf("response: %v", err)
	}
	if string(delivery.Body) != "payload" {
		t.Fatalf("body = %q, want payload", string(delivery.Body))
	}
	if delivery.SessionID != sid || delivery.RequestID != reqID || delivery.Seq != 1 {
		t.Fatalf("delivery = %+v", delivery)
	}
	if !delivery.Final || delivery.Status != impl.StatusOK {
		t.Fatalf("final/status = %v/%d", delivery.Final, delivery.Status)
	}
	if got := m.Stats().Delivered; got != 1 {
		t.Fatalf("delivered = %d, want 1", got)
	}
}

func TestOnResponseRejectsUnknownSession(t *testing.T) {
	m := newMux(t, impl.MuxConfig{})
	if _, err := m.OnResponse(impl.SessionID(42), 1, impl.StatusOK, []byte("x")); !errors.Is(err, impl.ErrNoSession) {
		t.Fatalf("want ErrNoSession, got %v", err)
	}
}

func TestOnResponseSeqMismatchCounts(t *testing.T) {
	m := newMux(t, impl.MuxConfig{})
	sid := mustOpen(t, m, "alice", impl.FlagAuthor)
	if _, err := m.Send(sid, 5, []byte("request")); err != nil {
		t.Fatalf("send: %v", err)
	}
	if _, err := m.OnResponse(sid, 6, impl.StatusOK, []byte("x")); !errors.Is(err, impl.ErrSeqMismatch) {
		t.Fatalf("want ErrSeqMismatch, got %v", err)
	}
	if got := m.Stats().SeqErrors; got != 1 {
		t.Fatalf("seq errors = %d, want 1", got)
	}
}

func TestOnResponseContinueMarksNotFinal(t *testing.T) {
	m := newMux(t, impl.MuxConfig{})
	sid := mustOpen(t, m, "alice", impl.FlagAuthor)
	if _, err := m.Send(sid, 1, []byte("who")); err != nil {
		t.Fatalf("send: %v", err)
	}
	delivery, err := m.OnResponse(sid, 1, impl.StatusContinue, []byte("user?"))
	if err != nil {
		t.Fatalf("continue: %v", err)
	}
	if delivery.Final {
		t.Fatalf("continue delivery must not be final: %+v", delivery)
	}
	if delivery.Status != impl.StatusContinue {
		t.Fatalf("status = %d, want %d", delivery.Status, impl.StatusContinue)
	}
	if string(delivery.Body) != "user?" {
		t.Fatalf("body = %q, want user?", string(delivery.Body))
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	m := newMux(t, impl.MuxConfig{})
	first := mustOpen(t, m, "alice", impl.FlagAuthor)
	second := mustOpen(t, m, "bob", impl.FlagAcct)
	id1, err := m.Send(first, 1, []byte("a"))
	if err != nil {
		t.Fatalf("send 1: %v", err)
	}
	if _, err := m.Send(second, 1, []byte("b")); err != nil {
		t.Fatalf("send 2: %v", err)
	}
	snap, err := m.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := newMux(t, impl.MuxConfig{})
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Active(); got != 2 {
		t.Fatalf("active after restore = %d, want 2", got)
	}
	stats := restored.Stats()
	if stats.Sent != 2 || stats.Opened != 2 {
		t.Fatalf("stats after restore = %+v", stats)
	}
	id2, err := restored.Send(first, 2, []byte("c"))
	if err != nil {
		t.Fatalf("send after restore: %v", err)
	}
	if !(id2 > id1) {
		t.Fatalf("request id after restore = %d, want > %d", id2, id1)
	}
	if err := restored.Restore(impl.MuxState{Version: 99}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("bad version: want ErrInvalidInput, got %v", err)
	}
}
