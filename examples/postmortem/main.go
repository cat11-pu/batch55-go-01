// Command postmortem 复现 obligation_binding_gate 的越权绕过复盘场景：
// 朴素拼接与长度前缀指纹、四个绑定项的命中/脱离、强制与可选义务审计序列、
// 补偿队列、过期边界、快照延续、副本隔离与并发一次性消耗。
// 运行：go run ./examples/postmortem（任何不变量被破坏都会以非零状态退出）。
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	impl "gsb/batch55-go-vuln-23"
)

var failedChecks int

func check(condition bool, message string) {
	if !condition {
		failedChecks++
		fmt.Printf("  [CHECK-FAIL] %s\n", message)
	}
}

func wantErr(err error, target error, label string) {
	if !errors.Is(err, target) {
		failedChecks++
		fmt.Printf("  [CHECK-FAIL] %s: want %v, got %v\n", label, target, err)
	}
}

func newGate(ttl int64) *impl.ObligationGate {
	gate, err := impl.NewObligationGate(impl.GateConfig{TTL: ttl})
	if err != nil {
		fmt.Printf("  [FATAL] new gate ttl=%d: %v\n", ttl, err)
		os.Exit(2)
	}
	return gate
}

func canonicalGrant() impl.GrantRequest {
	return impl.GrantRequest{
		Subject:  "u7",
		Resource: "doc:42",
		Action:   "read",
		Params:   []impl.Param{{Key: "a", Value: "1"}},
	}
}

func canonicalPermit() impl.PermitRequest {
	return impl.PermitRequest{
		Subject:  "u7",
		Resource: "doc:42",
		Action:   "read",
		Params:   []impl.Param{{Key: "a", Value: "1"}},
	}
}

func naiveConcat(params []impl.Param) string {
	parts := make([]string, 0, len(params))
	for _, param := range params {
		parts = append(parts, param.Key+"="+param.Value)
	}
	return strings.Join(parts, "&")
}

func printAuditRows(label string, records []impl.AuditRecord) {
	fmt.Printf("%s（%d 条）:\n", label, len(records))
	for _, record := range records {
		fmt.Printf("  Seq=%-2d Obligation=%-12s Phase=%-9s Detail=%s\n",
			record.Seq, record.Obligation, record.Phase, record.Detail)
	}
}

func section(title string) {
	fmt.Printf("\n========== %s ==========\n", title)
}

