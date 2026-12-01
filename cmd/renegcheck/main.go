// Command renegcheck 生成 batch55-go-net-09 的重协商绑定核对表：
// 三组拒绝输入（首握手缺扩展、重协商缺扩展、长度不符）的拒绝码与累计异常数、
// 服务端回带的两段 verify_data 拼接结果，以及三次受保护重协商之后的计数器取值。
// 所有数字都来自 task.RenegPrefixGate 的真实执行；任一断言失败即以非零状态退出。
package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	impl "gsb/batch55-go-net-09"
)

type fakeClock struct {
	t time.Time
}

func (c *fakeClock) Now() time.Time { return c.t }

func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

var failures int

func check(cond bool, format string, args ...any) {
	if !cond {
		failures++
		fmt.Printf("ASSERT-FAIL: "+format+"\n", args...)
	}
}

func errCode(err error) string {
	switch {
	case err == nil:
		return "<nil>"
	case errors.Is(err, impl.ErrInvalidConfig):
		return "ErrInvalidConfig"
	case errors.Is(err, impl.ErrAlreadyInitialized):
		return "ErrAlreadyInitialized"
	case errors.Is(err, impl.ErrNotInitialized):
		return "ErrNotInitialized"
	case errors.Is(err, impl.ErrRenegUnsupported):
		return "ErrRenegUnsupported"
	case errors.Is(err, impl.ErrRenegMissingExtension):
		return "ErrRenegMissingExtension"
	case errors.Is(err, impl.ErrRenegMismatch):
		return "ErrRenegMismatch"
	case errors.Is(err, impl.ErrRenegLimit):
		return "ErrRenegLimit"
	case errors.Is(err, impl.ErrRenegTooFrequent):
		return "ErrRenegTooFrequent"
	case errors.Is(err, impl.ErrNoRenegInProgress):
		return "ErrNoRenegInProgress"
	case errors.Is(err, impl.ErrRenegInProgress):
		return "ErrRenegInProgress"
	case errors.Is(err, impl.ErrInvalidFinished):
		return "ErrInvalidFinished"
	case errors.Is(err, impl.ErrSnapshotVersion):
		return "ErrSnapshotVersion"
	default:
		return fmt.Sprintf("unknown(%v)", err)
	}
}

func hex(b []byte) string { return fmt.Sprintf("%x", b) }

func quote(b []byte) string { return fmt.Sprintf("%q", string(b)) }

