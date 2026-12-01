package task

import (
	"errors"
	"reflect"
	"testing"
	"time"

	impl "gsb/batch55-go-net-15"
)

var relayNow = time.Unix(1700000000, 0)

func relayConfig() impl.RelayConfig {
	return impl.RelayConfig{
		LocalDomains:   []string{"example.com", "local.example"},
		RelayWhitelist: []string{"203.0.113.5"},
		Delegations:    map[string][]string{"alice@example.com": {"partner.example"}},
	}
}

func greet(t *testing.T, g *impl.SmtpRelayGuard, source string) string {
	t.Helper()
	id, err := g.Greet(source, "mx1.example.com", relayNow)
	if err != nil {
		t.Fatalf("greet %s: %v", source, err)
	}
	return id
}

func TestGreetCreatesSession(t *testing.T) {
	g := impl.NewSmtpRelayGuard(relayConfig())
	id := greet(t, g, "198.51.100.7")
	if id == "" {
		t.Fatalf("session id is empty")
	}
	info, ok := g.SessionInfo(id)
	if !ok {
		t.Fatalf("session info missing")
	}
	if info.Source != "198.51.100.7" || info.Helo != "mx1.example.com" || info.State != impl.StateGreeted {
		t.Fatalf("info = %+v", info)
	}
	if !info.CreatedAt.Equal(relayNow) {
		t.Fatalf("created at = %v, want %v", info.CreatedAt, relayNow)
	}
	stats := g.Stats()
	if stats.Sessions != 1 || stats.Hellos != 1 {
		t.Fatalf("stats = %+v, want sessions 1 hellos 1", stats)
	}
}

func TestGreetRejectsEmptySource(t *testing.T) {
	g := impl.NewSmtpRelayGuard(relayConfig())
	if _, err := g.Greet("   ", "mx1.example.com", relayNow); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("blank source want ErrInvalidInput, got %v", err)
	}
	if _, err := g.Greet("", "mx1.example.com", relayNow); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty source want ErrInvalidInput, got %v", err)
	}
}

func TestHelloIsIdempotent(t *testing.T) {
	g := impl.NewSmtpRelayGuard(relayConfig())
	id := greet(t, g, "198.51.100.7")
	if err := g.Hello(id, "mx2.example.com"); err != nil {
		t.Fatalf("first hello: %v", err)
	}
	if err := g.Hello(id, "mx2.example.com"); err != nil {
		t.Fatalf("repeated hello: %v", err)
	}
	if got := g.Stats().Hellos; got != 2 {
		t.Fatalf("hellos = %d, want 2", got)
	}
	info, _ := g.SessionInfo(id)
	if info.Helo != "mx2.example.com" {
		t.Fatalf("helo = %q", info.Helo)
	}
	if err := g.Hello(id, " "); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("blank helo want ErrInvalidInput, got %v", err)
	}
	if err := g.Hello("missing", "mx3"); !errors.Is(err, impl.ErrNoSession) {
		t.Fatalf("unknown session want ErrNoSession, got %v", err)
	}
}

func TestAuthRequiresLocalIdentity(t *testing.T) {
	g := impl.NewSmtpRelayGuard(relayConfig())
	id := greet(t, g, "198.51.100.7")
	if err := g.Auth(id, "alice@remote.example"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("remote identity want ErrInvalidInput, got %v", err)
	}
	if err := g.Auth(id, "alice@example.com"); err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if err := g.Auth(id, "alice@example.com"); err != nil {
		t.Fatalf("repeated authenticate: %v", err)
	}
	if got := g.Stats().Auths; got != 1 {
		t.Fatalf("auths = %d, want 1", got)
	}
	if err := g.Auth(id, "bob@example.com"); !errors.Is(err, impl.ErrBadSequence) {
		t.Fatalf("second identity want ErrBadSequence, got %v", err)
	}
	info, _ := g.SessionInfo(id)
	if info.State != impl.StateAuthenticated || info.AuthIdentity != "alice@example.com" {
		t.Fatalf("info = %+v", info)
	}
}

func TestMailRequiresSession(t *testing.T) {
	g := impl.NewSmtpRelayGuard(relayConfig())
	if err := g.MailFrom("missing", "alice@example.com"); !errors.Is(err, impl.ErrNoSession) {
		t.Fatalf("mail want ErrNoSession, got %v", err)
	}
	if _, err := g.RcptTo("missing", "d@remote.example", relayNow); !errors.Is(err, impl.ErrNoSession) {
		t.Fatalf("rcpt want ErrNoSession, got %v", err)
	}
	if err := g.Reset("missing"); !errors.Is(err, impl.ErrNoSession) {
		t.Fatalf("reset want ErrNoSession, got %v", err)
	}
	if err := g.Close("missing"); !errors.Is(err, impl.ErrNoSession) {
		t.Fatalf("close want ErrNoSession, got %v", err)
	}
}

