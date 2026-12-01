package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-vuln-23"
)

func newGate(t *testing.T, ttl int64) *impl.ObligationGate {
	t.Helper()
	g, err := impl.NewObligationGate(impl.GateConfig{TTL: ttl})
	if err != nil {
		t.Fatalf("new gate: %v", err)
	}
	if g == nil {
		t.Fatal("new gate returned nil")
	}
	return g
}

func baseGrant() impl.GrantRequest {
	return impl.GrantRequest{
		Subject:  "u7",
		Resource: "doc:42",
		Action:   "read",
		Params:   []impl.Param{{Key: "a", Value: "1"}},
	}
}

func TestNewObligationGateRejectsBadTTL(t *testing.T) {
	if _, err := impl.NewObligationGate(impl.GateConfig{TTL: 0}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("zero ttl: want ErrInvalidInput, got %v", err)
	}
	if _, err := impl.NewObligationGate(impl.GateConfig{TTL: -5}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative ttl: want ErrInvalidInput, got %v", err)
	}
}

func TestTickSetsAndRejectsNegative(t *testing.T) {
	g := newGate(t, 30)
	if err := g.Tick(-1); !errors.Is(err, impl.ErrInvalidTick) {
		t.Fatalf("negative tick: want ErrInvalidTick, got %v", err)
	}
	if err := g.Tick(100); err != nil {
		t.Fatalf("tick 100: %v", err)
	}
	if got := g.Now(); got != 100 {
		t.Fatalf("now = %d, want 100", got)
	}
}

func TestGrantRejectsEmptyBindingFields(t *testing.T) {
	g := newGate(t, 30)
	cases := []impl.GrantRequest{
		{Resource: "doc:42", Action: "read"},
		{Subject: "u7", Action: "read"},
		{Subject: "u7", Resource: "doc:42"},
	}
	for _, req := range cases {
		if _, err := g.Grant(req); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("grant %+v: want ErrInvalidInput, got %v", req, err)
		}
	}
}

func TestGrantRejectsEmptyParamKey(t *testing.T) {
	g := newGate(t, 30)
	req := baseGrant()
	req.Params = []impl.Param{{Key: "", Value: "x"}}
	if _, err := g.Grant(req); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty param key: want ErrInvalidInput, got %v", err)
	}
}

func TestGrantRejectsDuplicateObligation(t *testing.T) {
	g := newGate(t, 30)
	req := baseGrant()
	req.Mandatory = []string{"O1"}
	req.Optional = []string{"O1"}
	if _, err := g.Grant(req); !errors.Is(err, impl.ErrDuplicateObligation) {
		t.Fatalf("cross-list duplicate: want ErrDuplicateObligation, got %v", err)
	}
	req.Mandatory = []string{"O1", "O1"}
	req.Optional = nil
	if _, err := g.Grant(req); !errors.Is(err, impl.ErrDuplicateObligation) {
		t.Fatalf("same-list duplicate: want ErrDuplicateObligation, got %v", err)
	}
}

func TestGrantIssuesSequentialTokens(t *testing.T) {
	g := newGate(t, 30)
	if err := g.Tick(100); err != nil {
		t.Fatalf("tick: %v", err)
	}
	first, err := g.Grant(baseGrant())
	if err != nil {
		t.Fatalf("grant first: %v", err)
	}
	if first != "tk-1" {
		t.Fatalf("first token = %q, want tk-1", first)
	}
	info, err := g.Token(first)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	if info.ExpiresAt != 130 || info.IssuedAt != 100 {
		t.Fatalf("token info = %+v, want issued 100 exp 130", info)
	}
	second, err := g.Grant(baseGrant())
	if err != nil {
		t.Fatalf("grant second: %v", err)
	}
	if second != "tk-2" {
		t.Fatalf("second token = %q, want tk-2", second)
	}
}

func TestGrantStoresParameterFingerprint(t *testing.T) {
	g := newGate(t, 30)
	req := baseGrant()
	req.Params = []impl.Param{{Key: "a", Value: "1"}, {Key: "b", Value: "2"}}
	id, err := g.Grant(req)
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	info, err := g.Token(id)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	if info.Fingerprint == "" {
		t.Fatal("fingerprint is empty")
	}
	if got := impl.Fingerprint(req.Params); got != info.Fingerprint {
		t.Fatalf("fingerprint = %q, token stores %q", got, info.Fingerprint)
	}
}

func TestAuthorizeUnknownToken(t *testing.T) {
	g := newGate(t, 30)
	if _, err := g.Authorize("ghost", impl.PermitRequest{}, nil); !errors.Is(err, impl.ErrUnknownToken) {
		t.Fatalf("unknown token: want ErrUnknownToken, got %v", err)
	}
}

func TestAuthorizeExpiredToken(t *testing.T) {
	g := newGate(t, 30)
	if err := g.Tick(0); err != nil {
		t.Fatalf("tick: %v", err)
	}
	id, err := g.Grant(baseGrant())
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	if err := g.Tick(200); err != nil {
		t.Fatalf("tick: %v", err)
	}
	req := impl.PermitRequest{Subject: "u7", Resource: "doc:42", Action: "read", Params: []impl.Param{{Key: "a", Value: "1"}}}
	if _, err := g.Authorize(id, req, nil); !errors.Is(err, impl.ErrExpired) {
		t.Fatalf("expired: want ErrExpired, got %v", err)
	}
}

