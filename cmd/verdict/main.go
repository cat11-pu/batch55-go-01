// Command verdict 生成 batch55-go-net-01 的协商裁决摘录：
// 三组客户端报价的选择结果、一次缺哨兵拒绝记录、Explain 拒绝条目清单。
// 所有结论都来自 task.NegotiationPolicy 的真实执行，并在不一致时非零退出。
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	impl "gsb/batch55-go-net-01"
)

const (
	verTLS10 = uint16(0x0301)
	verTLS11 = uint16(0x0302)
	verTLS12 = uint16(0x0303)
	verTLS13 = uint16(0x0304)
)

var versionNames = map[uint16]string{
	verTLS10: "TLS 1.0",
	verTLS11: "TLS 1.1",
	verTLS12: "TLS 1.2",
	verTLS13: "TLS 1.3",
}

var cipherNames = map[uint16]string{
	0x1301: "TLS_AES_128_GCM_SHA256",
	0x1302: "TLS_AES_256_GCM_SHA384",
	0xc02f: "ECDHE-RSA-AES128-GCM-SHA256",
	0xc030: "ECDHE-RSA-AES256-GCM-SHA384",
	0x0033: "TLS_DHE_RSA_WITH_AES_128_CBC_SHA",
}

var failures int

func check(cond bool, format string, args ...any) {
	if !cond {
		failures++
		fmt.Printf("ASSERT-FAIL: "+format+"\n", args...)
	}
}

func hexVersion(v uint16) string {
	return fmt.Sprintf("0x%04x", v)
}

func versionLabel(v uint16) string {
	if name, ok := versionNames[v]; ok {
		return fmt.Sprintf("%s (%s)", hexVersion(v), name)
	}
	return hexVersion(v)
}

func cipherLabel(c uint16) string {
	if name, ok := cipherNames[c]; ok {
		return fmt.Sprintf("0x%04x %s", c, name)
	}
	return fmt.Sprintf("0x%04x", c)
}

func formatUint16List(values []uint16, label func(uint16) string) string {
	parts := make([]string, 0, len(values))
	for _, v := range values {
		parts = append(parts, label(v))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func buildPolicy(fallback bool) *impl.NegotiationPolicy {
	p := impl.NewNegotiationPolicy(impl.PolicyConfig{
		Versions:        []uint16{verTLS13, verTLS12},
		RequireSentinel: true,
		FallbackNoALPN:  fallback,
	})
	mustOK(p.AllowVersion(verTLS13))
	mustOK(p.AllowVersion(verTLS12))
	mustOK(p.SetCipherOrder(verTLS13, []uint16{0x1301, 0x1302}))
	mustOK(p.SetCipherOrder(verTLS12, []uint16{0xc02f, 0xc030}))
	mustOK(p.SetALPN([]string{"h2", "http/1.1"}))
	return p
}

func mustOK(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "setup failed: %v\n", err)
		os.Exit(2)
	}
}

func printHello(tag string, h impl.ClientHello) {
	fmt.Printf("  %s 客户端报价:\n", tag)
	fmt.Printf("    versions   : %s\n", formatUint16List(h.Versions, versionLabel))
	fmt.Printf("    suites     : %s\n", formatUint16List(h.Suites, cipherLabel))
	fmt.Printf("    alpn       : [%s]\n", strings.Join(h.ALPN, ", "))
	tail := "<empty>"
	if len(h.RandomTail) > 0 {
		tail = fmt.Sprintf("%d bytes: %q", len(h.RandomTail), string(h.RandomTail))
	}
	fmt.Printf("    randomTail : %s\n", tail)
}

func printSelection(sel impl.Selection) {
	alpn := sel.ALPN
	if alpn == "" {
		alpn = "(空，无 ALPN 交集且策略允许回落)"
	}
	fmt.Printf("  => 裁决: version=%s | cipher=%s | ALPN=%s\n",
		versionLabel(sel.Version), cipherLabel(sel.Cipher), alpn)
}

