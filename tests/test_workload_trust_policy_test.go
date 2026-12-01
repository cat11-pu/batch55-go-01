package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-auth-12"
)

const (
	trustIssuer   = "https://token.actions.example"
	trustAudience = "sts.example.com"
)

func newTrustFixture(t *testing.T) *impl.TrustPolicy {
	t.Helper()
	return impl.NewTrustPolicy(impl.TrustConfig{
		MaxLifetime: 24 * time.Hour,
		Clock:       func() time.Time { return time.Date(2026, 2, 2, 10, 0, 0, 0, time.UTC) },
	})
}

func defineTrust(t *testing.T, p *impl.TrustPolicy, spec impl.PolicySpec) string {
	t.Helper()
	id, err := p.Define(spec)
	if err != nil {
		t.Fatalf("define %s: %v", spec.ID, err)
	}
	return id
}

func trustRequest() impl.IdentityRequest {
	return impl.IdentityRequest{
		Issuer:            trustIssuer,
		Audience:          trustAudience,
		Subject:           "repo:org/checkout",
		Conditions:        map[string]string{"env": "prod"},
		RequestedLifetime: 5 * time.Minute,
	}
}

func TestDefineStoresPolicy(t *testing.T) {
	p := newTrustFixture(t)
	id := defineTrust(t, p, impl.PolicySpec{
		ID:             "pol-a",
		Issuer:         trustIssuer,
		Audience:       trustAudience,
		SubjectPattern: "repo:org/checkout",
		MaxLifetime:    15 * time.Minute,
		Conditions:     map[string]string{"env": "prod"},
	})
	if id != "pol-a" {
		t.Fatalf("id = %q, want pol-a", id)
	}
	info, ok := p.Policy("pol-a")
	if !ok {
		t.Fatal("policy pol-a missing")
	}
	if info.Issuer != trustIssuer || info.SubjectPattern != "repo:org/checkout" || info.MaxLifetime != 15*time.Minute {
		t.Fatalf("policy = %+v", info)
	}
	if info.Disabled {
		t.Fatal("fresh policy must be enabled")
	}
	if p.Count() != 1 {
		t.Fatalf("count = %d, want 1", p.Count())
	}
}

