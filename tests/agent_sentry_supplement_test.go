package task

import (
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	impl "gsb/batch55-go-auth-02"
)

const agentTestRPID = "https://agent-supplement.example"

func agentNewSentry() *impl.CounterSentry {
	return impl.NewCounterSentry(agentTestRPID)
}

func agentAssertion(credentialID string, count uint32) impl.Assertion {
	return impl.Assertion{
		CredentialID: credentialID,
		RPID:         agentTestRPID,
		SignCount:    count,
		UserPresent:  true,
		UserVerified: true,
	}
}

func agentMustRegister(t *testing.T, s *impl.CounterSentry, id string, count uint32) {
	t.Helper()
	if err := s.Register(id, count); err != nil {
		t.Fatalf("Register(%q, %d): %v", id, count, err)
	}
}

// 行为 8：UserPresent=false 必须被拒绝，水位不前进、不计入 Asserts、不记录 UV。
func TestAgentAddedUserPresenceBlocksAdvance(t *testing.T) {
	s := agentNewSentry()
	agentMustRegister(t, s, "up", 3)

	a := agentAssertion("up", 4)
	a.UserPresent = false
	if err := s.Verify(a); !errors.Is(err, impl.ErrUserPresenceRequired) {
		t.Fatalf("UP=false: want ErrUserPresenceRequired, got %v", err)
	}
	if hw, ok := s.HighWater("up"); !ok || hw != 3 {
		t.Fatalf("high water after UP failure = %d ok=%v, want 3", hw, ok)
	}
	st, _ := s.Status("up")
	if st.Asserts != 0 {
		t.Fatalf("Asserts = %d, want 0", st.Asserts)
	}
	if st.LastUV {
		t.Fatal("LastUV must not be recorded for a rejected assertion")
	}
	if st.Frozen {
		t.Fatal("UP failure must not freeze the credential")
	}

	ok := agentAssertion("up", 4)
	ok.UserVerified = true
	if err := s.Verify(ok); err != nil {
		t.Fatalf("healthy verify after UP rejection: %v", err)
	}
	st, _ = s.Status("up")
	if st.HighWater != 4 || st.Asserts != 1 || !st.LastUV {
		t.Fatalf("status after healthy verify = %+v", st)
	}
}

// 行为 6：初始计数为 0 的认证器持续上报 0 必须一直放行。
func TestAgentAddedZeroCounterKeepsAllowing(t *testing.T) {
	s := agentNewSentry()
	agentMustRegister(t, s, "zero", 0)

	for i := 0; i < 8; i++ {
		if err := s.Verify(agentAssertion("zero", 0)); err != nil {
			t.Fatalf("zero-counter assertion #%d rejected: %v", i+1, err)
		}
	}
	st, ok := s.Status("zero")
	if !ok {
		t.Fatal("zero credential missing")
	}
	if st.HighWater != 0 || st.Asserts != 8 || st.Frozen {
		t.Fatalf("zero-counter status = %+v, want HW=0 Asserts=8 Frozen=false", st)
	}

	// 计数器开始前进后正常抬水位；之后停在同一非零值即按回退冻结。
	if err := s.Verify(agentAssertion("zero", 1)); err != nil {
		t.Fatalf("count 1 after zero stream: %v", err)
	}
	if err := s.Verify(agentAssertion("zero", 1)); !errors.Is(err, impl.ErrCounterRegressed) {
		t.Fatalf("equal nonzero count: want ErrCounterRegressed, got %v", err)
	}
	if st, _ := s.Status("zero"); !st.Frozen || st.HighWater != 1 || st.Asserts != 9 {
		t.Fatalf("status after nonzero equal regression = %+v", st)
	}
}

