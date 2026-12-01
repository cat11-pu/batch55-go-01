// Command reset-ledger 驱动 ResetInjectionGuard 跑通离路注入处置账场景，
// 产出 artifacts/disposition-ledger.md 与 artifacts/guard-snapshot.json；
// restore 子命令在独立进程中读取快照并核对跨进程恢复后的连接清单。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	impl "gsb/batch55-go-net-02"
)

type manualClock struct {
	t time.Time
}

func (c *manualClock) Now() time.Time { return c.t }

func (c *manualClock) advance(d time.Duration) { c.t = c.t.Add(d) }

type eventRecord struct {
	Step    int    `json:"step"`
	RelMS   int64  `json:"rel_ms"`
	Conn    string `json:"conn"`
	Packet  string `json:"packet"`
	Seq     uint32 `json:"seq"`
	Verdict string `json:"verdict"`
	Err     string `json:"error,omitempty"`
	Note    string `json:"note,omitempty"`
}

type ledgerData struct {
	GeneratedAt string          `json:"generated_at"`
	Config      configView      `json:"config"`
	Events      []eventRecord   `json:"events"`
	AuxEvents   []eventRecord   `json:"aux_events"`
	Snapshot    impl.GuardState `json:"snapshot"`
}

type configView struct {
	ReceiveWindow   uint32 `json:"receive_window"`
	ChallengeBudget int    `json:"challenge_budget"`
	WindowMS        int    `json:"window_ms"`
	CooldownMS      int    `json:"cooldown_ms"`
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "capture":
		fs := flag.NewFlagSet("capture", flag.ExitOnError)
		outDir := fs.String("out", "artifacts", "directory for ledger and snapshot")
		_ = fs.Parse(os.Args[2:])
		if err := runCapture(*outDir); err != nil {
			fmt.Fprintf(os.Stderr, "capture failed: %v\n", err)
			os.Exit(1)
		}
	case "restore":
		fs := flag.NewFlagSet("restore", flag.ExitOnError)
		snapshotPath := fs.String("snapshot", "artifacts/guard-snapshot.json", "snapshot JSON path")
		ledgerPath := fs.String("ledger", "artifacts/disposition-ledger.md", "ledger markdown to append restore section")
		_ = fs.Parse(os.Args[2:])
		if err := runRestore(*snapshotPath, *ledgerPath); err != nil {
			fmt.Fprintf(os.Stderr, "restore failed: %v\n", err)
			os.Exit(1)
		}
	case "-h", "--help", "help":
		usage()
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: reset-ledger capture [-out artifacts] | reset-ledger restore [-snapshot artifacts/guard-snapshot.json] [-ledger artifacts/disposition-ledger.md]")
}

