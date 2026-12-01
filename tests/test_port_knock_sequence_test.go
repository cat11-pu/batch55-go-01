package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-net-18"
)

func knockConfig() impl.KnockConfig {
	return impl.KnockConfig{
		Sequence:    []int{1000, 2000, 3000},
		StepWindow:  5 * time.Second,
		TotalWindow: 30 * time.Second,
		MaxFailures: 3,
		BanDuration: time.Minute,
		TicketTTL:   time.Minute,
	}
}

func completeSequence(t *testing.T, g *impl.KnockGate, src string, t0 time.Time) string {
	t.Helper()
	var last impl.KnockResult
	for i, port := range []int{1000, 2000, 3000} {
		res, err := g.Knock(src, port, t0.Add(time.Duration(i)*time.Second))
		if err != nil {
			t.Fatalf("knock %d: %v", port, err)
		}
		last = res
	}
	if !last.Complete || last.Ticket == "" {
		t.Fatalf("sequence should complete with a ticket, got %+v", last)
	}
	return last.Ticket
}

func TestKnockCompletesSequenceIssuesTicket(t *testing.T) {
	g := impl.NewKnockGate(knockConfig())
	t0 := time.Unix(1700000000, 0)
	res, err := g.Knock("10.0.0.1", 1000, t0)
	if err != nil {
		t.Fatalf("first knock: %v", err)
	}
	if !res.Accepted || res.Progress != 1 {
		t.Fatalf("first knock = %+v, want accepted progress 1", res)
	}
	res, err = g.Knock("10.0.0.1", 2000, t0.Add(time.Second))
	if err != nil || res.Progress != 2 {
		t.Fatalf("second knock = %+v err=%v, want progress 2", res, err)
	}
	res, err = g.Knock("10.0.0.1", 3000, t0.Add(2*time.Second))
	if err != nil {
		t.Fatalf("third knock: %v", err)
	}
	if !res.Complete || res.Ticket == "" {
		t.Fatalf("third knock = %+v, want completion with ticket", res)
	}
	token, ok := g.Ticket("10.0.0.1")
	if !ok || token != res.Ticket {
		t.Fatalf("ticket = %q ok=%v, want %q", token, ok, res.Ticket)
	}
	if got := g.Stats().Tickets; got != 1 {
		t.Fatalf("tickets = %d, want 1", got)
	}
}

func TestKnockRejectsInvalidArguments(t *testing.T) {
	g := impl.NewKnockGate(knockConfig())
	t0 := time.Unix(1700000000, 0)
	if _, err := g.Knock("", 1000, t0); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty source: want ErrInvalidInput, got %v", err)
	}
	if _, err := g.Knock("10.0.0.1", 0, t0); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("zero port: want ErrInvalidInput, got %v", err)
	}
}

func TestKnockWrongPortResetsProgress(t *testing.T) {
	g := impl.NewKnockGate(knockConfig())
	t0 := time.Unix(1700000000, 0)
	if _, err := g.Knock("10.0.0.2", 1000, t0); err != nil {
		t.Fatalf("first knock: %v", err)
	}
	res, err := g.Knock("10.0.0.2", 9999, t0.Add(time.Second))
	if err != nil {
		t.Fatalf("wrong port knock: %v", err)
	}
	if res.Accepted || !res.Reset || res.Progress != 0 {
		t.Fatalf("wrong port result = %+v, want reset with progress 0", res)
	}
	if got := g.Progress("10.0.0.2"); got != 0 {
		t.Fatalf("progress = %d, want 0", got)
	}
	res, err = g.Knock("10.0.0.2", 1000, t0.Add(2*time.Second))
	if err != nil || res.Progress != 1 {
		t.Fatalf("restart result = %+v err=%v, want progress 1", res, err)
	}
}

func TestKnockRejectsOutOfOrderStart(t *testing.T) {
	g := impl.NewKnockGate(knockConfig())
	t0 := time.Unix(1700000000, 0)
	res, err := g.Knock("10.0.0.3", 2000, t0)
	if err != nil {
		t.Fatalf("out of order knock: %v", err)
	}
	if res.Accepted || res.Progress != 0 {
		t.Fatalf("out of order result = %+v, want rejected progress 0", res)
	}
	if got := g.Stats().Failures; got != 1 {
		t.Fatalf("failures = %d, want 1", got)
	}
}

func TestKnockBansAfterFailureThreshold(t *testing.T) {
	g := impl.NewKnockGate(knockConfig())
	t0 := time.Unix(1700000000, 0)
	var last impl.KnockResult
	for i, port := range []int{9100, 9200, 9300} {
		res, err := g.Knock("10.0.0.4", port, t0.Add(time.Duration(i)*time.Second))
		if err != nil {
			t.Fatalf("knock %d: %v", port, err)
		}
		last = res
	}
	if !last.Banned {
		t.Fatalf("third failure should ban the source, got %+v", last)
	}
	if got := g.Stats().Bans; got != 1 {
		t.Fatalf("bans = %d, want 1", got)
	}
}

func TestKnockAfterCompletionIsIgnored(t *testing.T) {
	g := impl.NewKnockGate(knockConfig())
	t0 := time.Unix(1700000000, 0)
	token := completeSequence(t, g, "10.0.0.5", t0)
	res, err := g.Knock("10.0.0.5", 1000, t0.Add(3*time.Second))
	if err != nil {
		t.Fatalf("knock after completion: %v", err)
	}
	if !res.Ignored {
		t.Fatalf("knock after completion = %+v, want ignored", res)
	}
	if again, ok := g.Ticket("10.0.0.5"); !ok || again != token {
		t.Fatalf("ticket changed after extra knock: %q ok=%v", again, ok)
	}
}

