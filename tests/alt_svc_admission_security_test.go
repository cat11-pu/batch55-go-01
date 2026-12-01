package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-net-20"
)

func TestSecurityRecordUntrustedContexts(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	contexts := []impl.ResponseContext{
		{Origin: originMain, Secure: false, Authenticated: true},
		{Origin: originMain, Secure: true, Authenticated: false},
		{Origin: originMain, Secure: true, Authenticated: true, Via: true},
	}
	for _, ctx := range contexts {
		if _, err := a.Apply(ctx, `h3="cdn.other.net:8443"; ma=60`, altNow); !errors.Is(err, impl.ErrUntrustedContext) {
			t.Fatalf("apply untrusted: %v", err)
		}
	}
	if stats := a.Stats(); stats.RejectedUntrusted != len(contexts) {
		t.Fatalf("rejected untrusted = %d, want %d", stats.RejectedUntrusted, len(contexts))
	}
	if got := len(a.Candidates(originMain, altNow)); got != 0 {
		t.Fatalf("untrusted context wrote %d candidates", got)
	}
	if got := len(a.Quarantined(originMain, altNow)); got != 0 {
		t.Fatalf("untrusted context wrote %d quarantined candidates", got)
	}
}

func TestSecurityRecordCrossHostProof(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	report, err := a.Apply(trustedContext(), `h3="cdn.other.net:8443"; ma=600`, altNow)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.Accepted != 0 || report.Quarantined != 1 {
		t.Fatalf("report = %+v", report)
	}
	if alt, ok := a.Select(originMain, altNow); ok || alt.Host != "a.example.com" {
		t.Fatalf("quarantined candidate selected: %+v ok=%v", alt, ok)
	}

	missingOrigin := impl.Proof{
		CandidateHost: "cdn.other.net",
		SANs:          []string{"cdn.other.net"},
		ResolvedIP:    "203.0.113.10",
	}
	if promoted, err := a.SubmitProof(originMain, "cdn.other.net", missingOrigin, altNow); !errors.Is(err, impl.ErrProofRejected) || promoted {
		t.Fatalf("proof without origin SAN: promoted=%v err=%v", promoted, err)
	}
	missingCandidate := impl.Proof{
		CandidateHost: "cdn.other.net",
		SANs:          []string{"a.example.com"},
		ResolvedIP:    "203.0.113.10",
	}
	if promoted, err := a.SubmitProof(originMain, "cdn.other.net", missingCandidate, altNow); !errors.Is(err, impl.ErrProofRejected) || promoted {
		t.Fatalf("proof without candidate SAN: promoted=%v err=%v", promoted, err)
	}

	complete := impl.Proof{
		CandidateHost: "cdn.other.net",
		SANs:          []string{"a.example.com", "cdn.other.net"},
		ResolvedIP:    "203.0.113.10",
	}
	if promoted, err := a.SubmitProof(originMain, "cdn.other.net", complete, altNow); err != nil || !promoted {
		t.Fatalf("complete proof: promoted=%v err=%v", promoted, err)
	}
	alt, ok := a.Select(originMain, altNow)
	if !ok || alt.Host != "cdn.other.net" || alt.Port != 8443 {
		t.Fatalf("select after promotion = %+v ok=%v", alt, ok)
	}
	if got := len(a.Quarantined(originMain, altNow)); got != 0 {
		t.Fatalf("quarantined after promotion = %d", got)
	}
	candidates := a.Candidates(originMain, altNow)
	if len(candidates) != 1 || candidates[0].Quarantined || candidates[0].Failures != 0 {
		t.Fatalf("promoted candidate = %+v", candidates)
	}
	if got := a.Stats().Promoted; got != 1 {
		t.Fatalf("promoted stats = %d, want 1", got)
	}
}

func TestSecurityRecordProofAddressPolicy(t *testing.T) {
	addresses := []string{"", "127.0.0.1", "10.0.0.1", "192.168.1.1", "172.16.0.1", "169.254.1.1", "224.0.0.1", "0.0.0.0", "::1", "fd00::1", "fe80::1", "ff00::1", "::"}
	for _, address := range addresses {
		a := impl.NewAltSvcAdmission()
		if _, err := a.Apply(trustedContext(), `h3="cdn.other.net:8443"; ma=600`, altNow); err != nil {
			t.Fatalf("apply: %v", err)
		}
		proof := impl.Proof{
			CandidateHost: "cdn.other.net",
			SANs:          []string{"a.example.com", "cdn.other.net"},
			ResolvedIP:    address,
		}
		if promoted, err := a.SubmitProof(originMain, "cdn.other.net", proof, altNow); !errors.Is(err, impl.ErrProofRejected) || promoted {
			t.Fatalf("address %q: promoted=%v err=%v", address, promoted, err)
		}
	}

	a := impl.NewAltSvcAdmission()
	if _, err := a.Apply(trustedContext(), `h3="cdn.other.net:8443"; ma=600`, altNow); err != nil {
		t.Fatalf("apply: %v", err)
	}
	proof := impl.Proof{
		CandidateHost: "cdn.other.net",
		SANs:          []string{"a.example.com", "*.other.net"},
		ResolvedIP:    "203.0.113.10",
	}
	if promoted, err := a.SubmitProof(originMain, "cdn.other.net", proof, altNow); !errors.Is(err, impl.ErrProofRejected) || promoted {
		t.Fatalf("wildcard SAN: promoted=%v err=%v", promoted, err)
	}
}