func runCapture(outDir string) error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	clock := &manualClock{t: time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC)}
	cfg := impl.ResetGuardConfig{
		ReceiveWindow:   4096,
		ChallengeBudget: 10,
		WindowMS:        1000,
		CooldownMS:      100,
		Now:             clock.Now,
	}
	g, err := impl.NewResetInjectionGuard(cfg)
	if err != nil {
		return err
	}

	exactKey := impl.ConnKey{Local: "10.0.0.1:443", Remote: "203.0.113.9:5555"}
	outKey := impl.ConnKey{Local: "10.0.0.1:443", Remote: "203.0.113.10:5556"}
	advanceKey := impl.ConnKey{Local: "10.0.0.1:443", Remote: "198.51.100.7:1234"}
	synKey := impl.ConnKey{Local: "10.0.0.1:443", Remote: "198.51.100.8:4444"}

	opens := []struct {
		label string
		key   impl.ConnKey
		rcv   uint32
	}{
		{"conn-exact 203.0.113.9:5555", exactKey, 1001},
		{"conn-outwin 203.0.113.10:5556", outKey, 1001},
		{"conn-advance 198.51.100.7:1234", advanceKey, 1001},
		{"conn-syn 198.51.100.8:4444", synKey, 5001},
	}
	for _, o := range opens {
		if err := g.OpenConnection(o.key, o.rcv); err != nil {
			return fmt.Errorf("open %s: %w", o.label, err)
		}
	}

	var events []eventRecord
	step := 0
	relMS := func() int64 { return clock.Now().UnixMilli() - clock.t.UnixMilli() }
	record := func(connLabel, packet string, seq uint32, verdict impl.InjectionVerdict, callErr error, note string) {
		step++
		rec := eventRecord{
			Step: step, RelMS: relMS(), Conn: connLabel, Packet: packet, Seq: seq,
			Verdict: string(verdict), Note: note,
		}
		if callErr != nil {
			rec.Err = callErr.Error()
		}
		events = append(events, rec)
	}
	rst := func(label string, key impl.ConnKey, seq uint32, note string) {
		v, err := g.InjectRST(key, seq)
		record(label, "RST", seq, v, err, note)
	}
	syn := func(label string, key impl.ConnKey, seq uint32, note string) {
		v, err := g.InjectSYN(key, seq)
		record(label, "SYN", seq, v, err, note)
	}

	rst("conn-exact 203.0.113.9:5555", exactKey, 1001, "序号精确等于 RCV.NXT=1001，立即确认关闭")
	rst("conn-outwin 203.0.113.10:5556", outKey, 1001+4096, "seq=5097 恰为开区间上界 RCV.NXT+窗口，窗口外静默丢弃")
	rst("conn-exact 203.0.113.9:5555", exactKey, 1001, "连接已 CLOSED，关闭后迟到 RST 只记账")
	syn("conn-exact 203.0.113.9:5555", exactKey, 1001, "关闭后迟到 SYN 同样按迟到处理，不产生挑战")

	if err := g.AdvanceRCVNxt(advanceKey, 5000); err != nil {
		return err
	}
	step++
	events = append(events, eventRecord{
		Step: step, RelMS: relMS(), Conn: "conn-advance 198.51.100.7:1234",
		Packet: "ADVANCE", Seq: 5000, Verdict: "advanced",
		Note: "RCV.NXT 1001 推进 +5000 -> 6001，接收窗口变为 [6001,10097)",
	})
	rst("conn-advance 198.51.100.7:1234", advanceKey, 1001, "推进前的旧期望序号 1001 已小于新 RCV.NXT，按窗口外 dropped")
	rst("conn-advance 198.51.100.7:1234", advanceKey, 6001, "新期望序号 6001 精确命中，连接关闭")

	syn("conn-syn 198.51.100.8:4444", synKey, 5100, "窗口内非期望 SYN，只回挑战应答并累加 SYNChallenges")
	syn("conn-syn 198.51.100.8:4444", synKey, 100, "seq=100 落在窗口外，直接丢弃")

	auxEvents, auxStats, auxRemaining := runBudgetCooldownDemo()

	snapshot, err := g.Snapshot()
	if err != nil {
		return err
	}
	snapshotJSON, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return err
	}
	snapshotPath := filepath.Join(outDir, "guard-snapshot.json")
	if err := os.WriteFile(snapshotPath, snapshotJSON, 0o644); err != nil {
		return err
	}

	stats := g.Stats()
	prefix203 := g.PrefixStats("203.0.113.")
	prefix198 := g.PrefixStats("198.51.100.")
	allPrefix := g.PrefixStats("")
	active := g.ActiveConnections()

	ledger := buildLedgerMarkdown(ledgerData{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Config: configView{
			ReceiveWindow: cfg.ReceiveWindow, ChallengeBudget: cfg.ChallengeBudget,
			WindowMS: cfg.WindowMS, CooldownMS: cfg.CooldownMS,
		},
		Events: events, AuxEvents: auxEvents, Snapshot: snapshot,
	}, stats, prefix203, prefix198, allPrefix, active, auxStats, auxRemaining)
	ledgerPath := filepath.Join(outDir, "disposition-ledger.md")
	if err := os.WriteFile(ledgerPath, []byte(ledger), 0o644); err != nil {
		return err
	}

	data, _ := json.MarshalIndent(ledgerData{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Config: configView{
			ReceiveWindow: cfg.ReceiveWindow, ChallengeBudget: cfg.ChallengeBudget,
			WindowMS: cfg.WindowMS, CooldownMS: cfg.CooldownMS,
		},
		Events: events, AuxEvents: auxEvents, Snapshot: snapshot,
	}, "", "  ")
	if err := os.WriteFile(filepath.Join(outDir, "ledger-events.json"), data, 0o644); err != nil {
		return err
	}

	fmt.Printf("capture complete: %s\n", ledgerPath)
	fmt.Printf("snapshot v%d: %d connections (active=%d)\n", snapshot.Version, len(snapshot.Connections), active)
	fmt.Printf("stats: %+v\n", stats)
	return nil
}

