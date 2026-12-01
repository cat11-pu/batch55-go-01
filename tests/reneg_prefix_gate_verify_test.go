package task

import (
	"bytes"
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-net-09"
)

func TestVerifyInvalidConfigNegativeInterval(t *testing.T) {
	if _, err := impl.NewRenegPrefixGate(impl.RenegConfig{MaxRenegotiations: 3, MinIntervalMS: -1}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("want ErrInvalidConfig for negative interval, got %v", err)
	}
	if _, err := impl.NewRenegPrefixGate(impl.RenegConfig{MaxRenegotiations: -1, MinIntervalMS: 0}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("want ErrInvalidConfig for non-positive limit, got %v", err)
	}
}

func TestVerifyNilClockDefaultsToTimeNow(t *testing.T) {
	g, err := impl.NewRenegPrefixGate(impl.RenegConfig{MaxRenegotiations: 1, MinIntervalMS: 0})
	if err != nil {
		t.Fatalf("new gate with nil clock: %v", err)
	}
	if err := g.BeginInitial(impl.HelloInfo{HasSCSV: true}); err != nil {
		t.Fatalf("begin initial: %v", err)
	}
	if err := g.CompleteInitial(
		impl.FinishedInfo{VerifyData: []byte("client-12byt")},
		impl.FinishedInfo{VerifyData: []byte("server-12byt")},
	); err != nil {
		t.Fatalf("complete initial: %v", err)
	}
}

func TestVerifyInitialMissingMarkerRejectedAndGateUsable(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	if err := g.BeginInitial(impl.HelloInfo{}); !errors.Is(err, impl.ErrRenegUnsupported) {
		t.Fatalf("want ErrRenegUnsupported, got %v", err)
	}
	if stats := g.Stats(); stats.InitialHandshakes != 0 {
		t.Fatalf("initial handshakes after reject = %d, want 0", stats.InitialHandshakes)
	}
	// A rejected registration must not leave a half-initialized gate behind.
	completeInitial(t, g, []byte("client-12byt"), []byte("server-12byt"))
	if stats := g.Stats(); stats.InitialHandshakes != 1 {
		t.Fatalf("InitialHandshakes = %d, want 1", stats.InitialHandshakes)
	}
}

func TestVerifyInitialNonEmptyRenegInfoRejected(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	err := g.BeginInitial(impl.HelloInfo{
		HasRenegotiationInfo: true,
		RenegotiationInfo:    []byte("attacker-prefix"),
	})
	if !errors.Is(err, impl.ErrRenegMismatch) {
		t.Fatalf("want ErrRenegMismatch, got %v", err)
	}
	if err := g.CompleteInitial(
		impl.FinishedInfo{VerifyData: []byte("client-12byt")},
		impl.FinishedInfo{VerifyData: []byte("server-12byt")},
	); !errors.Is(err, impl.ErrNotInitialized) {
		t.Fatalf("want ErrNotInitialized after rejected begin, got %v", err)
	}
}

func TestVerifyCompleteInitialWithoutBegin(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	err := g.CompleteInitial(
		impl.FinishedInfo{VerifyData: []byte("client-12byt")},
		impl.FinishedInfo{VerifyData: []byte("server-12byt")},
	)
	if !errors.Is(err, impl.ErrNotInitialized) {
		t.Fatalf("want ErrNotInitialized, got %v", err)
	}
}

func TestVerifyDuplicateCompleteInitial(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	completeInitial(t, g, []byte("client-12byt"), []byte("server-12byt"))
	err := g.CompleteInitial(
		impl.FinishedInfo{VerifyData: []byte("client-12byt")},
		impl.FinishedInfo{VerifyData: []byte("server-12byt")},
	)
	if !errors.Is(err, impl.ErrAlreadyInitialized) {
		t.Fatalf("want ErrAlreadyInitialized, got %v", err)
	}
	if stats := g.Stats(); stats.InitialHandshakes != 1 {
		t.Fatalf("InitialHandshakes = %d, want 1", stats.InitialHandshakes)
	}
}

