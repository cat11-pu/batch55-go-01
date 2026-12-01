package task

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-sys-25"
)

type brokerClock struct {
	now time.Time
}

func (c *brokerClock) Now() time.Time {
	return c.now
}

func (c *brokerClock) Add(d time.Duration) {
	c.now = c.now.Add(d)
}

func newTestBroker(t *testing.T) (*impl.UpcallBroker, *brokerClock) {
	t.Helper()
	clk := &brokerClock{now: time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)}
	b := impl.NewUpcallBroker(impl.BrokerConfig{
		Now:         clk.Now,
		DefaultTTL:  30 * time.Second,
		NegativeTTL: time.Minute,
	})
	return b, clk
}

func testKeyRequest(description, requester, authKey string) impl.KeyRequest {
	return impl.KeyRequest{
		Description: description,
		Requester:   requester,
		AuthKey:     authKey,
		CalloutInfo: "callout:" + description,
		Timeout:     30 * time.Second,
	}
}

func testDigest(description, payload string) string {
	h := sha256.New()
	h.Write([]byte(description))
	h.Write([]byte{0})
	h.Write([]byte(payload))
	return hex.EncodeToString(h.Sum(nil))
}

func TestSubmitRejectsInvalidRequest(t *testing.T) {
	b, _ := newTestBroker(t)
	if _, err := b.Submit(impl.KeyRequest{Requester: "w", AuthKey: "a"}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty description: want ErrInvalidInput, got %v", err)
	}
	if _, err := b.Submit(impl.KeyRequest{Description: "k", AuthKey: "a"}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty requester: want ErrInvalidInput, got %v", err)
	}
	if _, err := b.Submit(impl.KeyRequest{Description: "k", Requester: "w"}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty auth key: want ErrInvalidInput, got %v", err)
	}
	if got := b.UpcallCount(); got != 0 {
		t.Fatalf("upcalls = %d, want 0", got)
	}
}

func TestSubmitStartsSingleUpcall(t *testing.T) {
	b, clk := newTestBroker(t)
	ticket, err := b.Submit(testKeyRequest("key-1", "worker-1", "auth-1"))
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if ticket.Description != "key-1" || ticket.Seq != 1 {
		t.Fatalf("ticket = %+v", ticket)
	}
	if got := b.UpcallCount(); got != 1 {
		t.Fatalf("upcalls = %d, want 1", got)
	}
	state, ok := b.Status("key-1")
	if !ok {
		t.Fatal("status should exist")
	}
	if state.State != "pending" || state.Waiters != 1 || state.Upcalls != 1 {
		t.Fatalf("state = %+v", state)
	}
	if !state.Deadline.Equal(clk.now.Add(30 * time.Second)) {
		t.Fatalf("deadline = %v", state.Deadline)
	}
}

func TestSubmitJoinsExistingUpcall(t *testing.T) {
	b, _ := newTestBroker(t)
	first, err := b.Submit(testKeyRequest("key-2", "worker-1", "auth-2"))
	if err != nil {
		t.Fatalf("first submit: %v", err)
	}
	second, err := b.Submit(testKeyRequest("key-2", "worker-2", "auth-2"))
	if err != nil {
		t.Fatalf("second submit: %v", err)
	}
	if first.Seq != 1 || second.Seq != 2 {
		t.Fatalf("tickets = %+v / %+v", first, second)
	}
	if got := b.Waiters("key-2"); got != 2 {
		t.Fatalf("waiters = %d, want 2", got)
	}
	state, _ := b.Status("key-2")
	if state.Waiters != 2 || state.State != "pending" {
		t.Fatalf("state = %+v", state)
	}
}

func TestClaimRejectsWrongAuthority(t *testing.T) {
	b, _ := newTestBroker(t)
	if _, err := b.Submit(testKeyRequest("key-3", "worker-1", "auth-3")); err != nil {
		t.Fatalf("submit: %v", err)
	}
	if _, err := b.Claim("key-3", "auth-wrong"); !errors.Is(err, impl.ErrNoAuthority) {
		t.Fatalf("want ErrNoAuthority, got %v", err)
	}
}

func TestClaimUnknownKey(t *testing.T) {
	b, _ := newTestBroker(t)
	if _, err := b.Claim("missing", "auth"); !errors.Is(err, impl.ErrUnknownKey) {
		t.Fatalf("want ErrUnknownKey, got %v", err)
	}
}

