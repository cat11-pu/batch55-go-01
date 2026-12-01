package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-net-08"
)

const (
	clientStrictExt = "kex-strict-c-v00@openssh.com"
	serverStrictExt = "kex-strict-s-v00@openssh.com"
)

func newGate(t *testing.T) *impl.StrictKexGate {
	t.Helper()
	g, err := impl.NewStrictKexGate(impl.KexConfig{
		AllowedKex: []string{"curve25519-sha256", "ecdh-sha2-nistp256"},
	})
	if err != nil {
		t.Fatalf("new gate: %v", err)
	}
	return g
}

func clientBothStrict() impl.KexInit {
	return impl.KexInit{
		Extensions:    []string{clientStrictExt},
		KexAlgorithms: []string{"curve25519-sha256"},
	}
}

func serverBothStrict() impl.KexInit {
	return impl.KexInit{
		Extensions:    []string{serverStrictExt},
		KexAlgorithms: []string{"curve25519-sha256"},
	}
}

func TestNewRejectsEmptyAllowedKex(t *testing.T) {
	_, err := impl.NewStrictKexGate(impl.KexConfig{})
	if !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("want ErrInvalidConfig, got %v", err)
	}
}

func TestClientInitDuplicateRejected(t *testing.T) {
	g := newGate(t)
	if err := g.ClientInit(clientBothStrict()); err != nil {
		t.Fatalf("client init: %v", err)
	}
	if err := g.ClientInit(clientBothStrict()); !errors.Is(err, impl.ErrDuplicateKexInit) {
		t.Fatalf("want ErrDuplicateKexInit, got %v", err)
	}
}

func TestNegotiateRequiresBothInits(t *testing.T) {
	g := newGate(t)
	if err := g.ClientInit(clientBothStrict()); err != nil {
		t.Fatalf("client init: %v", err)
	}
	if _, err := g.Negotiate(); !errors.Is(err, impl.ErrIncompleteKexInit) {
		t.Fatalf("want ErrIncompleteKexInit, got %v", err)
	}
}