func TestVerifyEmptyFinishedRejectedAtomically(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	if err := g.BeginInitial(impl.HelloInfo{HasRenegotiationInfo: true}); err != nil {
		t.Fatalf("begin initial: %v", err)
	}
	err := g.CompleteInitial(
		impl.FinishedInfo{VerifyData: []byte("")},
		impl.FinishedInfo{VerifyData: []byte("server-12byt")},
	)
	if !errors.Is(err, impl.ErrInvalidFinished) {
		t.Fatalf("want ErrInvalidFinished, got %v", err)
	}
	// No binding may have been written; a valid completion must still work.
	if err := g.CompleteInitial(
		impl.FinishedInfo{VerifyData: []byte("client-12byt")},
		impl.FinishedInfo{VerifyData: []byte("server-12byt")},
	); err != nil {
		t.Fatalf("valid completion after invalid finished: %v", err)
	}
	if err := g.BeginReneg(impl.HelloInfo{
		HasRenegotiationInfo: true,
		RenegotiationInfo:    []byte("client-12byt"),
	}); err != nil {
		t.Fatalf("reneg after atomic retry: %v", err)
	}
}

func TestVerifyBindingsAreCopied(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	client := []byte("client-12byt")
	server := []byte("server-12byt")
	completeInitial(t, g, client, server)
	for i := range client {
		client[i] = 'X'
	}
	for i := range server {
		server[i] = 'Y'
	}
	if err := g.BeginReneg(impl.HelloInfo{
		HasRenegotiationInfo: true,
		RenegotiationInfo:    []byte("client-12byt"),
	}); err != nil {
		t.Fatalf("gate must keep independent copies, got %v", err)
	}
}

func TestVerifyRenegMissingExtensionCountsAborted(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	completeInitial(t, g, []byte("client-12byt"), []byte("server-12byt"))
	if err := g.BeginReneg(impl.HelloInfo{HasSCSV: true}); !errors.Is(err, impl.ErrRenegMissingExtension) {
		t.Fatalf("SCSV-only reneg hello must not be accepted, got %v", err)
	}
	if stats := g.Stats(); stats.Aborted != 1 {
		t.Fatalf("Aborted = %d, want 1", stats.Aborted)
	}
}

func TestVerifyLengthAndByteMismatch(t *testing.T) {
	cases := []struct {
		name string
		bind []byte
	}{
		{"shorter", []byte("client-12by")},
		{"longer", []byte("client-12bytX")},
		{"same-length-different-byte", []byte("client-12bxt")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, _ := newGate(t, 3, 0)
			completeInitial(t, g, []byte("client-12byt"), []byte("server-12byt"))
			err := g.BeginReneg(impl.HelloInfo{
				HasRenegotiationInfo: true,
				RenegotiationInfo:    tc.bind,
			})
			if !errors.Is(err, impl.ErrRenegMismatch) {
				t.Fatalf("want ErrRenegMismatch, got %v", err)
			}
			if stats := g.Stats(); stats.Aborted != 1 {
				t.Fatalf("Aborted = %d, want 1", stats.Aborted)
			}
			// A failed begin must not occupy the in-progress slot.
			if err := g.BeginReneg(impl.HelloInfo{
				HasRenegotiationInfo: true,
				RenegotiationInfo:    []byte("client-12byt"),
			}); err != nil {
				t.Fatalf("retry with exact binding after rejection: %v", err)
			}
		})
	}
}

func TestVerifyRenegInProgressGuardsOrder(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	completeInitial(t, g, []byte("client-12byt"), []byte("server-12byt"))
	hello := impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: []byte("client-12byt")}
	if err := g.BeginReneg(hello); err != nil {
		t.Fatalf("first begin: %v", err)
	}
	if err := g.BeginReneg(hello); !errors.Is(err, impl.ErrRenegInProgress) {
		t.Fatalf("want ErrRenegInProgress, got %v", err)
	}
	if _, err := g.CompleteReneg(
		impl.FinishedInfo{VerifyData: []byte("next-client-")},
		impl.FinishedInfo{VerifyData: []byte("next-server-")},
	); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if _, err := g.CompleteReneg(
		impl.FinishedInfo{VerifyData: []byte("next-client-")},
		impl.FinishedInfo{VerifyData: []byte("next-server-")},
	); !errors.Is(err, impl.ErrNoRenegInProgress) {
		t.Fatalf("second complete want ErrNoRenegInProgress, got %v", err)
	}
}