func TestClaimReturnsCallout(t *testing.T) {
	b, clk := newTestBroker(t)
	if _, err := b.Submit(testKeyRequest("key-4", "worker-1", "auth-4")); err != nil {
		t.Fatalf("submit: %v", err)
	}
	claim, err := b.Claim("key-4", "auth-4")
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if claim.Description != "key-4" || claim.CalloutInfo != "callout:key-4" {
		t.Fatalf("claim = %+v", claim)
	}
	if !claim.Deadline.Equal(clk.now.Add(30 * time.Second)) {
		t.Fatalf("deadline = %v", claim.Deadline)
	}
	state, _ := b.Status("key-4")
	if state.State != "claimed" {
		t.Fatalf("state = %q, want claimed", state.State)
	}
	if _, err := b.Claim("key-4", "auth-4"); !errors.Is(err, impl.ErrAlreadyClaimed) {
		t.Fatalf("second claim: want ErrAlreadyClaimed, got %v", err)
	}
}

func TestCompleteReturnsDigest(t *testing.T) {
	b, _ := newTestBroker(t)
	ticket, err := b.Submit(testKeyRequest("key-5", "worker-1", "auth-5"))
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if _, err := b.Claim("key-5", "auth-5"); err != nil {
		t.Fatalf("claim: %v", err)
	}
	digest, err := b.Complete("key-5", "auth-5", "secret-payload")
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if want := testDigest("key-5", "secret-payload"); digest != want {
		t.Fatalf("digest = %q, want %q", digest, want)
	}
	waited, err := b.Wait(ticket)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if waited != digest {
		t.Fatalf("waited digest = %q, want %q", waited, digest)
	}
	state, _ := b.Status("key-5")
	if state.State != "ready" || state.Digest != digest {
		t.Fatalf("state = %+v", state)
	}
}

func TestCompleteRequiresClaim(t *testing.T) {
	b, _ := newTestBroker(t)
	if _, err := b.Submit(testKeyRequest("key-6", "worker-1", "auth-6")); err != nil {
		t.Fatalf("submit: %v", err)
	}
	if _, err := b.Complete("key-6", "auth-6", "payload"); !errors.Is(err, impl.ErrNotClaimed) {
		t.Fatalf("want ErrNotClaimed, got %v", err)
	}
}

func TestCompleteRejectsWrongAuthority(t *testing.T) {
	b, _ := newTestBroker(t)
	if _, err := b.Submit(testKeyRequest("key-7", "worker-1", "auth-7")); err != nil {
		t.Fatalf("submit: %v", err)
	}
	if _, err := b.Claim("key-7", "auth-7"); err != nil {
		t.Fatalf("claim: %v", err)
	}
	if _, err := b.Complete("key-7", "auth-wrong", "payload"); !errors.Is(err, impl.ErrNoAuthority) {
		t.Fatalf("want ErrNoAuthority, got %v", err)
	}
	if _, err := b.Complete("key-7", "auth-7", "payload"); err != nil {
		t.Fatalf("complete after rejected attempt: %v", err)
	}
}

