package task

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	impl "gsb/batch55-go-auth-09"
)

const (
	sourceA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	handleB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func artifactAt(index uint16, source, handle string) string {
	return fmt.Sprintf("0004%04x%s%s", index, source, handle)
}

func twoEndpointRouter(t *testing.T) *impl.ArtifactRoute {
	t.Helper()
	r := impl.NewArtifactRoute()
	err := r.RegisterIdP(impl.IdPConfig{
		EntityID:  "idp-a",
		SourceID:  sourceA,
		Endpoints: []string{"https://idp.example/e0", "https://idp.example/e1"},
	})
	if err != nil {
		t.Fatalf("register idp: %v", err)
	}
	return r
}

func TestRegisterIdPNormalizesSourceID(t *testing.T) {
	r := impl.NewArtifactRoute()
	upper := strings.Repeat("AB", 20)
	if err := r.RegisterIdP(impl.IdPConfig{EntityID: "idp-a", SourceID: upper, Endpoints: []string{"https://idp.example/e0"}}); err != nil {
		t.Fatalf("register: %v", err)
	}
	cfg, ok := r.Resolve(strings.ToLower(upper))
	if !ok {
		t.Fatal("source id should resolve after registering with upper case")
	}
	if cfg.EntityID != "idp-a" {
		t.Fatalf("entity = %q, want idp-a", cfg.EntityID)
	}
	if cfg.SourceID != strings.ToLower(upper) {
		t.Fatalf("source id = %q, want lower case", cfg.SourceID)
	}
	if got := r.Stats().IdPs; got != 1 {
		t.Fatalf("idps = %d, want 1", got)
	}
}

func TestRegisterIdPRejectsDuplicate(t *testing.T) {
	r := twoEndpointRouter(t)
	err := r.RegisterIdP(impl.IdPConfig{
		EntityID:  "idp-b",
		SourceID:  strings.ToUpper(sourceA),
		Endpoints: []string{"https://other.example/e0"},
	})
	if !errors.Is(err, impl.ErrSourceIDTaken) {
		t.Fatalf("duplicate source id = %v, want ErrSourceIDTaken", err)
	}
	if got := r.Stats().IdPs; got != 1 {
		t.Fatalf("idps = %d, want 1", got)
	}
}

func TestRegisterIdPRejectsMissingEndpoints(t *testing.T) {
	r := impl.NewArtifactRoute()
	if err := r.RegisterIdP(impl.IdPConfig{EntityID: "", SourceID: sourceA, Endpoints: []string{"https://idp.example/e0"}}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty entity = %v, want ErrInvalidInput", err)
	}
	if err := r.RegisterIdP(impl.IdPConfig{EntityID: "idp-a", SourceID: sourceA}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("missing endpoints = %v, want ErrInvalidInput", err)
	}
	if got := r.Stats().IdPs; got != 0 {
		t.Fatalf("idps = %d, want 0", got)
	}
}

func TestDecodeReturnsSegments(t *testing.T) {
	r := impl.NewArtifactRoute()
	art, err := r.Decode(artifactAt(1, sourceA, handleB))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if art.TypeCode != 0x0004 || art.EndpointIndex != 1 {
		t.Fatalf("type/index = %#04x/%d, want 0x0004/1", art.TypeCode, art.EndpointIndex)
	}
	if art.SourceID != sourceA || art.MessageHandle != handleB {
		t.Fatalf("source/handle = %q/%q, want %q/%q", art.SourceID, art.MessageHandle, sourceA, handleB)
	}
}

func TestResolveUnknownSourceID(t *testing.T) {
	r := twoEndpointRouter(t)
	if _, ok := r.Resolve(sourceA); !ok {
		t.Fatal("registered source id must resolve")
	}
	if _, ok := r.Resolve(strings.Repeat("c", 40)); ok {
		t.Fatal("unknown source id must not resolve")
	}
}

func TestRouteSelectsEndpointByIndex(t *testing.T) {
	r := twoEndpointRouter(t)
	var calls []string
	fetch := func(endpoint string) (impl.ResolutionResponse, error) {
		calls = append(calls, endpoint)
		return impl.ResolutionResponse{InResponseTo: "req-1", StatusCode: 200, Body: "assertion"}, nil
	}
	res, err := r.Route(fetch, artifactAt(1, sourceA, handleB), "req-1")
	if err != nil {
		t.Fatalf("route: %v", err)
	}
	if res.Endpoint != "https://idp.example/e1" || res.EndpointIndex != 1 {
		t.Fatalf("result = %+v, want endpoint e1 at index 1", res)
	}
	if res.EntityID != "idp-a" || res.Body != "assertion" {
		t.Fatalf("result = %+v, want idp-a with assertion body", res)
	}
	if len(calls) != 1 || calls[0] != "https://idp.example/e1" {
		t.Fatalf("calls = %v, want only e1", calls)
	}
	if got := r.Stats().Routes; got != 1 {
		t.Fatalf("routes = %d, want 1", got)
	}
}

func TestRouteRetriesNextEndpointOnTimeout(t *testing.T) {
	r := twoEndpointRouter(t)
	var calls []string
	fetch := func(endpoint string) (impl.ResolutionResponse, error) {
		calls = append(calls, endpoint)
		if endpoint == "https://idp.example/e0" {
			return impl.ResolutionResponse{}, impl.ErrEndpointTimeout
		}
		return impl.ResolutionResponse{InResponseTo: "req-1", StatusCode: 200, Body: "ok"}, nil
	}
	res, err := r.Route(fetch, artifactAt(0, sourceA, handleB), "req-1")
	if err != nil {
		t.Fatalf("route: %v", err)
	}
	if res.Endpoint != "https://idp.example/e1" {
		t.Fatalf("endpoint = %q, want e1", res.Endpoint)
	}
	if len(calls) != 2 {
		t.Fatalf("calls = %d, want 2", len(calls))
	}
	failures := r.Failures()
	if len(failures) != 1 {
		t.Fatalf("failures = %d, want 1", len(failures))
	}
	if failures[0].Endpoint != "https://idp.example/e0" || failures[0].Reason != "timeout" {
		t.Fatalf("failure = %+v, want e0 timeout", failures[0])
	}
}

func TestRouteReturnsTimeoutWhenAllEndpointsTimeout(t *testing.T) {
	r := twoEndpointRouter(t)
	var calls []string
	fetch := func(endpoint string) (impl.ResolutionResponse, error) {
		calls = append(calls, endpoint)
		return impl.ResolutionResponse{}, impl.ErrEndpointTimeout
	}
	if _, err := r.Route(fetch, artifactAt(0, sourceA, handleB), "req-1"); !errors.Is(err, impl.ErrEndpointTimeout) {
		t.Fatalf("route = %v, want ErrEndpointTimeout", err)
	}
	if len(calls) != 2 {
		t.Fatalf("calls = %d, want 2", len(calls))
	}
	if got := len(r.Failures()); got != 2 {
		t.Fatalf("failures = %d, want 2", got)
	}
}

func TestRouteReturnsUpstreamStatusForServerErrors(t *testing.T) {
	r := twoEndpointRouter(t)
	fetch := func(endpoint string) (impl.ResolutionResponse, error) {
		if endpoint == "https://idp.example/e0" {
			return impl.ResolutionResponse{StatusCode: 503}, nil
		}
		return impl.ResolutionResponse{StatusCode: 500}, nil
	}
	if _, err := r.Route(fetch, artifactAt(0, sourceA, handleB), "req-1"); !errors.Is(err, impl.ErrUpstreamStatus) {
		t.Fatalf("route = %v, want ErrUpstreamStatus", err)
	}
	failures := r.Failures()
	if len(failures) != 2 {
		t.Fatalf("failures = %d, want 2", len(failures))
	}
	for i, record := range failures {
		if record.Reason != "upstream" {
			t.Fatalf("failure %d reason = %q, want upstream", i, record.Reason)
		}
	}
}

func TestBindResponseAcceptsMatchingResponse(t *testing.T) {
	r := impl.NewArtifactRoute()
	if err := r.BindResponse(impl.ResolutionResponse{InResponseTo: "req-7", StatusCode: 200}, "req-7"); err != nil {
		t.Fatalf("bind response = %v, want nil", err)
	}
}

func TestBindResponseRejectsEmptyRequestID(t *testing.T) {
	r := impl.NewArtifactRoute()
	if err := r.BindResponse(impl.ResolutionResponse{InResponseTo: ""}, ""); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("bind response = %v, want ErrInvalidInput", err)
	}
}