// 行为 4/5/7：回退冻结留痕、粘滞拒绝更大计数、人工解冻后恢复并保留水位与次数。
func TestAgentAddedRegressionFreezeStickyUntilUnfreeze(t *testing.T) {
	s := agentNewSentry()
	agentMustRegister(t, s, "clone", 10)
	if err := s.Verify(agentAssertion("clone", 12)); err != nil {
		t.Fatalf("advance verify: %v", err)
	}

	if err := s.Verify(agentAssertion("clone", 12)); !errors.Is(err, impl.ErrCounterRegressed) {
		t.Fatalf("equal count: want ErrCounterRegressed, got %v", err)
	}
	reason := s.FreezeReason("clone")
	if reason == "" {
		t.Fatal("auto freeze reason must not be empty")
	}
	if !strings.Contains(strings.ToLower(reason), "counter") {
		t.Fatalf("freeze reason %q should mention the counter", reason)
	}
	st, _ := s.Status("clone")
	if !st.Frozen || st.Reason != reason || st.HighWater != 12 || st.Asserts != 1 {
		t.Fatalf("status after regression freeze = %+v", st)
	}

	// 粘滞：下一次计数更大也必须继续拒绝，且原因/水位/次数不被改写。
	if err := s.Verify(agentAssertion("clone", 999)); !errors.Is(err, impl.ErrCredentialFrozen) {
		t.Fatalf("larger count after freeze: want ErrCredentialFrozen, got %v", err)
	}
	if got := s.FreezeReason("clone"); got != reason {
		t.Fatalf("reason mutated by blocked verify: %q want %q", got, reason)
	}
	if hw, _ := s.HighWater("clone"); hw != 12 {
		t.Fatalf("high water changed to %d while frozen", hw)
	}

	if err := s.Unfreeze("clone"); err != nil {
		t.Fatalf("unfreeze: %v", err)
	}
	st, _ = s.Status("clone")
	if st.Frozen || st.Reason != "" || st.HighWater != 12 || st.Asserts != 1 {
		t.Fatalf("status after unfreeze = %+v", st)
	}
	if err := s.Verify(agentAssertion("clone", 13)); err != nil {
		t.Fatalf("verify after manual unfreeze: %v", err)
	}
	st, _ = s.Status("clone")
	if st.HighWater != 13 || st.Asserts != 2 || !st.LastUV {
		t.Fatalf("status after post-unfreeze verify = %+v", st)
	}

	if err := s.Unfreeze("missing"); !errors.Is(err, impl.ErrUnknownCredential) {
		t.Fatalf("Unfreeze unknown: want ErrUnknownCredential, got %v", err)
	}
}

// 行为 5：小于水位同样冻结且 Reason 非空，水位保持不变。
func TestAgentAddedLowerCounterFreezesWithReason(t *testing.T) {
	s := agentNewSentry()
	agentMustRegister(t, s, "low", 9)
	if err := s.Verify(agentAssertion("low", 0)); !errors.Is(err, impl.ErrCounterRegressed) {
		t.Fatalf("lower count: want ErrCounterRegressed, got %v", err)
	}
	st, _ := s.Status("low")
	if !st.Frozen || st.Reason == "" {
		t.Fatalf("lower-count freeze status = %+v", st)
	}
	if st.HighWater != 9 || st.Asserts != 0 {
		t.Fatalf("failed regression must not advance/count: %+v", st)
	}
}

// 行为 11：Snapshot 是带版本号的深拷贝，修改快照不影响哨兵内部状态。
func TestAgentAddedSnapshotIsDeepCopyWithVersion(t *testing.T) {
	s := agentNewSentry()
	agentMustRegister(t, s, "c1", 5)
	if err := s.Verify(agentAssertion("c1", 8)); err != nil {
		t.Fatalf("verify c1: %v", err)
	}
	agentMustRegister(t, s, "c2", 1)
	if err := s.Freeze("c2", "manual hold"); err != nil {
		t.Fatalf("freeze c2: %v", err)
	}

	snap := s.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	if snap.RPID != agentTestRPID {
		t.Fatalf("snapshot RPID = %q", snap.RPID)
	}
	if len(snap.Credentials) != 2 {
		t.Fatalf("snapshot credentials = %d, want 2", len(snap.Credentials))
	}

	mutated := snap.Credentials["c1"]
	mutated.HighWater = 12345
	mutated.Frozen = true
	mutated.Reason = "tampered"
	mutated.Asserts = 999
	mutated.LastUV = false
	snap.Credentials["c1"] = mutated
	delete(snap.Credentials, "c2")

	st1, ok := s.Status("c1")
	if !ok {
		t.Fatal("c1 missing in sentry")
	}
	if st1.HighWater != 8 || st1.Frozen || st1.Reason != "" || st1.Asserts != 1 || !st1.LastUV {
		t.Fatalf("sentry c1 mutated through snapshot: %+v", st1)
	}
	st2, ok := s.Status("c2")
	if !ok || !st2.Frozen || st2.Reason != "manual hold" {
		t.Fatalf("c2 affected by snapshot map deletion: %+v ok=%v", st2, ok)
	}
}