func main() {
	p := buildPolicy(true)

	fmt.Println("================================================================")
	fmt.Println(" batch55-go-net-01 handshake_policy_negotiator 协商裁决摘录")
	fmt.Println(" 策略表: versions={TLS1.3 0x0304, TLS1.2 0x0303}")
	fmt.Println("         cipher[TLS1.3]=[0x1301, 0x1302] (服务端优先)")
	fmt.Println("         cipher[TLS1.2]=[0xc02f, 0xc030] (服务端优先)")
	fmt.Println("         alpn=[h2, http/1.1] (服务端优先)")
	fmt.Println("         RequireSentinel=true, FallbackNoALPN=true")
	fmt.Println("================================================================")

	// 三组客户端报价。
	g1 := impl.ClientHello{
		Versions:   []uint16{verTLS12, verTLS13},
		Suites:     []uint16{0x1302, 0x1301, 0xc02f},
		ALPN:       []string{"http/1.1", "h2"},
		RandomTail: []byte("probe-g1-tail-bytes"),
	}
	g2 := impl.ClientHello{
		Versions:   []uint16{verTLS12},
		Suites:     []uint16{0xc030, 0xc02f},
		ALPN:       []string{"http/1.1"},
		RandomTail: []byte("probe-g2-tail-bytes"),
	}
	g3 := impl.ClientHello{
		Versions: []uint16{verTLS13},
		Suites:   []uint16{0x1301},
		ALPN:     []string{"spdy/3", "weird/9"},
	}

	fmt.Println("\n[1/4] 三组客户端报价的协商裁决")

	fmt.Println("\n-- 报价组 G1：TLS1.3 首选（客户端故意把 1.2 版本与高优先套件排前）--")
	printHello("G1", g1)
	sel1, err := p.Negotiate(g1)
	mustOK(err)
	printSelection(sel1)
	check(sel1 == (impl.Selection{Version: verTLS13, Cipher: 0x1301, ALPN: "h2"}),
		"G1 selection = %+v", sel1)

	fmt.Println("\n-- 报价组 G2：仅 TLS1.2 兼容报价（客户端把 0xc030 排在 0xc02f 前）--")
	printHello("G2", g2)
	sel2, err := p.Negotiate(g2)
	mustOK(err)
	printSelection(sel2)
	check(sel2 == (impl.Selection{Version: verTLS12, Cipher: 0xc02f, ALPN: "http/1.1"}),
		"G2 selection = %+v", sel2)

	fmt.Println("\n-- 报价组 G3：TLS1.3 但 ALPN 无交集（策略允许回落，ALPN 置空）--")
	printHello("G3", g3)
	sel3, err := p.Negotiate(g3)
	mustOK(err)
	printSelection(sel3)
	check(sel3 == (impl.Selection{Version: verTLS13, Cipher: 0x1301, ALPN: ""}),
		"G3 selection = %+v", sel3)

	// 一次缺哨兵的降级拒绝记录。
	fmt.Println("\n[2/4] 缺降级哨兵的拒绝记录（客户端最高 1.3，实际裁决落在 1.2）")
	downgradeHello := impl.ClientHello{
		Versions:   []uint16{verTLS13, verTLS12},
		Suites:     []uint16{0xc02f, 0xc030},
		ALPN:       []string{"h2"},
		RandomTail: []byte("random-tail-without-sentinel"),
	}
	downgradeSel := impl.Selection{Version: verTLS12, Cipher: 0xc02f, ALPN: "h2"}
	printHello("D", downgradeHello)
	fmt.Printf("  待校验 Selection: version=%s cipher=%s ALPN=%q\n",
		versionLabel(downgradeSel.Version), cipherLabel(downgradeSel.Cipher), downgradeSel.ALPN)
	rejectErr := p.CheckDowngrade(downgradeHello, downgradeSel)
	fmt.Printf("  CheckDowngrade => error = %v\n", rejectErr)
	fmt.Printf("  errors.Is(err, ErrDowngradeSentinel) = %v\n", errors.Is(rejectErr, impl.ErrDowngradeSentinel))
	check(errors.Is(rejectErr, impl.ErrDowngradeSentinel), "missing sentinel should return ErrDowngradeSentinel")

	fmt.Println("\n  对照：同一降级报价，随机数尾部携带标准哨兵 DOWNGRD\\x01 时放行:")
	withSentinel := downgradeHello
	withSentinel.RandomTail = append(make([]byte, 24), impl.DowngradeSentinel...)
	okErr := p.CheckDowngrade(withSentinel, downgradeSel)
	fmt.Printf("  sentinel tail hex = %x\n", impl.DowngradeSentinel)
	fmt.Printf("  CheckDowngrade => error = %v\n", okErr)
	check(okErr == nil, "suffixed sentinel should pass")

	// Explain 输出。
	fmt.Println("\n[3/4] Explain 输出：被拒版本与被拒套件条目清单")
	explainHello := impl.ClientHello{
		Versions: []uint16{verTLS13, verTLS11},
		Suites:   []uint16{0x1301, 0xc02f},
		ALPN:     []string{"h2"},
	}
	printHello("E", explainHello)
	reasons := p.Explain(explainHello)
	fmt.Printf("  Explain 返回 %d 条 RejectReason:\n", len(reasons))
	for i, reason := range reasons {
		fmt.Printf("    #%d Kind=%-7s Value=%-8s Detail=%s\n", i+1, reason.Kind, reason.Value, reason.Detail)
	}
	check(len(reasons) == 2, "explain len = %d", len(reasons))
	var sawVersion, sawCipher bool
	for _, reason := range reasons {
		switch reason.Kind {
		case impl.RejectKindVersion:
			sawVersion = reason.Value == "0x0302"
		case impl.RejectKindCipher:
			sawCipher = reason.Value == "0xc02f"
		}
	}
	check(sawVersion, "explain missing rejected version 0x0302")
	check(sawCipher, "explain missing rejected cipher 0xc02f")

	// 计数对账。
	fmt.Println("\n[4/4] Stats 计数（四类分离）")
	stats := p.Stats()
	fmt.Printf("  Negotiated=%d Failed=%d DowngradeRejected=%d ALPNFallback=%d\n",
		stats.Negotiated, stats.Failed, stats.DowngradeRejected, stats.ALPNFallback)
	check(stats.Negotiated == 3, "Negotiated = %d, want 3", stats.Negotiated)
	check(stats.Failed == 0, "Failed = %d, want 0 in this excerpt flow", stats.Failed)
	check(stats.DowngradeRejected == 1, "DowngradeRejected = %d, want 1", stats.DowngradeRejected)
	check(stats.ALPNFallback == 1, "ALPNFallback = %d, want 1", stats.ALPNFallback)

	fmt.Println("\n================================================================")
	if failures == 0 {
		fmt.Println(" VERDICT SELF-CHECK: ALL ASSERTIONS PASSED")
	} else {
		fmt.Printf(" VERDICT SELF-CHECK: %d ASSERTION(S) FAILED\n", failures)
		os.Exit(1)
	}
	fmt.Println("================================================================")
}