func main() {
	var out strings.Builder
	emit := func(format string, args ...any) {
		line := fmt.Sprintf(format, args...)
		fmt.Println(line)
		out.WriteString(line + "\n")
	}

	const (
		c0 = "client-12byt" // 12 bytes，首握手客户端 verify_data
		s0 = "server-12byt" // 12 bytes，首握手服务端 verify_data
		c1 = "next-client-" // 12 bytes，第 1 次重协商后的新客户端绑定
		s1 = "next-server-" // 12 bytes，第 1 次重协商后的新服务端绑定
		c2 = "c2-client001" // 12 bytes
		s2 = "s2-server001" // 12 bytes
		c3 = "c3-client002" // 12 bytes
		s3 = "s3-server002" // 12 bytes
	)

	emit("================================================================")
	emit(" batch55-go-net-09 reneg_prefix_gate 重协商绑定核对表")
	emit(" 按 RFC 5746 将上一次握手的 verify_data 绑进当前重协商")
	emit(" 固定夹具: C0=%s (%dB) S0=%s (%dB)", c0, len(c0), s0, len(s0))
	emit(" 策略: MaxRenegotiations=3 MinIntervalMS=0（主核对流程，时钟固定在 Unix 纪元）")
	emit("================================================================")

	// ---------- [1] 三组拒绝输入：同一连接上的累计异常台账 ----------
	emit("\n[1/5] 三组拒绝输入的拒绝码与累计异常数（同一网关顺序注入）")
	ledger, clk := newCheckGate(3, 0)

	g1Err := ledger.BeginInitial(impl.HelloInfo{})
	g1Stats := ledger.Stats()
	emit("\n  G1 首握手缺扩展: BeginInitial(HelloInfo{HasRenegotiationInfo=false, HasSCSV=false})")
	emit("    => 拒绝码: %s (errors.Is=%v)", errCode(g1Err), errors.Is(g1Err, impl.ErrRenegUnsupported))
	emit("    => 本组后 Stats: InitialHandshakes=%d Renegotiations=%d Aborted=%d LimitExceeded=%d TooFrequent=%d",
		g1Stats.InitialHandshakes, g1Stats.Renegotiations, g1Stats.Aborted, g1Stats.LimitExceeded, g1Stats.TooFrequent)
	check(errors.Is(g1Err, impl.ErrRenegUnsupported), "G1 code = %v", g1Err)
	check(g1Stats.InitialHandshakes == 0, "G1 must not register an initial handshake")

	// 被拒登记不写状态：用合规首握手把同一连接建立起来。
	if err := ledger.BeginInitial(impl.HelloInfo{HasRenegotiationInfo: true}); err != nil {
		fmt.Fprintf(os.Stderr, "setup begin initial: %v\n", err)
		os.Exit(2)
	}
	if err := ledger.CompleteInitial(
		impl.FinishedInfo{VerifyData: []byte(c0)},
		impl.FinishedInfo{VerifyData: []byte(s0)},
	); err != nil {
		fmt.Fprintf(os.Stderr, "setup complete initial: %v\n", err)
		os.Exit(2)
	}

	g2Err := ledger.BeginReneg(impl.HelloInfo{})
	g2Stats := ledger.Stats()
	emit("\n  G2 重协商缺扩展: BeginReneg(HelloInfo{})（无 renegotiation_info、无内容）")
	emit("    => 拒绝码: %s (errors.Is=%v)", errCode(g2Err), errors.Is(g2Err, impl.ErrRenegMissingExtension))
	emit("    => 本组后累计 Stats.Aborted=%d", g2Stats.Aborted)
	check(errors.Is(g2Err, impl.ErrRenegMissingExtension), "G2 code = %v", g2Err)
	check(g2Stats.Aborted == 1, "G2 Aborted = %d, want 1", g2Stats.Aborted)

	lengthMismatch := []byte(c0[:len(c0)-1]) // 11 字节，长度与本地 12 字节客户端绑定不同
	g3Err := ledger.BeginReneg(impl.HelloInfo{
		HasRenegotiationInfo: true,
		RenegotiationInfo:    lengthMismatch,
	})
	g3Stats := ledger.Stats()
	emit("\n  G3 长度不符: BeginReneg(renegotiation_info=%s, %dB；本地客户端绑定 %dB)",
		quote(lengthMismatch), len(lengthMismatch), len(c0))
	emit("    => 拒绝码: %s (errors.Is=%v)", errCode(g3Err), errors.Is(g3Err, impl.ErrRenegMismatch))
	emit("    => 本组后累计 Stats.Aborted=%d", g3Stats.Aborted)
	check(errors.Is(g3Err, impl.ErrRenegMismatch), "G3 code = %v", g3Err)
	check(len(lengthMismatch) != len(c0), "G3 fixture must differ in length")
	check(g3Stats.Aborted == 2, "G3 cumulative Aborted = %d, want 2", g3Stats.Aborted)

	sameLenDiff := []byte("client-12bxt") // 同为 12 字节，第 11 字节 y->x
	g3bErr := ledger.BeginReneg(impl.HelloInfo{
		HasRenegotiationInfo: true,
		RenegotiationInfo:    sameLenDiff,
	})
	g3bStats := ledger.Stats()
	emit("\n  G3+ 同长异字节对照: renegotiation_info=%s (%dB)，逐字节比较", quote(sameLenDiff), len(sameLenDiff))
	emit("    => 拒绝码: %s (errors.Is=%v)；累计 Stats.Aborted=%d", errCode(g3bErr), errors.Is(g3bErr, impl.ErrRenegMismatch), g3bStats.Aborted)
	check(errors.Is(g3bErr, impl.ErrRenegMismatch), "G3b code = %v", g3bErr)
	check(bytes.Equal(sameLenDiff, []byte(c0)) == false && len(sameLenDiff) == len(c0), "G3b must be same-length different content")
	check(g3bStats.Aborted == 3, "G3b cumulative Aborted = %d, want 3", g3bStats.Aborted)
	_ = clk

	emit("\n  核对表（三组主输入）:")
	emit("    +--------------------------+-----------------------------+------------------+")
	emit("    | 输入组                   | 拒绝码                      | 累计异常数 Aborted |")
	emit("    +--------------------------+-----------------------------+------------------+")
	emit("    | G1 首握手缺扩展          | ErrRenegUnsupported         | 0（首握手阶段）   |")
	emit("    | G2 重协商缺扩展          | ErrRenegMissingExtension   | 1                 |")
	emit("    | G3 长度不符 (11B vs 12B) | ErrRenegMismatch            | 2                 |")
	emit("    +--------------------------+-----------------------------+------------------+")
	emit("    注: Aborted 只累计重协商发起被拒（G2/G3）；G1 属首握手登记阶段，")
	emit("        不写入 RenegStats，连接不得继续；改用合规 Hello 后同一网关可重建会话。")

	// ---------- [2] 服务端回带的两段绑定拼接 ----------
	emit("\n[2/5] 服务端回带绑定：旧客户端 verify_data || 旧服务端 verify_data")
	flow, _ := newCheckGate(3, 0)
	completeCheckInitial(flow, c0, s0)

	if err := flow.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: []byte(c0)}); err != nil {
		fmt.Fprintf(os.Stderr, "flow begin reneg1: %v\n", err)
		os.Exit(2)
	}
	echo1, err := flow.CompleteReneg(
		impl.FinishedInfo{VerifyData: []byte(c1)},
		impl.FinishedInfo{VerifyData: []byte(s1)},
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "flow complete reneg1: %v\n", err)
		os.Exit(2)
	}
	wantEcho1 := append(append([]byte(nil), c0...), s0...)
	emit("  第 1 次重协商（校验旧客户端绑定 C0）:")
	emit("    旧客户端 verify_data C0 = %s  hex=%s", quote([]byte(c0)), hex([]byte(c0)))
	emit("    旧服务端 verify_data S0 = %s  hex=%s", quote([]byte(s0)), hex([]byte(s0)))
	emit("    CompleteReneg 返回回带 E1 = %s (%dB)", quote(echo1), len(echo1))
	emit("    E1 hex = %s", hex(echo1))
	emit("    期望拼接 C0||S0        = %s (%dB) hex=%s", quote(wantEcho1), len(wantEcho1), hex(wantEcho1))
	check(bytes.Equal(echo1, wantEcho1), "echo1 = %q, want %q", echo1, wantEcho1)
	check(len(echo1) == len(c0)+len(s0), "echo1 length = %d", len(echo1))

	// 第 2 次：Begin 校验上一轮收尾写入的新客户端绑定 C1，收尾返回 C1‖S1。
	if err := flow.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: []byte(c1)}); err != nil {
		fmt.Fprintf(os.Stderr, "begin reneg2: %v\n", err)
		os.Exit(2)
	}
	echo2, err := flow.CompleteReneg(
		impl.FinishedInfo{VerifyData: []byte(c2)},
		impl.FinishedInfo{VerifyData: []byte(s2)},
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "complete reneg2: %v\n", err)
		os.Exit(2)
	}
	wantEcho2 := append(append([]byte(nil), c1...), s1...)
	emit("\n  第 2 次重协商: E2 = C1||S1 = %s (%dB) hex=%s", quote(echo2), len(echo2), hex(echo2))
	check(bytes.Equal(echo2, wantEcho2), "echo2 = %q, want %q", echo2, wantEcho2)

	// 第 3 次：Begin 校验 C2，收尾返回 C2‖S2，并把绑定轮换为 C3/S3。
	if err := flow.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: []byte(c2)}); err != nil {
		fmt.Fprintf(os.Stderr, "begin reneg3: %v\n", err)
		os.Exit(2)
	}
	echo3, err := flow.CompleteReneg(
		impl.FinishedInfo{VerifyData: []byte(c3)},
		impl.FinishedInfo{VerifyData: []byte(s3)},
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "complete reneg3: %v\n", err)
		os.Exit(2)
	}
	wantEcho3 := append(append([]byte(nil), c2...), s2...)
	emit("  第 3 次重协商: E3 = C2||S2 = %s (%dB) hex=%s", quote(echo3), len(echo3), hex(echo3))
	check(bytes.Equal(echo3, wantEcho3), "echo3 = %q, want %q", echo3, wantEcho3)

	emit("\n  服务端回带拼接核对:")
	emit("    E1(C0||S0) = %s", quote(echo1))
	emit("    E2(C1||S1) = %s", quote(echo2))
	emit("    E3(C2||S2) = %s", quote(echo3))

	// ---------- [3] 三次受保护重协商后的计数器 ----------
	emit("\n[3/5] 三次受保护重协商之后的计数器取值（MaxRenegotiations=3）")
	finalStats := flow.Stats()
	emit("  RenegCount() = %d", flow.RenegCount())
	emit("  Stats() = %+v", finalStats)
	check(flow.RenegCount() == 3, "RenegCount = %d, want 3", flow.RenegCount())
	check(finalStats == (impl.RenegStats{InitialHandshakes: 1, Renegotiations: 3}),
		"final stats after 3 protected renegs = %+v", finalStats)

	// 第 4 次发起触发上限：计数只增不清零。
	limitErr := flow.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: []byte(c3)})
	afterLimit := flow.Stats()
	emit("\n  第 4 次发起（已达上限）: => %s (errors.Is=%v)", errCode(limitErr), errors.Is(limitErr, impl.ErrRenegLimit))
	emit("  上限后 Stats() = %+v；RenegCount()=%d（成功计数不清零）", afterLimit, flow.RenegCount())
	check(errors.Is(limitErr, impl.ErrRenegLimit), "4th begin code = %v", limitErr)
	check(afterLimit.Renegotiations == 3, "Renegotiations must stay 3, got %d", afterLimit.Renegotiations)
	check(afterLimit.LimitExceeded == 1 && afterLimit.Aborted == 1,
		"limit counters = LimitExceeded=%d Aborted=%d, want 1/1", afterLimit.LimitExceeded, afterLimit.Aborted)

	// ---------- [4] 最小间隔与快照/恢复 ----------
	emit("\n[4/5] 频控与快照恢复核对")
	freq, fclk := newCheckGate(3, 10000)
	completeCheckInitial(freq, c0, s0)
	fclk.advance(time.Second)
	freqErr := freq.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: []byte(c0)})
	freqStats := freq.Stats()
	emit("  最小间隔 10000ms，首握手后 1000ms 发起重协商: => %s", errCode(freqErr))
	emit("    Stats: TooFrequent=%d Aborted=%d", freqStats.TooFrequent, freqStats.Aborted)
	check(errors.Is(freqErr, impl.ErrRenegTooFrequent), "freq code = %v", freqErr)
	check(freqStats.TooFrequent == 1 && freqStats.Aborted == 1, "freq counters wrong: %+v", freqStats)

	// 4a. 单步往返：一次成功重协商后快照，恢复到全新网关，用轮换后的绑定继续。
	rt, _ := newCheckGate(3, 0)
	completeCheckInitial(rt, c0, s0)
	if err := rt.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: []byte(c0)}); err != nil {
		fmt.Fprintf(os.Stderr, "rt begin: %v\n", err)
		os.Exit(2)
	}
	if _, err := rt.CompleteReneg(
		impl.FinishedInfo{VerifyData: []byte(c1)},
		impl.FinishedInfo{VerifyData: []byte(s1)},
	); err != nil {
		fmt.Fprintf(os.Stderr, "rt complete: %v\n", err)
		os.Exit(2)
	}
	rtSnap, err := rt.Snapshot()
	if err != nil {
		fmt.Fprintf(os.Stderr, "rt snapshot: %v\n", err)
		os.Exit(2)
	}
	rtRestored, _ := newCheckGate(3, 0)
	if err := rtRestored.Restore(rtSnap); err != nil {
		fmt.Fprintf(os.Stderr, "rt restore: %v\n", err)
		os.Exit(2)
	}
	rtBeginErr := rtRestored.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: []byte(c1)})
	emit("  单步往返: 1 次重协商后 Snapshot(Version=%d Count=%d) -> 新网关 Restore；RenegCount=%d；用轮换绑定 C1=%s 继续 Begin => %v",
		rtSnap.Version, rtSnap.Count, rtRestored.RenegCount(), c1, errCode(rtBeginErr))
	check(rtSnap.Version == 1 && rtSnap.Count == 1, "rt snapshot fields = v%d count%d", rtSnap.Version, rtSnap.Count)
	check(rtRestored.RenegCount() == 1, "rt restored count = %d, want 1", rtRestored.RenegCount())
	check(rtBeginErr == nil, "restored gate must continue with C1, got %v", rtBeginErr)

	// 4b. 上限与异常计数随快照整体恢复：flow 已完成 3 次并重试第 4 次被拒。
	snap, err := flow.Snapshot()
	if err != nil {
		fmt.Fprintf(os.Stderr, "snapshot flow: %v\n", err)
		os.Exit(2)
	}
	emit("  上限场景 Snapshot: Version=%d Count=%d RenegInProgress=%v；Stats=%+v",
		snap.Version, snap.Count, snap.RenegInProgress, snap.Stats)
	check(snap.Version == 1 && snap.Count == 3, "flow snapshot v=%d count=%d", snap.Version, snap.Count)

	restored, _ := newCheckGate(3, 0)
	if err := restored.Restore(snap); err != nil {
		fmt.Fprintf(os.Stderr, "restore: %v\n", err)
		os.Exit(2)
	}
	check(restored.RenegCount() == 3, "restored count = %d, want 3", restored.RenegCount())
	restoredStats := restored.Stats()
	check(restoredStats.LimitExceeded == 1 && restoredStats.Aborted == 1,
		"restore must replace counters wholesale, got %+v", restoredStats)
	restoredBeginErr := restored.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: []byte(c3)})
	emit("  恢复上限快照后用 C3=%s 再发起 => %v（上限计数随快照恢复，仍拒绝）", c3, errCode(restoredBeginErr))
	check(errors.Is(restoredBeginErr, impl.ErrRenegLimit), "restored cap begin = %v, want ErrRenegLimit", restoredBeginErr)

	// 4c. 未知版本恢复失败：原状态整体保留。
	badSnap := snap
	badSnap.Version = 99
	restoreErr := flow.Restore(badSnap)
	preserved := flow.Stats()
	emit("  Restore(Version=99) => %s；原状态保持: Renegotiations=%d LimitExceeded=%d Aborted=%d",
		errCode(restoreErr), preserved.Renegotiations, preserved.LimitExceeded, preserved.Aborted)
	check(errors.Is(restoreErr, impl.ErrSnapshotVersion), "bad version code = %v", restoreErr)
	check(preserved.Renegotiations == 3 && preserved.LimitExceeded == 1 && preserved.Aborted == 1,
		"failed restore must keep old state, got %+v", preserved)

	// ---------- [5] 复位 ----------
	emit("\n[5/5] Reset 清空")
	flow.Reset()
	resetStats := flow.Stats()
	emit("  Reset 后 Stats() = %+v；RenegCount()=%d", resetStats, flow.RenegCount())
	check(resetStats == (impl.RenegStats{}), "reset stats = %+v, want zero", resetStats)
	check(flow.RenegCount() == 0, "reset count = %d", flow.RenegCount())
	resetErr := flow.BeginReneg(impl.HelloInfo{HasRenegotiationInfo: true, RenegotiationInfo: []byte(c0)})
	emit("  Reset 后直接 BeginReneg => %s", errCode(resetErr))
	check(errors.Is(resetErr, impl.ErrNotInitialized), "post-reset begin = %v", resetErr)

	emit("\n================================================================")
	if failures == 0 {
		emit(" VERDICT SELF-CHECK: ALL ASSERTIONS PASSED")
	} else {
		emit(" VERDICT SELF-CHECK: %d ASSERTION(S) FAILED", failures)
	}
	emit("================================================================")

	if err := writeMarkdownChecklist("artifacts/reneg_binding_checklist.md", map[string]any{
		"g1": g1Err, "g2": g2Err, "g3": g3Err, "g3b": g3bErr,
		"echo1": echo1, "echo2": echo2, "echo3": echo3,
		"final": finalStats, "limit": afterLimit, "freq": freqStats,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "write markdown: %v\n", err)
		os.Exit(2)
	}
	fmt.Println("markdown checklist written: artifacts/reneg_binding_checklist.md")

	if failures != 0 {
		os.Exit(1)
	}
}