// 行为 11：Restore 只接受版本 1 且 RPID 一致，失败不得改动现有状态。
func TestAgentAddedRestoreValidatesVersionAndRPID(t *testing.T) {
	s := agentNewSentry()
	agentMustRegister(t, s, "keep", 1)

	wrongVersion := impl.SentrySnapshot{Version: 0, RPID: agentTestRPID, Credentials: map[string]impl.CredentialStatus{}}
	if err := s.Restore(wrongVersion); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 0: want ErrInvalidInput, got %v", err)
	}
	wrongRPID := impl.SentrySnapshot{
		Version:     1,
		RPID:        "https://other.example",
		Credentials: map[string]impl.CredentialStatus{},
	}
	if err := s.Restore(wrongRPID); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("rpid mismatch: want ErrInvalidInput, got %v", err)
	}
	if _, ok := s.Status("keep"); !ok {
		t.Fatal("failed Restore must leave existing credentials untouched")
	}
	if hw, _ := s.HighWater("keep"); hw != 1 {
		t.Fatalf("existing high water changed after failed restore: %d", hw)
	}
}

// 硬约束：冻结状态与水位依靠快照跨重启延续，恢复后粘滞仍然生效，人工解冻可恢复。
func TestAgentAddedFrozenStateSurvivesSnapshotRestore(t *testing.T) {
	s := agentNewSentry()
	agentMustRegister(t, s, "clone", 10)
	if err := s.Verify(agentAssertion("clone", 12)); err != nil {
		t.Fatalf("advance: %v", err)
	}
	if err := s.Verify(agentAssertion("clone", 12)); !errors.Is(err, impl.ErrCounterRegressed) {
		t.Fatalf("regress: want ErrCounterRegressed, got %v", err)
	}
	reason := s.FreezeReason("clone")
	agentMustRegister(t, s, "manual", 2)
	if err := s.Freeze("manual", "review required"); err != nil {
		t.Fatalf("manual freeze: %v", err)
	}

	snap := s.Snapshot()
	restarted := agentNewSentry()
	if err := restarted.Restore(snap); err != nil {
		t.Fatalf("restore after simulated restart: %v", err)
	}

	st, ok := restarted.Status("clone")
	if !ok {
		t.Fatal("clone missing after restore")
	}
	if !st.Frozen || st.HighWater != 12 || st.Asserts != 1 || st.Reason != reason || st.LastUV != true {
		t.Fatalf("clone state not preserved: %+v (reason=%q)", st, reason)
	}
	stManual, ok := restarted.Status("manual")
	if !ok || !stManual.Frozen || stManual.Reason != "review required" || stManual.HighWater != 2 {
		t.Fatalf("manual credential not preserved: %+v ok=%v", stManual, ok)
	}
	if got := restarted.FrozenCount(); got != 2 {
		t.Fatalf("FrozenCount after restore = %d, want 2", got)
	}

	// 重启后冻结依然粘滞：更大计数也被拒绝。
	if err := restarted.Verify(agentAssertion("clone", 999)); !errors.Is(err, impl.ErrCredentialFrozen) {
		t.Fatalf("post-restart larger verify: want ErrCredentialFrozen, got %v", err)
	}

	// 人工复核解冻后，水位与成功次数保留，校验重新放行。
	if err := restarted.Unfreeze("clone"); err != nil {
		t.Fatalf("unfreeze after restore: %v", err)
	}
	if err := restarted.Verify(agentAssertion("clone", 13)); err != nil {
		t.Fatalf("verify after post-restart unfreeze: %v", err)
	}
	st, _ = restarted.Status("clone")
	if st.Frozen || st.Reason != "" || st.HighWater != 13 || st.Asserts != 2 {
		t.Fatalf("clone after recovery verify = %+v", st)
	}
}

// 行为 10：删除凭据后不可查、不可校验；删除冻结凭据同步减少冻结计数。
func TestAgentAddedRemoveFrozenUpdatesCount(t *testing.T) {
	s := agentNewSentry()
	for _, id := range []string{"a", "b", "c"} {
		agentMustRegister(t, s, id, 1)
	}
	if err := s.Freeze("a", "r1"); err != nil {
		t.Fatalf("freeze a: %v", err)
	}
	if err := s.Freeze("b", "r2"); err != nil {
		t.Fatalf("freeze b: %v", err)
	}
	if got := s.FrozenCount(); got != 2 {
		t.Fatalf("FrozenCount = %d, want 2", got)
	}

	if err := s.Remove("a"); err != nil {
		t.Fatalf("remove frozen a: %v", err)
	}
	if got := s.FrozenCount(); got != 1 {
		t.Fatalf("FrozenCount after removing frozen a = %d, want 1", got)
	}
	if _, ok := s.Status("a"); ok {
		t.Fatal("removed credential still visible via Status")
	}
	if err := s.Verify(agentAssertion("a", 5)); !errors.Is(err, impl.ErrUnknownCredential) {
		t.Fatalf("verify removed: want ErrUnknownCredential, got %v", err)
	}

	if err := s.Remove("c"); err != nil {
		t.Fatalf("remove unfrozen c: %v", err)
	}
	if got := s.FrozenCount(); got != 1 {
		t.Fatalf("FrozenCount after removing unfrozen c = %d, want 1", got)
	}
	if err := s.Remove("b"); err != nil {
		t.Fatalf("remove frozen b: %v", err)
	}
	if got := s.FrozenCount(); got != 0 {
		t.Fatalf("FrozenCount after removing all = %d, want 0", got)
	}
	if err := s.Remove("ghost"); !errors.Is(err, impl.ErrUnknownCredential) {
		t.Fatalf("Remove unknown: want ErrUnknownCredential, got %v", err)
	}
}

