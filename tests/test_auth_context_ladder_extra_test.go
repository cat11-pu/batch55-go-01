package task

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-auth-05"
)

func localRegressionLadder() *impl.ContextLadder {
	return impl.NewContextLadder([]string{"urn:low", "urn:mid", "urn:high"}, 2*time.Minute)
}

func localRegressionNow() time.Time {
	return time.Date(2026, 3, 2, 14, 0, 0, 0, time.UTC)
}

func localRegressionPayRequirement() impl.RequirementSpec {
	return impl.RequirementSpec{MinACR: "urn:high", MinFactor: 2, MaxAge: 10 * time.Minute}
}

func TestLocalLadderRegressionRankAndFactorMappings(t *testing.T) {
	c := localRegressionLadder()
	if rank, ok := c.RankOf("urn:mid"); !ok || rank != 1 {
		t.Fatalf("RankOf(urn:mid) = %d, %v; want 1, true", rank, ok)
	}
	if rank, ok := c.RankOf("urn:unknown"); ok || rank != 0 {
		t.Fatalf("RankOf(urn:unknown) = %d, %v; want 0, false", rank, ok)
	}
	for method, want := range map[string]int{
		"pwd": 1, "otp": 2, "face": 2, "hwk": 3, "webauthn": 0,
	} {
		if got := c.FactorRank(method); got != want {
			t.Fatalf("FactorRank(%q) = %d; want %d", method, got, want)
		}
	}
}

func TestLocalLadderRegressionDefineValidation(t *testing.T) {
	c := localRegressionLadder()
	tests := []impl.RequirementSpec{
		{MinACR: "urn:low", MinFactor: -1, MaxAge: time.Minute},
		{MinACR: "urn:low", MinFactor: 4, MaxAge: time.Minute},
		{MinACR: "urn:low", MinFactor: 1, MaxAge: 0},
	}
	for _, spec := range tests {
		if err := c.DefineRequirement("pay", spec); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("DefineRequirement(%+v) error = %v; want ErrInvalidInput", spec, err)
		}
	}
	if err := c.DefineRequirement(" ", impl.RequirementSpec{
		MinACR: "urn:low", MinFactor: 0, MaxAge: time.Minute,
	}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("blank operation error = %v; want ErrInvalidInput", err)
	}
}

