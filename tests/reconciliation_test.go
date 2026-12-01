package task

import (
	"testing"
	"time"

	impl "gsb/batch55-go-auth-03"
)

// TestReconciliationChecklist 输出登出对账清单：
// sid 键与 sub 键各一条墓碑、同一 jti 的两次返回、
// 后到会话的 revoked 状态，以及一次 Prune 前后墓碑数量的变化。
func TestReconciliationChecklist(t *testing.T) {
	l := impl.NewLogoutArrival(time.Minute)
	now := arrivalTime()
	if err := l.RegisterIssuer(testIssuer, now); err != nil {
		t.Fatalf("register issuer: %v", err)
	}

	token := impl.LogoutToken{Issuer: testIssuer, JTI: "J-REC-1", SID: "s-9", Sub: "user-1", IssuedAt: now}

	first, err := l.Apply(token, now)
	if err != nil {
		t.Fatalf("first apply: %v", err)
	}
	second, err := l.Apply(token, now.Add(time.Second))
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	t.Logf("同一 jti 第一次 Apply: Applied=%v Replayed=%v Tombstones=%v", first.Applied, first.Replayed, first.Tombstones)
	t.Logf("同一 jti 第二次 Apply: Applied=%v Replayed=%v", second.Applied, second.Replayed)
	if !first.Applied || first.Replayed {
		t.Fatalf("first apply = %+v, want Applied=true Replayed=false", first)
	}
	if second.Applied || !second.Replayed {
		t.Fatalf("second apply = %+v, want Applied=false Replayed=true", second)
	}

	sidInfo, ok := l.Tombstone("sid:s-9")
	if !ok {
		t.Fatal("tombstone sid:s-9 should exist")
	}
	subInfo, ok := l.Tombstone("sub:user-1")
	if !ok {
		t.Fatal("tombstone sub:user-1 should exist")
	}
	t.Logf("墓碑 sid 键: key=%s jti=%s hits=%d recordedAt=%s", sidInfo.Key, sidInfo.JTI, sidInfo.Hits, sidInfo.RecordedAt)
	t.Logf("墓碑 sub 键: key=%s jti=%s hits=%d recordedAt=%s", subInfo.Key, subInfo.JTI, subInfo.Hits, subInfo.RecordedAt)
	if sidInfo.Hits != 1 || subInfo.Hits != 1 {
		t.Fatalf("replayed apply must not bump hits, got sid=%d sub=%d", sidInfo.Hits, subInfo.Hits)
	}

	if err := l.StartSession("sess-late", testIssuer, "s-9", "user-1", now.Add(2*time.Second)); err != impl.ErrSessionLoggedOut {
		t.Fatalf("late session: want ErrSessionLoggedOut, got %v", err)
	}
	st, ok := l.SessionState("sess-late")
	if !ok || st.State != "revoked" {
		t.Fatalf("late session state = %+v ok=%v, want revoked", st, ok)
	}
	t.Logf("后到会话: id=%s state=%s", st.SessionID, st.State)

	audit := l.Audit()
	if len(audit) != 1 {
		t.Fatalf("audit entries = %d, want 1 (replay must not append)", len(audit))
	}
	t.Logf("审计: jti=%s sid=%s sub=%s tombstones=%v revoked=%d",
		audit[0].JTI, audit[0].SID, audit[0].Sub, audit[0].Tombstones, audit[0].RevokedSessions)

	before := l.Stats().Tombstones
	pruned := l.Prune(now.Add(2 * time.Minute))
	after := l.Stats().Tombstones
	t.Logf("Prune: 前=%d 清理=%d 后=%d", before, pruned, after)
	if before != 2 || pruned != 2 || after != 0 {
		t.Fatalf("prune: before=%d pruned=%d after=%d, want 2/2/0", before, pruned, after)
	}
}
