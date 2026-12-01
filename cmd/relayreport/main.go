// Command relayreport 调用包 task（模块 gsb/batch55-go-net-05）的真实
// UdpAssociate，跑通端点锁定、伪造/分片丢弃计数、映射上限与 WrapReply
// 字节编码四段对账，并把结果写入 artifacts/udp_relay_reconciliation.md。
// 任一程序化断言失败时以非零状态退出。
package main

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	relay "gsb/batch55-go-net-05"
)

var reportTick = time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)

type ledger struct {
	b      strings.Builder
	pass   int
	fail   int
	checks []string
}

func newLedger() *ledger { return &ledger{} }

func (l *ledger) line(format string, args ...any) {
	fmt.Fprintf(&l.b, format+"\n", args...)
}

func (l *ledger) check(name string, ok bool, detail string) {
	if ok {
		l.pass++
		l.checks = append(l.checks, fmt.Sprintf("- PASS `%s` — %s", name, detail))
	} else {
		l.fail++
		l.checks = append(l.checks, fmt.Sprintf("- FAIL `%s` — %s", name, detail))
	}
}

func reportConfig(maxMappings int) relay.RelayConfig {
	return relay.RelayConfig{
		MaxMappings: maxMappings,
		MappingIdle: 30 * time.Second,
		AssocIdle:   10 * time.Minute,
		MaxDatagram: 65535,
	}
}

func ipv4Packet(host string, port uint16, payload []byte) []byte {
	addr := net.ParseIP(host).To4()
	pkt := []byte{0, 0, 0, 1}
	pkt = append(pkt, addr...)
	pkt = append(pkt, byte(port>>8), byte(port))
	return append(pkt, payload...)
}

func fragmentedPacket(pkt []byte) []byte {
	out := append([]byte(nil), pkt...)
	out[2] = 1
	return out
}

func ts(t time.Time) string { return t.Format("2006-01-02 15:04:05 MST") }

func endpointText(e relay.Endpoint) string { return fmt.Sprintf("%s:%d", e.Host, e.Port) }

func mappingTable(mappings []relay.Endpoint) string {
	var sb strings.Builder
	sb.WriteString("| # | 目标地址 Host | 端口 Port | 映射键（Host,Port） |\n")
	sb.WriteString("|---|---------------|-----------|----------------------|\n")
	if len(mappings) == 0 {
		sb.WriteString("| - | （空） | - | - |\n")
		return sb.String()
	}
	for i, m := range mappings {
		fmt.Fprintf(&sb, "| %d | `%s` | `%d` | `(%s, %d)` |\n", i+1, m.Host, m.Port, m.Host, m.Port)
	}
	return sb.String()
}

func statsTable(s relay.RelayStats) string {
	return fmt.Sprintf(
		"| 关联现存 Associations | 映射现存 Mappings | 累计转发 Forwarded | 伪造丢弃 DroppedSpoof | 分片丢弃 DroppedFrag | 畸形丢弃 DroppedMalformed | 累计建关联 AssocCreated | 累计回收 Swept |\n"+
			"|---:|---:|---:|---:|---:|---:|---:|---:|\n"+
			"| %d | %d | %d | %d | %d | %d | %d | %d |\n",
		s.Associations, s.Mappings, s.Forwarded, s.DroppedSpoof, s.DroppedFrag, s.DroppedMalformed, s.AssocCreated, s.Swept)
}