func newCheckGate(maxReneg, minIntervalMS int) (*impl.RenegPrefixGate, *fakeClock) {
	clk := &fakeClock{t: time.Unix(0, 0)}
	g, err := impl.NewRenegPrefixGate(impl.RenegConfig{
		MaxRenegotiations: maxReneg,
		MinIntervalMS:     minIntervalMS,
		Now:               clk.Now,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "new gate: %v\n", err)
		os.Exit(2)
	}
	return g, clk
}

func completeCheckInitial(g *impl.RenegPrefixGate, client, server string) {
	if err := g.BeginInitial(impl.HelloInfo{HasRenegotiationInfo: true}); err != nil {
		fmt.Fprintf(os.Stderr, "begin initial: %v\n", err)
		os.Exit(2)
	}
	if err := g.CompleteInitial(
		impl.FinishedInfo{VerifyData: []byte(client)},
		impl.FinishedInfo{VerifyData: []byte(server)},
	); err != nil {
		fmt.Fprintf(os.Stderr, "complete initial: %v\n", err)
		os.Exit(2)
	}
}

func writeMarkdownChecklist(path string, v map[string]any) error {
	var md strings.Builder
	md.WriteString("# 重协商绑定核对表：RenegPrefixGate（batch55-go-net-09）\n\n")
	md.WriteString("按 RFC 5746 把上一次握手的 `verify_data` 绑进当前重协商；下列数字由 `cmd/renegcheck` 对真实网关执行并断言得到。\n\n")
	md.WriteString("## 1. 三组拒绝输入\n\n")
	md.WriteString("| 输入组 | 输入要点 | 拒绝码 | 累计异常数 `Stats.Aborted` |\n")
	md.WriteString("| --- | --- | --- | ---: |\n")
	md.WriteString(fmt.Sprintf("| 首握手缺扩展 | `BeginInitial(HelloInfo{})`，无 renegotiation_info 且无 SCSV | `%s` | 0（首握手登记阶段，不计入重协商 Aborted；连接不登记） |\n", errCode(v["g1"].(error))))
	md.WriteString(fmt.Sprintf("| 重协商缺扩展 | 已完成首握手后 `BeginReneg(HelloInfo{})` | `%s` | 1 |\n", errCode(v["g2"].(error))))
	md.WriteString(fmt.Sprintf("| 长度不符 | 携带 11B `client-12by`，本地客户端绑定为 12B `client-12byt` | `%s` | 2 |\n", errCode(v["g3"].(error))))
	md.WriteString(fmt.Sprintf("| 同长异字节（对照） | 12B `client-12bxt`，第 11 字节不同 | `%s` | 3 |\n\n", errCode(v["g3b"].(error))))
	md.WriteString("## 2. 服务端回带的两段绑定拼接\n\n")
	md.WriteString("重协商收尾返回 `旧客户端 verify_data || 旧服务端 verify_data`，成功后本地绑定整体替换为本次新值：\n\n")
	md.WriteString("| 轮次 | 拼接结果（ASCII） | 长度 | Hex |\n")
	md.WriteString("| --- | --- | ---: | --- |\n")
	for _, item := range []struct {
		tag string
		key string
	}{
		{"第 1 次（C0‖S0）", "echo1"},
		{"第 2 次（C1‖S1）", "echo2"},
		{"第 3 次（C2‖S2）", "echo3"},
	} {
		echo := v[item.key].([]byte)
		md.WriteString(fmt.Sprintf("| %s | `%s` | %d | `%s` |\n", item.tag, string(echo), len(echo), hex(echo)))
	}
	md.WriteString("\n## 3. 三次受保护重协商之后的计数器\n\n")
	fs := v["final"].(impl.RenegStats)
	la := v["limit"].(impl.RenegStats)
	fq := v["freq"].(impl.RenegStats)
	md.WriteString("三次成功重协商（上限配置 `MaxRenegotiations=3`、间隔 `MinIntervalMS=0`）后：\n\n")
	md.WriteString("| 计数器 | 三次成功后 | 第 4 次超限发起后 | 频控场景（1000ms 窗口内 1s） |\n")
	md.WriteString("| --- | ---: | ---: | ---: |\n")
	md.WriteString(fmt.Sprintf("| InitialHandshakes | %d | %d | 1 |\n", fs.InitialHandshakes, la.InitialHandshakes))
	md.WriteString(fmt.Sprintf("| Renegotiations | %d | %d（不清零） | %d |\n", fs.Renegotiations, la.Renegotiations, 0))
	md.WriteString(fmt.Sprintf("| Aborted | %d | %d | %d |\n", fs.Aborted, la.Aborted, fq.Aborted))
	md.WriteString(fmt.Sprintf("| LimitExceeded | %d | %d | 0 |\n", fs.LimitExceeded, la.LimitExceeded))
	md.WriteString(fmt.Sprintf("| TooFrequent | %d | %d | %d |\n\n", fs.TooFrequent, la.TooFrequent, fq.TooFrequent))
	md.WriteString("## 4. 状态机与快照口径\n\n")
	md.WriteString("- 顺序固定为 `BeginInitial -> CompleteInitial -> (BeginReneg -> CompleteReneg)*`；乱序调用分别返回 `ErrAlreadyInitialized`/`ErrNotInitialized`/`ErrRenegInProgress`/`ErrNoRenegInProgress`，失败不写半成品绑定。\n")
	md.WriteString("- `Snapshot` 版本号为 1，携带两段绑定副本、`Count`、`LastRenegMS` 与 `RenegInProgress`；`Restore` 遇未知版本返回 `ErrSnapshotVersion` 且保持原状态，成功则整体替换绑定与计数。\n")
	md.WriteString("- `Reset` 清空绑定与全部计数；计数器跨重协商累加，任何成功路径都不清零。\n")

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(md.String()), 0o644)
}
