package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-auth-04"
)

const (
	testClientID  = "client-a"
	testRedirect  = "https://app.example/callback"
	testVerifier  = "verifier-abcdef-123456"
	testSubjectID = "user-1"
)

func vaultTime() time.Time {
	return time.Date(2026, 3, 2, 12, 0, 0, 0, time.UTC)
}

func issueS256(t *testing.T, v *impl.CodeVault, now time.Time) string {
	t.Helper()
	code, err := v.Issue(impl.AuthCodeRequest{
		ClientID:    testClientID,
		RedirectURI: testRedirect,
		Challenge:   v.S256Challenge(testVerifier),
		Method:      "S256",
		Subject:     testSubjectID,
		TTL:         5 * time.Minute,
	}, now)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	return code
}

func TestIssueReturnsDistinctCodes(t *testing.T) {
	v := impl.NewCodeVault(10)
	now := vaultTime()
	first, err := v.Issue(impl.AuthCodeRequest{
		ClientID:    testClientID,
		RedirectURI: testRedirect,
		Challenge:   "challenge-1",
		Method:      "plain",
		Subject:     testSubjectID,
		TTL:         time.Minute,
	}, now)
	if err != nil {
		t.Fatalf("first issue: %v", err)
	}
	second, err := v.Issue(impl.AuthCodeRequest{
		ClientID:    testClientID,
		RedirectURI: testRedirect,
		Challenge:   "challenge-2",
		Method:      "plain",
		Subject:     testSubjectID,
		TTL:         time.Minute,
	}, now)
	if err != nil {
		t.Fatalf("second issue: %v", err)
	}
	if first == "" || second == "" {
		t.Fatalf("codes must not be empty: %q %q", first, second)
	}
	if first == second {
		t.Fatalf("codes must be distinct, got %q twice", first)
	}
	if _, ok := v.Inspect(first); !ok {
		t.Fatalf("first code %q should be inspectable", first)
	}
	if _, ok := v.Inspect(second); !ok {
		t.Fatalf("second code %q should be inspectable", second)
	}
}