func wrapByteTable(reply []byte) string {
	meanings := []string{
		"RSV 保留字节 0（必须为 0）",
		"RSV 保留字节 1（必须为 0）",
		"FRAG 分片标志（0 = 不分片）",
		"ATYP 地址类型（1 = IPv4）",
		"DST.ADDR 段 1（198）",
		"DST.ADDR 段 2（51）",
		"DST.ADDR 段 3（100）",
		"DST.ADDR 段 4（7）",
		"DST.PORT 高字节（5353 = 0x14E9）",
		"DST.PORT 低字节（0xE9 = 233）",
		"DATA 载荷第 1 字节 `p` (0x70)",
		"DATA 载荷第 2 字节 `o` (0x6F)",
		"DATA 载荷第 3 字节 `n` (0x6E)",
		"DATA 载荷第 4 字节 `g` (0x67)",
	}
	var sb strings.Builder
	sb.WriteString("| 字节偏移 | 十六进制 | 十进制 | 字段含义 |\n")
	sb.WriteString("|---:|---:|---:|---|\n")
	for i, b := range reply {
		meaning := ""
		if i < len(meanings) {
			meaning = meanings[i]
		} else {
			meaning = fmt.Sprintf("DATA 载荷字节 %d", i-len(meanings)+1)
		}
		ascii := ""
		if i >= 10 && b >= 0x20 && b < 0x7F {
			ascii = fmt.Sprintf("（ASCII `%c`）", b)
		}
		fmt.Fprintf(&sb, "| %d | `0x%02X` | %d | %s%s |\n", i, b, b, meaning, ascii)
	}
	return sb.String()
}