func TestMailRejectsSourceRoute(t *testing.T) {
	g := impl.NewSmtpRelayGuard(relayConfig())
	id := greet(t, g, "198.51.100.7")
	bad := []string{"@a,@b:u@example.com", "u%x@example.com", "u!x@example.com", "u@@example.com", "u@", "@example.com"}
	for _, sender := range bad {
		if err := g.MailFrom(id, sender); !errors.Is(err, impl.ErrInvalidAddress) {
			t.Fatalf("sender %q want ErrInvalidAddress, got %v", sender, err)
		}
	}
	if err := g.MailFrom(id, "u@example.com"); err != nil {
		t.Fatalf("valid sender: %v", err)
	}
}

func TestMailResetsTransaction(t *testing.T) {
	g := impl.NewSmtpRelayGuard(relayConfig())
	id := greet(t, g, "198.51.100.7")
	if err := g.Auth(id, "alice@example.com"); err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if err := g.MailFrom(id, "alice@example.com"); err != nil {
		t.Fatalf("mail: %v", err)
	}
	if _, err := g.RcptTo(id, "d@remote.example", relayNow); err != nil {
		t.Fatalf("first rcpt: %v", err)
	}
	info, _ := g.SessionInfo(id)
	if len(info.Recipients) != 1 {
		t.Fatalf("recipients = %v", info.Recipients)
	}
	if err := g.MailFrom(id, "alice@example.com"); err != nil {
		t.Fatalf("second mail: %v", err)
	}
	info, _ = g.SessionInfo(id)
	if len(info.Recipients) != 0 {
		t.Fatalf("recipients after new transaction = %v", info.Recipients)
	}
	if _, err := g.RcptTo(id, "d2@remote.example", relayNow); err != nil {
		t.Fatalf("rcpt after reset: %v", err)
	}
}

func TestRcptRequiresMailFrom(t *testing.T) {
	g := impl.NewSmtpRelayGuard(relayConfig())
	id := greet(t, g, "203.0.113.5")
	if _, err := g.RcptTo(id, "d@remote.example", relayNow); !errors.Is(err, impl.ErrBadSequence) {
		t.Fatalf("rcpt before mail want ErrBadSequence, got %v", err)
	}
	if err := g.MailFrom(id, "x@example.com"); err != nil {
		t.Fatalf("mail: %v", err)
	}
	result, err := g.RcptTo(id, "d@remote.example", relayNow)
	if err != nil || !result.Accepted || !result.Relayed {
		t.Fatalf("rcpt result = %+v err=%v", result, err)
	}
}

func TestAuthenticatedRelayAccepted(t *testing.T) {
	g := impl.NewSmtpRelayGuard(relayConfig())
	id := greet(t, g, "198.51.100.7")
	if err := g.Auth(id, "alice@example.com"); err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if err := g.MailFrom(id, "alice@example.com"); err != nil {
		t.Fatalf("mail: %v", err)
	}
	result, err := g.RcptTo(id, "d@remote.example", relayNow)
	if err != nil {
		t.Fatalf("rcpt: %v", err)
	}
	if !result.Accepted || !result.Relayed || result.Local {
		t.Fatalf("result = %+v, want accepted relay", result)
	}
	if got := g.Stats().RelayAccepted; got != 1 {
		t.Fatalf("relay accepted = %d, want 1", got)
	}
}

func TestDelegatedRelayAccepted(t *testing.T) {
	g := impl.NewSmtpRelayGuard(relayConfig())
	id := greet(t, g, "198.51.100.7")
	if err := g.Auth(id, "alice@example.com"); err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if err := g.MailFrom(id, "alice@partner.example"); err != nil {
		t.Fatalf("delegated mail: %v", err)
	}
	result, err := g.RcptTo(id, "d@remote.example", relayNow)
	if err != nil || !result.Relayed {
		t.Fatalf("result = %+v err=%v, want relayed", result, err)
	}
}

func TestUnauthenticatedRelayDenied(t *testing.T) {
	g := impl.NewSmtpRelayGuard(relayConfig())
	id := greet(t, g, "198.51.100.7")
	if err := g.MailFrom(id, "bob@example.com"); err != nil {
		t.Fatalf("mail: %v", err)
	}
	if _, err := g.RcptTo(id, "c@remote.example", relayNow); !errors.Is(err, impl.ErrRelayDenied) {
		t.Fatalf("want ErrRelayDenied, got %v", err)
	}
	if got := g.Stats().RelayDenied; got != 1 {
		t.Fatalf("relay denied = %d, want 1", got)
	}
	info, _ := g.SessionInfo(id)
	if info.State != impl.StateMailFrom || len(info.Recipients) != 0 {
		t.Fatalf("session should stay in transaction: %+v", info)
	}
}