// 并发校验：64 个 goroutine 用相同计数竞争同一凭据，临界区串行化后结果必须
// 恰好是 1 次成功 + 1 次回退冻结 + 其余立即看到冻结；不存在中间状态。
func TestAgentAddedConcurrentSameCountAtomicFreeze(t *testing.T) {
	s := agentNewSentry()
	const goroutines = 64
	agentMustRegister(t, s, "race-cred", 0)

	var wg sync.WaitGroup
	var success, regressed, frozen, unexpected int64
	start := make(chan struct{})

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			err := s.Verify(agentAssertion("race-cred", 1))
			switch {
			case err == nil:
				atomic.AddInt64(&success, 1)
			case errors.Is(err, impl.ErrCounterRegressed):
				atomic.AddInt64(&regressed, 1)
			case errors.Is(err, impl.ErrCredentialFrozen):
				atomic.AddInt64(&frozen, 1)
			default:
				atomic.AddInt64(&unexpected, 1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if success != 1 {
		t.Fatalf("success count = %d, want 1", success)
	}
	if regressed != 1 {
		t.Fatalf("regressed count = %d, want 1", regressed)
	}
	if frozen != goroutines-2 {
		t.Fatalf("frozen count = %d, want %d", frozen, goroutines-2)
	}
	if unexpected != 0 {
		t.Fatalf("unexpected errors = %d", unexpected)
	}

	st, ok := s.Status("race-cred")
	if !ok || !st.Frozen || st.HighWater != 1 || st.Asserts != 1 || st.Reason == "" {
		t.Fatalf("final state after concurrency = %+v ok=%v", st, ok)
	}
	if got := s.FrozenCount(); got != 1 {
		t.Fatalf("FrozenCount = %d, want 1", got)
	}
	if err := s.Verify(agentAssertion("race-cred", 100)); !errors.Is(err, impl.ErrCredentialFrozen) {
		t.Fatalf("verify after concurrent freeze: want ErrCredentialFrozen, got %v", err)
	}
}

// 并发混合负载：并发 Verify 与只读/快照操作交错，配合 -race 验证锁与深拷贝。
func TestAgentAddedConcurrentMixedWorkload(t *testing.T) {
	s := agentNewSentry()
	const credentialCount = 8
	for i := 0; i < credentialCount; i++ {
		agentMustRegister(t, s, fmt.Sprintf("mix-%d", i), 1)
	}

	var wg sync.WaitGroup
	for worker := 0; worker < 12; worker++ {
		wg.Add(1)
		go func(seed int64) {
			defer wg.Done()
			rng := rand.New(rand.NewSource(seed))
			for iteration := 0; iteration < 100; iteration++ {
				id := fmt.Sprintf("mix-%d", rng.Intn(credentialCount))
				switch iteration % 4 {
				case 0:
					a := agentAssertion(id, uint32(rng.Intn(20)))
					if rng.Intn(3) == 0 {
						a.UserPresent = false
					}
					_ = s.Verify(a)
				case 1:
					_, _ = s.Status(id)
				case 2:
					_, _ = s.HighWater(id)
					_ = s.FreezeReason(id)
				default:
					_ = s.FrozenCount()
					_ = s.Snapshot()
				}
			}
		}(int64(worker + 1))
	}
	wg.Wait()

	frozenSeen := 0
	for i := 0; i < credentialCount; i++ {
		id := fmt.Sprintf("mix-%d", i)
		st, ok := s.Status(id)
		if !ok {
			t.Errorf("credential %s disappeared", id)
			continue
		}
		if st.HighWater < 1 {
			t.Errorf("credential %s high water regressed to %d", id, st.HighWater)
		}
		if st.Frozen {
			frozenSeen++
			if st.Reason == "" {
				t.Errorf("frozen credential %s has empty reason", id)
			}
		}
	}
	if got := s.FrozenCount(); got != frozenSeen {
		t.Fatalf("FrozenCount = %d but Status scan found %d frozen", got, frozenSeen)
	}
}