func TestAuthorizeHappyPath(t *testing.T) {
	g := newGate(t, 30)
	if err := g.Tick(10); err != nil {
		t.Fatalf("tick: %v", err)
	}
	id, err := g.Grant(baseGrant())
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	req := impl.PermitRequest{Subject: "u7", Resource: "doc:42", Action: "read", Params: []impl.Param{{Key: "a", Value: "1"}}}
	verdict, err := g.Authorize(id, req, nil)
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if verdict.Outcome != "Permit" {
		t.Fatalf("outcome = %q, want Permit", verdict.Outcome)
	}
	if len(verdict.Audit) != 0 || len(verdict.Compensations) != 0 {
		t.Fatalf("verdict = %+v, want no audit or compensation", verdict)
	}
}

func TestAuthorizeRunsAllObligations(t *testing.T) {
	g := newGate(t, 30)
	req := baseGrant()
	req.Mandatory = []string{"O1", "O2"}
	req.Optional = []string{"O3"}
	id, err := g.Grant(req)
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	permit := impl.PermitRequest{Subject: "u7", Resource: "doc:42", Action: "read", Params: []impl.Param{{Key: "a", Value: "1"}}}
	outcomes := map[string]bool{"O1": true, "O2": true, "O3": true}
	verdict, err := g.Authorize(id, permit, outcomes)
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if verdict.Outcome != "Permit" {
		t.Fatalf("outcome = %q, want Permit", verdict.Outcome)
	}
	if len(verdict.Audit) != 3 {
		t.Fatalf("audit = %+v, want three records", verdict.Audit)
	}
	for _, record := range verdict.Audit {
		if record.Phase != "completed" {
			t.Fatalf("record = %+v, want completed", record)
		}
	}
	if len(verdict.Compensations) != 0 {
		t.Fatalf("compensations = %v", verdict.Compensations)
	}
}

func TestAuthorizeMarksOptionalAudit(t *testing.T) {
	g := newGate(t, 30)
	req := baseGrant()
	req.Mandatory = []string{"O1"}
	req.Optional = []string{"O3"}
	id, err := g.Grant(req)
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	permit := impl.PermitRequest{Subject: "u7", Resource: "doc:42", Action: "read", Params: []impl.Param{{Key: "a", Value: "1"}}}
	verdict, err := g.Authorize(id, permit, map[string]bool{"O1": true, "O3": true})
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	found := false
	for _, record := range verdict.Audit {
		if record.Obligation == "O3" && record.Detail == "optional" {
			found = true
		}
	}
	if !found {
		t.Fatalf("audit = %+v, want optional O3", verdict.Audit)
	}
}

func TestTokensListsIssuedOrder(t *testing.T) {
	g := newGate(t, 30)
	first, err := g.Grant(baseGrant())
	if err != nil {
		t.Fatalf("grant first: %v", err)
	}
	second, err := g.Grant(baseGrant())
	if err != nil {
		t.Fatalf("grant second: %v", err)
	}
	tokens := g.Tokens()
	if len(tokens) != 2 || tokens[0] != first || tokens[1] != second {
		t.Fatalf("tokens = %v, want [%s %s]", tokens, first, second)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	g := newGate(t, 30)
	if err := g.Tick(50); err != nil {
		t.Fatalf("tick: %v", err)
	}
	first, err := g.Grant(baseGrant())
	if err != nil {
		t.Fatalf("grant first: %v", err)
	}
	if _, err := g.Grant(baseGrant()); err != nil {
		t.Fatalf("grant second: %v", err)
	}
	permit := impl.PermitRequest{Subject: "u7", Resource: "doc:42", Action: "read", Params: []impl.Param{{Key: "a", Value: "1"}}}
	if _, err := g.Authorize(first, permit, nil); err != nil {
		t.Fatalf("authorize: %v", err)
	}
	snap, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("version = %d, want 1", snap.Version)
	}
	restored := newGate(t, 30)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if tokens := restored.Tokens(); len(tokens) != 2 {
		t.Fatalf("restored tokens = %v", tokens)
	}
	info, err := restored.Token("tk-2")
	if err != nil {
		t.Fatalf("restored token: %v", err)
	}
	if info.ExpiresAt != 80 {
		t.Fatalf("restored expiry = %d, want 80", info.ExpiresAt)
	}
	if err := restored.Restore(impl.GateState{Version: 2}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 2: want ErrInvalidInput, got %v", err)
	}
	dup := impl.GateState{
		Version: 1,
		Tokens: []impl.TokenInfo{
			{ID: "tk-1", Subject: "u7", Resource: "doc:42", Action: "read", IssuedAt: 0, ExpiresAt: 30},
			{ID: "tk-1", Subject: "u7", Resource: "doc:42", Action: "read", IssuedAt: 0, ExpiresAt: 30},
		},
	}
	if err := restored.Restore(dup); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("duplicate tokens: want ErrInvalidInput, got %v", err)
	}
}

func TestStatsCounters(t *testing.T) {
	g := newGate(t, 30)
	id, err := g.Grant(baseGrant())
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	permit := impl.PermitRequest{Subject: "u7", Resource: "doc:42", Action: "read", Params: []impl.Param{{Key: "a", Value: "1"}}}
	if _, err := g.Authorize(id, permit, nil); err != nil {
		t.Fatalf("authorize: %v", err)
	}
	stats := g.Stats()
	if stats.Grants != 1 || stats.Authorizes != 1 || stats.Permits != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.Revoked != 0 || stats.Detached != 0 || stats.Expired != 0 || stats.Replayed != 0 {
		t.Fatalf("stats = %+v", stats)
	}
}