func TestDefineRejectsEmptyFields(t *testing.T) {
	p := newTrustFixture(t)
	_, err := p.Define(impl.PolicySpec{
		Issuer:         "",
		Audience:       trustAudience,
		SubjectPattern: "repo:org/checkout",
		MaxLifetime:    time.Minute,
	})
	if !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestDefineRejectsDuplicateID(t *testing.T) {
	p := newTrustFixture(t)
	defineTrust(t, p, impl.PolicySpec{
		ID:             "pol-a",
		Issuer:         trustIssuer,
		Audience:       trustAudience,
		SubjectPattern: "repo:org/checkout",
		MaxLifetime:    time.Minute,
	})
	_, err := p.Define(impl.PolicySpec{
		ID:             "pol-a",
		Issuer:         trustIssuer,
		Audience:       trustAudience,
		SubjectPattern: "repo:org/billing",
		MaxLifetime:    time.Minute,
	})
	if !errors.Is(err, impl.ErrPolicyExists) {
		t.Fatalf("want ErrPolicyExists, got %v", err)
	}
}

func TestDefineRejectsZeroLifetime(t *testing.T) {
	p := newTrustFixture(t)
	_, err := p.Define(impl.PolicySpec{
		Issuer:         trustIssuer,
		Audience:       trustAudience,
		SubjectPattern: "repo:org/checkout",
		MaxLifetime:    0,
	})
	if !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestPoliciesForIssuerFiltersAndSorts(t *testing.T) {
	p := newTrustFixture(t)
	defineTrust(t, p, impl.PolicySpec{ID: "pol-b", Issuer: trustIssuer, Audience: trustAudience, SubjectPattern: "repo:org/b", MaxLifetime: time.Minute})
	defineTrust(t, p, impl.PolicySpec{ID: "pol-a", Issuer: trustIssuer, Audience: trustAudience, SubjectPattern: "repo:org/a", MaxLifetime: time.Minute})
	defineTrust(t, p, impl.PolicySpec{ID: "pol-c", Issuer: "https://other.example", Audience: trustAudience, SubjectPattern: "repo:org/c", MaxLifetime: time.Minute})
	got := p.PoliciesFor(trustIssuer)
	if len(got) != 2 {
		t.Fatalf("policies = %d, want 2", len(got))
	}
	if got[0].ID != "pol-a" || got[1].ID != "pol-b" {
		t.Fatalf("order = %q,%q, want pol-a,pol-b", got[0].ID, got[1].ID)
	}
}

func TestDisableRemovesPolicyFromEvaluation(t *testing.T) {
	p := newTrustFixture(t)
	defineTrust(t, p, impl.PolicySpec{
		ID:             "pol-a",
		Issuer:         trustIssuer,
		Audience:       trustAudience,
		SubjectPattern: "repo:org/checkout",
		MaxLifetime:    15 * time.Minute,
	})
	if err := p.Disable("pol-a"); err != nil {
		t.Fatalf("disable: %v", err)
	}
	info, ok := p.Policy("pol-a")
	if !ok || !info.Disabled {
		t.Fatalf("policy = %+v ok=%v, want disabled", info, ok)
	}
	if _, err := p.Evaluate(trustRequest()); !errors.Is(err, impl.ErrNoPolicy) {
		t.Fatalf("want ErrNoPolicy, got %v", err)
	}
	if got := p.PoliciesFor(trustIssuer); len(got) != 0 {
		t.Fatalf("policies for issuer = %d, want 0", len(got))
	}
}

func TestDisableUnknownPolicy(t *testing.T) {
	p := newTrustFixture(t)
	if err := p.Disable("pol-404"); !errors.Is(err, impl.ErrPolicyUnknown) {
		t.Fatalf("want ErrPolicyUnknown, got %v", err)
	}
}

func TestEvaluateIssuerMismatch(t *testing.T) {
	p := newTrustFixture(t)
	defineTrust(t, p, impl.PolicySpec{
		ID:             "pol-a",
		Issuer:         trustIssuer,
		Audience:       trustAudience,
		SubjectPattern: "repo:org/checkout",
		MaxLifetime:    15 * time.Minute,
	})
	req := trustRequest()
	req.Issuer = "https://evil.example"
	if _, err := p.Evaluate(req); !errors.Is(err, impl.ErrNoPolicy) {
		t.Fatalf("want ErrNoPolicy, got %v", err)
	}
}

func TestEvaluateAudienceMismatch(t *testing.T) {
	p := newTrustFixture(t)
	defineTrust(t, p, impl.PolicySpec{
		ID:             "pol-a",
		Issuer:         trustIssuer,
		Audience:       trustAudience,
		SubjectPattern: "repo:org/checkout",
		MaxLifetime:    15 * time.Minute,
	})
	req := trustRequest()
	req.Audience = "other.example.com"
	if _, err := p.Evaluate(req); !errors.Is(err, impl.ErrNoPolicy) {
		t.Fatalf("want ErrNoPolicy, got %v", err)
	}
}

func TestEvaluateSubjectExactMatch(t *testing.T) {
	p := newTrustFixture(t)
	defineTrust(t, p, impl.PolicySpec{
		ID:             "pol-a",
		Issuer:         trustIssuer,
		Audience:       trustAudience,
		SubjectPattern: "repo:org/checkout",
		MaxLifetime:    15 * time.Minute,
	})
	dec, err := p.Evaluate(trustRequest())
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if dec.PolicyID != "pol-a" || dec.Subject != "repo:org/checkout" || dec.Audience != trustAudience {
		t.Fatalf("decision = %+v", dec)
	}
	if dec.Token == "" {
		t.Fatal("token is empty")
	}
}

func TestEvaluateWholeSegmentWildcard(t *testing.T) {
	p := newTrustFixture(t)
	defineTrust(t, p, impl.PolicySpec{
		ID:             "pol-a",
		Issuer:         trustIssuer,
		Audience:       trustAudience,
		SubjectPattern: "repo:org/*",
		MaxLifetime:    15 * time.Minute,
	})
	req := trustRequest()
	req.Subject = "repo:org/billing"
	if _, err := p.Evaluate(req); err != nil {
		t.Fatalf("evaluate wildcard: %v", err)
	}
}

func TestEvaluateConditionUnmet(t *testing.T) {
	p := newTrustFixture(t)
	defineTrust(t, p, impl.PolicySpec{
		ID:             "pol-a",
		Issuer:         trustIssuer,
		Audience:       trustAudience,
		SubjectPattern: "repo:org/*",
		MaxLifetime:    15 * time.Minute,
		Conditions:     map[string]string{"env": "prod"},
	})
	req := trustRequest()
	req.Conditions = map[string]string{"env": "staging"}
	if _, err := p.Evaluate(req); !errors.Is(err, impl.ErrNoPolicy) {
		t.Fatalf("want ErrNoPolicy, got %v", err)
	}
}

func TestEvaluateRequestedLifetimeBelowCap(t *testing.T) {
	p := newTrustFixture(t)
	defineTrust(t, p, impl.PolicySpec{
		ID:             "pol-a",
		Issuer:         trustIssuer,
		Audience:       trustAudience,
		SubjectPattern: "repo:org/*",
		MaxLifetime:    15 * time.Minute,
	})
	req := trustRequest()
	req.RequestedLifetime = 3 * time.Minute
	dec, err := p.Evaluate(req)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if dec.Lifetime != 3*time.Minute {
		t.Fatalf("lifetime = %v, want 3m", dec.Lifetime)
	}
	if dec.ExpiresAt.Sub(dec.IssuedAt) != 3*time.Minute {
		t.Fatalf("window = %v, want 3m", dec.ExpiresAt.Sub(dec.IssuedAt))
	}
}

func TestSnapshotRestoreKeepsPolicies(t *testing.T) {
	p := newTrustFixture(t)
	defineTrust(t, p, impl.PolicySpec{
		ID:             "pol-a",
		Issuer:         trustIssuer,
		Audience:       trustAudience,
		SubjectPattern: "repo:org/checkout",
		MaxLifetime:    15 * time.Minute,
	})
	snap := p.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := newTrustFixture(t)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if _, ok := restored.Policy("pol-a"); !ok {
		t.Fatal("policy missing after restore")
	}
	if _, err := restored.Evaluate(trustRequest()); err != nil {
		t.Fatalf("evaluate after restore: %v", err)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	p := newTrustFixture(t)
	if err := p.Restore(impl.TrustSnapshot{Version: 42}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
