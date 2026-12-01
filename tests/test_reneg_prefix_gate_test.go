package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-net-09"
)

type fakeClock struct {
	t time.Time
}

func (c *fakeClock) Now() time.Time {
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.t = c.t.Add(d)
}

func newGate(t *testing.T, maxReneg, minIntervalMS int) (*impl.RenegPrefixGate, *fakeClock) {
	t.Helper()
	clk := &fakeClock{t: time.Unix(0, 0)}
	g, err := impl.NewRenegPrefixGate(impl.RenegConfig{
		MaxRenegotiations: maxReneg,
		MinIntervalMS:     minIntervalMS,
		Now:               clk.Now,
	})
	if err != nil {
		t.Fatalf("new gate: %v", err)
	}
	return g, clk
}

func completeInitial(t *testing.T, g *impl.RenegPrefixGate, client, server []byte) {
	t.Helper()
	if err := g.BeginInitial(impl.HelloInfo{HasRenegotiationInfo: true}); err != nil {
		t.Fatalf("begin initial: %v", err)
	}
	if err := g.CompleteInitial(
		impl.FinishedInfo{VerifyData: client},
		impl.FinishedInfo{VerifyData: server},
	); err != nil {
		t.Fatalf("complete initial: %v", err)
	}
}

func TestNewRejectsInvalidLimit(t *testing.T) {
	_, err := impl.NewRenegPrefixGate(impl.RenegConfig{MaxRenegotiations: 0})
	if !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("want ErrInvalidConfig, got %v", err)
	}
}

func TestBeginInitialWithRenegInfo(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	if err := g.BeginInitial(impl.HelloInfo{HasRenegotiationInfo: true}); err != nil {
		t.Fatalf("begin initial: %v", err)
	}
}

func TestBeginInitialWithSCSV(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	if err := g.BeginInitial(impl.HelloInfo{HasSCSV: true}); err != nil {
		t.Fatalf("begin initial with scsv: %v", err)
	}
}

func TestCompleteInitialCounts(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	completeInitial(t, g, []byte("client-12byt"), []byte("server-12byt"))
	if stats := g.Stats(); stats.InitialHandshakes != 1 {
		t.Fatalf("initial handshakes = %d, want 1", stats.InitialHandshakes)
	}
}

func TestDuplicateBeginInitialRejected(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	if err := g.BeginInitial(impl.HelloInfo{HasRenegotiationInfo: true}); err != nil {
		t.Fatalf("begin initial: %v", err)
	}
	if err := g.BeginInitial(impl.HelloInfo{HasRenegotiationInfo: true}); !errors.Is(err, impl.ErrAlreadyInitialized) {
		t.Fatalf("want ErrAlreadyInitialized, got %v", err)
	}
}

func TestBeginRenegWithExactBinding(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	client := []byte("client-12byt")
	completeInitial(t, g, client, []byte("server-12byt"))
	err := g.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: client})
	if err != nil {
		t.Fatalf("begin reneg: %v", err)
	}
}

func TestBeginRenegMismatchedBinding(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	client := []byte("client-12byt")
	completeInitial(t, g, client, []byte("server-12byt"))
	bad := []byte("xclient-12byt")
	err := g.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: bad})
	if !errors.Is(err, impl.ErrRenegMismatch) {
		t.Fatalf("want ErrRenegMismatch, got %v", err)
	}
	if stats := g.Stats(); stats.Aborted != 1 {
		t.Fatalf("aborted = %d, want 1", stats.Aborted)
	}
}

func TestRenegMissingExtensionRejected(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	completeInitial(t, g, []byte("client-12byt"), []byte("server-12byt"))
	err := g.BeginReneg(impl.HelloInfo{})
	if !errors.Is(err, impl.ErrRenegMissingExtension) {
		t.Fatalf("want ErrRenegMissingExtension, got %v", err)
	}
}

func TestCompleteRenegWithoutBeginRejected(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	completeInitial(t, g, []byte("client-12byt"), []byte("server-12byt"))
	_, err := g.CompleteReneg(
		impl.FinishedInfo{VerifyData: []byte("next-client-")},
		impl.FinishedInfo{VerifyData: []byte("next-server-")},
	)
	if !errors.Is(err, impl.ErrNoRenegInProgress) {
		t.Fatalf("want ErrNoRenegInProgress, got %v", err)
	}
}

