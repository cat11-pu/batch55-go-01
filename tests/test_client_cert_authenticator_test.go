package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-auth-13"
)

const (
	certLeafFP   = "1111111111111111111111111111111111111111111111111111111111111111"
	certInterFP  = "2222222222222222222222222222222222222222222222222222222222222222"
	certAnchorFP = "3333333333333333333333333333333333333333333333333333333333333333"
	certRootName = "CN=Root CA"
)

type certClock struct {
	mu sync.Mutex
	at time.Time
}

func (c *certClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *certClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.at = c.at.Add(d)
	c.mu.Unlock()
}

type certFixture struct {
	auth   *impl.CertAuthenticator
	clock  *certClock
	anchor impl.CertRecord
	inter  impl.CertRecord
	leaf   impl.CertRecord
}

func newCertFixture(t *testing.T) *certFixture {
	t.Helper()
	base := time.Date(2026, 3, 3, 9, 0, 0, 0, time.UTC)
	clock := &certClock{at: base}
	auth := impl.NewCertAuthenticator(impl.CertConfig{
		CacheTTL:        time.Hour,
		RevocationTTL:   5 * time.Minute,
		RevocationGrace: time.Minute,
		Clock:           clock.Now,
	})
	anchor := impl.CertRecord{
		Fingerprint: certAnchorFP,
		Subject:     certRootName,
		Issuer:      certRootName,
		IsCA:        true,
		NotBefore:   base.Add(-24 * time.Hour),
		NotAfter:    base.Add(24 * time.Hour),
	}
	if err := auth.AddAnchor(anchor); err != nil {
		t.Fatalf("add anchor: %v", err)
	}
	inter := impl.CertRecord{
		Fingerprint: certInterFP,
		Subject:     "CN=Intermediate CA",
		Issuer:      certRootName,
		IsCA:        true,
		NotBefore:   base.Add(-24 * time.Hour),
		NotAfter:    base.Add(24 * time.Hour),
	}
	leaf := impl.CertRecord{
		Fingerprint: certLeafFP,
		Subject:     "CN=client-1",
		Issuer:      "CN=Intermediate CA",
		IsCA:        false,
		NotBefore:   base.Add(-time.Hour),
		NotAfter:    base.Add(12 * time.Hour),
		ExtKeyUsage: []string{"clientAuth"},
	}
	if err := auth.RevokeCache(certLeafFP, false); err != nil {
		t.Fatalf("seed revocation: %v", err)
	}
	return &certFixture{auth: auth, clock: clock, anchor: anchor, inter: inter, leaf: leaf}
}

func TestAddAnchorStoresAnchor(t *testing.T) {
	f := newCertFixture(t)
	got, ok := f.auth.Anchor(certAnchorFP)
	if !ok {
		t.Fatal("anchor missing")
	}
	if got.Subject != certRootName || !got.IsCA {
		t.Fatalf("anchor = %+v", got)
	}
}