func TestVerifyCompleteRenegEchoAndRotation(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	oldClient := []byte("client-12byt")
	oldServer := []byte("server-12byt")
	completeInitial(t, g, oldClient, oldServer)
	if err := g.BeginReneg(impl.HelloInfo{
		HasRenegotiationInfo: true,
		RenegotiationInfo:    append([]byte(nil), oldClient...),
	}); err != nil {
		t.Fatalf("begin: %v", err)
	}
	newClient := []byte("next-client-")
	newServer := []byte("next-server-")
	echo, err := g.CompleteReneg(
		impl.FinishedInfo{VerifyData: newClient},
		impl.FinishedInfo{VerifyData: newServer},
	)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	wantEcho := append(append([]byte(nil), oldClient...), oldServer...)
	if !bytes.Equal(echo, wantEcho) {
		t.Fatalf("echo = %q (%x), want %q (%x)", echo, echo, wantEcho, wantEcho)
	}
	echo[0] = 'Z'
	if err := g.BeginReneg(impl.HelloInfo{
		HasRenegotiationInfo: true,
		RenegotiationInfo:    oldClient,
	}); !errors.Is(err, impl.ErrRenegMismatch) {
		t.Fatalf("mutated echo must not alias stored binding; got %v", err)
	}
	if err := g.BeginReneg(impl.HelloInfo{
		HasRenegotiationInfo: true,
		RenegotiationInfo:    newClient,
	}); err != nil {
		t.Fatalf("rotated client binding must be accepted: %v", err)
	}
}

func TestVerifyCompleteRenegEmptyFinishedKeepsPending(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	completeInitial(t, g, []byte("client-12byt"), []byte("server-12byt"))
	if err := g.BeginReneg(impl.HelloInfo{
		HasRenegotiationInfo: true,
		RenegotiationInfo:    []byte("client-12byt"),
	}); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := g.CompleteReneg(
		impl.FinishedInfo{VerifyData: []byte("")},
		impl.FinishedInfo{VerifyData: []byte("next-server-")},
	); !errors.Is(err, impl.ErrInvalidFinished) {
		t.Fatalf("want ErrInvalidFinished, got %v", err)
	}
	echo, err := g.CompleteReneg(
		impl.FinishedInfo{VerifyData: []byte("next-client-")},
		impl.FinishedInfo{VerifyData: []byte("next-server-")},
	)
	if err != nil {
		t.Fatalf("retry completion: %v", err)
	}
	if want := "client-12bytserver-12byt"; string(echo) != want {
		t.Fatalf("echo = %q, want %q", echo, want)
	}
	if g.RenegCount() != 1 {
		t.Fatalf("count = %d, want 1", g.RenegCount())
	}
}