func TestRouteUnknownSourceIsFatal(t *testing.T) {
	r := impl.NewArtifactRoute()
	sourceC := strings.Repeat("c", 40)
	fetch := func(endpoint string) (impl.ResolutionResponse, error) {
		return impl.ResolutionResponse{InResponseTo: "req-1", StatusCode: 200}, nil
	}
	if _, err := r.Route(fetch, artifactAt(0, sourceC, handleB), "req-1"); !errors.Is(err, impl.ErrUnknownSourceID) {
		t.Fatalf("route = %v, want ErrUnknownSourceID", err)
	}
	if got := len(r.Failures()); got != 0 {
		t.Fatalf("failures = %d, want 0", got)
	}
	if got := r.Stats().Fatal; got != 1 {
		t.Fatalf("fatal = %d, want 1", got)
	}
}

func TestFailuresAccumulateAcrossCalls(t *testing.T) {
	r := twoEndpointRouter(t)
	fetch := func(endpoint string) (impl.ResolutionResponse, error) {
		if endpoint == "https://idp.example/e0" {
			return impl.ResolutionResponse{}, impl.ErrEndpointTimeout
		}
		return impl.ResolutionResponse{InResponseTo: "req-1", StatusCode: 200, Body: "ok"}, nil
	}
	for i := 0; i < 2; i++ {
		if _, err := r.Route(fetch, artifactAt(0, sourceA, handleB), "req-1"); err != nil {
			t.Fatalf("route %d: %v", i, err)
		}
	}
	if got := len(r.Failures()); got != 2 {
		t.Fatalf("failures = %d, want 2", got)
	}
	if got := r.Stats().Failures; got != 2 {
		t.Fatalf("stats failures = %d, want 2", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	r := twoEndpointRouter(t)
	fetch := func(endpoint string) (impl.ResolutionResponse, error) {
		if endpoint == "https://idp.example/e0" {
			return impl.ResolutionResponse{}, impl.ErrEndpointTimeout
		}
		return impl.ResolutionResponse{InResponseTo: "req-1", StatusCode: 200, Body: "ok"}, nil
	}
	if _, err := r.Route(fetch, artifactAt(0, sourceA, handleB), "req-1"); err != nil {
		t.Fatalf("route: %v", err)
	}
	snap := r.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewArtifactRoute()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if _, ok := restored.Resolve(sourceA); !ok {
		t.Fatal("source id should resolve after restore")
	}
	if got := len(restored.Failures()); got != 1 {
		t.Fatalf("failures after restore = %d, want 1", got)
	}
	if got := restored.Stats().Routes; got != 1 {
		t.Fatalf("routes after restore = %d, want 1", got)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	r := impl.NewArtifactRoute()
	if err := r.Restore(impl.RouteSnapshot{Version: 99}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("restore = %v, want ErrInvalidInput", err)
	}
}