func TestRecipientLimitEnforced(t *testing.T) {
	cfg := relayConfig()
	cfg.MaxRecipients = 3
	g := impl.NewSmtpRelayGuard(cfg)
	id := greet(t, g, "203.0.113.5")
	if err := g.MailFrom(id, "x@local.example"); err != nil {
		t.Fatalf("mail: %v", err)
	}
	for i := 0; i < 3; i++ {
		if _, err := g.RcptTo(id, "d@remote.example", relayNow); err != nil {
			t.Fatalf("rcpt %d: %v", i, err)
		}
	}
	if _, err := g.RcptTo(id, "e@remote.example", relayNow); !errors.Is(err, impl.ErrTooManyRecipients) {
		t.Fatalf("want ErrTooManyRecipients, got %v", err)
	}
	if got := g.Stats().RecipientLimited; got != 1 {
		t.Fatalf("recipient limited = %d, want 1", got)
	}
	info, _ := g.SessionInfo(id)
	if len(info.Recipients) != 3 {
		t.Fatalf("recipients = %v", info.Recipients)
	}
	if err := g.Reset(id); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if err := g.MailFrom(id, "x@local.example"); err != nil {
		t.Fatalf("mail after reset: %v", err)
	}
	if _, err := g.RcptTo(id, "f@remote.example", relayNow); err != nil {
		t.Fatalf("rcpt after reset: %v", err)
	}
}

func TestResetKeepsAuth(t *testing.T) {
	g := impl.NewSmtpRelayGuard(relayConfig())
	id := greet(t, g, "198.51.100.7")
	if err := g.Auth(id, "alice@example.com"); err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if err := g.MailFrom(id, "alice@example.com"); err != nil {
		t.Fatalf("mail: %v", err)
	}
	if _, err := g.RcptTo(id, "d@remote.example", relayNow); err != nil {
		t.Fatalf("rcpt: %v", err)
	}
	if err := g.Reset(id); err != nil {
		t.Fatalf("reset: %v", err)
	}
	info, _ := g.SessionInfo(id)
	if info.State != impl.StateAuthenticated || info.Sender != "" || len(info.Recipients) != 0 {
		t.Fatalf("info after reset = %+v", info)
	}
	if _, err := g.RcptTo(id, "d@remote.example", relayNow); !errors.Is(err, impl.ErrBadSequence) {
		t.Fatalf("rcpt after reset want ErrBadSequence, got %v", err)
	}
	if err := g.MailFrom(id, "alice@example.com"); err != nil {
		t.Fatalf("mail after reset: %v", err)
	}
	if _, err := g.RcptTo(id, "d@remote.example", relayNow); err != nil {
		t.Fatalf("relay after reset: %v", err)
	}
}

func TestWhitelistedRelayAccepted(t *testing.T) {
	g := impl.NewSmtpRelayGuard(relayConfig())
	id := greet(t, g, "203.0.113.5")
	if err := g.MailFrom(id, ""); err != nil {
		t.Fatalf("null sender: %v", err)
	}
	result, err := g.RcptTo(id, "d@remote.example", relayNow)
	if err != nil || !result.Relayed {
		t.Fatalf("result = %+v err=%v, want relayed", result, err)
	}
}

func TestSnapshotRestoreKeepsSession(t *testing.T) {
	g := impl.NewSmtpRelayGuard(relayConfig())
	id := greet(t, g, "198.51.100.7")
	if err := g.Auth(id, "alice@example.com"); err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if err := g.MailFrom(id, "alice@example.com"); err != nil {
		t.Fatalf("mail: %v", err)
	}
	if _, err := g.RcptTo(id, "d@remote.example", relayNow); err != nil {
		t.Fatalf("rcpt: %v", err)
	}
	snap, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewSmtpRelayGuard(relayConfig())
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	info, ok := restored.SessionInfo(id)
	if !ok {
		t.Fatalf("restored session missing")
	}
	if info.State != impl.StateMailFrom || info.AuthIdentity != "alice@example.com" || info.Sender != "alice@example.com" {
		t.Fatalf("restored info = %+v", info)
	}
	if !reflect.DeepEqual(info.Recipients, []string{"d@remote.example"}) {
		t.Fatalf("restored recipients = %v", info.Recipients)
	}
	if _, err := restored.RcptTo(id, "d2@remote.example", relayNow); err != nil {
		t.Fatalf("rcpt after restore: %v", err)
	}
	if err := restored.Restore(impl.RelayState{Version: 2}); !errors.Is(err, impl.ErrStateVersion) {
		t.Fatalf("bad version want ErrStateVersion, got %v", err)
	}
}