func runBudgetCooldownDemo() ([]eventRecord, impl.GuardStats, int) {
	clock := &manualClock{t: time.Unix(0, 0)}
	g, err := impl.NewResetInjectionGuard(impl.ResetGuardConfig{
		ReceiveWindow:   4096,
		ChallengeBudget: 2,
		WindowMS:        1000,
		CooldownMS:      100,
		Now:             clock.Now,
	})
	if err != nil {
		panic(err)
	}
	k := impl.ConnKey{Local: "10.0.0.1:443", Remote: "203.0.113.20:9000"}
	if err := g.OpenConnection(k, 2000); err != nil {
		panic(err)
	}
	var events []eventRecord
	step := 0
	add := func(at time.Duration, packet string, seq uint32, syn bool, note string) {
		clock.t = time.Unix(0, 0).Add(at)
		var v impl.InjectionVerdict
		var callErr error
		if syn {
			v, callErr = g.InjectSYN(k, seq)
		} else {
			v, callErr = g.InjectRST(k, seq)
		}
		step++
		rec := eventRecord{Step: step, RelMS: at.Milliseconds(), Conn: "conn-budget 203.0.113.20:9000",
			Packet: packet, Seq: seq, Verdict: string(v), Note: note}
		if callErr != nil {
			rec.Err = callErr.Error()
		}
		events = append(events, rec)
	}
	add(0, "RST", 2100, false, "每连接份额=预算2/活动1=2，首次挑战")
	add(20*time.Millisecond, "RST", 2200, false, "冷却100ms内同四元组重复，合并为一次机会")
	add(40*time.Millisecond, "SYN", 2100, true, "冷却内跨协议重复，同样合并")
	add(200*time.Millisecond, "RST", 2300, false, "冷却已过且窗口额度尚余 1，再次挑战")
	add(200*time.Millisecond, "RST", 2400, false, "同一时刻紧随的重复注入进入新冷却窗口，合并")
	add(350*time.Millisecond, "RST", 2500, false, "冷却已过但本窗口 2 份额度用尽，预算抑制")
	add(1050*time.Millisecond, "RST", 2600, false, "跨越 1000ms 预算窗口，额度重算后恢复挑战")
	return events, g.Stats(), g.ChallengeBudgetRemaining()
}

