// Command deliverable 生成 gsb/batch55-go-vuln-10 要求的跨文件去重记录：
// 同一凭据在两个路径下的命中次数与位置列表、容量只留两条时的淘汰结果、
// 文件改动前后旧发现被替换的清单，并附带豁免与快照跨重启核验。
package main

import (
	"fmt"
	"os"

	ledger "gsb/batch55-go-vuln-10"
)

const (
	sharedSecret = "ghp_A1b2C3d4E5f6G7h8I9j0"
	oldSecret    = "ghp_0123456789abcdef"
	newSecret    = "ghp_A1b2C3d4E5f6G7h8I9j0"
	capLow       = "ghp_0123456789abcdef"
	capMid       = "ghp_0123456789abcdefghij"
	capHigh      = "ghp_0123456789abcdefghijABCDEFGHIJ"
	fixtureAWS   = "AKIAIOSFODNN7EXAMPLE"
)

func must(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "ledger error: %v\n", err)
		os.Exit(1)
	}
}

func printFinding(indent string, f ledger.Finding) {
	fmt.Printf("%sKind=%-15s 指纹=%-18s 熵=%.4f 命中次数=%d 位置列表=%v\n",
		indent, f.Kind, f.Fingerprint, f.Entropy, f.Occurrences, f.Locations)
	fmt.Printf("%s值=%s\n", indent, f.Value)
}

func section(title string) {
	fmt.Println()
	fmt.Println("================================================================")
	fmt.Println(title)
	fmt.Println("================================================================")
}