func TestFailWritesNegative(t *testing.T) {
	b, clk := newTestBroker(t)
	ticket, err := b.Submit(testKeyRequest("key-8", "worker-1", "auth-8"))
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if _, err := b.Claim("key-8", "auth-8"); err != nil {
		t.Fatalf("claim: %v", err)
	}
	if err := b.Fail("key-8", "auth-8", "denied"); err != nil {
		t.Fatalf("fail: %v", err)
	}
	state, _ := b.Status("key-8")
	if state.State != "negative" || state.Reason != "denied" {
		t.Fatalf("state = %+v", state)
	}
	if !state.ExpiresAt.Equal(clk.now.Add(time.Minute)) {
		t.Fatalf("expires at = %v", state.ExpiresAt)
	}
	if _, err := b.Wait(ticket); !errors.Is(err, impl.ErrNegative) {
		t.Fatalf("wait: want ErrNegative, got %v", err)
	}
	if _, err := b.Submit(testKeyRequest("key-8", "worker-2", "auth-8")); !errors.Is(err, impl.ErrNegative) {
		t.Fatalf("resubmit within ttl: want ErrNegative, got %v", err)
	}
	stats := b.Stats()
	if stats.Negative != 1 || stats.NegativeHits != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestExpireTimesOutPending(t *testing.T) {
	b, clk := newTestBroker(t)
	req := testKeyRequest("key-9", "worker-1", "auth-9")
	req.Timeout = 10 * time.Second
	ticket, err := b.Submit(req)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	clk.Add(11 * time.Second)
	if got := b.Expire(); got != 1 {
		t.Fatalf("expired = %d, want 1", got)
	}
	state, _ := b.Status("key-9")
	if state.State != "negative" || state.Reason != "timeout" {
		t.Fatalf("state = %+v", state)
	}
	if _, err := b.Wait(ticket); !errors.Is(err, impl.ErrNegative) {
		t.Fatalf("wait: want ErrNegative, got %v", err)
	}
	if got := b.Expire(); got != 0 {
		t.Fatalf("second expire = %d, want 0", got)
	}
	if got := b.Stats().Expired; got != 1 {
		t.Fatalf("expired counter = %d, want 1", got)
	}
}

func TestWaitUnknownTicket(t *testing.T) {
	b, _ := newTestBroker(t)
	if _, err := b.Wait(impl.Ticket{Description: "missing", Seq: 1}); !errors.Is(err, impl.ErrUnknownKey) {
		t.Fatalf("missing key: want ErrUnknownKey, got %v", err)
	}
	ticket, err := b.Submit(testKeyRequest("key-10", "worker-1", "auth-10"))
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if _, err := b.Wait(impl.Ticket{Description: ticket.Description, Seq: 99}); !errors.Is(err, impl.ErrUnknownTicket) {
		t.Fatalf("unknown ticket: want ErrUnknownTicket, got %v", err)
	}
	if _, err := b.Wait(ticket); !errors.Is(err, impl.ErrPending) {
		t.Fatalf("pending: want ErrPending, got %v", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	b, clk := newTestBroker(t)
	ticket, err := b.Submit(testKeyRequest("key-11", "worker-1", "auth-11"))
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if _, err := b.Claim("key-11", "auth-11"); err != nil {
		t.Fatalf("claim: %v", err)
	}
	digest, err := b.Complete("key-11", "auth-11", "payload")
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	snap := b.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewUpcallBroker(impl.BrokerConfig{Now: clk.Now, DefaultTTL: 30 * time.Second, NegativeTTL: time.Minute})
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.UpcallCount(); got != 1 {
		t.Fatalf("restored upcalls = %d, want 1", got)
	}
	waited, err := restored.Wait(ticket)
	if err != nil {
		t.Fatalf("restored wait: %v", err)
	}
	if waited != digest {
		t.Fatalf("restored digest = %q, want %q", waited, digest)
	}
	state, ok := restored.Status("key-11")
	if !ok || state.State != "ready" {
		t.Fatalf("restored state = %+v, ok=%v", state, ok)
	}
}

func TestRestoreRejectsBadVersion(t *testing.T) {
	b, _ := newTestBroker(t)
	if err := b.Restore(impl.BrokerSnapshot{Version: 3}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 3: want ErrInvalidInput, got %v", err)
	}
	if err := b.Restore(impl.BrokerSnapshot{}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 0: want ErrInvalidInput, got %v", err)
	}
	if got := b.UpcallCount(); got != 0 {
		t.Fatalf("upcalls after failed restore = %d, want 0", got)
	}
}

func TestStatsCounters(t *testing.T) {
	b, _ := newTestBroker(t)
	if _, err := b.Submit(testKeyRequest("key-12", "worker-1", "auth-12")); err != nil {
		t.Fatalf("submit key-12: %v", err)
	}
	if _, err := b.Claim("key-12", "auth-12"); err != nil {
		t.Fatalf("claim key-12: %v", err)
	}
	if _, err := b.Complete("key-12", "auth-12", "payload"); err != nil {
		t.Fatalf("complete key-12: %v", err)
	}
	if _, err := b.Submit(testKeyRequest("key-13", "worker-2", "auth-13")); err != nil {
		t.Fatalf("submit key-13: %v", err)
	}
	if _, err := b.Claim("key-13", "auth-13"); err != nil {
		t.Fatalf("claim key-13: %v", err)
	}
	if err := b.Fail("key-13", "auth-13", "bad callout"); err != nil {
		t.Fatalf("fail key-13: %v", err)
	}
	stats := b.Stats()
	if stats.Upcalls != 2 || stats.Ready != 1 || stats.Negative != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.Pending != 0 || stats.Claimed != 0 || stats.Waiters != 2 {
		t.Fatalf("stats = %+v", stats)
	}
	if got := b.UpcallCount(); got != 2 {
		t.Fatalf("upcall count = %d, want 2", got)
	}
}