func TestBothStrictEnablesStrict(t *testing.T) {
	g := newGate(t)
	if err := g.ClientInit(clientBothStrict()); err != nil {
		t.Fatalf("client init: %v", err)
	}
	if err := g.ServerInit(serverBothStrict()); err != nil {
		t.Fatalf("server init: %v", err)
	}
	neg, err := g.Negotiate()
	if err != nil {
		t.Fatalf("negotiate: %v", err)
	}
	if !neg.Strict || neg.Reason != impl.ReasonStrictEnabled {
		t.Fatalf("neg = %+v", neg)
	}
	if neg.Algorithm != "curve25519-sha256" {
		t.Fatalf("algorithm = %q", neg.Algorithm)
	}
	if stats := g.Stats(); stats.StrictEnabled != 1 || stats.Negotiations != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestNeitherStrictFallsBack(t *testing.T) {
	g := newGate(t)
	if err := g.ClientInit(impl.KexInit{KexAlgorithms: []string{"curve25519-sha256"}}); err != nil {
		t.Fatalf("client init: %v", err)
	}
	if err := g.ServerInit(impl.KexInit{KexAlgorithms: []string{"curve25519-sha256"}}); err != nil {
		t.Fatalf("server init: %v", err)
	}
	neg, err := g.Negotiate()
	if err != nil {
		t.Fatalf("negotiate: %v", err)
	}
	if neg.Strict || neg.Reason != impl.ReasonPeerUnsupported {
		t.Fatalf("neg = %+v", neg)
	}
	if stats := g.Stats(); stats.StrictFallbacks != 1 {
		t.Fatalf("fallbacks = %d, want 1", stats.StrictFallbacks)
	}
}

func TestNoCommonKexRejected(t *testing.T) {
	g, err := impl.NewStrictKexGate(impl.KexConfig{AllowedKex: []string{"curve25519-sha256"}})
	if err != nil {
		t.Fatalf("new gate: %v", err)
	}
	if err := g.ClientInit(impl.KexInit{KexAlgorithms: []string{"diffie-hellman-group14-sha256"}}); err != nil {
		t.Fatalf("client init: %v", err)
	}
	if err := g.ServerInit(impl.KexInit{KexAlgorithms: []string{"curve25519-sha256"}}); err != nil {
		t.Fatalf("server init: %v", err)
	}
	if _, err := g.Negotiate(); !errors.Is(err, impl.ErrNoCommonKex) {
		t.Fatalf("want ErrNoCommonKex, got %v", err)
	}
}

func TestNegotiatePicksClientPreference(t *testing.T) {
	g := newGate(t)
	if err := g.ClientInit(impl.KexInit{KexAlgorithms: []string{"ecdh-sha2-nistp256", "curve25519-sha256"}}); err != nil {
		t.Fatalf("client init: %v", err)
	}
	if err := g.ServerInit(impl.KexInit{KexAlgorithms: []string{"curve25519-sha256", "ecdh-sha2-nistp256"}}); err != nil {
		t.Fatalf("server init: %v", err)
	}
	neg, err := g.Negotiate()
	if err != nil {
		t.Fatalf("negotiate: %v", err)
	}
	if neg.Algorithm != "ecdh-sha2-nistp256" {
		t.Fatalf("algorithm = %q, want client first common", neg.Algorithm)
	}
}

func TestAcceptBeforeNegotiateRejected(t *testing.T) {
	g := newGate(t)
	if err := g.AcceptPacket(impl.PacketKex); !errors.Is(err, impl.ErrNotNegotiated) {
		t.Fatalf("want ErrNotNegotiated, got %v", err)
	}
}

func TestMatchedGuessConsumed(t *testing.T) {
	g := newGate(t)
	client := impl.KexInit{
		KexAlgorithms:         []string{"curve25519-sha256"},
		FirstKexPacketFollows: true,
		GuessedKex:            "curve25519-sha256",
	}
	if err := g.ClientInit(client); err != nil {
		t.Fatalf("client init: %v", err)
	}
	if err := g.ServerInit(serverBothStrict()); err != nil {
		t.Fatalf("server init: %v", err)
	}
	if _, err := g.Negotiate(); err != nil {
		t.Fatalf("negotiate: %v", err)
	}
	if err := g.AcceptPacket(impl.PacketGuess); err != nil {
		t.Fatalf("accept guess: %v", err)
	}
	if seq := g.SendSequence(); seq != 1 {
		t.Fatalf("send seq = %d, want 1", seq)
	}
}

func TestNewKeysBeforeNegotiateRejected(t *testing.T) {
	g := newGate(t)
	if _, err := g.OnNewKeys(); !errors.Is(err, impl.ErrNotNegotiated) {
		t.Fatalf("want ErrNotNegotiated, got %v", err)
	}
}

func TestSecondNewKeysRejected(t *testing.T) {
	g := newGate(t)
	if err := g.ClientInit(clientBothStrict()); err != nil {
		t.Fatalf("client init: %v", err)
	}
	if err := g.ServerInit(serverBothStrict()); err != nil {
		t.Fatalf("server init: %v", err)
	}
	if _, err := g.Negotiate(); err != nil {
		t.Fatalf("negotiate: %v", err)
	}
	if _, err := g.OnNewKeys(); err != nil {
		t.Fatalf("first newkeys: %v", err)
	}
	if _, err := g.OnNewKeys(); !errors.Is(err, impl.ErrUnexpectedNewKeys) {
		t.Fatalf("want ErrUnexpectedNewKeys, got %v", err)
	}
}

func TestReexchangeTamperDetected(t *testing.T) {
	g := newGate(t)
	if err := g.ClientInit(clientBothStrict()); err != nil {
		t.Fatalf("client init: %v", err)
	}
	if err := g.ServerInit(serverBothStrict()); err != nil {
		t.Fatalf("server init: %v", err)
	}
	if _, err := g.Negotiate(); err != nil {
		t.Fatalf("negotiate: %v", err)
	}
	if _, err := g.OnNewKeys(); err != nil {
		t.Fatalf("newkeys: %v", err)
	}
	err := g.Reexchange(impl.KexInit{KexAlgorithms: []string{"curve25519-sha256"}})
	if !errors.Is(err, impl.ErrExtensionTampered) {
		t.Fatalf("want ErrExtensionTampered, got %v", err)
	}
	if stats := g.Stats(); stats.TamperDetected != 1 {
		t.Fatalf("tamper detected = %d, want 1", stats.TamperDetected)
	}
}

func TestStatsCounters(t *testing.T) {
	g := newGate(t)
	if err := g.ClientInit(clientBothStrict()); err != nil {
		t.Fatalf("client init: %v", err)
	}
	if err := g.ServerInit(serverBothStrict()); err != nil {
		t.Fatalf("server init: %v", err)
	}
	if _, err := g.Negotiate(); err != nil {
		t.Fatalf("negotiate: %v", err)
	}
	stats := g.Stats()
	if stats.ClientInits != 1 || stats.ServerInits != 1 || stats.Negotiations != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	g := newGate(t)
	if err := g.ClientInit(clientBothStrict()); err != nil {
		t.Fatalf("client init: %v", err)
	}
	if err := g.ServerInit(serverBothStrict()); err != nil {
		t.Fatalf("server init: %v", err)
	}
	if _, err := g.Negotiate(); err != nil {
		t.Fatalf("negotiate: %v", err)
	}
	if _, err := g.OnNewKeys(); err != nil {
		t.Fatalf("newkeys: %v", err)
	}
	g.NextSendSequence()
	g.NextSendSequence()
	state, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Version != 1 {
		t.Fatalf("version = %d, want 1", state.Version)
	}
	restored := newGate(t)
	if err := restored.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if seq := restored.SendSequence(); seq != 2 {
		t.Fatalf("restored send seq = %d, want 2", seq)
	}
	if stats := restored.Stats(); stats.Negotiations != 1 || stats.NewKeys != 1 {
		t.Fatalf("restored stats = %+v", stats)
	}
}

func TestResetClearsState(t *testing.T) {
	g := newGate(t)
	if err := g.ClientInit(clientBothStrict()); err != nil {
		t.Fatalf("client init: %v", err)
	}
	if err := g.ServerInit(serverBothStrict()); err != nil {
		t.Fatalf("server init: %v", err)
	}
	if _, err := g.Negotiate(); err != nil {
		t.Fatalf("negotiate: %v", err)
	}
	g.NextSendSequence()
	g.Reset()
	if stats := g.Stats(); stats != (impl.KexStats{}) {
		t.Fatalf("stats after reset = %+v", stats)
	}
	if seq := g.SendSequence(); seq != 0 {
		t.Fatalf("send seq after reset = %d, want 0", seq)
	}
	if _, err := g.Negotiate(); !errors.Is(err, impl.ErrIncompleteKexInit) {
		t.Fatalf("want ErrIncompleteKexInit after reset, got %v", err)
	}
}
