package task

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-auth-11"
)

type scramClock struct {
	mu sync.Mutex
	at time.Time
}

func (c *scramClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *scramClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.at = c.at.Add(d)
	c.mu.Unlock()
}

func newScramFixture(t *testing.T) (*impl.ScramHandshake, *scramClock) {
	t.Helper()
	clock := &scramClock{at: time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)}
	h := impl.NewScramHandshake(impl.ScramConfig{
		Iterations:     4096,
		SessionTTL:     time.Minute,
		ChannelBinding: "none",
		Now:            clock.Now,
	})
	if err := h.SetPassword("alice", "s3cret"); err != nil {
		t.Fatalf("set password: %v", err)
	}
	return h, clock
}

func scramHMAC(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return m.Sum(nil)
}

func scramPBKDF2(password, salt []byte, iter, keyLen int) []byte {
	prf := hmac.New(sha256.New, password)
	var out []byte
	for block := 1; len(out) < keyLen; block++ {
		prf.Reset()
		prf.Write(salt)
		var idx [4]byte
		binary.BigEndian.PutUint32(idx[:], uint32(block))
		prf.Write(idx[:])
		u := prf.Sum(nil)
		acc := append([]byte{}, u...)
		for i := 1; i < iter; i++ {
			prf.Reset()
			prf.Write(u)
			u = prf.Sum(nil)
			for j := range acc {
				acc[j] ^= u[j]
			}
		}
		out = append(out, acc...)
	}
	return out[:keyLen]
}

func scramServerFirst(o impl.ScramOffer) string {
	return fmt.Sprintf("r=%s,s=%s,i=%d", o.ServerNonce, o.Salt, o.Iterations)
}

func scramProof(t *testing.T, password string, o impl.ScramOffer, firstBare, finalBare string) string {
	t.Helper()
	salt, err := base64.StdEncoding.DecodeString(o.Salt)
	if err != nil {
		t.Fatalf("decode salt: %v", err)
	}
	salted := scramPBKDF2([]byte(password), salt, o.Iterations, sha256.Size)
	clientKey := scramHMAC(salted, "Client Key")
	storedKey := sha256.Sum256(clientKey)
	authMessage := firstBare + "," + scramServerFirst(o) + "," + finalBare
	clientSig := scramHMAC(storedKey[:], authMessage)
	proof := make([]byte, len(clientKey))
	for i := range proof {
		proof[i] = clientKey[i] ^ clientSig[i]
	}
	return base64.StdEncoding.EncodeToString(proof)
}

func scramFinal(t *testing.T, h *impl.ScramHandshake, clientNonce string) (impl.ScramOffer, string) {
	t.Helper()
	firstBare := "n=alice,r=" + clientNonce
	offer, err := h.Start("alice", "n,,"+firstBare)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	finalBare := "c=biws,r=" + offer.ServerNonce
	return offer, finalBare + ",p=" + scramProof(t, "s3cret", offer, firstBare, finalBare)
}

func TestStartReturnsOffer(t *testing.T) {
	h, _ := newScramFixture(t)
	offer, err := h.Start("alice", "n,,n=alice,r=abc123")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if !strings.HasPrefix(offer.ServerNonce, "abc123") || offer.ServerNonce == "abc123" {
		t.Fatalf("server nonce = %q, want extension of abc123", offer.ServerNonce)
	}
	if offer.Iterations != 4096 {
		t.Fatalf("iterations = %d, want 4096", offer.Iterations)
	}
	if offer.Salt == "" || offer.SessionID == "" {
		t.Fatalf("offer = %+v, want salt and session id", offer)
	}
	info, ok := h.SessionState(offer.SessionID)
	if !ok || info.State != "started" || info.User != "alice" {
		t.Fatalf("session = %+v ok=%v", info, ok)
	}
}

func TestStartRejectsUnknownUser(t *testing.T) {
	clock := &scramClock{at: time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)}
	h := impl.NewScramHandshake(impl.ScramConfig{Iterations: 4096, SessionTTL: time.Minute, Now: clock.Now})
	if _, err := h.Start("nobody", "n,,n=nobody,r=abc123"); !errors.Is(err, impl.ErrUnknownUser) {
		t.Fatalf("want ErrUnknownUser, got %v", err)
	}
}

func TestStartRejectsMalformedClientFirst(t *testing.T) {
	h, _ := newScramFixture(t)
	if _, err := h.Start("alice", "r=abc123"); !errors.Is(err, impl.ErrClientFirstInvalid) {
		t.Fatalf("want ErrClientFirstInvalid, got %v", err)
	}
}

func TestStartRejectsUserMismatch(t *testing.T) {
	h, _ := newScramFixture(t)
	if _, err := h.Start("alice", "n,,n=bob,r=abc123"); !errors.Is(err, impl.ErrClientFirstInvalid) {
		t.Fatalf("want ErrClientFirstInvalid, got %v", err)
	}
}

func TestStartAssignsDistinctSessions(t *testing.T) {
	h, _ := newScramFixture(t)
	first, err := h.Start("alice", "n,,n=alice,r=nonce-a")
	if err != nil {
		t.Fatalf("first start: %v", err)
	}
	second, err := h.Start("alice", "n,,n=alice,r=nonce-a")
	if err != nil {
		t.Fatalf("second start: %v", err)
	}
	if first.SessionID == second.SessionID {
		t.Fatalf("session ids both %q", first.SessionID)
	}
	if first.ServerNonce == second.ServerNonce {
		t.Fatalf("server nonces both %q", first.ServerNonce)
	}
	if h.SessionCount() != 2 {
		t.Fatalf("session count = %d, want 2", h.SessionCount())
	}
}