func TestAddAnchorRejectsEmptyFingerprint(t *testing.T) {
	f := newCertFixture(t)
	if err := f.auth.AddAnchor(impl.CertRecord{Subject: "CN=Empty"}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestVerifyValidChain(t *testing.T) {
	f := newCertFixture(t)
	verdict, err := f.auth.Verify([]impl.CertRecord{f.leaf, f.inter})
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if verdict.ChainLength != 2 || verdict.AnchorSubject != certRootName {
		t.Fatalf("verdict = %+v", verdict)
	}
	if verdict.Cached {
		t.Fatal("first verdict must not be cached")
	}
	if verdict.Fingerprint != certLeafFP {
		t.Fatalf("fingerprint = %q, want %q", verdict.Fingerprint, certLeafFP)
	}
}

func TestVerifyUnknownIssuer(t *testing.T) {
	f := newCertFixture(t)
	orphan := f.leaf
	orphan.Fingerprint = "4444444444444444444444444444444444444444444444444444444444444444"
	orphan.Issuer = "CN=Unknown CA"
	if err := f.auth.RevokeCache(orphan.Fingerprint, false); err != nil {
		t.Fatalf("seed revocation: %v", err)
	}
	if _, err := f.auth.Verify([]impl.CertRecord{orphan}); !errors.Is(err, impl.ErrUntrustedChain) {
		t.Fatalf("want ErrUntrustedChain, got %v", err)
	}
}

func TestVerifyBrokenLink(t *testing.T) {
	f := newCertFixture(t)
	other := f.inter
	other.Fingerprint = "5555555555555555555555555555555555555555555555555555555555555555"
	other.Subject = "CN=Other CA"
	if _, err := f.auth.Verify([]impl.CertRecord{f.leaf, other}); !errors.Is(err, impl.ErrChainBroken) {
		t.Fatalf("want ErrChainBroken, got %v", err)
	}
}

func TestVerifyIntermediateNotCA(t *testing.T) {
	f := newCertFixture(t)
	notCA := f.inter
	notCA.IsCA = false
	if _, err := f.auth.Verify([]impl.CertRecord{f.leaf, notCA}); !errors.Is(err, impl.ErrChainBroken) {
		t.Fatalf("want ErrChainBroken, got %v", err)
	}
}

func TestStatsCountsVerdicts(t *testing.T) {
	f := newCertFixture(t)
	for i := 0; i < 2; i++ {
		if _, err := f.auth.Verify([]impl.CertRecord{f.leaf, f.inter}); err != nil {
			t.Fatalf("verify %d: %v", i, err)
		}
	}
	stats := f.auth.Stats()
	if stats.Allowed != 2 || stats.Rejected != 0 || stats.Cached != 1 {
		t.Fatalf("stats = %+v, want allowed=2 rejected=0 cached=1", stats)
	}
}

func TestVerifyRevokedWithinTTL(t *testing.T) {
	f := newCertFixture(t)
	if err := f.auth.RevokeCache(certLeafFP, true); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, err := f.auth.Verify([]impl.CertRecord{f.leaf, f.inter}); !errors.Is(err, impl.ErrCertRevoked) {
		t.Fatalf("want ErrCertRevoked, got %v", err)
	}
}

func TestVerifyMissingRevocationState(t *testing.T) {
	f := newCertFixture(t)
	unchecked := f.leaf
	unchecked.Fingerprint = "7777777777777777777777777777777777777777777777777777777777777777"
	if _, err := f.auth.Verify([]impl.CertRecord{unchecked, f.inter}); !errors.Is(err, impl.ErrRevocationUnknown) {
		t.Fatalf("want ErrRevocationUnknown, got %v", err)
	}
}

func TestVerifyUsesCacheOnSecondCall(t *testing.T) {
	f := newCertFixture(t)
	first, err := f.auth.Verify([]impl.CertRecord{f.leaf, f.inter})
	if err != nil {
		t.Fatalf("first verify: %v", err)
	}
	if first.Cached {
		t.Fatal("first verdict must not be cached")
	}
	second, err := f.auth.Verify([]impl.CertRecord{f.leaf, f.inter})
	if err != nil {
		t.Fatalf("second verify: %v", err)
	}
	if !second.Cached {
		t.Fatal("second verdict must be served from cache")
	}
}

func TestBindAccountLinksFingerprint(t *testing.T) {
	f := newCertFixture(t)
	if err := f.auth.BindAccount(certLeafFP, "acct-1"); err != nil {
		t.Fatalf("bind: %v", err)
	}
	account, ok := f.auth.AccountFor(certLeafFP)
	if !ok || account != "acct-1" {
		t.Fatalf("account = %q ok=%v", account, ok)
	}
	verdict, err := f.auth.Verify([]impl.CertRecord{f.leaf, f.inter})
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if verdict.Account != "acct-1" {
		t.Fatalf("verdict account = %q, want acct-1", verdict.Account)
	}
}

func TestBindAccountRejectsRebind(t *testing.T) {
	f := newCertFixture(t)
	if err := f.auth.BindAccount(certLeafFP, "acct-1"); err != nil {
		t.Fatalf("bind: %v", err)
	}
	if err := f.auth.BindAccount(certLeafFP, "acct-2"); !errors.Is(err, impl.ErrAccountTaken) {
		t.Fatalf("want ErrAccountTaken, got %v", err)
	}
}

func TestSweepRemovesExpiredEntries(t *testing.T) {
	f := newCertFixture(t)
	if _, err := f.auth.Verify([]impl.CertRecord{f.leaf, f.inter}); err != nil {
		t.Fatalf("verify: %v", err)
	}
	f.clock.Advance(2 * time.Hour)
	if got := f.auth.Sweep(); got != 2 {
		t.Fatalf("swept = %d, want 2", got)
	}
	if _, ok := f.auth.RevocationState(certLeafFP); ok {
		t.Fatal("revocation entry should be purged")
	}
}

func TestSnapshotRestoreKeepsState(t *testing.T) {
	f := newCertFixture(t)
	if _, err := f.auth.Verify([]impl.CertRecord{f.leaf, f.inter}); err != nil {
		t.Fatalf("verify: %v", err)
	}
	snap := f.auth.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewCertAuthenticator(impl.CertConfig{
		CacheTTL:        time.Hour,
		RevocationTTL:   5 * time.Minute,
		RevocationGrace: time.Minute,
		Clock:           f.clock.Now,
	})
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	verdict, err := restored.Verify([]impl.CertRecord{f.leaf, f.inter})
	if err != nil {
		t.Fatalf("verify after restore: %v", err)
	}
	if !verdict.Cached {
		t.Fatal("cache should survive restore")
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	f := newCertFixture(t)
	if err := f.auth.Restore(impl.CertSnapshot{Version: 7}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