func TestCompleteRenegCounts(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	client := []byte("client-12byt")
	completeInitial(t, g, client, []byte("server-12byt"))
	if err := g.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: client}); err != nil {
		t.Fatalf("begin reneg: %v", err)
	}
	if _, err := g.CompleteReneg(
		impl.FinishedInfo{VerifyData: []byte("next-client-")},
		impl.FinishedInfo{VerifyData: []byte("next-server-")},
	); err != nil {
		t.Fatalf("complete reneg: %v", err)
	}
	if n := g.RenegCount(); n != 1 {
		t.Fatalf("reneg count = %d, want 1", n)
	}
	if stats := g.Stats(); stats.Renegotiations != 1 {
		t.Fatalf("renegotiations = %d, want 1", stats.Renegotiations)
	}
}

func TestRenegTooSoonRejected(t *testing.T) {
	g, clk := newGate(t, 3, 10000)
	client := []byte("client-12byt")
	completeInitial(t, g, client, []byte("server-12byt"))
	clk.advance(time.Second)
	err := g.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: client})
	if !errors.Is(err, impl.ErrRenegTooFrequent) {
		t.Fatalf("want ErrRenegTooFrequent, got %v", err)
	}
}

func TestRenegCountAcrossIntervals(t *testing.T) {
	g, clk := newGate(t, 3, 10000)
	client := []byte("client-12byt")
	completeInitial(t, g, client, []byte("server-12byt"))
	for i := 0; i < 2; i++ {
		clk.advance(11 * time.Second)
		if err := g.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: client}); err != nil {
			t.Fatalf("begin reneg %d: %v", i, err)
		}
		if _, err := g.CompleteReneg(
			impl.FinishedInfo{VerifyData: client},
			impl.FinishedInfo{VerifyData: []byte("server-12byt")},
		); err != nil {
			t.Fatalf("complete reneg %d: %v", i, err)
		}
	}
	if n := g.RenegCount(); n != 2 {
		t.Fatalf("reneg count = %d, want 2", n)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	client := []byte("client-12byt")
	completeInitial(t, g, client, []byte("server-12byt"))
	if err := g.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: client}); err != nil {
		t.Fatalf("begin reneg: %v", err)
	}
	nextClient := []byte("next-client-")
	if _, err := g.CompleteReneg(
		impl.FinishedInfo{VerifyData: nextClient},
		impl.FinishedInfo{VerifyData: []byte("next-server-")},
	); err != nil {
		t.Fatalf("complete reneg: %v", err)
	}
	state, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Version != 1 {
		t.Fatalf("version = %d, want 1", state.Version)
	}
	restored, _ := newGate(t, 3, 0)
	if err := restored.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if n := restored.RenegCount(); n != 1 {
		t.Fatalf("restored count = %d, want 1", n)
	}
	if err := restored.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: nextClient}); err != nil {
		t.Fatalf("restored begin reneg: %v", err)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	completeInitial(t, g, []byte("client-12byt"), []byte("server-12byt"))
	state, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	state.Version = 9
	if err := g.Restore(state); !errors.Is(err, impl.ErrSnapshotVersion) {
		t.Fatalf("want ErrSnapshotVersion, got %v", err)
	}
	if stats := g.Stats(); stats.InitialHandshakes != 1 {
		t.Fatalf("stats after failed restore = %+v", stats)
	}
}

func TestResetClearsState(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	completeInitial(t, g, []byte("client-12byt"), []byte("server-12byt"))
	g.Reset()
	if n := g.RenegCount(); n != 0 {
		t.Fatalf("count after reset = %d, want 0", n)
	}
	if stats := g.Stats(); stats != (impl.RenegStats{}) {
		t.Fatalf("stats after reset = %+v", stats)
	}
	err := g.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: []byte("client-12byt")})
	if !errors.Is(err, impl.ErrNotInitialized) {
		t.Fatalf("want ErrNotInitialized after reset, got %v", err)
	}
}
