package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-auth-05"
)

var ladderLevels = []string{"urn:low", "urn:mid", "urn:high"}

func newLadder() *impl.ContextLadder {
	return impl.NewContextLadder(ladderLevels, 2*time.Minute)
}

func ladderTime() time.Time {
	return time.Date(2026, 3, 2, 14, 0, 0, 0, time.UTC)
}

func payRequirement() impl.RequirementSpec {
	return impl.RequirementSpec{MinACR: "urn:high", MinFactor: 2, MaxAge: 10 * time.Minute}
}

func TestDefineRequirementStores(t *testing.T) {
	c := newLadder()
	if err := c.DefineRequirement("pay", payRequirement()); err != nil {
		t.Fatalf("define: %v", err)
	}
	got, ok := c.RequirementFor("pay")
	if !ok {
		t.Fatal("pay requirement should exist")
	}
	if got.MinACR != "urn:high" || got.MinFactor != 2 || got.MaxAge != 10*time.Minute {
		t.Fatalf("requirement = %+v", got)
	}
}

func TestDefineRejectsUnknownACR(t *testing.T) {
	c := newLadder()
	spec := impl.RequirementSpec{MinACR: "urn:nope", MinFactor: 1, MaxAge: time.Minute}
	if err := c.DefineRequirement("pay", spec); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestDefineRejectsDuplicate(t *testing.T) {
	c := newLadder()
	if err := c.DefineRequirement("pay", payRequirement()); err != nil {
		t.Fatalf("first define: %v", err)
	}
	if err := c.DefineRequirement("pay", payRequirement()); !errors.Is(err, impl.ErrDuplicateRequirement) {
		t.Fatalf("want ErrDuplicateRequirement, got %v", err)
	}
}

func TestBindReplacesLatest(t *testing.T) {
	c := newLadder()
	now := ladderTime()
	if err := c.BindContext("sess-1", impl.SessionContext{ACR: "urn:low", AMR: []string{"pwd"}, AuthTime: now}); err != nil {
		t.Fatalf("first bind: %v", err)
	}
	if err := c.BindContext("sess-1", impl.SessionContext{ACR: "urn:high", AMR: []string{"hwk"}, AuthTime: now}); err != nil {
		t.Fatalf("second bind: %v", err)
	}
	ctx, ok := c.SessionContextOf("sess-1")
	if !ok {
		t.Fatal("sess-1 should exist")
	}
	if ctx.ACR != "urn:high" {
		t.Fatalf("acr = %q, want urn:high", ctx.ACR)
	}
}

func TestBindRevokedSessionRejected(t *testing.T) {
	c := newLadder()
	now := ladderTime()
	if err := c.BindContext("sess-1", impl.SessionContext{ACR: "urn:high", AMR: []string{"otp"}, AuthTime: now}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	if err := c.Revoke("sess-1"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if err := c.BindContext("sess-1", impl.SessionContext{ACR: "urn:high", AMR: []string{"otp"}, AuthTime: now}); !errors.Is(err, impl.ErrSessionRevoked) {
		t.Fatalf("want ErrSessionRevoked, got %v", err)
	}
}

func TestEvaluateUnknownOperation(t *testing.T) {
	c := newLadder()
	now := ladderTime()
	if err := c.BindContext("sess-1", impl.SessionContext{ACR: "urn:high", AMR: []string{"otp"}, AuthTime: now}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	if _, err := c.Evaluate("sess-1", "refund", now); !errors.Is(err, impl.ErrUnknownOperation) {
		t.Fatalf("want ErrUnknownOperation, got %v", err)
	}
}

func TestEvaluateUnknownSession(t *testing.T) {
	c := newLadder()
	if err := c.DefineRequirement("pay", payRequirement()); err != nil {
		t.Fatalf("define: %v", err)
	}
	if _, err := c.Evaluate("sess-404", "pay", ladderTime()); !errors.Is(err, impl.ErrUnknownSession) {
		t.Fatalf("want ErrUnknownSession, got %v", err)
	}
}

func TestEvaluateAllow(t *testing.T) {
	c := newLadder()
	now := ladderTime()
	if err := c.DefineRequirement("pay", payRequirement()); err != nil {
		t.Fatalf("define: %v", err)
	}
	if err := c.BindContext("sess-1", impl.SessionContext{ACR: "urn:high", AMR: []string{"otp"}, AuthTime: now.Add(-time.Minute)}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	ev, err := c.Evaluate("sess-1", "pay", now)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if ev.Decision != impl.DecisionAllow {
		t.Fatalf("decision = %v, want allow", ev.Decision)
	}
	if ev.Reason != "" {
		t.Fatalf("reason = %q, want empty", ev.Reason)
	}
}

func TestEvaluateStepUpACR(t *testing.T) {
	c := newLadder()
	now := ladderTime()
	if err := c.DefineRequirement("pay", payRequirement()); err != nil {
		t.Fatalf("define: %v", err)
	}
	if err := c.BindContext("sess-1", impl.SessionContext{ACR: "urn:low", AMR: []string{"hwk"}, AuthTime: now.Add(-time.Minute)}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	ev, err := c.Evaluate("sess-1", "pay", now)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if ev.Decision != impl.DecisionStepUp {
		t.Fatalf("decision = %v, want step-up", ev.Decision)
	}
}

func TestEvaluateStepUpStale(t *testing.T) {
	c := newLadder()
	now := ladderTime()
	if err := c.DefineRequirement("pay", payRequirement()); err != nil {
		t.Fatalf("define: %v", err)
	}
	if err := c.BindContext("sess-1", impl.SessionContext{ACR: "urn:high", AMR: []string{"otp"}, AuthTime: now.Add(-time.Hour)}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	ev, err := c.Evaluate("sess-1", "pay", now)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if ev.Decision != impl.DecisionStepUp {
		t.Fatalf("decision = %v, want step-up", ev.Decision)
	}
	if ev.Reason == "" {
		t.Fatal("step-up result must carry a reason")
	}
}

func TestEvaluateStepUpFactor(t *testing.T) {
	c := newLadder()
	now := ladderTime()
	if err := c.DefineRequirement("pay", payRequirement()); err != nil {
		t.Fatalf("define: %v", err)
	}
	if err := c.BindContext("sess-1", impl.SessionContext{ACR: "urn:high", AMR: []string{"pwd"}, AuthTime: now.Add(-time.Minute)}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	ev, err := c.Evaluate("sess-1", "pay", now)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if ev.Decision != impl.DecisionStepUp {
		t.Fatalf("decision = %v, want step-up", ev.Decision)
	}
}

func TestEvaluateRevokedSessionDenies(t *testing.T) {
	c := newLadder()
	now := ladderTime()
	if err := c.DefineRequirement("pay", payRequirement()); err != nil {
		t.Fatalf("define: %v", err)
	}
	if err := c.BindContext("sess-1", impl.SessionContext{ACR: "urn:high", AMR: []string{"otp"}, AuthTime: now}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	if err := c.Revoke("sess-1"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	ev, err := c.Evaluate("sess-1", "pay", now)
	if err != nil {
		t.Fatalf("evaluate revoked session: %v", err)
	}
	if ev.Decision != impl.DecisionDeny {
		t.Fatalf("decision = %v, want deny", ev.Decision)
	}
}

func TestStatsCountsDecisions(t *testing.T) {
	c := newLadder()
	now := ladderTime()
	if err := c.DefineRequirement("pay", payRequirement()); err != nil {
		t.Fatalf("define: %v", err)
	}
	if err := c.BindContext("sess-1", impl.SessionContext{ACR: "urn:high", AMR: []string{"otp"}, AuthTime: now.Add(-time.Minute)}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	if _, err := c.Evaluate("sess-1", "pay", now); err != nil {
		t.Fatalf("allow evaluation: %v", err)
	}
	if err := c.BindContext("sess-2", impl.SessionContext{ACR: "urn:low", AMR: []string{"pwd"}, AuthTime: now}); err != nil {
		t.Fatalf("bind sess-2: %v", err)
	}
	if _, err := c.Evaluate("sess-2", "pay", now); err != nil {
		t.Fatalf("step-up evaluation: %v", err)
	}
	stats := c.Stats()
	if stats.Allowed != 1 || stats.StepUps != 1 {
		t.Fatalf("stats = %+v, want 1 allow and 1 step-up", stats)
	}
	if stats.Sessions != 2 || stats.Requirements != 1 {
		t.Fatalf("stats = %+v, want 2 sessions and 1 requirement", stats)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	c := newLadder()
	now := ladderTime()
	if err := c.DefineRequirement("pay", payRequirement()); err != nil {
		t.Fatalf("define: %v", err)
	}
	if err := c.BindContext("sess-1", impl.SessionContext{ACR: "urn:high", AMR: []string{"otp"}, AuthTime: now.Add(-time.Minute)}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	if _, err := c.Evaluate("sess-1", "pay", now); err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	snap := c.Snapshot()
	restored := newLadder()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if _, ok := restored.RequirementFor("pay"); !ok {
		t.Fatal("pay requirement should survive restore")
	}
	if _, ok := restored.SessionContextOf("sess-1"); !ok {
		t.Fatal("sess-1 should survive restore")
	}
	ev, err := restored.Evaluate("sess-1", "pay", now)
	if err != nil {
		t.Fatalf("evaluate after restore: %v", err)
	}
	if ev.Decision != impl.DecisionAllow {
		t.Fatalf("decision after restore = %v, want allow", ev.Decision)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	c := newLadder()
	snap := impl.LadderSnapshot{Version: 99}
	if err := c.Restore(snap); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