func TestContinueVerifiesProof(t *testing.T) {
	h, _ := newScramFixture(t)
	offer, final := scramFinal(t, h, "cli-nonce-1")
	finish, err := h.Continue(offer.SessionID, final)
	if err != nil {
		t.Fatalf("continue: %v", err)
	}
	if finish.ServerSignature == "" || finish.User != "alice" {
		t.Fatalf("finish = %+v", finish)
	}
	info, ok := h.SessionState(offer.SessionID)
	if !ok || info.State != "finished" {
		t.Fatalf("session = %+v ok=%v", info, ok)
	}
}

func TestContinueRejectsWrongProof(t *testing.T) {
	h, _ := newScramFixture(t)
	firstBare := "n=alice,r=cli-nonce-2"
	offer, err := h.Start("alice", "n,,"+firstBare)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	finalBare := "c=biws,r=" + offer.ServerNonce
	final := finalBare + ",p=" + scramProof(t, "wrong-password", offer, firstBare, finalBare)
	if _, err := h.Continue(offer.SessionID, final); !errors.Is(err, impl.ErrProofInvalid) {
		t.Fatalf("want ErrProofInvalid, got %v", err)
	}
}

func TestContinueUnknownSession(t *testing.T) {
	h, _ := newScramFixture(t)
	if _, err := h.Continue("session-404", "c=biws,r=x,p=y"); !errors.Is(err, impl.ErrUnknownSession) {
		t.Fatalf("want ErrUnknownSession, got %v", err)
	}
}

func TestContinueMalformedClientFinal(t *testing.T) {
	h, _ := newScramFixture(t)
	offer, err := h.Start("alice", "n,,n=alice,r=cli-nonce-3")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := h.Continue(offer.SessionID, "garbage"); !errors.Is(err, impl.ErrClientFinalInvalid) {
		t.Fatalf("want ErrClientFinalInvalid, got %v", err)
	}
}

func TestContinueExpiredSession(t *testing.T) {
	h, clock := newScramFixture(t)
	offer, final := scramFinal(t, h, "cli-nonce-4")
	clock.Advance(2 * time.Minute)
	if _, err := h.Continue(offer.SessionID, final); !errors.Is(err, impl.ErrSessionExpired) {
		t.Fatalf("want ErrSessionExpired, got %v", err)
	}
	info, ok := h.SessionState(offer.SessionID)
	if !ok || info.State != "terminated" {
		t.Fatalf("session = %+v ok=%v, want terminated", info, ok)
	}
}

func TestAbortMarksSessionAborted(t *testing.T) {
	h, _ := newScramFixture(t)
	offer, err := h.Start("alice", "n,,n=alice,r=cli-nonce-5")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := h.Abort(offer.SessionID); err != nil {
		t.Fatalf("abort: %v", err)
	}
	info, ok := h.SessionState(offer.SessionID)
	if !ok || info.State != "aborted" {
		t.Fatalf("session = %+v ok=%v, want aborted", info, ok)
	}
	if h.SessionCount() != 0 {
		t.Fatalf("session count = %d, want 0", h.SessionCount())
	}
}

func TestSweepExpiresIdleSessions(t *testing.T) {
	h, clock := newScramFixture(t)
	for _, nonce := range []string{"cli-nonce-6", "cli-nonce-7"} {
		if _, err := h.Start("alice", "n,,n=alice,r="+nonce); err != nil {
			t.Fatalf("start %s: %v", nonce, err)
		}
	}
	clock.Advance(90 * time.Second)
	if got := h.Sweep(); got != 2 {
		t.Fatalf("swept = %d, want 2", got)
	}
	if h.SessionCount() != 0 {
		t.Fatalf("session count = %d, want 0", h.SessionCount())
	}
}

func TestStatsCounters(t *testing.T) {
	h, _ := newScramFixture(t)
	offer, final := scramFinal(t, h, "cli-nonce-8")
	if _, err := h.Continue(offer.SessionID, final); err != nil {
		t.Fatalf("continue: %v", err)
	}
	firstBare := "n=alice,r=cli-nonce-9"
	bad, err := h.Start("alice", "n,,"+firstBare)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	badBare := "c=biws,r=" + bad.ServerNonce
	if _, err := h.Continue(bad.SessionID, badBare+",p="+scramProof(t, "nope", bad, firstBare, badBare)); !errors.Is(err, impl.ErrProofInvalid) {
		t.Fatalf("want ErrProofInvalid, got %v", err)
	}
	stats := h.Stats()
	if stats.Created != 2 || stats.Finished != 1 || stats.Rejected != 1 || stats.Aborted != 0 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestSnapshotRestoreKeepsSession(t *testing.T) {
	h, clock := newScramFixture(t)
	offer, final := scramFinal(t, h, "cli-nonce-10")
	snap := h.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewScramHandshake(impl.ScramConfig{
		Iterations:     4096,
		SessionTTL:     time.Minute,
		ChannelBinding: "none",
		Now:            clock.Now,
	})
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	finish, err := restored.Continue(offer.SessionID, final)
	if err != nil {
		t.Fatalf("continue after restore: %v", err)
	}
	if finish.ServerSignature == "" {
		t.Fatal("server signature after restore is empty")
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	h, _ := newScramFixture(t)
	if err := h.Restore(impl.ScramSnapshot{Version: 99}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