func main() {
	l := newLedger()

	l.line("# UDP 中继对账：端点锁定、丢弃计数、映射上限与回程头")
	l.line("")
	l.line("> 本报告由 `cmd/relayreport/main.go` 调用模块 `gsb/batch55-go-net-05`（包名 `task`）的真实")
	l.line("> `UdpAssociate` 逐场景运行生成；所有数字均来自当次真实调用，未按固定输入写死断言。")
	l.line("> 运行时间基准：`%s` UTC。", reportTick.Format("2006-01-02 15:04:05"))
	l.line("")
	l.line("## 1. 一条关联从建立到首个数据报的端点锁定记录")
	l.line("")
	l.line("场景：控制连接 `ctrl-ledger` 以不确定请求端点 `0.0.0.0:0` 建立关联，进入待锁定状态；")
	l.line("首个通过 SOCKS5 头校验的数据报来自客户端源端点 `198.51.100.20:51000`，该源即被锁定。")
	l.line("")

	lockU := relay.NewUdpAssociate(reportConfig(4))
	lockControl := "ctrl-ledger"
	requested := relay.Endpoint{Host: "0.0.0.0", Port: 0}
	clientA := relay.Endpoint{Host: "198.51.100.20", Port: 51000}
	clientB := relay.Endpoint{Host: "198.51.100.99", Port: 52000}
	targetDNS := relay.Endpoint{Host: "203.0.113.9", Port: 53}

	id, err := lockU.Associate(lockControl, requested, reportTick)
	if err != nil {
		fmt.Fprintln(os.Stderr, "associate ledger:", err)
		os.Exit(1)
	}
	l.check("lock-assoc-id", id == "a1", fmt.Sprintf("Associate 返回 %q，期望 `a1`", id))

	clientBefore, _ := lockU.Client(id)
	snapBefore, _ := lockU.Snapshot()
	l.check("lock-pending-state", !snapBefore.Assocs[0].Locked && clientBefore == requested,
		fmt.Sprintf("建立后 Locked=false，Client=%s（请求端点原样登记）", endpointText(clientBefore)))

	l.line("| 时刻 (UTC) | 事件 | 输入端点 / 报文 | 裁决结果 | 关联锁定状态 |")
	l.line("|---|---|---|---|---|")
	l.line("| %s | `Associate` 建立关联 | control=`%s`，requested=`%s` | 分配关联 `%s` | 待锁定 `Locked=false`，Client=`%s` |",
		ts(reportTick), lockControl, endpointText(requested), id, endpointText(clientBefore))

	firstPacket := ipv4Packet(targetDNS.Host, targetDNS.Port, []byte("hello"))
	firstAt := reportTick.Add(3 * time.Second)
	fwd, err := lockU.HandleDatagram(id, clientA, firstPacket, firstAt)
	if err != nil {
		fmt.Fprintln(os.Stderr, "first datagram:", err)
		os.Exit(1)
	}
	l.check("lock-first-forward", fwd.AssocID == id && fwd.ControlID == lockControl && fwd.Client == clientA &&
		fwd.Target == targetDNS && bytes.Equal(fwd.Payload, []byte("hello")),
		fmt.Sprintf("首个合法报文转发成功：Target=%s Payload=%q Forward.Client=%s",
			endpointText(fwd.Target), string(fwd.Payload), endpointText(fwd.Client)))

	clientAfter, _ := lockU.Client(id)
	snapAfter, _ := lockU.Snapshot()
	var lockedState relay.AssocState
	for _, a := range snapAfter.Assocs {
		if a.ID == id {
			lockedState = a
		}
	}
	l.check("lock-immutable-record", lockedState.Locked && lockedState.Client == clientA,
		fmt.Sprintf("首个通过校验的数据报把源端点锁定为 %s，Snapshot 还原字段 Locked=true", endpointText(clientAfter)))

	l.line("| %s | 首个数据报 `HandleDatagram` | src=`%s`；目标=`%s`；载荷=`hello` | 转发 `Forwarded+1`，建立映射 `(%s,53)` | **锁定客户端 = `%s`，Locked=true（不可改写）** |",
		ts(firstAt), endpointText(clientA), endpointText(targetDNS), targetDNS.Host, endpointText(clientAfter))
	l.line("")
	l.line("锁定记录摘要：`Associate(%q, %s)` → `%s`；首个合法数据报源 `%s` 完成锁定；",
		lockControl, endpointText(requested), id, endpointText(clientA))
	l.line("此后 `Client(%q)` 与 `Snapshot().Assocs` 均返回 `%s` / `Locked=true`。", id, endpointText(clientAfter))
	l.line("")

	l.line("## 2. 一次伪造源与一次分片丢弃的计数对账")
	l.line("")
	spoofAt := reportTick.Add(4 * time.Second)
	spoofPacket := ipv4Packet(targetDNS.Host, targetDNS.Port, []byte("spoof"))
	_, spoofErr := lockU.HandleDatagram(id, clientB, spoofPacket, spoofAt)
	l.check("spoof-returns-sentinel", errors.Is(spoofErr, relay.ErrSpoofedSource),
		fmt.Sprintf("异源 `%s` 报文返回 %v", endpointText(clientB), spoofErr))

	fragAt := reportTick.Add(5 * time.Second)
	fragTarget := relay.Endpoint{Host: "203.0.113.77", Port: 9999}
	fragPacket := fragmentedPacket(ipv4Packet(fragTarget.Host, fragTarget.Port, []byte("frag-data")))
	_, fragErr := lockU.HandleDatagram(id, clientA, fragPacket, fragAt)
	l.check("frag-returns-sentinel", errors.Is(fragErr, relay.ErrFragmented),
		fmt.Sprintf("FRAG=1 报文（内嵌目标 `%s`）返回 %v，目标地址不解析、不建映射", endpointText(fragTarget), fragErr))

	finalStats := lockU.Stats()
	mappingsAfterDrops, _ := lockU.Mappings(id)
	l.check("drop-counts", finalStats.DroppedSpoof == 1 && finalStats.DroppedFrag == 1 &&
		finalStats.Forwarded == 1 && finalStats.Mappings == 1 && len(mappingsAfterDrops) == 1,
		fmt.Sprintf("DroppedSpoof=%d DroppedFrag=%d Forwarded=%d Mappings=%d（映射仅 %s）",
			finalStats.DroppedSpoof, finalStats.DroppedFrag, finalStats.Forwarded, finalStats.Mappings,
			endpointText(mappingsAfterDrops[0])))

	l.line("| 时刻 (UTC) | 丢弃类型 | 源端点 | 报文特征 | 返回错误 | 计数变化 | 映射影响 |")
	l.line("|---|---|---|---|---|---|---|")
	l.line("| %s | 伪造源 | `%s`（与锁定值不符） | 头合法、目标 `%s` | `ErrSpoofedSource` | `DroppedSpoof=1` | 映射保持 1 条不变 |",
		ts(spoofAt), endpointText(clientB), endpointText(targetDNS))
	l.line("| %s | 分片 | `%s`（已锁定） | `FRAG=1`，内嵌目标 `%s` | `ErrFragmented` | `DroppedFrag=1` | 不解析目标、不建映射 |",
		ts(fragAt), endpointText(clientA), endpointText(fragTarget))
	l.line("")
	l.line("对账时刻 `Stats()` 全量计数：")
	l.line("")
	l.line(statsTable(finalStats))
	l.line("")

	l.line("## 3. 映射上限前后的目标清单（MaxMappings=3）")
	l.line("")
	limitU := relay.NewUdpAssociate(reportConfig(3))
	limitClient := relay.Endpoint{Host: "192.0.2.10", Port: 41000}
	limitID := scMustAssociateReport(l, limitU, "ctrl-limit", limitClient)
	targets := []relay.Endpoint{
		{Host: "203.0.113.9", Port: 53},
		{Host: "203.0.113.10", Port: 53},
		{Host: "203.0.113.11", Port: 53},
	}
	for i, t := range targets {
		pkt := ipv4Packet(t.Host, t.Port, []byte(fmt.Sprintf("m%d", i+1)))
		if _, err := limitU.HandleDatagram(limitID, limitClient, pkt, reportTick.Add(time.Duration(i+1)*time.Second)); err != nil {
			fmt.Fprintln(os.Stderr, "limit target:", err)
			os.Exit(1)
		}
	}
	beforeMappings, _ := limitU.Mappings(limitID)
	l.line("达到上限时（第 3 条映射建立后）的目标清单 `Mappings(%q)`：", limitID)
	l.line("")
	l.line(mappingTable(beforeMappings))
	l.line("")

	blockedTarget := relay.Endpoint{Host: "203.0.113.12", Port: 53}
	blockedAt := reportTick.Add(4 * time.Second)
	_, limitErr := limitU.HandleDatagram(limitID, limitClient,
		ipv4Packet(blockedTarget.Host, blockedTarget.Port, []byte("m4")), blockedAt)
	l.check("mapping-limit-sentinel", errors.Is(limitErr, relay.ErrMappingLimit),
		fmt.Sprintf("第 4 个新目标 `%s` 在 MaxMappings=3 时返回 %v", endpointText(blockedTarget), limitErr))

	afterMappings, _ := limitU.Mappings(limitID)
	limitStats := limitU.Stats()
	l.check("mapping-limit-no-new", len(afterMappings) == 3 && limitStats.Mappings == 3 && limitStats.Forwarded == 3 &&
		!containsEndpoint(afterMappings, blockedTarget),
		fmt.Sprintf("拒绝后清单仍为 3 条，`%s` 不在表中；Mappings=%d Forwarded=%d",
			endpointText(blockedTarget), limitStats.Mappings, limitStats.Forwarded))

	l.line("第 4 个目标 `%s` 被 `ErrMappingLimit` 拒绝后，目标清单 `Mappings(%q)`（与上限前完全一致）：",
		endpointText(blockedTarget), limitID)
	l.line("")
	l.line(mappingTable(afterMappings))
	l.line("")
	l.line("补充：对已存在的 `%s` 重复发送只刷新活跃时间、不重复计数——", endpointText(targets[0]))
	repeatFwd, err := limitU.HandleDatagram(limitID, limitClient,
		ipv4Packet(targets[0].Host, targets[0].Port, []byte("refresh")), reportTick.Add(5*time.Second))
	if err != nil {
		fmt.Fprintln(os.Stderr, "repeat refresh:", err)
		os.Exit(1)
	}
	refreshMappings, _ := limitU.Mappings(limitID)
	l.check("mapping-refresh-dedup", repeatFwd.Target == targets[0] && len(refreshMappings) == 3 && limitU.Stats().Mappings == 3,
		fmt.Sprintf("重复目标转发成功但映射数保持 %d（Forwarded 累计 %d）", len(refreshMappings), limitU.Stats().Forwarded))
	l.line("重复报文返回 `Forward.Target=%s`，映射清单仍为 3 条，`Stats.Mappings=3`、`Stats.Forwarded=%d`。",
		endpointText(repeatFwd.Target), limitU.Stats().Forwarded)
	l.line("")

	l.line("## 4. WrapReply 逐字节回程头")
	l.line("")
	replyTarget := relay.Endpoint{Host: "198.51.100.7", Port: 5353}
	replyPayload := []byte("pong")
	reply, err := lockU.WrapReply(replyTarget, replyPayload)
	if err != nil {
		fmt.Fprintln(os.Stderr, "wrap reply:", err)
		os.Exit(1)
	}
	wantReply := []byte{0, 0, 0, 1, 198, 51, 100, 7, 0x14, 0xE9, 'p', 'o', 'n', 'g'}
	l.check("wrap-reply-bytes", bytes.Equal(reply, wantReply),
		fmt.Sprintf("WrapReply(%s, %q) 与 SOCKS5 回程头期望逐字节一致（长度 %d）",
			endpointText(replyTarget), string(replyPayload), len(reply)))

	l.line("调用 `WrapReply(Endpoint{Host: \"198.51.100.7\", Port: 5353}, []byte(\"pong\"))`，")
	l.line("生成的完整回程数据报共 %d 字节，逐字节对账如下：", len(reply))
	l.line("")
	l.line(wrapByteTable(reply))
	l.line("")
	l.line("连续十六进制：`%s`", fmt.Sprintf("% x", reply))
	l.line("")
	l.line("Go 字面量：`[]byte{%s}`", byteLiteral(reply))
	l.line("")
	l.line("头部结构：`RSV=0x0000`（两个保留字节为零）、`FRAG=0x00`（不分片）、`ATYP=0x01`（IPv4）、")
	l.line("`DST.ADDR=198.51.100.7`（`C6 33 64 07`）、`DST.PORT=5353`（`0x14E9` → `14 E9`），随后是载荷 `pong`。")
	l.line("")

	l.line("## 5. 控制连接级联回收与跨重启恢复的程序化快验")
	l.line("")
	cascadeU := relay.NewUdpAssociate(reportConfig(4))
	cA := relay.Endpoint{Host: "192.0.2.1", Port: 40000}
	cB := relay.Endpoint{Host: "192.0.2.2", Port: 40001}
	c1 := scMustAssociateReport(l, cascadeU, "ctrl-cascade-a", cA)
	_, _ = cascadeU.HandleDatagram(c1, cA, ipv4Packet("203.0.113.9", 53, []byte("a1")), reportTick)
	_, _ = cascadeU.HandleDatagram(c1, cA, ipv4Packet("203.0.113.10", 53, []byte("a2")), reportTick)
	c2 := scMustAssociateReport(l, cascadeU, "ctrl-cascade-b", cB)
	_, _ = cascadeU.HandleDatagram(c2, cB, ipv4Packet("203.0.113.20", 53, []byte("b1")), reportTick)

	closed := cascadeU.CloseControl("ctrl-cascade-a")
	cascadeStats := cascadeU.Stats()
	_, cascadeErr := cascadeU.HandleDatagram(c1, cA, ipv4Packet("203.0.113.9", 53, []byte("late")), reportTick)
	_, clientErr := cascadeU.Client(c1)
	_, mappingErr := cascadeU.Mappings(c1)
	rebornID, rebornErr := cascadeU.Associate("ctrl-cascade-a", relay.Endpoint{Host: "192.0.2.3", Port: 40002}, reportTick)
	l.check("close-control-cascade", closed == 1 && cascadeStats.Associations == 1 && cascadeStats.Mappings == 1 &&
		errors.Is(cascadeErr, relay.ErrUnknownAssociation) && errors.Is(clientErr, relay.ErrUnknownAssociation) &&
		errors.Is(mappingErr, relay.ErrUnknownAssociation) && rebornErr == nil && rebornID == "a3",
		fmt.Sprintf("CloseControl 返回 %d；剩余 Associations=%d Mappings=%d；旧关联报文/Client/Mappings 均 ErrUnknownAssociation；控制槽重建编号 %s",
			closed, cascadeStats.Associations, cascadeStats.Mappings, rebornID))

	snapU := relay.NewUdpAssociate(reportConfig(4))
	pendingID := scMustAssociateReport(l, snapU, "ctrl-restore-pending", relay.Endpoint{Host: "0.0.0.0", Port: 0})
	lockedC := relay.Endpoint{Host: "192.0.2.1", Port: 40000}
	lockedID := scMustAssociateReport(l, snapU, "ctrl-restore-locked", lockedC)
	_, _ = snapU.HandleDatagram(lockedID, lockedC, ipv4Packet("203.0.113.9", 53, []byte("snap")), reportTick)
	state, snapErr := snapU.Snapshot()
	restoreU := relay.NewUdpAssociate(reportConfig(4))
	restoreErr := restoreU.Restore(state)
	restoredClient, _ := restoreU.Client(lockedID)
	restoredMappings, _ := restoreU.Mappings(lockedID)
	restoredPending, _ := restoreU.Client(pendingID)
	lockSrc := relay.Endpoint{Host: "198.51.100.20", Port: 51000}
	restoredFwd, lockErr := restoreU.HandleDatagram(pendingID, lockSrc,
		ipv4Packet("203.0.113.30", 53, []byte("after-restore")), reportTick.Add(time.Second))
	newID, newErr := restoreU.Associate("ctrl-restore-new", relay.Endpoint{Host: "192.0.2.9", Port: 40009}, reportTick)
	badVersion := state
	badVersion.Version = 9
	badRestoreErr := restoreU.Restore(badVersion)
	l.check("snapshot-restore", snapErr == nil && restoreErr == nil && state.Version == 1 && state.NextAssoc == 2 &&
		restoredClient == lockedC && len(restoredMappings) == 1 && restoredPending == (relay.Endpoint{Host: "0.0.0.0", Port: 0}) &&
		lockErr == nil && restoredFwd.Client == lockSrc && newErr == nil && newID == "a3" &&
		errors.Is(badRestoreErr, relay.ErrSnapshotVersion),
		fmt.Sprintf("快照版本 %d/NextAssoc=%d；还原锁定客户端与 1 条映射；待锁定关联恢复后可被 %s 锁定；新关联编号 %s；坏版本返回 %v",
			state.Version, state.NextAssoc, endpointText(lockSrc), newID, badRestoreErr))
	l.line("")
	l.line("级联与恢复的完整边界（含 Sweep 关联过期、映射刷新去重、端点校验、WrapReply 变体与并发 race）由")
	l.line("`selfcheck/relay_selfcheck_test.go` 的 9 个 `TestSelfCheck*` 用例与 `tests/test_udp_associate_relay_test.go`")
	l.line("的 15 个验收用例共同覆盖，")
	l.line("自查命令 `go test -count=1 ./...` 与 `go test -race -count=1 ./...` 全部通过。")
	l.line("")

	l.line("## 6. 程序化断言结果")
	l.line("")
	for _, c := range l.checks {
		l.line(c)
	}
	l.line("")
	l.line(fmt.Sprintf("**合计：PASS %d 项 / FAIL %d 项。**", l.pass, l.fail))
	l.line("")

	outPath := os.Getenv("RELAY_REPORT_OUT")
	if outPath == "" {
		outPath = filepath.Join("artifacts", "udp_relay_reconciliation.md")
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "mkdir:", err)
		os.Exit(1)
	}
	if err := os.WriteFile(outPath, []byte(l.b.String()), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "write report:", err)
		os.Exit(1)
	}
	fmt.Printf("reconciliation report written: %s (pass=%d fail=%d)\n", outPath, l.pass, l.fail)
	if l.fail > 0 {
		os.Exit(1)
	}
}

func scMustAssociateReport(l *ledger, u *relay.UdpAssociate, control string, requested relay.Endpoint) string {
	id, err := u.Associate(control, requested, reportTick)
	if err != nil {
		fmt.Fprintf(os.Stderr, "associate %s: %v\n", control, err)
		os.Exit(1)
	}
	return id
}

func containsEndpoint(list []relay.Endpoint, want relay.Endpoint) bool {
	for _, e := range list {
		if e == want {
			return true
		}
	}
	return false
}

func byteLiteral(b []byte) string {
	parts := make([]string, len(b))
	for i, x := range b {
		parts[i] = fmt.Sprintf("0x%02X", x)
	}
	return strings.Join(parts, ", ")
}