func TestSecurityRecordCrossHostReplacement(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	if _, err := a.Apply(trustedContext(), `h3="cdn.other.net:8443"; ma=600`, altNow); err != nil {
		t.Fatalf("apply: %v", err)
	}
	proof := impl.Proof{
		CandidateHost: "cdn.other.net",
		SANs:          []string{"a.example.com", "cdn.other.net"},
		ResolvedIP:    "203.0.113.10",
	}
	if _, err := a.SubmitProof(originMain, "cdn.other.net", proof, altNow); err != nil {
		t.Fatalf("proof: %v", err)
	}
	if _, ok := a.Select(originMain, altNow); !ok {
		t.Fatalf("candidate should be selectable after proof")
	}
	report, err := a.Apply(trustedContext(), `h3="cdn.other.net:8443"; ma=600`, altNow)
	if err != nil {
		t.Fatalf("repeat apply: %v", err)
	}
	if report.Quarantined != 1 {
		t.Fatalf("report = %+v", report)
	}
	if _, ok := a.Select(originMain, altNow); ok {
		t.Fatalf("repeated cross-host advert must be quarantined again")
	}
	if got := len(a.Candidates(originMain, altNow)); got != 1 {
		t.Fatalf("candidate count = %d, want replacement only", got)
	}
	if got := len(a.Quarantined(originMain, altNow)); got != 1 {
		t.Fatalf("quarantined count = %d, want 1", got)
	}
}

func TestSecurityRecordOriginScopedClear(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	if _, err := a.Apply(trustedContext(), `h3="a.example.com:8443"; ma=600`, altNow); err != nil {
		t.Fatalf("apply origin A: %v", err)
	}
	if _, err := a.Apply(trustedContext(), `h3="cdn.other.net:9443"; ma=600`, altNow); err != nil {
		t.Fatalf("quarantine origin A: %v", err)
	}
	ctxB := trustedContext()
	ctxB.Origin = "https://a.example.com:8443"
	if _, err := a.Apply(ctxB, `h3="a.example.com:8445"; ma=600`, altNow); err != nil {
		t.Fatalf("apply origin B: %v", err)
	}

	report, err := a.Apply(trustedContext(), `h3="a.example.com:8443"; ma=0`, altNow)
	if err != nil {
		t.Fatalf("clear origin A: %v", err)
	}
	if !report.Cleared {
		t.Fatalf("clear report = %+v", report)
	}
	if got := len(a.Candidates(originMain, altNow)); got != 0 {
		t.Fatalf("origin A candidates after clear = %d, want 0", got)
	}
	if got := len(a.Quarantined(originMain, altNow)); got != 0 {
		t.Fatalf("origin A quarantined after clear = %d, want 0", got)
	}
	if got := len(a.Candidates(ctxB.Origin, altNow)); got != 1 {
		t.Fatalf("origin B candidates after clear = %d, want 1", got)
	}
	if alt, ok := a.Select(ctxB.Origin, altNow); !ok || alt.Port != 8445 {
		t.Fatalf("origin B select = %+v ok=%v", alt, ok)
	}
	if got := a.Stats().Cleared; got != 1 {
		t.Fatalf("cleared stats = %d, want 1", got)
	}
}

func TestSecurityRecordSelectionBoundary(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	header := `h3="a.example.com:8443"; ma=200, h2="a.example.com:8444"; ma=200, h3="a.example.com:8445"; ma=600`
	if _, err := a.Apply(trustedContext(), header, altNow); err != nil {
		t.Fatalf("apply: %v", err)
	}
	alt, ok := a.Select(originMain, altNow)
	if !ok || alt.Protocol != "h3" || alt.Port != 8445 {
		t.Fatalf("latest candidate = %+v ok=%v", alt, ok)
	}
	if got := len(a.Candidates(originMain, altNow.Add(200*time.Second))); got != 1 {
		t.Fatalf("candidates after one expiry = %d, want 1", got)
	}
	if alt, ok := a.Select(originMain, altNow.Add(600*time.Second)); ok || alt.Protocol != "origin" {
		t.Fatalf("expiry boundary select = %+v ok=%v", alt, ok)
	}
	if got := len(a.Candidates(originMain, altNow.Add(600*time.Second))); got != 0 {
		t.Fatalf("candidates at expiry boundary = %d, want 0", got)
	}
}

func TestSecurityRecordFailover(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	header := `h3="a.example.com:8443"; ma=200, h2="a.example.com:8444"; ma=100`
	if _, err := a.Apply(trustedContext(), header, altNow); err != nil {
		t.Fatalf("apply: %v", err)
	}
	alt, alive := a.OnFailure(originMain, altNow)
	if !alive || alt.Port != 8444 || alt.Protocol != "h2" {
		t.Fatalf("failover = %+v alive=%v", alt, alive)
	}
	if got := len(a.Candidates(originMain, altNow)); got != 1 {
		t.Fatalf("candidates after failure = %d, want 1", got)
	}
}