func TestConfigureRejectsBadSequence(t *testing.T) {
	g := impl.NewKnockGate(knockConfig())
	if err := g.Configure(nil); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty sequence: want ErrInvalidInput, got %v", err)
	}
	if err := g.Configure([]int{1000, 1000, 2000}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("duplicate ports: want ErrInvalidInput, got %v", err)
	}
	if err := g.Configure([]int{4000, 5000}); err != nil {
		t.Fatalf("valid sequence: %v", err)
	}
}

func TestProgressTracksAcceptedKnocks(t *testing.T) {
	g := impl.NewKnockGate(knockConfig())
	t0 := time.Unix(1700000000, 0)
	if got := g.Progress("10.9.9.9"); got != 0 {
		t.Fatalf("unknown source progress = %d, want 0", got)
	}
	if _, err := g.Knock("10.0.0.6", 1000, t0); err != nil {
		t.Fatalf("first knock: %v", err)
	}
	if got := g.Progress("10.0.0.6"); got != 1 {
		t.Fatalf("progress = %d, want 1", got)
	}
}

func TestTicketUnavailableBeforeCompletion(t *testing.T) {
	g := impl.NewKnockGate(knockConfig())
	t0 := time.Unix(1700000000, 0)
	if _, err := g.Knock("10.0.0.7", 1000, t0); err != nil {
		t.Fatalf("first knock: %v", err)
	}
	if _, err := g.Knock("10.0.0.7", 2000, t0.Add(time.Second)); err != nil {
		t.Fatalf("second knock: %v", err)
	}
	if token, ok := g.Ticket("10.0.0.7"); ok || token != "" {
		t.Fatalf("ticket = %q ok=%v before completion, want none", token, ok)
	}
}

func TestRedeemSucceedsOnMatchingPort(t *testing.T) {
	g := impl.NewKnockGate(knockConfig())
	t0 := time.Unix(1700000000, 0)
	token := completeSequence(t, g, "10.0.0.8", t0)
	if err := g.Redeem("10.0.0.8", token, 3000, t0.Add(time.Minute)); err != nil {
		t.Fatalf("redeem: %v", err)
	}
	if got := g.Stats().Redeemed; got != 1 {
		t.Fatalf("redeemed = %d, want 1", got)
	}
	if _, ok := g.Ticket("10.0.0.8"); ok {
		t.Fatalf("ticket should be consumed after redemption")
	}
}

func TestRedeemRejectsWrongPort(t *testing.T) {
	g := impl.NewKnockGate(knockConfig())
	t0 := time.Unix(1700000000, 0)
	token := completeSequence(t, g, "10.0.0.9", t0)
	if err := g.Redeem("10.0.0.9", token, 4000, t0.Add(10*time.Second)); !errors.Is(err, impl.ErrPortMismatch) {
		t.Fatalf("want ErrPortMismatch, got %v", err)
	}
	if err := g.Redeem("10.0.0.9", token, 3000, t0.Add(11*time.Second)); err != nil {
		t.Fatalf("redeem on bound port after mismatch: %v", err)
	}
}

func TestRedeemRejectsWrongTicket(t *testing.T) {
	g := impl.NewKnockGate(knockConfig())
	t0 := time.Unix(1700000000, 0)
	_ = completeSequence(t, g, "10.0.1.1", t0)
	if err := g.Redeem("10.0.1.1", "deadbeef", 3000, t0.Add(time.Second)); !errors.Is(err, impl.ErrTicketMismatch) {
		t.Fatalf("want ErrTicketMismatch, got %v", err)
	}
}

func TestRedeemRejectsExpiredTicket(t *testing.T) {
	g := impl.NewKnockGate(knockConfig())
	t0 := time.Unix(1700000000, 0)
	token := completeSequence(t, g, "10.0.1.2", t0)
	if err := g.Redeem("10.0.1.2", token, 3000, t0.Add(2*time.Minute)); !errors.Is(err, impl.ErrTicketExpired) {
		t.Fatalf("want ErrTicketExpired, got %v", err)
	}
}

func TestExpireDropsBannedSource(t *testing.T) {
	g := impl.NewKnockGate(knockConfig())
	t0 := time.Unix(1700000000, 0)
	if err := g.Ban("10.0.1.3", t0); err != nil {
		t.Fatalf("ban: %v", err)
	}
	if got := g.Expire(t0.Add(2 * time.Minute)); got != 1 {
		t.Fatalf("expired = %d, want 1", got)
	}
	res, err := g.Knock("10.0.1.3", 1000, t0.Add(2*time.Minute+time.Second))
	if err != nil || res.Progress != 1 {
		t.Fatalf("knock after expiry = %+v err=%v, want progress 1", res, err)
	}
}

func TestSnapshotRestoreKeepsProgress(t *testing.T) {
	cfg := knockConfig()
	g := impl.NewKnockGate(cfg)
	t0 := time.Unix(1700000000, 0)
	if _, err := g.Knock("10.0.1.4", 1000, t0); err != nil {
		t.Fatalf("first knock: %v", err)
	}
	state, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", state.Version)
	}
	restored := impl.NewKnockGate(cfg)
	if err := restored.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Progress("10.0.1.4"); got != 1 {
		t.Fatalf("restored progress = %d, want 1", got)
	}
	res, err := restored.Knock("10.0.1.4", 2000, t0.Add(time.Second))
	if err != nil || res.Progress != 2 {
		t.Fatalf("knock after restore = %+v err=%v, want progress 2", res, err)
	}
}
