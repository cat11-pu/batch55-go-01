package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"
)

const (
	verifyTLS13 = uint16(0x0304)
	verifyTLS12 = uint16(0x0303)
	verifyTLS11 = uint16(0x0302)
)

func newVerifyPolicy(t *testing.T, fallbackNoALPN, requireSentinel bool) *NegotiationPolicy {
	t.Helper()
	p := NewNegotiationPolicy(PolicyConfig{
		Versions:        []uint16{verifyTLS13, verifyTLS12},
		RequireSentinel: requireSentinel,
		FallbackNoALPN:  fallbackNoALPN,
	})
	mustVerifyNil(t, p.AllowVersion(verifyTLS13))
	mustVerifyNil(t, p.AllowVersion(verifyTLS12))
	mustVerifyNil(t, p.SetCipherOrder(verifyTLS13, []uint16{0x1301, 0x1302}))
	mustVerifyNil(t, p.SetCipherOrder(verifyTLS12, []uint16{0xc02f, 0xc030}))
	mustVerifyNil(t, p.SetALPN([]string{"h2", "http/1.1"}))
	return p
}

func mustVerifyNil(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestVerifyDeterministicRepeatedNegotiation(t *testing.T) {
	p := newVerifyPolicy(t, true, true)
	hello := ClientHello{
		Versions:   []uint16{verifyTLS12, verifyTLS13},
		Suites:     []uint16{0x1302, 0x1301, 0xc02f},
		ALPN:       []string{"http/1.1", "h2"},
		RandomTail: []byte("tail"),
	}
	want := Selection{Version: verifyTLS13, Cipher: 0x1301, ALPN: "h2"}
	first, err := p.Negotiate(hello)
	mustVerifyNil(t, err)
	if first != want {
		t.Fatalf("first selection = %+v, want %+v", first, want)
	}
	for i := 0; i < 200; i++ {
		got, err := p.Negotiate(hello)
		mustVerifyNil(t, err)
		if got != first {
			t.Fatalf("iteration %d selection = %+v, want %+v", i, got, first)
		}
	}

	other := newVerifyPolicy(t, true, true)
	again, err := other.Negotiate(hello)
	mustVerifyNil(t, err)
	if again != first {
		t.Fatalf("independent policy selection = %+v, want %+v", again, first)
	}
}

func TestVerifyStatsFourCategoriesAreSeparate(t *testing.T) {
	p := newVerifyPolicy(t, true, true)

	ok13 := ClientHello{Versions: []uint16{verifyTLS13}, Suites: []uint16{0x1301}, ALPN: []string{"h2"}}
	ok12 := ClientHello{Versions: []uint16{verifyTLS12}, Suites: []uint16{0xc030, 0xc02f}, ALPN: []string{"http/1.1"}}
	fallbackALPN := ClientHello{Versions: []uint16{verifyTLS13}, Suites: []uint16{0x1301}, ALPN: []string{"spdy/3"}}
	noVersion := ClientHello{Versions: []uint16{verifyTLS11}, Suites: []uint16{0x1301}}
	noCipher := ClientHello{Versions: []uint16{verifyTLS12}, Suites: []uint16{0x1301}}

	for i := 0; i < 2; i++ {
		if _, err := p.Negotiate(ok13); err != nil {
			t.Fatalf("ok13: %v", err)
		}
	}
	if _, err := p.Negotiate(ok12); err != nil {
		t.Fatalf("ok12: %v", err)
	}
	if _, err := p.Negotiate(fallbackALPN); err != nil {
		t.Fatalf("fallback alpn: %v", err)
	}
	if _, err := p.Negotiate(noVersion); !errors.Is(err, ErrNoCommonVersion) {
		t.Fatalf("noVersion err = %v", err)
	}
	if _, err := p.Negotiate(noCipher); !errors.Is(err, ErrNoCommonCipher) {
		t.Fatalf("noCipher err = %v", err)
	}

	downgradeHello := ClientHello{
		Versions:   []uint16{verifyTLS13, verifyTLS12},
		Suites:     []uint16{0xc02f, 0xc030},
		ALPN:       []string{"h2"},
		RandomTail: []byte("missing-sentinel-tail"),
	}
	downgradeSel := Selection{Version: verifyTLS12, Cipher: 0xc02f, ALPN: "h2"}
	if err := p.CheckDowngrade(downgradeHello, downgradeSel); !errors.Is(err, ErrDowngradeSentinel) {
		t.Fatalf("CheckDowngrade = %v, want ErrDowngradeSentinel", err)
	}

	stats := p.Stats()
	if stats.Negotiated != 4 {
		t.Errorf("Negotiated = %d, want 4 (two 1.3 + one 1.2 + one ALPN-fallback)", stats.Negotiated)
	}
	if stats.Failed != 2 {
		t.Errorf("Failed = %d, want 2 (version+cipher only)", stats.Failed)
	}
	if stats.ALPNFallback != 1 {
		t.Errorf("ALPNFallback = %d, want 1", stats.ALPNFallback)
	}
	if stats.DowngradeRejected != 1 {
		t.Errorf("DowngradeRejected = %d, want 1", stats.DowngradeRejected)
	}

	// A valid sentinel must not add a downgrade rejection.
	withSentinel := downgradeHello
	withSentinel.RandomTail = append([]byte("0123456789abcdef"), DowngradeSentinel...)
	if err := p.CheckDowngrade(withSentinel, downgradeSel); err != nil {
		t.Fatalf("CheckDowngrade with sentinel: %v", err)
	}
	if got := p.Stats().DowngradeRejected; got != 1 {
		t.Fatalf("DowngradeRejected after valid sentinel = %d, want 1", got)
	}

	// Reset clears counters but keeps the table usable.
	p.Reset()
	if got := p.Stats(); got != (NegotiationStats{}) {
		t.Fatalf("stats after reset = %+v", got)
	}
	if sel, err := p.Negotiate(ok13); err != nil || sel.Cipher != 0x1301 {
		t.Fatalf("policy unusable after reset: %+v %v", sel, err)
	}
}

func TestVerifySentinelRules(t *testing.T) {
	t.Run("missing sentinel on downgrade rejected", func(t *testing.T) {
		p := newVerifyPolicy(t, true, true)
		hello := ClientHello{Versions: []uint16{verifyTLS13, verifyTLS12}, RandomTail: []byte("plain")}
		err := p.CheckDowngrade(hello, Selection{Version: verifyTLS12})
		if !errors.Is(err, ErrDowngradeSentinel) {
			t.Fatalf("err = %v, want ErrDowngradeSentinel", err)
		}
		if p.Stats().DowngradeRejected != 1 {
			t.Fatalf("downgrade counter = %+v", p.Stats())
		}
	})
	t.Run("suffix sentinel accepted", func(t *testing.T) {
		p := newVerifyPolicy(t, true, true)
		tail := make([]byte, 32)
		copy(tail[24:], DowngradeSentinel)
		hello := ClientHello{Versions: []uint16{verifyTLS13, verifyTLS12}, RandomTail: tail}
		if err := p.CheckDowngrade(hello, Selection{Version: verifyTLS12}); err != nil {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("exact sentinel accepted", func(t *testing.T) {
		p := newVerifyPolicy(t, true, true)
		hello := ClientHello{Versions: []uint16{verifyTLS13}, RandomTail: append([]byte(nil), DowngradeSentinel...)}
		if err := p.CheckDowngrade(hello, Selection{Version: verifyTLS12}); err != nil {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("equal version arbitrary tail accepted", func(t *testing.T) {
		p := newVerifyPolicy(t, true, true)
		hello := ClientHello{Versions: []uint16{verifyTLS12}, RandomTail: []byte("plain-bytes")}
		if err := p.CheckDowngrade(hello, Selection{Version: verifyTLS12}); err != nil {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("zero selection rejected", func(t *testing.T) {
		p := newVerifyPolicy(t, true, true)
		err := p.CheckDowngrade(ClientHello{Versions: []uint16{verifyTLS13}}, Selection{})
		if !errors.Is(err, ErrInvalidSelection) {
			t.Fatalf("err = %v, want ErrInvalidSelection", err)
		}
	})
	t.Run("policy disables sentinel enforcement", func(t *testing.T) {
		p := newVerifyPolicy(t, true, false)
		hello := ClientHello{Versions: []uint16{verifyTLS13, verifyTLS12}, RandomTail: []byte("no-marker")}
		if err := p.CheckDowngrade(hello, Selection{Version: verifyTLS12}); err != nil {
			t.Fatalf("err = %v, want nil when RequireSentinel=false", err)
		}
		if p.Stats().DowngradeRejected != 0 {
			t.Fatalf("counter should stay zero: %+v", p.Stats())
		}
	})
}

func TestVerifyExplainShowcaseAndReadOnly(t *testing.T) {
	p := newVerifyPolicy(t, true, true)
	hello := ClientHello{
		Versions: []uint16{verifyTLS13, verifyTLS11},
		Suites:   []uint16{0x1301, 0xc02f},
		ALPN:     []string{"h2"},
	}
	beforeStats := p.Stats()
	beforeSnapshot, err := p.Snapshot()
	mustVerifyNil(t, err)

	var reasons []RejectReason
	for i := 0; i < 10; i++ {
		reasons = p.Explain(hello)
		if len(reasons) != 2 {
			t.Fatalf("run %d: len(reasons) = %d, want 2: %+v", i, len(reasons), reasons)
		}
	}

	var versionValues, cipherValues []string
	for _, reason := range reasons {
		switch reason.Kind {
		case RejectKindVersion:
			versionValues = append(versionValues, reason.Value)
			if reason.Detail == "" {
				t.Fatalf("reject reason missing detail: %+v", reason)
			}
		case RejectKindCipher:
			cipherValues = append(cipherValues, reason.Value)
		case RejectKindALPN:
			t.Fatalf("unexpected alpn reject for offered h2: %+v", reason)
		default:
			t.Fatalf("unknown kind %q", reason.Kind)
		}
	}
	if !reflect.DeepEqual(versionValues, []string{"0x0302"}) {
		t.Fatalf("rejected versions = %v", versionValues)
	}
	if !reflect.DeepEqual(cipherValues, []string{"0xc02f"}) {
		t.Fatalf("rejected ciphers = %v, want [0xc02f] scoped to TLS1.3 table", cipherValues)
	}

	if after := p.Stats(); after != beforeStats {
		t.Fatalf("Explain mutated stats: before=%+v after=%+v", beforeStats, after)
	}
	afterSnapshot, err := p.Snapshot()
	mustVerifyNil(t, err)
	if !reflect.DeepEqual(beforeSnapshot, afterSnapshot) {
		t.Fatalf("Explain mutated policy table:\nbefore=%+v\nafter=%+v", beforeSnapshot, afterSnapshot)
	}
}

func TestVerifyConcurrentNegotiationCounts(t *testing.T) {
	p := newVerifyPolicy(t, true, true)
	hellos := []ClientHello{
		{Versions: []uint16{verifyTLS12, verifyTLS13}, Suites: []uint16{0x1302, 0x1301}, ALPN: []string{"http/1.1", "h2"}},
		{Versions: []uint16{verifyTLS12}, Suites: []uint16{0xc030, 0xc02f}, ALPN: []string{"http/1.1"}},
		{Versions: []uint16{verifyTLS13}, Suites: []uint16{0x1301}, ALPN: []string{"spdy/3"}},
		{Versions: []uint16{verifyTLS11}, Suites: []uint16{0x1301}},
		{Versions: []uint16{verifyTLS12}, Suites: []uint16{0x1301}},
	}

	const workers = 16
	const iterations = 200
	var wg sync.WaitGroup
	var tallyMu sync.Mutex
	var ok, failed, fallback int

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			localOK, localFailed, localFallback := 0, 0, 0
			for i := 0; i < iterations; i++ {
				hello := hellos[(worker+i)%len(hellos)]
				sel, err := p.Negotiate(hello)
				switch {
				case err == nil:
					localOK++
					if hello.ALPN[0] == "spdy/3" && sel.ALPN != "" {
						t.Errorf("fallback hello selected ALPN %q", sel.ALPN)
					}
					if hello.Versions[0] == verifyTLS12 && len(hello.Versions) == 1 && sel.Version != verifyTLS12 {
						t.Errorf("tls12 hello selected version %#x", sel.Version)
					}
					if hello.ALPN[0] == "spdy/3" {
						localFallback++
						if sel.ALPN != "" {
							t.Errorf("expected empty ALPN on fallback, got %q", sel.ALPN)
						}
					}
				case errors.Is(err, ErrNoCommonVersion), errors.Is(err, ErrNoCommonCipher):
					localFailed++
				default:
					t.Errorf("unexpected negotiate error: %v", err)
				}
				_ = p.Stats()
				_ = p.Explain(hello)
			}
			tallyMu.Lock()
			ok += localOK
			failed += localFailed
			fallback += localFallback
			tallyMu.Unlock()
		}(w)
	}
	wg.Wait()

	stats := p.Stats()
	if stats.Negotiated != ok {
		t.Errorf("Negotiated stats=%d tally=%d", stats.Negotiated, ok)
	}
	if stats.Failed != failed {
		t.Errorf("Failed stats=%d tally=%d", stats.Failed, failed)
	}
	if stats.ALPNFallback != fallback {
		t.Errorf("ALPNFallback stats=%d tally=%d", stats.ALPNFallback, fallback)
	}
	totalCalls := workers * iterations
	if stats.Negotiated+stats.Failed != totalCalls {
		t.Errorf("total counted = %d, want %d", stats.Negotiated+stats.Failed, totalCalls)
	}
}

func TestVerifyConcurrentUpdatesSnapshotsAndRestores(t *testing.T) {
	p := newVerifyPolicy(t, true, true)
	goodSnapshot, err := p.Snapshot()
	mustVerifyNil(t, err)
	badSnapshot := goodSnapshot
	badSnapshot.Version = 99

	hellos := []ClientHello{
		{Versions: []uint16{verifyTLS13}, Suites: []uint16{0x1301}, ALPN: []string{"h2"}},
		{Versions: []uint16{verifyTLS12}, Suites: []uint16{0xc02f}, ALPN: []string{"http/1.1"}},
		{Versions: []uint16{verifyTLS11}},
	}

	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				hello := hellos[(worker+i)%len(hellos)]
				_, _ = p.Negotiate(hello)
				_ = p.Explain(hello)
				if _, err := p.Snapshot(); err != nil {
					t.Errorf("snapshot: %v", err)
					return
				}
				switch i % 4 {
				case 0:
					if err := p.Restore(goodSnapshot); err != nil {
						t.Errorf("restore good: %v", err)
					}
				case 1:
					if err := p.Restore(badSnapshot); !errors.Is(err, ErrSnapshotVersion) {
						t.Errorf("restore bad = %v, want ErrSnapshotVersion", err)
					}
				}
			}
		}(w)
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			switch i % 5 {
			case 0:
				_ = p.AllowVersion(0x0301)
			case 1:
				_ = p.SetCipherOrder(0x0301, []uint16{0x0033})
			case 2:
				_ = p.SetALPN([]string{"h2", "http/1.1"})
			case 3:
				_ = p.SetALPN([]string{"h2", "h2"})
			case 4:
				_ = p.AllowVersion(verifyTLS13)
			}
			_ = p.Stats()
			p.Reset()
		}
	}()

	wg.Wait()

	// After the storm the base table (or a valid restored snapshot) must still serve.
	sel, err := p.Negotiate(ClientHello{
		Versions: []uint16{verifyTLS13}, Suites: []uint16{0x1301}, ALPN: []string{"h2"},
	})
	if err != nil {
		t.Fatalf("policy unusable after concurrency storm: %v", err)
	}
	if sel != (Selection{Version: verifyTLS13, Cipher: 0x1301, ALPN: "h2"}) {
		t.Fatalf("final selection = %+v", sel)
	}
	if err := p.Restore(badSnapshot); !errors.Is(err, ErrSnapshotVersion) {
		t.Fatalf("final bad restore = %v", err)
	}
}

func TestVerifyRestoreFailureIsAtomic(t *testing.T) {
	p := newVerifyPolicy(t, true, true)
	good, err := p.Snapshot()
	mustVerifyNil(t, err)

	// Mutate the live table after the snapshot.
	mustVerifyNil(t, p.AllowVersion(0x0301))
	mustVerifyNil(t, p.SetCipherOrder(0x0301, []uint16{0x0033}))
	mustVerifyNil(t, p.SetALPN([]string{"h2"}))
	p.Reset()

	bad := good
	bad.Version = 99
	if err := p.Restore(bad); !errors.Is(err, ErrSnapshotVersion) {
		t.Fatalf("bad restore = %v, want ErrSnapshotVersion", err)
	}

	tbl := p.currentTable()
	if _, ok := tbl.versions[0x0301]; !ok {
		t.Fatal("failed restore rolled back the newly allowed version")
	}
	if !reflect.DeepEqual(tbl.alpn, []string{"h2"}) {
		t.Fatalf("failed restore changed ALPN table: %q", tbl.alpn)
	}
	if got := p.Stats(); got != (NegotiationStats{}) {
		t.Fatalf("failed restore touched stats: %+v", got)
	}
	if _, err := p.Negotiate(ClientHello{
		Versions: []uint16{0x0301}, Suites: []uint16{0x0033}, ALPN: []string{"h2"},
	}); err != nil {
		t.Fatalf("mutated table unusable after failed restore: %v", err)
	}

	// Restoring the known-good snapshot replaces the whole table and counts.
	good.Stats = NegotiationStats{Negotiated: 7, Failed: 2}
	mustVerifyNil(t, p.Restore(good))
	tbl = p.currentTable()
	if _, ok := tbl.versions[0x0301]; ok {
		t.Fatal("restore did not replace version table")
	}
	if !reflect.DeepEqual(tbl.alpn, []string{"h2", "http/1.1"}) {
		t.Fatalf("restore did not replace ALPN table: %q", tbl.alpn)
	}
	if got := p.Stats(); got.Negotiated != 7 || got.Failed != 2 {
		t.Fatalf("restore did not restore stats: %+v", got)
	}
	sel, err := p.Negotiate(ClientHello{
		Versions: []uint16{verifyTLS13}, Suites: []uint16{0x1301}, ALPN: []string{"http/1.1", "h2"},
	})
	mustVerifyNil(t, err)
	if sel.ALPN != "h2" || sel.Cipher != 0x1301 || sel.Version != verifyTLS13 {
		t.Fatalf("post-restore selection = %+v", sel)
	}
}

func TestVerifyUpdateCopiesInputsAndReplacesWholeTable(t *testing.T) {
	p := newVerifyPolicy(t, true, true)

	suites := []uint16{0x1301, 0x1302}
	mustVerifyNil(t, p.SetCipherOrder(verifyTLS13, suites))
	suites[0] = 0xffff
	sel, err := p.Negotiate(ClientHello{Versions: []uint16{verifyTLS13}, Suites: []uint16{0x1301, 0x1302}, ALPN: []string{"h2"}})
	mustVerifyNil(t, err)
	if sel.Cipher != 0x1301 {
		t.Fatalf("caller slice alias leaked into policy: cipher = %#x", sel.Cipher)
	}

	// Second write replaces rather than merges the version table.
	mustVerifyNil(t, p.SetCipherOrder(verifyTLS13, []uint16{0x1302}))
	sel, err = p.Negotiate(ClientHello{Versions: []uint16{verifyTLS13}, Suites: []uint16{0x1301, 0x1302}, ALPN: []string{"h2"}})
	mustVerifyNil(t, err)
	if sel.Cipher != 0x1302 {
		t.Fatalf("whole replacement failed: cipher = %#x, want 0x1302", sel.Cipher)
	}

	// Snapshot must be an independent deep copy.
	state, err := p.Snapshot()
	mustVerifyNil(t, err)
	state.Ciphers[verifyTLS13][0] = 0x1234
	state.ALPN[0] = "tampered"
	state.Versions = append(state.Versions, 0x0301)
	reasons := p.Explain(ClientHello{Versions: []uint16{verifyTLS13}, Suites: []uint16{0x1302}, ALPN: []string{"h2"}})
	if len(reasons) != 0 {
		t.Fatalf("tampered snapshot leaked into policy: %+v", reasons)
	}
}

// TestVerifyVerdictArtifactScenarios pins the three excerpt groups and the
// missing-sentinel rejection record to real negotiated output.
func TestVerifyVerdictArtifactScenarios(t *testing.T) {
	p := newVerifyPolicy(t, true, true)

	g1 := ClientHello{
		Versions:   []uint16{verifyTLS12, verifyTLS13},
		Suites:     []uint16{0x1302, 0x1301, 0xc02f},
		ALPN:       []string{"http/1.1", "h2"},
		RandomTail: []byte("probe-g1"),
	}
	sel1, err := p.Negotiate(g1)
	mustVerifyNil(t, err)
	if want := (Selection{Version: verifyTLS13, Cipher: 0x1301, ALPN: "h2"}); sel1 != want {
		t.Fatalf("G1 = %+v, want %+v", sel1, want)
	}

	g2 := ClientHello{
		Versions:   []uint16{verifyTLS12},
		Suites:     []uint16{0xc030, 0xc02f},
		ALPN:       []string{"http/1.1"},
		RandomTail: []byte("probe-g2"),
	}
	sel2, err := p.Negotiate(g2)
	mustVerifyNil(t, err)
	if want := (Selection{Version: verifyTLS12, Cipher: 0xc02f, ALPN: "http/1.1"}); sel2 != want {
		t.Fatalf("G2 = %+v, want %+v", sel2, want)
	}

	g3 := ClientHello{
		Versions: []uint16{verifyTLS13},
		Suites:   []uint16{0x1301},
		ALPN:     []string{"spdy/3", "weird/9"},
	}
	sel3, err := p.Negotiate(g3)
	mustVerifyNil(t, err)
	if want := (Selection{Version: verifyTLS13, Cipher: 0x1301, ALPN: ""}); sel3 != want {
		t.Fatalf("G3 = %+v, want %+v", sel3, want)
	}

	downgradeHello := ClientHello{
		Versions:   []uint16{verifyTLS13, verifyTLS12},
		Suites:     []uint16{0xc02f, 0xc030},
		ALPN:       []string{"h2"},
		RandomTail: []byte("tail-without-downgrade-sentinel"),
	}
	downgradeSel := Selection{Version: verifyTLS12, Cipher: 0xc02f, ALPN: "h2"}
	if err := p.CheckDowngrade(downgradeHello, downgradeSel); !errors.Is(err, ErrDowngradeSentinel) {
		t.Fatalf("sentinel record err = %v", err)
	}

	explainHello := ClientHello{
		Versions: []uint16{verifyTLS13, verifyTLS11},
		Suites:   []uint16{0x1301, 0xc02f},
		ALPN:     []string{"h2"},
	}
	reasons := p.Explain(explainHello)
	if len(reasons) != 2 {
		t.Fatalf("explain len = %d: %+v", len(reasons), reasons)
	}

	stats := p.Stats()
	if stats.Negotiated != 3 || stats.Failed != 0 || stats.ALPNFallback != 1 || stats.DowngradeRejected != 1 {
		t.Fatalf("artifact stats = %+v", stats)
	}
}