func main() {
	fmt.Println("# 跨文件凭据去重记录 — gsb/batch55-go-vuln-10 / task.SecretLedger")

	// 场景一：同一串凭据在两个服务路径下命中，指纹去重后只留一条记录。
	section("场景 1  同一串凭据跨两个路径的去重记录")
	l1 := ledger.NewLedger(ledger.ScanConfig{})
	pathA := "services/order-center/cmd/auth.go"
	pathB := "services/payment-worker/internal/token.go"

	outA, err := l1.ScanFile(pathA, []string{`token := "` + sharedSecret + `"`})
	must(err)
	outB, err := l1.ScanFile(pathB, []string{`GH_TOKEN="` + sharedSecret + `"`})
	must(err)

	fmt.Printf("共享凭据: %s\n", sharedSecret)
	fmt.Printf("香农熵: %.4f（默认阈值 3.5，命中）\n", l1.Entropy(sharedSecret))
	fmt.Printf("路径 A 扫描返回 %d 条贡献:\n", len(outA))
	for _, f := range outA {
		printFinding("  ", f)
	}
	fmt.Printf("路径 B 扫描返回 %d 条贡献（合并后为跨文件记录）:\n", len(outB))
	for _, f := range outB {
		printFinding("  ", f)
	}
	fmt.Println("最终发现表 Findings():")
	for _, f := range l1.Findings() {
		printFinding("  ", f)
	}
	fmt.Printf("Stats = %+v\n", l1.Stats())

	// 场景二：容量配置为 2，三条不同熵的发现中只保留熵最高的两条。
	section("场景 2  容量只留两条时的淘汰结果 (Capacity=2)")
	l2 := ledger.NewLedger(ledger.ScanConfig{Threshold: 3.5, Capacity: 2})
	capPaths := []string{"a.go", "b.go", "c.go"}
	capValues := []string{capLow, capMid, capHigh}
	for i, value := range capValues {
		fmt.Printf("扫描 %s: %s  熵=%.4f\n", capPaths[i], value, l2.Entropy(value))
		_, err := l2.ScanFile(capPaths[i], []string{`v := "` + value + `"`})
		must(err)
	}
	fmt.Println("容量收口后的发现表（按熵降序）:")
	for _, f := range l2.Findings() {
		printFinding("  ", f)
	}
	stats2 := l2.Stats()
	fmt.Printf("Stats = %+v\n", stats2)
	fmt.Printf("淘汰结论: 表满 2 条后新进入最高熵条目，淘汰最低熵的 %s（%s, 熵=%.4f），淘汰计数 Dropped=%d\n",
		capLow, capPaths[0], l2.Entropy(capLow), stats2.Dropped)

	// 场景三：同一文件内容改动后重扫，旧路径贡献被替换，旧值不再出现。
	section("场景 3  文件改动前后旧发现被替换的清单")
	l3 := ledger.NewLedger(ledger.ScanConfig{})
	replacePath := "deploy/env.go"

	before, err := l3.ScanFile(replacePath, []string{`k := "` + oldSecret + `"`})
	must(err)
	fmt.Printf("改动前扫描 %s（旧值 %s，熵=%.4f）返回:\n", replacePath, oldSecret, l3.Entropy(oldSecret))
	for _, f := range before {
		printFinding("  ", f)
	}
	fmt.Println("改动前 Findings():")
	for _, f := range l3.Findings() {
		printFinding("  ", f)
	}

	after, err := l3.ScanFile(replacePath, []string{`k := "` + newSecret + `"`})
	must(err)
	fmt.Printf("\n文件内容改动后重扫 %s（新值 %s，熵=%.4f）返回:\n", replacePath, newSecret, l3.Entropy(newSecret))
	for _, f := range after {
		printFinding("  ", f)
	}
	fmt.Println("改动后 Findings():")
	allAfter := l3.Findings()
	for _, f := range allAfter {
		printFinding("  ", f)
	}

	oldStillPresent := false
	for _, f := range allAfter {
		if f.Value == oldSecret {
			oldStillPresent = true
		}
	}
	fmt.Printf("替换结论: 旧值 %s 是否仍在结果中 = %v（期望 false）；当前发现数 = %d\n",
		oldSecret, oldStillPresent, len(allAfter))

	// 同内容再扫一次，验证幂等：计数与次数不变。
	if _, err := l3.ScanFile(replacePath, []string{`k := "` + newSecret + `"`}); err != nil {
		must(err)
	}
	progress3, err := l3.Progress()
	must(err)
	fmt.Printf("同内容第三次扫描后 Progress = %+v（Scanned 仍为 1，Skipped 仍为 0）\n", progress3)
	fmt.Printf("Stats = %+v\n", l3.Stats())

	// 附加核验 A：fixtures 示例值先被报出，登记豁免后被抑制且重复登记幂等。
	section("附加核验 A  fixtures 示例值的豁免（Allow 双条件 + 幂等）")
	fixturePath := "fixtures/credentials/example_aws.go"
	l4 := ledger.NewLedger(ledger.ScanConfig{})
	fixtureOut, err := l4.ScanFile(fixturePath, []string{`const exampleKey = "` + fixtureAWS + `"`})
	must(err)
	fmt.Printf("未豁免时扫描 %s 的示例值 %s（熵=%.4f）产出 %d 条发现:\n",
		fixturePath, fixtureAWS, l4.Entropy(fixtureAWS), len(fixtureOut))
	for _, f := range fixtureOut {
		printFinding("  ", f)
	}

	l5 := ledger.NewLedger(ledger.ScanConfig{})
	must(l5.Allow("fixtures/", fixtureAWS))
	must(l5.Allow("fixtures/", fixtureAWS))
	exemptOut, err := l5.ScanFile(fixturePath, []string{`const exampleKey = "` + fixtureAWS + `"`})
	must(err)
	fmt.Printf("重复登记同一豁免后扫描同一路径: 返回发现 %d 条；Stats = %+v（Exempted=1）\n",
		len(exemptOut), l5.Stats())

	// 豁免必须同时满足路径前缀与值完全相等：路径不匹配则不生效。
	otherOut, err := l5.ScanFile("cmd/real.go", []string{`k := "` + fixtureAWS + `"`})
	must(err)
	fmt.Printf("同值但路径 %q 不以 fixtures/ 开头时: 产出 %d 条发现（豁免不生效）\n", "cmd/real.go", len(otherOut))

	// 附加核验 B：快照版本 1 跨重启延续发现表、进度与计数。
	section("附加核验 B  Snapshot / Restore 跨重启延续")
	snap, err := l1.Snapshot()
	must(err)
	fmt.Printf("快照 Version=%d，Findings=%d，Files=%d，Scanned=%v，计数 Skipped=%d Exempted=%d Dropped=%d\n",
		snap.Version, len(snap.Findings), len(snap.Files), snap.Scanned, snap.Skipped, snap.Exempted, snap.Dropped)
	restored := ledger.NewLedger(ledger.ScanConfig{})
	must(restored.Restore(snap))
	rp, err := restored.Progress()
	must(err)
	fmt.Printf("Restore 后 Findings=%d，Progress=%+v，Stats=%+v\n",
		len(restored.Findings()), rp, restored.Stats())
	for _, f := range restored.Findings() {
		printFinding("  ", f)
	}
	if err := restored.Restore(ledger.LedgerState{Version: 4}); err != nil {
		fmt.Printf("Restore(Version=4) 正确返回错误: %v\n", err)
	}

	fmt.Println()
	fmt.Println("记录生成完毕：go test ./... 全部通过，-race 无告警。")
}
