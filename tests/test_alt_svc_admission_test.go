package task

import (
	"errors"
	"reflect"
	"testing"
	"time"

	impl "gsb/batch55-go-net-20"
)

var altNow = time.Unix(1700000000, 0)

const originMain = "https://a.example.com"

func trustedContext() impl.ResponseContext {
	return impl.ResponseContext{Origin: originMain, Secure: true, Authenticated: true}
}

func TestApplyAcceptsSameHost(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	report, err := a.Apply(trustedContext(), `h3="a.example.com:8443"; ma=3600`, altNow)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.Accepted != 1 || report.Quarantined != 0 {
		t.Fatalf("report = %+v, want accepted 1", report)
	}
	alt, ok := a.Select(originMain, altNow)
	if !ok || alt.Host != "a.example.com" || alt.Port != 8443 || alt.Protocol != "h3" {
		t.Fatalf("select = %+v ok=%v", alt, ok)
	}
	if got := a.Stats().Accepted; got != 1 {
		t.Fatalf("stats accepted = %d, want 1", got)
	}
}

func TestApplyParsesMultipleAlternatives(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	header := `h3="a.example.com:8443"; ma=100, h2="a.example.com:8444"; ma=200`
	report, err := a.Apply(trustedContext(), header, altNow)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.Accepted != 2 {
		t.Fatalf("accepted = %d, want 2", report.Accepted)
	}
	if got := len(a.Candidates(originMain, altNow)); got != 2 {
		t.Fatalf("candidates = %d, want 2", got)
	}
	alt, ok := a.Select(originMain, altNow)
	if !ok || alt.Port != 8444 || alt.Protocol != "h2" {
		t.Fatalf("select = %+v ok=%v, want h2:8444", alt, ok)
	}
}

func TestApplyRejectsMalformedHeader(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	headers := []string{
		`h3="a.example.com:8443" extra`,
		`h3=a.example.com:8443`,
		`h3="a.example.com"`,
		`h3="a.example.com:70000"`,
		``,
	}
	for _, header := range headers {
		if _, err := a.Apply(trustedContext(), header, altNow); !errors.Is(err, impl.ErrBadHeader) {
			t.Fatalf("header %q want ErrBadHeader, got %v", header, err)
		}
	}
	if _, ok := a.Select(originMain, altNow); ok {
		t.Fatalf("select should fall back after malformed headers")
	}
	if got := a.Stats().RejectedSyntax; got != len(headers) {
		t.Fatalf("rejected syntax = %d, want %d", got, len(headers))
	}
}

func TestApplyIgnoresUnsupportedProtocol(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	header := `spdy="a.example.com:443"; ma=60, h3="a.example.com:8443"; ma=60`
	report, err := a.Apply(trustedContext(), header, altNow)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.Accepted != 1 || report.Ignored != 1 {
		t.Fatalf("report = %+v, want accepted 1 ignored 1", report)
	}
	candidates := a.Candidates(originMain, altNow)
	if len(candidates) != 1 || candidates[0].Protocol != "h3" {
		t.Fatalf("candidates = %+v", candidates)
	}
}

func TestApplyClampsMaxAge(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	if _, err := a.Apply(trustedContext(), `h3="a.example.com:8443"; ma=99999999`, altNow); err != nil {
		t.Fatalf("apply: %v", err)
	}
	candidates := a.Candidates(originMain, altNow)
	if len(candidates) != 1 {
		t.Fatalf("candidates = %+v", candidates)
	}
	want := altNow.Add(604800 * time.Second)
	if !candidates[0].ExpiresAt.Equal(want) {
		t.Fatalf("expires at = %v, want %v", candidates[0].ExpiresAt, want)
	}
}

func TestApplyDefaultMaxAge(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	if _, err := a.Apply(trustedContext(), `h3="a.example.com:8443"`, altNow); err != nil {
		t.Fatalf("apply: %v", err)
	}
	candidates := a.Candidates(originMain, altNow)
	want := altNow.Add(86400 * time.Second)
	if len(candidates) != 1 || !candidates[0].ExpiresAt.Equal(want) {
		t.Fatalf("candidates = %+v, want expiry %v", candidates, want)
	}
}

func TestApplyReplacesSameCandidate(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	if _, err := a.Apply(trustedContext(), `h3="a.example.com:8443"; ma=60`, altNow); err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if _, err := a.Apply(trustedContext(), `h3="a.example.com:8443"; ma=600`, altNow); err != nil {
		t.Fatalf("second apply: %v", err)
	}
	candidates := a.Candidates(originMain, altNow)
	if len(candidates) != 1 {
		t.Fatalf("candidates = %+v, want 1", candidates)
	}
	if want := altNow.Add(600 * time.Second); !candidates[0].ExpiresAt.Equal(want) {
		t.Fatalf("expires at = %v, want %v", candidates[0].ExpiresAt, want)
	}
	if got := a.Stats().Adverts; got != 2 {
		t.Fatalf("adverts = %d, want 2", got)
	}
}