func runRestore(snapshotPath, ledgerPath string) error {
	raw, err := os.ReadFile(snapshotPath)
	if err != nil {
		return err
	}
	var state impl.GuardState
	if err := json.Unmarshal(raw, &state); err != nil {
		return err
	}
	clock := &manualClock{t: time.Date(2026, 12, 2, 1, 10, 0, 0, time.UTC)}
	g, err := impl.NewResetInjectionGuard(impl.ResetGuardConfig{
		ReceiveWindow:   4096,
		ChallengeBudget: 10,
		WindowMS:        1000,
		CooldownMS:      100,
		Now:             clock.Now,
	})
	if err != nil {
		return err
	}
	if err := g.Restore(state); err != nil {
		return err
	}

	var b strings.Builder
	fmt.Fprintf(&b, "\n---\n\n## 跨进程恢复核对（独立 restore 进程, pid=%d, %s）\n\n", os.Getpid(), time.Now().UTC().Format(time.RFC3339))
	fmt.Fprintf(&b, "从 `%s` 反序列化 `GuardState`（Version=%d）并调用 `Restore` 整体替换连接表。\n\n", snapshotPath, state.Version)
	fmt.Fprintf(&b, "恢复后 `ActiveConnections()=%d`。连接清单：\n\n", g.ActiveConnections())
	b.WriteString("| 状态 | 本地地址 | 对端地址 | RCV.NXT | LastInjectMS |\n")
	b.WriteString("| --- | --- | --- | ---: | ---: |\n")
	established, closed := 0, 0
	for _, c := range state.Connections {
		fmt.Fprintf(&b, "| %s | `%s` | `%s` | %d | %d |\n", c.State, c.Key.Local, c.Key.Remote, c.RCVNxt, c.LastInjectMS)
		if c.State == impl.StateEstablished {
			established++
		}
		if c.State == impl.StateClosed {
			closed++
		}
		if st, ok := g.State(c.Key); !ok || st != c.State {
			return fmt.Errorf("restored state mismatch for %+v: got %q ok=%v want %q", c.Key, st, ok, c.State)
		}
	}
	fmt.Fprintf(&b, "\n清单合计：已建立 %d 条，已关闭 %d 条，与快照一致。\n\n", established, closed)

	probeKey := impl.ConnKey{Local: "10.0.0.1:443", Remote: "203.0.113.10:5556"}
	verdict, err := g.InjectRST(probeKey, 1001)
	if err != nil {
		return fmt.Errorf("post-restore probe: %w", err)
	}
	fmt.Fprintf(&b, "恢复后活性探测：对已建立连接 `%s` 注入精确序号 RST(seq=1001) -> 裁决 `%s`，`ActiveConnections()=%d`（证明恢复表可继续裁决且状态可推进）。\n",
		probeKey.Remote, verdict, g.ActiveConnections())

	reportPath := filepath.Join(filepath.Dir(ledgerPath), "restored-connections.md")
	if err := os.WriteFile(reportPath, []byte(b.String()), 0o644); err != nil {
		return err
	}
	f, err := os.OpenFile(ledgerPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.WriteString(b.String()); err != nil {
		return err
	}
	fmt.Print(b.String())
	fmt.Printf("restore report written: %s\n", reportPath)
	return nil
}

func buildLedgerMarkdown(d ledgerData, stats impl.GuardStats, p203, p198, pAll impl.PrefixCounters, active int,
	auxStats impl.GuardStats, auxRemaining int) string {
	var b strings.Builder
	b.WriteString("# 离路注入处置账：ResetInjectionGuard（batch55-go-net-02）\n\n")
	fmt.Fprintf(&b, "生成时间（UTC）：%s\n\n", d.GeneratedAt)
	b.WriteString("## 1. 裁决配置\n\n")
	b.WriteString("| 参数 | 值 |\n| --- | ---: |\n")
	fmt.Fprintf(&b, "| ReceiveWindow 接收窗口 | %d |\n", d.Config.ReceiveWindow)
	fmt.Fprintf(&b, "| ChallengeBudget 每秒挑战预算 | %d |\n", d.Config.ChallengeBudget)
	fmt.Fprintf(&b, "| WindowMS 预算窗口毫秒 | %d |\n", d.Config.WindowMS)
	fmt.Fprintf(&b, "| CooldownMS 重复注入冷却毫秒 | %d |\n\n", d.Config.CooldownMS)
	b.WriteString("所有裁决在同一把互斥锁内完成；序号按 uint32 模 2^32 计算窗口距离 `seq-RCV.NXT < ReceiveWindow`。\n\n")

	b.WriteString("## 2. 处置事件账\n\n")
	b.WriteString("| # | 相对时间(ms) | 连接（对端） | 报文 | 序号 | 裁决 | 说明 |\n")
	b.WriteString("| ---: | ---: | --- | --- | ---: | --- | --- |\n")
	for _, e := range d.Events {
		fmt.Fprintf(&b, "| %d | %d | %s | %s | %d | `%s` | %s |\n", e.Step, e.RelMS, e.Conn, e.Packet, e.Seq, e.Verdict, e.Note)
	}
	b.WriteString("\n")

	b.WriteString("## 3. 三类 RST 处置核对\n\n")
	b.WriteString("| RST 类别 | 事件 | 裁决 | 计数落点 |\n| --- | --- | --- | --- |\n")
	b.WriteString("| 精确命中期望序号 | `203.0.113.9:5555` seq=1001=RCV.NXT；`198.51.100.7:1234` 推进后 seq=6001=新 RCV.NXT | `closed` | `Stats.Closed` 随连接 ESTABLISHED→CLOSED 增 2；`RSTInspected` 增 2；活动连接数相应减 1 |\n")
	b.WriteString("| 窗口外（含旧序号） | `203.0.113.10:5556` seq=5097=RCV.NXT+4096 开区间端点；推进后 `198.51.100.7:1234` seq=1001<新 RCV.NXT=6001 | `dropped` | `Stats.Dropped` 增 2；连接保持 ESTABLISHED；不消耗挑战预算 |\n")
	b.WriteString("| 关闭后迟到 | `203.0.113.9:5555` 关闭后 seq=1001 的 RST（另有同连接迟到 SYN 1 条） | `ignored` | `Stats.LateInjections` 增 2（RST 1 + SYN 1）；前缀 `203.0.113.` 的 `Late` 增 2；不改状态、不发挑战 |\n\n")

	b.WriteString("## 4. RCV.NXT 推进记录\n\n")
	b.WriteString("连接 `198.51.100.7:1234` 初始 `RCV.NXT=1001`，`AdvanceRCVNxt(key, 5000)` 后 `RCV.NXT=6001`，窗口变为半开区间 `[6001, 10097)`：\n\n")
	b.WriteString("- 旧序号 `1001` 的 RST：模窗口距离 `1001-6001 mod 2^32` 远超 4096 → 裁决 `dropped`，计入 `Dropped`。\n")
	b.WriteString("- 新序号 `6001` 的 RST：精确等于 `RCV.NXT` → 裁决 `closed`，连接进入 `CLOSED`。\n")
	b.WriteString("- 对未知或已关闭连接调用 `AdvanceRCVNxt` 返回 `ErrUnknownConnection`。\n\n")

	b.WriteString("## 5. 全局计数 `Stats()`（主场景）\n\n")
	b.WriteString("| 计数 | 值 |\n| --- | ---: |\n")
	writeStatsRows(&b, stats)
	fmt.Fprintf(&b, "\n当前 `ActiveConnections()=%d`（快照时刻仍为 ESTABLISHED 的连接）。\n\n", active)

	b.WriteString("## 6. 对端地址前缀聚合 `PrefixStats`\n\n")
	b.WriteString("| 前缀 | Injections | Challenges | Suppressed | Dropped | Late |\n| --- | ---: | ---: | ---: | ---: | ---: |\n")
	writePrefixRow(&b, "203.0.113.", p203)
	writePrefixRow(&b, "198.51.100.", p198)
	writePrefixRow(&b, `""（全量）`, pAll)
	b.WriteString("\n前缀按对端地址字符串 `HasPrefix` 聚合；`Injections` 为该前缀全部已知连接注入数，其余五桶为处置去向（closed 不设前缀桶，体现为 Injections 与各桶之差）。\n\n")

	b.WriteString("## 7. 每秒预算均分与冷却合并演练（独立裁决器，预算=2，冷却=100ms，窗口=1000ms）\n\n")
	b.WriteString("单条活动连接的每窗口份额 = `ChallengeBudget / ActiveConnections = 2/1 = 2`。事件序列：\n\n")
	b.WriteString("| # | 相对时间(ms) | 报文 | 序号 | 裁决 | 说明 |\n| ---: | ---: | --- | ---: | --- | --- |\n")
	for _, e := range d.AuxEvents {
		fmt.Fprintf(&b, "| %d | %d | %s | %d | `%s` | %s |\n", e.Step, e.RelMS, e.Packet, e.Seq, e.Verdict, e.Note)
	}
	b.WriteString("\n演练计数：\n\n")
	b.WriteString("| 计数 | 值 |\n| --- | ---: |\n")
	writeStatsRows(&b, auxStats)
	fmt.Fprintf(&b, "\n窗口重算后 `ChallengeBudgetRemaining()=%d`（新窗口已发 1 次挑战，预算 2）。\n", auxRemaining)
	b.WriteString("- 冷却内重复注入的重复部分同时计入 `Suppressed` 与 `Coalesced`，每个冷却突发只保留一次挑战机会。\n")
	b.WriteString("- 每连接每窗口用量达到份额后，后续同类注入裁决 `suppressed`（只计 Suppressed，不计 Coalesced）；跨 `WindowMS` 窗口后用量清零，不能凭累计值透支。\n\n")

	b.WriteString("## 8. Snapshot 连接清单（Version=1，供跨进程 Restore）\n\n")
	b.WriteString("`Snapshot()` 导出 `GuardState{Version:1, Connections:[...], Stats}`，已写入 `artifacts/guard-snapshot.json`。清单（按本地/对端地址排序）：\n\n")
	b.WriteString("| 状态 | 本地地址 | 对端地址 | RCV.NXT | LastInjectMS |\n| --- | --- | --- | ---: | ---: |\n")
	for _, c := range d.Snapshot.Connections {
		fmt.Fprintf(&b, "| %s | `%s` | `%s` | %d | %d |\n", c.State, c.Key.Local, c.Key.Remote, c.RCVNxt, c.LastInjectMS)
	}
	b.WriteString("\n恢复核对见文末由独立 `restore` 进程追加的章节。\n")
	return b.String()
}

func writeStatsRows(b *strings.Builder, s impl.GuardStats) {
	rows := [][2]any{
		{"Opened 打开", s.Opened},
		{"Closed 关闭", s.Closed},
		{"RSTInspected RST 检查", s.RSTInspected},
		{"SYNInspected SYN 检查", s.SYNInspected},
		{"ChallengesSent RST 挑战", s.ChallengesSent},
		{"SYNChallenges SYN 挑战", s.SYNChallenges},
		{"Suppressed 抑制", s.Suppressed},
		{"Coalesced 合并", s.Coalesced},
		{"Dropped 丢弃", s.Dropped},
		{"LateInjections 迟到", s.LateInjections},
	}
	for _, r := range rows {
		fmt.Fprintf(b, "| %s | %d |\n", r[0], r[1])
	}
}

func writePrefixRow(b *strings.Builder, prefix string, c impl.PrefixCounters) {
	fmt.Fprintf(b, "| `%s` | %d | %d | %d | %d | %d |\n", prefix, c.Injections, c.Challenges, c.Suppressed, c.Dropped, c.Late)
}
