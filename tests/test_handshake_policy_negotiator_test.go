package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-net-01"
)

const (
	ver13 = uint16(0x0304)
	ver12 = uint16(0x0303)
)

func newPolicy(t *testing.T, fallback bool) *impl.NegotiationPolicy {
	t.Helper()
	p := impl.NewNegotiationPolicy(impl.PolicyConfig{
		Versions:        []uint16{ver13, ver12},
		RequireSentinel: true,
		FallbackNoALPN:  fallback,
	})
	if err := p.AllowVersion(ver13); err != nil {
		t.Fatalf("allow 1.3: %v", err)
	}
	if err := p.AllowVersion(ver12); err != nil {
		t.Fatalf("allow 1.2: %v", err)
	}
	if err := p.SetCipherOrder(ver13, []uint16{0x1301, 0x1302}); err != nil {
		t.Fatalf("cipher order 1.3: %v", err)
	}
	if err := p.SetCipherOrder(ver12, []uint16{0xc02f, 0xc030}); err != nil {
		t.Fatalf("cipher order 1.2: %v", err)
	}
	if err := p.SetALPN([]string{"h2", "http/1.1"}); err != nil {
		t.Fatalf("set alpn: %v", err)
	}
	return p
}

func TestNegotiatePicksHighestCommonVersion(t *testing.T) {
	p := newPolicy(t, true)
	sel, err := p.Negotiate(impl.ClientHello{
		Versions: []uint16{ver12, ver13},
		Suites:   []uint16{0x1301},
		ALPN:     []string{"h2"},
	})
	if err != nil {
		t.Fatalf("negotiate: %v", err)
	}
	if sel.Version != ver13 || sel.Cipher != 0x1301 || sel.ALPN != "h2" {
		t.Fatalf("selection = %+v", sel)
	}
	if stats := p.Stats(); stats.Negotiated != 1 || stats.Failed != 0 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestNegotiateRejectsDisjointVersions(t *testing.T) {
	p := newPolicy(t, true)
	sel, err := p.Negotiate(impl.ClientHello{
		Versions: []uint16{0x0302},
		Suites:   []uint16{0x1301},
	})
	if !errors.Is(err, impl.ErrNoCommonVersion) {
		t.Fatalf("negotiate = %v, want ErrNoCommonVersion", err)
	}
	if sel != (impl.Selection{}) {
		t.Fatalf("selection = %+v, want zero", sel)
	}
	if stats := p.Stats(); stats.Failed != 1 || stats.Negotiated != 0 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestNegotiateRejectsUnknownCipherForVersion(t *testing.T) {
	p := newPolicy(t, true)
	_, err := p.Negotiate(impl.ClientHello{
		Versions: []uint16{ver12},
		Suites:   []uint16{0x1301},
		ALPN:     []string{"h2"},
	})
	if !errors.Is(err, impl.ErrNoCommonCipher) {
		t.Fatalf("negotiate = %v, want ErrNoCommonCipher", err)
	}
}

func TestALPNServerPreferenceWins(t *testing.T) {
	p := newPolicy(t, true)
	sel, err := p.Negotiate(impl.ClientHello{
		Versions: []uint16{ver13},
		Suites:   []uint16{0x1301},
		ALPN:     []string{"http/1.1", "h2"},
	})
	if err != nil {
		t.Fatalf("negotiate: %v", err)
	}
	if sel.ALPN != "h2" {
		t.Fatalf("alpn = %q, want h2", sel.ALPN)
	}
}

func TestALPNNoIntersectionWithoutFallback(t *testing.T) {
	p := newPolicy(t, false)
	_, err := p.Negotiate(impl.ClientHello{
		Versions: []uint16{ver13},
		Suites:   []uint16{0x1301},
		ALPN:     []string{"spdy/3"},
	})
	if !errors.Is(err, impl.ErrALPNNotNegotiated) {
		t.Fatalf("negotiate = %v, want ErrALPNNotNegotiated", err)
	}
}

func TestSetCipherOrderRejectsUnknownVersion(t *testing.T) {
	p := newPolicy(t, true)
	if err := p.SetCipherOrder(0x0301, []uint16{0x1301}); !errors.Is(err, impl.ErrUnknownVersion) {
		t.Fatalf("set cipher order = %v, want ErrUnknownVersion", err)
	}
}

func TestSetALPNRejectsDuplicate(t *testing.T) {
	p := newPolicy(t, true)
	if err := p.SetALPN([]string{"h2", "h2"}); !errors.Is(err, impl.ErrDuplicateALPN) {
		t.Fatalf("set alpn = %v, want ErrDuplicateALPN", err)
	}
	sel, err := p.Negotiate(impl.ClientHello{
		Versions: []uint16{ver13},
		Suites:   []uint16{0x1301},
		ALPN:     []string{"h2"},
	})
	if err != nil || sel.ALPN != "h2" {
		t.Fatalf("negotiate = %+v, %v", sel, err)
	}
}

func TestCheckDowngradeAtEqualVersion(t *testing.T) {
	p := newPolicy(t, true)
	hello := impl.ClientHello{Versions: []uint16{ver12}, RandomTail: []byte("plain-bytes")}
	if err := p.CheckDowngrade(hello, impl.Selection{Version: ver12}); err != nil {
		t.Fatalf("check downgrade: %v", err)
	}
}

func TestExplainReportsRejectedItems(t *testing.T) {
	p := newPolicy(t, true)
	reasons := p.Explain(impl.ClientHello{
		Versions: []uint16{ver13, 0x0302},
		Suites:   []uint16{0x1301, 0xc02f},
		ALPN:     []string{"h2"},
	})
	if len(reasons) != 2 {
		t.Fatalf("reasons = %+v, want 2", reasons)
	}
	var sawVersion, sawCipher bool
	for _, r := range reasons {
		switch r.Kind {
		case "version":
			sawVersion = true
		case "cipher":
			sawCipher = true
		}
	}
	if !sawVersion || !sawCipher {
		t.Fatalf("reasons = %+v, want version and cipher", reasons)
	}
	if stats := p.Stats(); stats.Negotiated != 0 || stats.Failed != 0 {
		t.Fatalf("explain mutated stats: %+v", stats)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	p := newPolicy(t, true)
	first, err := p.Negotiate(impl.ClientHello{
		Versions: []uint16{ver13},
		Suites:   []uint16{0x1301},
		ALPN:     []string{"h2"},
	})
	if err != nil {
		t.Fatalf("first negotiate: %v", err)
	}
	state, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	p.Reset()
	if stats := p.Stats(); stats.Negotiated != 0 {
		t.Fatalf("reset stats = %+v", stats)
	}
	if err := p.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	second, err := p.Negotiate(impl.ClientHello{
		Versions: []uint16{ver13},
		Suites:   []uint16{0x1301},
		ALPN:     []string{"h2"},
	})
	if err != nil {
		t.Fatalf("second negotiate: %v", err)
	}
	if first != second {
		t.Fatalf("selection changed: %+v vs %+v", first, second)
	}
	if stats := p.Stats(); stats.Negotiated != 2 {
		t.Fatalf("stats after restore = %+v, want 2", stats)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	p := newPolicy(t, true)
	state, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	state.Version = 99
	if err := p.Restore(state); !errors.Is(err, impl.ErrSnapshotVersion) {
		t.Fatalf("restore = %v, want ErrSnapshotVersion", err)
	}
	if _, err := p.Negotiate(impl.ClientHello{
		Versions: []uint16{ver13},
		Suites:   []uint16{0x1301},
		ALPN:     []string{"h2"},
	}); err != nil {
		t.Fatalf("policy unusable after rejected restore: %v", err)
	}
}

func TestStatsCountsAndReset(t *testing.T) {
	p := newPolicy(t, true)
	hello := impl.ClientHello{Versions: []uint16{ver13}, Suites: []uint16{0x1301}, ALPN: []string{"h2"}}
	if _, err := p.Negotiate(hello); err != nil {
		t.Fatalf("first negotiate: %v", err)
	}
	if _, err := p.Negotiate(hello); err != nil {
		t.Fatalf("second negotiate: %v", err)
	}
	if _, err := p.Negotiate(impl.ClientHello{Versions: []uint16{0x0302}, Suites: []uint16{0x1301}}); !errors.Is(err, impl.ErrNoCommonVersion) {
		t.Fatalf("third negotiate = %v, want ErrNoCommonVersion", err)
	}
	stats := p.Stats()
	if stats.Negotiated != 2 || stats.Failed != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	p.Reset()
	if stats := p.Stats(); stats.Negotiated != 0 || stats.Failed != 0 {
		t.Fatalf("reset stats = %+v", stats)
	}
}

func TestAllowVersionEnablesNewVersion(t *testing.T) {
	p := impl.NewNegotiationPolicy(impl.PolicyConfig{
		Versions:        []uint16{ver12},
		RequireSentinel: true,
		FallbackNoALPN:  true,
	})
	if err := p.AllowVersion(ver13); err != nil {
		t.Fatalf("allow: %v", err)
	}
	if err := p.SetCipherOrder(ver13, []uint16{0x1301}); err != nil {
		t.Fatalf("cipher order: %v", err)
	}
	if err := p.SetALPN([]string{"h2"}); err != nil {
		t.Fatalf("alpn: %v", err)
	}
	sel, err := p.Negotiate(impl.ClientHello{
		Versions: []uint16{ver13},
		Suites:   []uint16{0x1301},
		ALPN:     []string{"h2"},
	})
	if err != nil {
		t.Fatalf("negotiate: %v", err)
	}
	if sel.Version != ver13 {
		t.Fatalf("version = 0x%04x, want 0x0304", sel.Version)
	}
}

func TestAllowVersionRange(t *testing.T) {
	p := impl.NewNegotiationPolicy(impl.PolicyConfig{Versions: []uint16{ver12}})
	if err := p.AllowVersion(0x0200); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("allow 0x0200 = %v, want ErrInvalidVersion", err)
	}
	if err := p.AllowVersion(0x0305); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("allow 0x0305 = %v, want ErrInvalidVersion", err)
	}
	if err := p.AllowVersion(ver12); err != nil {
		t.Fatalf("duplicate allow should be idempotent: %v", err)
	}
}

func TestNegotiateRejectsEmptySuites(t *testing.T) {
	p := newPolicy(t, true)
	_, err := p.Negotiate(impl.ClientHello{
		Versions: []uint16{ver13},
		ALPN:     []string{"h2"},
	})
	if !errors.Is(err, impl.ErrNoCommonCipher) {
		t.Fatalf("negotiate = %v, want ErrNoCommonCipher", err)
	}
}