func TestIssueRejectsMissingClient(t *testing.T) {
	v := impl.NewCodeVault(10)
	_, err := v.Issue(impl.AuthCodeRequest{
		RedirectURI: testRedirect,
		Challenge:   "challenge",
		Method:      "plain",
		Subject:     testSubjectID,
		TTL:         time.Minute,
	}, vaultTime())
	if !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestIssueRejectsUnknownMethod(t *testing.T) {
	v := impl.NewCodeVault(10)
	_, err := v.Issue(impl.AuthCodeRequest{
		ClientID:    testClientID,
		RedirectURI: testRedirect,
		Challenge:   "challenge",
		Method:      "S512",
		Subject:     testSubjectID,
		TTL:         time.Minute,
	}, vaultTime())
	if !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestIssueHonorsCapacity(t *testing.T) {
	v := impl.NewCodeVault(2)
	now := vaultTime()
	for i := 0; i < 2; i++ {
		if _, err := v.Issue(impl.AuthCodeRequest{
			ClientID:    testClientID,
			RedirectURI: testRedirect,
			Challenge:   "challenge",
			Method:      "plain",
			Subject:     testSubjectID,
			TTL:         time.Minute,
		}, now); err != nil {
			t.Fatalf("issue %d: %v", i+1, err)
		}
	}
	_, err := v.Issue(impl.AuthCodeRequest{
		ClientID:    testClientID,
		RedirectURI: testRedirect,
		Challenge:   "challenge",
		Method:      "plain",
		Subject:     testSubjectID,
		TTL:         time.Minute,
	}, now)
	if !errors.Is(err, impl.ErrVaultFull) {
		t.Fatalf("want ErrVaultFull, got %v", err)
	}
}

func TestRedeemUnknownCode(t *testing.T) {
	v := impl.NewCodeVault(10)
	_, err := v.Redeem(impl.RedeemRequest{
		Code:        "code-404",
		ClientID:    testClientID,
		RedirectURI: testRedirect,
		Verifier:    testVerifier,
	}, vaultTime())
	if !errors.Is(err, impl.ErrCodeUnknown) {
		t.Fatalf("want ErrCodeUnknown, got %v", err)
	}
}

func TestRedeemHappyPathS256(t *testing.T) {
	v := impl.NewCodeVault(10)
	now := vaultTime()
	code := issueS256(t, v, now)
	token, err := v.Redeem(impl.RedeemRequest{
		Code:        code,
		ClientID:    testClientID,
		RedirectURI: testRedirect,
		Verifier:    testVerifier,
	}, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("redeem: %v", err)
	}
	if token.Subject != testSubjectID {
		t.Fatalf("subject = %q, want %q", token.Subject, testSubjectID)
	}
	if token.ClientID != testClientID {
		t.Fatalf("client = %q, want %q", token.ClientID, testClientID)
	}
	if !token.ExpiresAt.Equal(now.Add(11 * time.Minute)) {
		t.Fatalf("token expiry = %v, want %v", token.ExpiresAt, now.Add(11*time.Minute))
	}
	info, ok := v.Inspect(code)
	if !ok || !info.Burned {
		t.Fatalf("code should be burned after redeem: %+v, ok=%v", info, ok)
	}
	if got := v.Stats().Redeemed; got != 1 {
		t.Fatalf("redeemed = %d, want 1", got)
	}
}

func TestRedeemHappyPathPlain(t *testing.T) {
	v := impl.NewCodeVault(10)
	now := vaultTime()
	code, err := v.Issue(impl.AuthCodeRequest{
		ClientID:    testClientID,
		RedirectURI: testRedirect,
		Challenge:   testVerifier,
		Method:      "plain",
		Subject:     testSubjectID,
		TTL:         time.Minute,
	}, now)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	token, err := v.Redeem(impl.RedeemRequest{
		Code:        code,
		ClientID:    testClientID,
		RedirectURI: testRedirect,
		Verifier:    testVerifier,
	}, now)
	if err != nil {
		t.Fatalf("redeem: %v", err)
	}
	if token.AccessToken == "" {
		t.Fatal("access token must not be empty")
	}
}

func TestRedeemExpired(t *testing.T) {
	v := impl.NewCodeVault(10)
	now := vaultTime()
	code, err := v.Issue(impl.AuthCodeRequest{
		ClientID:    testClientID,
		RedirectURI: testRedirect,
		Challenge:   testVerifier,
		Method:      "plain",
		Subject:     testSubjectID,
		TTL:         time.Minute,
	}, now)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	_, err = v.Redeem(impl.RedeemRequest{
		Code:        code,
		ClientID:    testClientID,
		RedirectURI: testRedirect,
		Verifier:    testVerifier,
	}, now.Add(2*time.Minute))
	if !errors.Is(err, impl.ErrCodeExpired) {
		t.Fatalf("want ErrCodeExpired, got %v", err)
	}
	info, ok := v.Inspect(code)
	if !ok || !info.Burned {
		t.Fatalf("expired code should be burned: %+v, ok=%v", info, ok)
	}
}

func TestRedeemClientMismatch(t *testing.T) {
	v := impl.NewCodeVault(10)
	now := vaultTime()
	code := issueS256(t, v, now)
	_, err := v.Redeem(impl.RedeemRequest{
		Code:        code,
		ClientID:    "client-b",
		RedirectURI: testRedirect,
		Verifier:    testVerifier,
	}, now)
	if !errors.Is(err, impl.ErrClientMismatch) {
		t.Fatalf("want ErrClientMismatch, got %v", err)
	}
}

func TestRedeemSameCodeTwice(t *testing.T) {
	v := impl.NewCodeVault(10)
	now := vaultTime()
	code := issueS256(t, v, now)
	if _, err := v.Redeem(impl.RedeemRequest{
		Code:        code,
		ClientID:    testClientID,
		RedirectURI: testRedirect,
		Verifier:    testVerifier,
	}, now); err != nil {
		t.Fatalf("first redeem: %v", err)
	}
	_, err := v.Redeem(impl.RedeemRequest{
		Code:        code,
		ClientID:    testClientID,
		RedirectURI: testRedirect,
		Verifier:    testVerifier,
	}, now)
	if !errors.Is(err, impl.ErrCodeBurned) {
		t.Fatalf("second redeem: want ErrCodeBurned, got %v", err)
	}
}

func TestRevokeThenRedeem(t *testing.T) {
	v := impl.NewCodeVault(10)
	now := vaultTime()
	code := issueS256(t, v, now)
	if err := v.Revoke(code); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	info, ok := v.Inspect(code)
	if !ok || !info.Burned {
		t.Fatalf("revoked code should be burned: %+v, ok=%v", info, ok)
	}
	_, err := v.Redeem(impl.RedeemRequest{
		Code:        code,
		ClientID:    testClientID,
		RedirectURI: testRedirect,
		Verifier:    testVerifier,
	}, now)
	if !errors.Is(err, impl.ErrCodeBurned) {
		t.Fatalf("want ErrCodeBurned, got %v", err)
	}
}

func TestRevokeUnknown(t *testing.T) {
	v := impl.NewCodeVault(10)
	if err := v.Revoke("code-404"); !errors.Is(err, impl.ErrCodeUnknown) {
		t.Fatalf("want ErrCodeUnknown, got %v", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	v := impl.NewCodeVault(10)
	now := vaultTime()
	first := issueS256(t, v, now)
	second, err := v.Issue(impl.AuthCodeRequest{
		ClientID:    testClientID,
		RedirectURI: testRedirect,
		Challenge:   testVerifier,
		Method:      "plain",
		Subject:     testSubjectID,
		TTL:         time.Minute,
	}, now)
	if err != nil {
		t.Fatalf("second issue: %v", err)
	}
	if _, err := v.Redeem(impl.RedeemRequest{
		Code:        first,
		ClientID:    testClientID,
		RedirectURI: testRedirect,
		Verifier:    testVerifier,
	}, now); err != nil {
		t.Fatalf("redeem: %v", err)
	}
	snap := v.Snapshot()
	restored := impl.NewCodeVault(10)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	firstInfo, ok := restored.Inspect(first)
	if !ok || !firstInfo.Burned {
		t.Fatalf("first code after restore = %+v, ok=%v", firstInfo, ok)
	}
	secondInfo, ok := restored.Inspect(second)
	if !ok || secondInfo.Burned {
		t.Fatalf("second code after restore = %+v, ok=%v", secondInfo, ok)
	}
	if restored.Count() != v.Count() {
		t.Fatalf("count after restore = %d, want %d", restored.Count(), v.Count())
	}
	if restored.Stats() != v.Stats() {
		t.Fatalf("stats after restore = %+v, want %+v", restored.Stats(), v.Stats())
	}
}

func TestPurgeExpiredRemoves(t *testing.T) {
	v := impl.NewCodeVault(10)
	now := vaultTime()
	for i := 0; i < 2; i++ {
		if _, err := v.Issue(impl.AuthCodeRequest{
			ClientID:    testClientID,
			RedirectURI: testRedirect,
			Challenge:   testVerifier,
			Method:      "plain",
			Subject:     testSubjectID,
			TTL:         time.Minute,
		}, now); err != nil {
			t.Fatalf("issue %d: %v", i+1, err)
		}
	}
	if got := v.PurgeExpired(now.Add(2 * time.Minute)); got != 2 {
		t.Fatalf("purged = %d, want 2", got)
	}
	if got := v.Count(); got != 0 {
		t.Fatalf("count = %d, want 0", got)
	}
	if _, ok := v.Inspect("code-1"); ok {
		t.Fatal("code-1 should be gone after purge")
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	v := impl.NewCodeVault(10)
	snap := impl.VaultSnapshot{Version: 99, Next: 1, Entries: map[string]impl.CodeInfo{}}
	if err := v.Restore(snap); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