func TestVerifyLimitAndCounters(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	completeInitial(t, g, []byte("client-12byt"), []byte("server-12byt"))

	client := []byte("client-12byt")
	for i := 0; i < 3; i++ {
		if err := g.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: client}); err != nil {
			t.Fatalf("protected reneg %d begin: %v", i+1, err)
		}
		nextClient := []byte{byte('c' + i), 'l', 'i', 'e', 'n', 't', '-', '0', '0', '0', byte('1' + i), 'x'}
		nextServer := []byte{byte('s' + i), 'e', 'r', 'v', 'e', 'r', '-', '0', '0', '0', byte('1' + i), 'y'}
		if _, err := g.CompleteReneg(
			impl.FinishedInfo{VerifyData: nextClient},
			impl.FinishedInfo{VerifyData: nextServer},
		); err != nil {
			t.Fatalf("protected reneg %d complete: %v", i+1, err)
		}
		client = nextClient
	}
	if n := g.RenegCount(); n != 3 {
		t.Fatalf("RenegCount = %d, want 3", n)
	}
	if stats := g.Stats(); stats != (impl.RenegStats{InitialHandshakes: 1, Renegotiations: 3}) {
		t.Fatalf("stats after 3 protected renegs = %+v", stats)
	}

	err := g.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: client})
	if !errors.Is(err, impl.ErrRenegLimit) {
		t.Fatalf("want ErrRenegLimit on 4th, got %v", err)
	}
	stats := g.Stats()
	if stats.Renegotiations != 3 {
		t.Fatalf("renegotiations after limit = %d, want 3 (success count never cleared)", stats.Renegotiations)
	}
	if stats.LimitExceeded != 1 || stats.Aborted != 1 {
		t.Fatalf("limit stats = %+v, want LimitExceeded=1 Aborted=1", stats)
	}
	if g.RenegCount() != 3 {
		t.Fatalf("RenegCount after limit = %d, want 3", g.RenegCount())
	}
	// The rejected 4th attempt must not leave a pending reneg.
	if _, err := g.CompleteReneg(
		impl.FinishedInfo{VerifyData: []byte("still-new-c")},
		impl.FinishedInfo{VerifyData: []byte("still-new-s")},
	); !errors.Is(err, impl.ErrNoRenegInProgress) {
		t.Fatalf("complete after limit reject want ErrNoRenegInProgress, got %v", err)
	}
}

func TestVerifyTooFrequentCountersAndBaseline(t *testing.T) {
	g, clk := newGate(t, 3, 10000)
	completeInitial(t, g, []byte("client-12byt"), []byte("server-12byt"))
	clk.advance(time.Second)
	err := g.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: []byte("client-12byt")})
	if !errors.Is(err, impl.ErrRenegTooFrequent) {
		t.Fatalf("want ErrRenegTooFrequent, got %v", err)
	}
	stats := g.Stats()
	if stats.TooFrequent != 1 || stats.Aborted != 1 {
		t.Fatalf("frequent stats = %+v, want TooFrequent=1 Aborted=1", stats)
	}
	// The rejected attempt must not move the interval baseline.
	clk.advance(10 * time.Second)
	if err := g.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: []byte("client-12byt")}); err != nil {
		t.Fatalf("reneg after waiting full window: %v", err)
	}
	if _, err := g.CompleteReneg(
		impl.FinishedInfo{VerifyData: []byte("next-client-")},
		impl.FinishedInfo{VerifyData: []byte("next-server-")},
	); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if stats := g.Stats(); stats.Renegotiations != 1 || stats.TooFrequent != 1 || stats.Aborted != 1 {
		t.Fatalf("stats after successful reneg = %+v", stats)
	}
}

func TestVerifySnapshotFieldsAndMidRenegRestore(t *testing.T) {
	g, clk := newGate(t, 3, 0)
	client := []byte("client-12byt")
	server := []byte("server-12byt")
	completeInitial(t, g, client, server)

	state, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Version != 1 || !state.InitialStarted || !state.Initialized || state.RenegInProgress {
		t.Fatalf("initial snapshot flags wrong: %+v", state)
	}
	if !bytes.Equal(state.ClientVerify, client) || !bytes.Equal(state.ServerVerify, server) {
		t.Fatalf("snapshot bindings mismatch")
	}
	if state.Count != 0 || state.LastRenegMS != 0 {
		t.Fatalf("initial snapshot count/ms = %d/%d, want 0/0", state.Count, state.LastRenegMS)
	}

	if err := g.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: client}); err != nil {
		t.Fatalf("begin: %v", err)
	}
	clk.advance(5 * time.Second)
	mid, err := g.Snapshot()
	if err != nil {
		t.Fatalf("mid snapshot: %v", err)
	}
	if !mid.RenegInProgress {
		t.Fatalf("mid snapshot must carry in-progress flag")
	}

	restored, _ := newGate(t, 3, 0)
	if err := restored.Restore(mid); err != nil {
		t.Fatalf("restore mid: %v", err)
	}
	echo, err := restored.CompleteReneg(
		impl.FinishedInfo{VerifyData: []byte("next-client-")},
		impl.FinishedInfo{VerifyData: []byte("next-server-")},
	)
	if err != nil {
		t.Fatalf("complete after mid restore: %v", err)
	}
	if want := "client-12bytserver-12byt"; string(echo) != want {
		t.Fatalf("echo after restore = %q, want %q", echo, want)
	}
	if restored.RenegCount() != 1 {
		t.Fatalf("restored count = %d, want 1", restored.RenegCount())
	}
}