func TestSecurityRecordRestoreQuarantine(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	if _, err := a.Apply(trustedContext(), `h3="cdn.other.net:8443"; ma=600`, altNow); err != nil {
		t.Fatalf("apply: %v", err)
	}
	snap, err := a.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := impl.NewAltSvcAdmission()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if _, ok := restored.Select(originMain, altNow); ok {
		t.Fatalf("restored quarantined candidate was selectable")
	}
	candidates := restored.Candidates(originMain, altNow)
	if len(candidates) != 1 || !candidates[0].Quarantined {
		t.Fatalf("restored candidates = %+v", candidates)
	}
	if !candidates[0].ExpiresAt.Equal(altNow.Add(600 * time.Second)) {
		t.Fatalf("restored expiry = %v", candidates[0].ExpiresAt)
	}
}

func TestSecurityRecordRestoreAtomic(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	if _, err := a.Apply(trustedContext(), `h3="a.example.com:8443"; ma=600`, altNow); err != nil {
		t.Fatalf("apply: %v", err)
	}
	bad := impl.AltSvcState{
		Version: 1,
		Candidates: []impl.Candidate{{
			Origin:   originMain,
			Protocol: "spdy",
			Host:     "a.example.com",
			Port:     9443,
		}},
	}
	if err := a.Restore(bad); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("restore invalid record: %v", err)
	}
	if alt, ok := a.Select(originMain, altNow); !ok || alt.Port != 8443 {
		t.Fatalf("failed restore changed state: %+v ok=%v", alt, ok)
	}
}

func TestSecurityRecordDelivery(t *testing.T) {
	untrusted := impl.NewAltSvcAdmission()
	ctx := trustedContext()
	ctx.Via = true
	if _, err := untrusted.Apply(ctx, `h3="cdn.other.net:8443"; ma=60`, altNow); !errors.Is(err, impl.ErrUntrustedContext) {
		t.Fatalf("untrusted apply: %v", err)
	}
	t.Logf("untrusted rejection count=%d", untrusted.Stats().RejectedUntrusted)

	cross := impl.NewAltSvcAdmission()
	if _, err := cross.Apply(trustedContext(), `h3="cdn.other.net:8443"; ma=600`, altNow); err != nil {
		t.Fatalf("cross-host apply: %v", err)
	}
	before, beforeSelected := cross.Select(originMain, altNow)
	missingOriginSAN := impl.Proof{
		CandidateHost: "cdn.other.net",
		SANs:          []string{"cdn.other.net"},
		ResolvedIP:    "203.0.113.10",
	}
	if promoted, err := cross.SubmitProof(originMain, "cdn.other.net", missingOriginSAN, altNow); !errors.Is(err, impl.ErrProofRejected) || promoted {
		t.Fatalf("incomplete proof: promoted=%v err=%v", promoted, err)
	}
	afterReject, afterRejectSelected := cross.Select(originMain, altNow)
	completeProof := impl.Proof{
		CandidateHost: "cdn.other.net",
		SANs:          []string{"a.example.com", "cdn.other.net"},
		ResolvedIP:    "203.0.113.10",
	}
	if promoted, err := cross.SubmitProof(originMain, "cdn.other.net", completeProof, altNow); err != nil || !promoted {
		t.Fatalf("complete proof: promoted=%v err=%v", promoted, err)
	}
	after, afterSelected := cross.Select(originMain, altNow)
	t.Logf(
		"cross-host before=%s:%d selected=%v; after_reject=%s:%d selected=%v; after_promote=%s:%d selected=%v",
		before.Host, before.Port, beforeSelected,
		afterReject.Host, afterReject.Port, afterRejectSelected,
		after.Host, after.Port, afterSelected,
	)

	scoped := impl.NewAltSvcAdmission()
	if _, err := scoped.Apply(trustedContext(), `h3="a.example.com:8443"; ma=600`, altNow); err != nil {
		t.Fatalf("apply origin A: %v", err)
	}
	otherOrigin := "https://a.example.com:8443"
	ctx = trustedContext()
	ctx.Origin = otherOrigin
	if _, err := scoped.Apply(ctx, `h3="a.example.com:8445"; ma=600`, altNow); err != nil {
		t.Fatalf("apply origin B: %v", err)
	}
	if _, err := scoped.Apply(trustedContext(), `h3="a.example.com:8443"; ma=0`, altNow); err != nil {
		t.Fatalf("clear origin A: %v", err)
	}
	clearedCount := len(scoped.Candidates(originMain, altNow))
	remainingCount := len(scoped.Candidates(otherOrigin, altNow))
	remaining, remainingSelected := scoped.Select(otherOrigin, altNow)
	t.Logf(
		"origin-scoped clear cleared=%d remaining=%d select=%s:%d selected=%v",
		clearedCount, remainingCount, remaining.Host, remaining.Port, remainingSelected,
	)
}