func main() {
	section("1. 参数写法的两种指纹")
	writingOne := []impl.Param{{Key: "a", Value: "x&b=y"}}
	writingTwo := []impl.Param{{Key: "a", Value: "x"}, {Key: "b", Value: "y"}}
	naiveOne, naiveTwo := naiveConcat(writingOne), naiveConcat(writingTwo)
	fpOne, fpTwo := impl.Fingerprint(writingOne), impl.Fingerprint(writingTwo)
	fmt.Printf("写法 W1 单个参数 a=x&b=y（Value 内含 &）:\n")
	fmt.Printf("  朴素拼接指纹 = %q\n", naiveOne)
	fmt.Printf("  长度前缀指纹 = %q\n", fpOne)
	fmt.Printf("写法 W2 两个参数 a=x 与 b=y:\n")
	fmt.Printf("  朴素拼接指纹 = %q\n", naiveTwo)
	fmt.Printf("  长度前缀指纹 = %q\n", fpTwo)
	fmt.Printf("朴素拼接是否碰撞: %v（两种写法被当成同一个查询串）\n", naiveOne == naiveTwo)
	fmt.Printf("长度前缀是否区分: %v\n", fpOne != fpTwo)
	check(naiveOne == "a=x&b=y" && naiveTwo == "a=x&b=y", "naive concatenation must collide")
	check(fpOne == "1:a5:x&b=y", "W1 length-prefixed fingerprint mismatch: "+fpOne)
	check(fpTwo == "1:a1:x1:b1:y", "W2 length-prefixed fingerprint mismatch: "+fpTwo)
	check(fpOne != fpTwo, "length-prefixed fingerprints must differ")
	check(impl.Fingerprint(nil) == "", "empty params fingerprint should be empty")

	section("2. 四个绑定项的命中与脱离（每项一张新凭证，脱离不消耗，补齐可复用）")
	bindGate := newGate(30)
	if err := bindGate.Tick(0); err != nil {
		fmt.Println("tick:", err)
	}
	type probeCase struct {
		dimension string
		bound     string
		attacked  string
		mutate    func(*impl.PermitRequest)
	}
	cases := []probeCase{
		{"Subject 主体", "u7", "u9", func(req *impl.PermitRequest) { req.Subject = "u9" }},
		{"Resource 资源", "doc:42", "doc:99", func(req *impl.PermitRequest) { req.Resource = "doc:99" }},
		{"Action 动作", "read", "export", func(req *impl.PermitRequest) { req.Action = "export" }},
		{"Fingerprint 参数指纹", "a=1", "a=1&mode=export", func(req *impl.PermitRequest) {
			req.Params = []impl.Param{{Key: "a", Value: "1"}, {Key: "mode", Value: "export"}}
		}},
	}
	for index, tc := range cases {
		id, err := bindGate.Grant(canonicalGrant())
		if err != nil {
			fmt.Printf("  grant %s: %v\n", tc.dimension, err)
			failedChecks++
			continue
		}
		attack := canonicalPermit()
		tc.mutate(&attack)
		_, detachErr := bindGate.Authorize(id, attack, nil)
		wantErr(detachErr, impl.ErrDetached, tc.dimension+" detach")
		infoAfterDetach, tokenErr := bindGate.Token(id)
		check(tokenErr == nil, tc.dimension+" token lookup")
		check(!infoAfterDetach.Consumed, tc.dimension+" detached token must stay unused")

		retryVerdict, retryErr := bindGate.Authorize(id, canonicalPermit(), nil)
		check(retryErr == nil && retryVerdict.Outcome == "Permit", tc.dimension+" corrected retry must permit")
		infoAfterRetry, _ := bindGate.Token(id)
		check(infoAfterRetry.Consumed, tc.dimension+" retried token must be consumed")

		fmt.Printf("  [%d] %s: 绑定=%-12q 攻击=%-16q -> 脱离=%v; 脱离后 Consumed=%v; 补齐四项重放 -> %s\n",
			index+1, tc.dimension, tc.bound, tc.attacked, detachErr, infoAfterDetach.Consumed, retryVerdict.Outcome)
	}
	bindStats := bindGate.Stats()
	fmt.Printf("  矩阵结束 Stats: %+v\n", bindStats)
	check(bindStats.Grants == 4, "matrix grants=4")
	check(bindStats.Detached == 4, "matrix detached=4")
	check(bindStats.Permits == 4, "matrix corrected retries permits=4")
	check(bindStats.Replayed == 0, "no replay in matrix")

	section("3. 过期整数刻度边界（发放时刻 t=0，TTL=30）")
	boundaryPermits, boundaryExpired := 0, 0
	for offset := int64(0); offset <= 31; offset++ {
		boundaryGate := newGate(30)
		_ = boundaryGate.Tick(0)
		id, err := boundaryGate.Grant(canonicalGrant())
		check(err == nil, "boundary grant offset "+fmt.Sprint(offset))
		_ = boundaryGate.Tick(offset)
		_, authErr := boundaryGate.Authorize(id, canonicalPermit(), nil)
		info, _ := boundaryGate.Token(id)
		switch {
		case authErr == nil:
			boundaryPermits++
			check(offset <= 30, "offset "+fmt.Sprint(offset)+" must be within t+30")
		case errors.Is(authErr, impl.ErrExpired):
			boundaryExpired++
			check(offset == 31, "only t+31 must expire, got offset "+fmt.Sprint(offset))
			check(!info.Consumed, "expired token must remain unused")
		default:
			failedChecks++
			fmt.Printf("  [CHECK-FAIL] offset=%d unexpected error %v\n", offset, authErr)
		}
		if offset == 0 || offset == 30 || offset == 31 {
			fmt.Printf("  t=%2d (= 发放 t + %2d): Authorize 错误=%-12v 凭证 Consumed=%v\n",
				offset, offset, authErr, info.Consumed)
		}
	}
	fmt.Printf("  0..30 共 31 个刻度放行次数=%d；t+31 过期次数=%d\n", boundaryPermits, boundaryExpired)
	check(boundaryPermits == 31 && boundaryExpired == 1, "boundary must be 31 permits + 1 expiry")

	lateGate := newGate(30)
	_ = lateGate.Tick(0)
	lateID, _ := lateGate.Grant(canonicalGrant())
	_ = lateGate.Tick(200)
	_, lateErr := lateGate.Authorize(lateID, canonicalPermit(), nil)
	wantErr(lateErr, impl.ErrExpired, "tick 200 with ttl30")

	for _, offset := range []int64{30, 31} {
		issueGate := newGate(30)
		_ = issueGate.Tick(100)
		issueID, _ := issueGate.Grant(canonicalGrant())
		issueInfo, _ := issueGate.Token(issueID)
		_ = issueGate.Tick(100 + offset)
		_, issueErr := issueGate.Authorize(issueID, canonicalPermit(), nil)
		fmt.Printf("  发放时刻 t=100（IssuedAt=%d ExpiresAt=%d）：刻度 t+%d=%d -> 错误=%v\n",
			issueInfo.IssuedAt, issueInfo.ExpiresAt, offset, 100+offset, issueErr)
		if offset == 30 {
			check(issueErr == nil, "t=130 (t+30) must still be valid")
		} else {
			wantErr(issueErr, impl.ErrExpired, "t=131 (t+31) must expire")
		}
	}

	section("4a. 全部义务成功：强制序列 + 可选完成")
	okGate := newGate(30)
	_ = okGate.Tick(10)
	okReq := canonicalGrant()
	okReq.Mandatory = []string{"m-authz", "m-quota"}
	okReq.Optional = []string{"o-notify"}
	okID, err := okGate.Grant(okReq)
	check(err == nil, "grant all-ok")
	okVerdict, err := okGate.Authorize(okID, canonicalPermit(),
		map[string]bool{"m-authz": true, "m-quota": true, "o-notify": true})
	check(err == nil && okVerdict.Outcome == "Permit", "all obligations permit")
	check(len(okVerdict.Audit) == 3, "all-ok verdict audit len=3")
	check(len(okVerdict.Compensations) == 0, "all-ok no compensation")
	printAuditRows("Verdict.Audit", okVerdict.Audit)
	fmt.Printf("  Compensations=%v Stats=%+v\n", okVerdict.Compensations, okGate.Stats())

	section("4b. 可选义务失败：只追加一条 failed/optional 审计，仍 Permit，无补偿")
	optGate := newGate(30)
	_ = optGate.Tick(10)
	optReq := canonicalGrant()
	optReq.Mandatory = []string{"m-authz", "m-quota"}
	optReq.Optional = []string{"o-notify"}
	optID, _ := optGate.Grant(optReq)
	optVerdict, err := optGate.Authorize(optID, canonicalPermit(),
		map[string]bool{"m-authz": true, "m-quota": true, "o-notify": false})
	check(err == nil && optVerdict.Outcome == "Permit", "optional failure still permit")
	check(len(optVerdict.Compensations) == 0, "optional failure no compensation")
	optionalFailed := 0
	for _, record := range optVerdict.Audit {
		if record.Phase == "failed" && record.Detail == "optional" && record.Obligation == "o-notify" {
			optionalFailed++
		}
	}
	check(optionalFailed == 1, "exactly one failed optional audit")
	printAuditRows("Verdict.Audit", optVerdict.Audit)
	fmt.Printf("  Compensations=%v Stats=%+v\n", optVerdict.Compensations, optGate.Stats())
	check(optGate.Stats().Revoked == 0 && optGate.Stats().Compensated == 0, "optional failure must not revoke/compensate")

	section("4c. 强制义务失败：逆序补偿队列 + 撤销审计序列 + 一次性重放")
	revGate := newGate(30)
	_ = revGate.Tick(20)
	revReq := canonicalGrant()
	revReq.Mandatory = []string{"m-authz", "m-quota", "m-watermark"}
	revReq.Optional = []string{"o-archive"}
	revID, _ := revGate.Grant(revReq)
	revOutcomes := map[string]bool{"m-authz": true, "m-quota": true, "m-watermark": false}
	revVerdict, err := revGate.Authorize(revID, canonicalPermit(), revOutcomes)
	check(err == nil, "mandatory failure returns verdict without error sentinel")
	check(revVerdict.Outcome == "Revoked", "outcome must be Revoked, got "+revVerdict.Outcome)
	check(strings.Contains(revVerdict.Reason, "m-watermark"), "reason names failed obligation: "+revVerdict.Reason)
	check(fmt.Sprint(revVerdict.Compensations) == "[m-quota m-authz]",
		fmt.Sprintf("compensation queue must be reverse completion order, got %v", revVerdict.Compensations))
	wantPhases := []string{"completed", "completed", "failed", "revoked"}
	if len(revVerdict.Audit) != len(wantPhases) {
		failedChecks++
		fmt.Printf("  [CHECK-FAIL] revoke audit len=%d want 4\n", len(revVerdict.Audit))
	}
	for i, want := range wantPhases {
		if i < len(revVerdict.Audit) && revVerdict.Audit[i].Phase != want {
			failedChecks++
			fmt.Printf("  [CHECK-FAIL] audit[%d].Phase=%s want %s\n", i, revVerdict.Audit[i].Phase, want)
		}
		if i < len(revVerdict.Audit) && revVerdict.Audit[i].Seq != i+1 {
			failedChecks++
			fmt.Printf("  [CHECK-FAIL] audit[%d].Seq=%d want %d (global seq)\n", i, revVerdict.Audit[i].Seq, i+1)
		}
	}
	printAuditRows("Verdict.Audit（本次判定）", revVerdict.Audit)
	fmt.Printf("  Reason=%q\n", revVerdict.Reason)
	fmt.Printf("  补偿队列 Compensations=%v（已完成项 [m-authz,m-quota] 的逆序）\n", revVerdict.Compensations)
	revStats := revGate.Stats()
	fmt.Printf("  首次判定 Stats=%+v\n", revStats)
	check(revStats.Revoked == 1 && revStats.Compensated == 2, "revoked=1 compensated=2")
	check(revStats.Permits == 0, "revoked attempt is not a permit")

	replayVerdict, replayErr := revGate.Authorize(revID, canonicalPermit(), revOutcomes)
	wantErr(replayErr, impl.ErrReplayed, "reuse after revocation/consume")
	check(replayVerdict.Outcome == "", "replay returns zero verdict")
	revInfo, _ := revGate.Token(revID)
	check(revInfo.Consumed, "revoked token is consumed")
	fmt.Printf("  同一凭证再次 Authorize -> %v；Token.Consumed=%v；Stats=%+v\n",
		replayErr, revInfo.Consumed, revGate.Stats())
	check(revGate.Stats().Replayed == 1 && revGate.Stats().Authorizes == 2, "replay counters")
	check(len(revGate.Audits()) == 4, "replay must not append audits")

	section("5. 快照跨重启延续 + 恢复失败不覆盖 + 读副本隔离")
	snapshot, snapErr := revGate.Snapshot()
	check(snapErr == nil && snapshot.Version == 1, "snapshot version 1")
	restored := newGate(30)
	check(restored.Restore(snapshot) == nil, "restore round trip")
	restoredAudits := restored.Audits()
	check(len(restoredAudits) == 4 && restoredAudits[3].Phase == "revoked", "audits survive restart")
	restoredStats := restored.Stats()
	check(restoredStats.Grants == 1 && restoredStats.Authorizes == 2 &&
		restoredStats.Revoked == 1 && restoredStats.Compensated == 2 && restoredStats.Replayed == 1,
		fmt.Sprintf("counters survive restart: %+v", restoredStats))
	restoredInfo, err := restored.Token(revID)
	check(err == nil && restoredInfo.Consumed && restoredInfo.IssuedAt == 20 && restoredInfo.ExpiresAt == 50,
		"token binding/consumed/absolute expiry survive")
	_, restartReplayErr := restored.Authorize(revID, canonicalPermit(), revOutcomes)
	wantErr(restartReplayErr, impl.ErrReplayed, "one-time state survives restart")

	// Snapshot 是深拷贝：篡改快照不得影响源网关，也不得影响已恢复的网关。
	snapshot.Tokens[0].Mandatory[0] = "HACKED"
	snapshot.Audits[0].Obligation = "HACKED"
	snapshot.Stats.Grants = 999
	originalInfo, _ := revGate.Token(revID)
	check(originalInfo.Mandatory[0] == "m-authz", "snapshot mutation must not alias source gate tokens")
	check(revGate.Audits()[0].Obligation == "m-authz", "snapshot mutation must not alias source gate audits")
	check(revGate.Stats().Grants == 1, "snapshot stats copy must not alias source")
	restoredTokenAfterMut, _ := restored.Token(revID)
	check(restoredTokenAfterMut.Mandatory[0] == "m-authz", "snapshot mutation must not alias restored tokens")
	check(restored.Stats().Grants == 1, "snapshot stats mutation must not alias restored stats")

	existingTokens := restored.Tokens()
	statsBeforeBad := restored.Stats()
	badStates := []struct {
		name  string
		state impl.GateState
	}{
		{"version 2", impl.GateState{Version: 2}},
		{"empty token id", impl.GateState{Version: 1, Tokens: []impl.TokenInfo{{ID: "", Subject: "u", Resource: "r", Action: "a"}}}},
		{"duplicate token id", impl.GateState{Version: 1, Tokens: []impl.TokenInfo{
			{ID: "tk-1", Subject: "u", Resource: "r", Action: "a", IssuedAt: 0, ExpiresAt: 30},
			{ID: "tk-1", Subject: "u", Resource: "r", Action: "a", IssuedAt: 0, ExpiresAt: 30},
		}}},
		{"empty subject", impl.GateState{Version: 1, Tokens: []impl.TokenInfo{{ID: "tk-9", Resource: "r", Action: "a"}}}},
		{"empty resource", impl.GateState{Version: 1, Tokens: []impl.TokenInfo{{ID: "tk-9", Subject: "u", Action: "a"}}}},
		{"empty action", impl.GateState{Version: 1, Tokens: []impl.TokenInfo{{ID: "tk-9", Subject: "u", Resource: "r"}}}},
		{"expiry before issued", impl.GateState{Version: 1, Tokens: []impl.TokenInfo{
			{ID: "tk-9", Subject: "u", Resource: "r", Action: "a", IssuedAt: 30, ExpiresAt: 10},
		}}},
		{"duplicate obligation", impl.GateState{Version: 1, Tokens: []impl.TokenInfo{
			{ID: "tk-9", Subject: "u", Resource: "r", Action: "a", Mandatory: []string{"O1", "O1"}},
		}}},
		{"cross-list duplicate obligation", impl.GateState{Version: 1, Tokens: []impl.TokenInfo{
			{ID: "tk-9", Subject: "u", Resource: "r", Action: "a", Mandatory: []string{"O1"}, Optional: []string{"O1"}},
		}}},
		{"empty audit phase", impl.GateState{Version: 1, Audits: []impl.AuditRecord{{Seq: 1, Obligation: "O1", Phase: ""}}}},
	}
	for _, bad := range badStates {
		err := restored.Restore(bad.state)
		wantErr(err, impl.ErrInvalidInput, "restore rejects "+bad.name)
	}
	check(fmt.Sprint(restored.Tokens()) == fmt.Sprint(existingTokens), "failed restore must keep token order")
	check(fmt.Sprintf("%+v", restored.Stats()) == fmt.Sprintf("%+v", statsBeforeBad), "failed restore must keep stats")

	nextID, grantErr := restored.Grant(canonicalGrant())
	check(grantErr == nil && nextID == "tk-2", "numbering continues after restore: "+nextID)
	fmt.Printf("  恢复后状态保持：Tokens=%v Stats=%+v；恢复后新发凭证=%s（编号延续）\n",
		restored.Tokens(), restored.Stats(), nextID)

	section("6. 读接口副本隔离")
	copyGate := newGate(30)
	copyReq := canonicalGrant()
	copyReq.Mandatory = []string{"M1"}
	copyReq.Optional = []string{"O1"}
	copyID, _ := copyGate.Grant(copyReq)
	tokenList := copyGate.Tokens()
	tokenList[0] = "mutated"
	check(copyGate.Tokens()[0] == copyID, "Tokens() copy isolation")
	info, _ := copyGate.Token(copyID)
	info.Mandatory[0] = "HACK"
	info.Optional[0] = "HACK"
	info.Consumed = true
	info2, _ := copyGate.Token(copyID)
	check(info2.Mandatory[0] == "M1" && info2.Optional[0] == "O1" && !info2.Consumed, "Token() deep copy isolation")
	_, _ = copyGate.Authorize(copyID, canonicalPermit(), map[string]bool{"M1": true, "O1": true})
	auditList := copyGate.Audits()
	auditList[0].Obligation = "HACK"
	check(copyGate.Audits()[0].Obligation == "M1", "Audits() copy isolation")

	section("7. 输入校验与未知凭证")
	_, err = impl.NewObligationGate(impl.GateConfig{TTL: 0})
	wantErr(err, impl.ErrInvalidInput, "ttl=0")
	_, err = impl.NewObligationGate(impl.GateConfig{TTL: -5})
	wantErr(err, impl.ErrInvalidInput, "ttl<0")
	valGate := newGate(30)
	wantErr(valGate.Tick(-1), impl.ErrInvalidTick, "tick negative")
	badGrants := []impl.GrantRequest{
		{Resource: "r", Action: "a"},
		{Subject: "u", Action: "a"},
		{Subject: "u", Resource: "r"},
		{Subject: "u", Resource: "r", Action: "a", Params: []impl.Param{{Key: "", Value: "x"}}},
		{Subject: "u", Resource: "r", Action: "a", Params: []impl.Param{{Key: "k", Value: "1"}, {Key: "k", Value: "2"}}},
		{Subject: "u", Resource: "r", Action: "a", Mandatory: []string{""}},
	}
	for i, bad := range badGrants {
		_, gerr := valGate.Grant(bad)
		wantErr(gerr, impl.ErrInvalidInput, fmt.Sprintf("bad grant #%d", i+1))
	}
	dupObl := canonicalGrant()
	dupObl.Mandatory = []string{"O1"}
	dupObl.Optional = []string{"O1"}
	_, dupErr := valGate.Grant(dupObl)
	wantErr(dupErr, impl.ErrDuplicateObligation, "cross-list duplicate obligation")
	_, unknownErr := valGate.Authorize("ghost", canonicalPermit(), nil)
	wantErr(unknownErr, impl.ErrUnknownToken, "unknown token authorize")
	_, tokenUnknownErr := valGate.Token("ghost")
	wantErr(tokenUnknownErr, impl.ErrUnknownToken, "unknown token lookup")

	section("8. 并发：同一凭证 32 个请求只有一个通过绑定")
	raceGate := newGate(30)
	_ = raceGate.Tick(0)
	raceReq := canonicalGrant()
	raceReq.Mandatory = []string{"M1"}
	raceID, _ := raceGate.Grant(raceReq)
	var wg sync.WaitGroup
	var counterMu sync.Mutex
	permits, replays, unexpected := 0, 0, 0
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			verdict, authErr := raceGate.Authorize(raceID, canonicalPermit(), map[string]bool{"M1": true})
			counterMu.Lock()
			defer counterMu.Unlock()
			switch {
			case authErr == nil && verdict.Outcome == "Permit":
				permits++
			case errors.Is(authErr, impl.ErrReplayed):
				replays++
			default:
				unexpected++
				fmt.Printf("  [CHECK-FAIL] concurrent unexpected: %v verdict=%+v\n", authErr, verdict)
			}
		}()
	}
	wg.Wait()
	raceStats := raceGate.Stats()
	fmt.Printf("  并发结果: Permit=%d Replayed=%d Unexpected=%d；Stats=%+v；Audits=%d\n",
		permits, replays, unexpected, raceStats, len(raceGate.Audits()))
	check(permits == 1 && replays == 31 && unexpected == 0, "exactly one concurrent permit")
	check(raceStats.Authorizes == 32 && raceStats.Permits == 1 && raceStats.Replayed == 31, "race counters")
	check(len(raceGate.Audits()) == 1 && raceGate.Audits()[0].Phase == "completed", "single obligation audit under concurrency")

	section("总结")
	if failedChecks == 0 {
		fmt.Println("全部复盘场景与不变量校验通过 (CHECK-FAIL=0)。")
	} else {
		fmt.Printf("存在 %d 项校验失败。\n", failedChecks)
		os.Exit(1)
	}
}