func TestVerifyRestoreReplacesStatsWholesaleAndFailedRestoreKeepsState(t *testing.T) {
	g, _ := newGate(t, 3, 0)
	completeInitial(t, g, []byte("client-12byt"), []byte("server-12byt"))
	if err := g.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: []byte("client-12byt")}); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := g.CompleteReneg(
		impl.FinishedInfo{VerifyData: []byte("next-client-")},
		impl.FinishedInfo{VerifyData: []byte("next-server-")},
	); err != nil {
		t.Fatalf("complete: %v", err)
	}
	good, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	other, _ := newGate(t, 5, 0)
	completeInitial(t, other, []byte("other-client-"), []byte("other-server-"))
	if err := other.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: []byte("wrong-binding")}); !errors.Is(err, impl.ErrRenegMismatch) {
		t.Fatalf("seed mismatch rejection: %v", err)
	}
	if stats := other.Stats(); stats.Aborted != 1 {
		t.Fatalf("seed Aborted = %d, want 1", stats.Aborted)
	}
	if err := other.Restore(good); err != nil {
		t.Fatalf("restore good: %v", err)
	}
	if stats := other.Stats(); stats.Renegotiations != 1 || stats.InitialHandshakes != 1 || stats.Aborted != 0 || stats.TooFrequent != 0 {
		t.Fatalf("restore must replace stats wholesale, got %+v", stats)
	}
	if err := other.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: []byte("next-client-")}); err != nil {
		t.Fatalf("restored binding rotation wrong: %v", err)
	}

	bad := good
	bad.Version = 42
	if err := g.Restore(bad); !errors.Is(err, impl.ErrSnapshotVersion) {
		t.Fatalf("want ErrSnapshotVersion, got %v", err)
	}
	if stats := g.Stats(); stats.Renegotiations != 1 {
		t.Fatalf("failed restore must keep counters, got %+v", stats)
	}
	if err := g.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: []byte("next-client-")}); err != nil {
		t.Fatalf("failed restore must keep bindings usable: %v", err)
	}
}

func TestVerifyResetThenFreshFlow(t *testing.T) {
	g, _ := newGate(t, 2, 0)
	completeInitial(t, g, []byte("client-12byt"), []byte("server-12byt"))
	g.Reset()
	if stats := g.Stats(); stats != (impl.RenegStats{}) {
		t.Fatalf("stats not zero after reset: %+v", stats)
	}
	if _, err := g.Snapshot(); err != nil {
		t.Fatalf("snapshot after reset: %v", err)
	}
	completeInitial(t, g, []byte("new-client-1"), []byte("new-server-1"))
	if err := g.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: []byte("new-client-1")}); err != nil {
		t.Fatalf("flow after reset: %v", err)
	}
}

func TestVerifyConcurrentStatsAndSnapshot(t *testing.T) {
	g, _ := newGate(t, 100, 0)
	completeInitial(t, g, []byte("client-12byt"), []byte("server-12byt"))

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				_ = g.Stats()
				_ = g.RenegCount()
				_, _ = g.Snapshot()
			}
		}()
	}
	for i := 0; i < 20; i++ {
		if err := g.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: []byte("client-12byt")}); err != nil {
			t.Fatalf("concurrent begin %d: %v", i, err)
		}
		if _, err := g.CompleteReneg(
			impl.FinishedInfo{VerifyData: []byte("client-12byt")},
			impl.FinishedInfo{VerifyData: []byte("server-12byt")},
		); err != nil {
			t.Fatalf("concurrent complete %d: %v", i, err)
		}
	}
	wg.Wait()
	if n := g.RenegCount(); n != 20 {
		t.Fatalf("reneg count = %d, want 20", n)
	}
}