func TestExpiryRemovesCandidate(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	if _, err := a.Apply(trustedContext(), `h3="a.example.com:8443"; ma=100`, altNow); err != nil {
		t.Fatalf("apply: %v", err)
	}
	later := altNow.Add(101 * time.Second)
	if got := len(a.Candidates(originMain, later)); got != 0 {
		t.Fatalf("candidates after expiry = %d, want 0", got)
	}
	if _, ok := a.Select(originMain, later); ok {
		t.Fatalf("select should fall back after expiry")
	}
}

func TestSelectFallbackOrigin(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	alt, ok := a.Select(originMain, altNow)
	if ok {
		t.Fatalf("select on empty pool should report no alternative")
	}
	if alt.Host != "a.example.com" || alt.Port != 443 || alt.Protocol != "origin" {
		t.Fatalf("fallback = %+v, want origin a.example.com:443", alt)
	}
}

func TestOnFailureDropsNonPersist(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	if _, err := a.Apply(trustedContext(), `h3="a.example.com:8443"; ma=600`, altNow); err != nil {
		t.Fatalf("apply: %v", err)
	}
	alt, alive := a.OnFailure(originMain, altNow)
	if alive {
		t.Fatalf("non-persist candidate should not survive failure: %+v", alt)
	}
	if _, ok := a.Select(originMain, altNow); ok {
		t.Fatalf("select should fall back after failure")
	}
	if got := a.Stats().Failures; got != 1 {
		t.Fatalf("failures = %d, want 1", got)
	}
}

func TestOnFailureKeepsPersistOnce(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	if _, err := a.Apply(trustedContext(), `h3="a.example.com:8443"; ma=600; persist=1`, altNow); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if _, alive := a.OnFailure(originMain, altNow); !alive {
		t.Fatalf("persist candidate should survive first failure")
	}
	if _, ok := a.Select(originMain, altNow); !ok {
		t.Fatalf("persist candidate should remain selectable")
	}
	if _, alive := a.OnFailure(originMain, altNow); alive {
		t.Fatalf("persist candidate should be evicted on second failure")
	}
	if _, ok := a.Select(originMain, altNow); ok {
		t.Fatalf("select should fall back after second failure")
	}
}

func TestStatsCountsAdverts(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	if _, err := a.Apply(trustedContext(), `h3="a.example.com:8443"; ma=60`, altNow); err != nil {
		t.Fatalf("valid apply: %v", err)
	}
	if _, err := a.Apply(trustedContext(), `broken`, altNow); !errors.Is(err, impl.ErrBadHeader) {
		t.Fatalf("broken header want ErrBadHeader, got %v", err)
	}
	stats := a.Stats()
	if stats.Adverts != 2 || stats.Accepted != 1 || stats.RejectedSyntax != 1 {
		t.Fatalf("stats = %+v, want adverts 2 accepted 1 rejected 1", stats)
	}
}

func TestSnapshotRestoreCandidates(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	if _, err := a.Apply(trustedContext(), `h3="a.example.com:8443"; ma=600`, altNow); err != nil {
		t.Fatalf("apply: %v", err)
	}
	snap, err := a.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewAltSvcAdmission()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	alt, ok := restored.Select(originMain, altNow)
	if !ok || alt.Port != 8443 {
		t.Fatalf("restored select = %+v ok=%v", alt, ok)
	}
	if got := len(restored.Candidates(originMain, altNow)); got != 1 {
		t.Fatalf("restored candidates = %d, want 1", got)
	}
	if err := restored.Restore(impl.AltSvcState{Version: 2}); !errors.Is(err, impl.ErrStateVersion) {
		t.Fatalf("bad version want ErrStateVersion, got %v", err)
	}
}

func TestApplyRejectsBadOrigin(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	ctx := trustedContext()
	ctx.Origin = "not-a-url"
	if _, err := a.Apply(ctx, `h3="a.example.com:8443"; ma=60`, altNow); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("bad origin want ErrInvalidInput, got %v", err)
	}
}

func TestOriginsListsAppliedOrigins(t *testing.T) {
	a := impl.NewAltSvcAdmission()
	if _, err := a.Apply(trustedContext(), `h3="a.example.com:8443"; ma=60`, altNow); err != nil {
		t.Fatalf("apply 443: %v", err)
	}
	ctx := trustedContext()
	ctx.Origin = "https://a.example.com:8443"
	if _, err := a.Apply(ctx, `h3="a.example.com:8445"; ma=60`, altNow); err != nil {
		t.Fatalf("apply 8443: %v", err)
	}
	got := a.Origins()
	want := []string{"https://a.example.com", "https://a.example.com:8443"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("origins = %v, want %v", got, want)
	}
}