func TestLocalLadderRegressionBindCopyAndRevocation(t *testing.T) {
	c := localRegressionLadder()
	now := localRegressionNow()
	amr := []string{"pwd", "hwk"}
	if err := c.BindContext("sess-1", impl.SessionContext{
		ACR: "urn:high", AMR: amr, AuthTime: now,
	}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	amr[0] = "otp"
	got, ok := c.SessionContextOf("sess-1")
	if !ok || got.AMR[0] != "pwd" {
		t.Fatalf("stored context aliases caller input: %+v, %v", got, ok)
	}
	got.AMR[0] = "face"
	again, _ := c.SessionContextOf("sess-1")
	if again.AMR[0] != "pwd" {
		t.Fatalf("Stored context aliases another stored context: %+v", again)
	}

	if err := c.Revoke("sess-1"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if err := c.BindContext("sess-1", impl.SessionContext{
		ACR: "urn:high", AMR: []string{"hwk"}, AuthTime: now,
	}); !errors.Is(err, impl.ErrSessionRevoked) {
		t.Fatalf("rebind revoked session error = %v; want ErrSessionRevoked", err)
	}
}

func TestLocalLadderRegressionUnknownACR(t *testing.T) {
	c := localRegressionLadder()
	now := localRegressionNow()
	if err := c.DefineRequirement("pay", impl.RequirementSpec{
		MinACR: "urn:low", MinFactor: 0, MaxAge: time.Minute,
	}); err != nil {
		t.Fatalf("define: %v", err)
	}
	if err := c.BindContext("sess-1", impl.SessionContext{ACR: "urn:unknown", AuthTime: now}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	ev, err := c.Evaluate("sess-1", "pay", now)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if ev.Decision != impl.DecisionStepUp || !strings.Contains(strings.ToLower(ev.Reason), "acr") {
		t.Fatalf("evaluation = %+v; want ACR step-up", ev)
	}
}

func TestLocalLadderRegressionStrongestAMR(t *testing.T) {
	c := localRegressionLadder()
	now := localRegressionNow()
	if err := c.DefineRequirement("pay", localRegressionPayRequirement()); err != nil {
		t.Fatalf("define: %v", err)
	}
	if err := c.BindContext("sess-1", impl.SessionContext{
		ACR: "urn:high", AMR: []string{"pwd", "hwk"}, AuthTime: now,
	}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	ev, err := c.Evaluate("sess-1", "pay", now)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if ev.Decision != impl.DecisionAllow {
		t.Fatalf("evaluation = %+v; want allow", ev)
	}
}

func TestLocalLadderRegressionFutureSkew(t *testing.T) {
	c := localRegressionLadder()
	now := localRegressionNow()
	if err := c.DefineRequirement("pay", localRegressionPayRequirement()); err != nil {
		t.Fatalf("define: %v", err)
	}
	if err := c.BindContext("sess-1", impl.SessionContext{
		ACR: "urn:high", AMR: []string{"otp"}, AuthTime: now.Add(2 * time.Minute),
	}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	ev, err := c.Evaluate("sess-1", "pay", now)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if ev.Decision != impl.DecisionAllow {
		t.Fatalf("evaluation = %+v; want allow at skew boundary", ev)
	}

	if err := c.BindContext("sess-2", impl.SessionContext{
		ACR: "urn:high", AMR: []string{"otp"}, AuthTime: now.Add(2*time.Minute + time.Nanosecond),
	}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	ev, err = c.Evaluate("sess-2", "pay", now)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if ev.Decision != impl.DecisionStepUp || !strings.Contains(strings.ToLower(ev.Reason), "future") {
		t.Fatalf("evaluation = %+v; want future step-up", ev)
	}
}

func TestLocalLadderRegressionMaxAgeBoundary(t *testing.T) {
	c := localRegressionLadder()
	now := localRegressionNow()
	if err := c.DefineRequirement("pay", localRegressionPayRequirement()); err != nil {
		t.Fatalf("define: %v", err)
	}
	if err := c.BindContext("sess-1", impl.SessionContext{
		ACR: "urn:high", AMR: []string{"otp"}, AuthTime: now.Add(-10 * time.Minute),
	}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	ev, err := c.Evaluate("sess-1", "pay", now)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if ev.Decision != impl.DecisionAllow {
		t.Fatalf("evaluation at max age boundary = %+v; want allow", ev)
	}
}

func TestLocalLadderRegressionSnapshotRevocation(t *testing.T) {
	c := localRegressionLadder()
	now := localRegressionNow()
	if err := c.DefineRequirement("pay", localRegressionPayRequirement()); err != nil {
		t.Fatalf("define: %v", err)
	}
	if err := c.BindContext("sess-1", impl.SessionContext{
		ACR: "urn:high", AMR: []string{"otp"}, AuthTime: now,
	}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	if err := c.Revoke("sess-1"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	snap := c.Snapshot()

	restored := localRegressionLadder()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	ev, err := restored.Evaluate("sess-1", "pay", now)
	if err != nil {
		t.Fatalf("evaluate restored revoked session: %v", err)
	}
	if ev.Decision != impl.DecisionDeny || !strings.Contains(strings.ToLower(ev.Reason), "revoked") {
		t.Fatalf("evaluation = %+v; want revoked deny", ev)
	}
	if err := restored.BindContext("sess-1", impl.SessionContext{
		ACR: "urn:high", AMR: []string{"hwk"}, AuthTime: now,
	}); !errors.Is(err, impl.ErrSessionRevoked) {
		t.Fatalf("rebind restored revoked session error = %v; want ErrSessionRevoked", err)
	}
}

func TestLocalLadderRegressionRestoreMismatch(t *testing.T) {
	c := localRegressionLadder()
	now := localRegressionNow()
	if err := c.DefineRequirement("pay", localRegressionPayRequirement()); err != nil {
		t.Fatalf("define: %v", err)
	}
	snap := c.Snapshot()
	snap.Levels = []string{"urn:low", "urn:high"}
	if err := c.Restore(snap); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("restore error = %v; want ErrInvalidInput", err)
	}
	if _, ok := c.RequirementFor("pay"); !ok {
		t.Fatal("failed restore changed existing requirements")
	}
	if err := c.BindContext("sess-1", impl.SessionContext{ACR: "urn:high", AuthTime: now}); err != nil {
		t.Fatalf("bind after failed restore: %v", err)
	}
}

func TestLocalLadderRegressionConcurrentBindEvaluate(t *testing.T) {
	c := localRegressionLadder()
	now := localRegressionNow()
	if err := c.DefineRequirement("pay", localRegressionPayRequirement()); err != nil {
		t.Fatalf("define: %v", err)
	}
	if err := c.BindContext("sess-1", impl.SessionContext{
		ACR: "urn:high", AMR: []string{"otp"}, AuthTime: now,
	}); err != nil {
		t.Fatalf("bind: %v", err)
	}

	const workers = 8
	const iterations = 100
	errs := make(chan error, workers*iterations)
	var wg sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				acr := "urn:low"
				amr := []string{"pwd"}
				if (worker+i)%2 == 0 {
					acr = "urn:high"
					amr = []string{"pwd", "hwk"}
				}
				if err := c.BindContext("sess-1", impl.SessionContext{
					ACR: acr, AMR: amr, AuthTime: now,
				}); err != nil {
					errs <- err
					return
				}
				if _, err := c.Evaluate("sess-1", "pay", now); err != nil {
					errs <- err
					return
				}
			}
		}(worker)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent operation: %v", err)
	}
}
