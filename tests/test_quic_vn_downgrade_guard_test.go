package task

import (
	"encoding/binary"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	impl "gsb/batch55-go-net-14"
)

const vnPeer = "10.0.0.1"

func baseConfig() impl.VNConfig {
	return impl.VNConfig{
		CurrentVersion:    1,
		VersionLowerBound: 1,
		LocalPriority:     []uint32{2, 3},
	}
}

func vnPacket(dcid string, versions []uint32) []byte {
	scid := strings.Repeat("s", 32)
	packet := []byte{0xc0, 0, 0, 0, 0, byte(len(dcid))}
	packet = append(packet, dcid...)
	packet = append(packet, byte(len(scid)))
	packet = append(packet, scid...)
	for _, v := range versions {
		var raw [4]byte
		binary.BigEndian.PutUint32(raw[:], v)
		packet = append(packet, raw[:]...)
	}
	return packet
}

func openedGuard(t *testing.T, cfg impl.VNConfig) *impl.VersionNegotiationGuard {
	t.Helper()
	g := impl.NewVersionNegotiationGuard(cfg)
	if err := g.OpenConnection(vnPeer, "c0", []uint32{1, 2, 3}); err != nil {
		t.Fatalf("open connection: %v", err)
	}
	return g
}

func TestOpenConnectionRecordsLedger(t *testing.T) {
	g := openedGuard(t, baseConfig())
	if got := g.CurrentVersion(); got != 1 {
		t.Fatalf("current version = %d, want 1", got)
	}
	if got := g.TargetCID(); got != "c0" {
		t.Fatalf("target cid = %q, want c0", got)
	}
	if got := g.Proposed(); !reflect.DeepEqual(got, []uint32{1, 2, 3}) {
		t.Fatalf("proposed = %v, want [1 2 3]", got)
	}
	if g.Authenticated() || g.Switched() {
		t.Fatalf("fresh ledger authenticated=%v switched=%v", g.Authenticated(), g.Switched())
	}
	if got := g.Stats().Adjudications; got != 0 {
		t.Fatalf("adjudications = %d, want 0", got)
	}
}

func TestOpenConnectionRejectsBadInput(t *testing.T) {
	bad := []struct {
		name string
		cfg  impl.VNConfig
		peer string
		cid  string
		set  []uint32
	}{
		{"empty peer", baseConfig(), "", "c0", []uint32{1, 2}},
		{"empty cid", baseConfig(), vnPeer, "", []uint32{1, 2}},
		{"empty proposal", baseConfig(), vnPeer, "c0", nil},
		{"zero version", baseConfig(), vnPeer, "c0", []uint32{0, 2}},
		{"duplicate version", baseConfig(), vnPeer, "c0", []uint32{2, 2}},
		{"zero current", impl.VNConfig{VersionLowerBound: 1, LocalPriority: []uint32{1}}, vnPeer, "c0", []uint32{1}},
		{"empty priority", impl.VNConfig{CurrentVersion: 1, VersionLowerBound: 1}, vnPeer, "c0", []uint32{1}},
		{"duplicate priority", impl.VNConfig{CurrentVersion: 1, VersionLowerBound: 1, LocalPriority: []uint32{2, 2}}, vnPeer, "c0", []uint32{1}},
	}
	for _, tc := range bad {
		g := impl.NewVersionNegotiationGuard(tc.cfg)
		if err := g.OpenConnection(tc.peer, tc.cid, tc.set); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("%s: want ErrInvalidInput, got %v", tc.name, err)
		}
	}
}

func TestOpenConnectionTwiceRejected(t *testing.T) {
	g := openedGuard(t, baseConfig())
	err := g.OpenConnection("10.0.0.9", "c9", []uint32{3})
	if !errors.Is(err, impl.ErrAlreadyOpen) {
		t.Fatalf("want ErrAlreadyOpen, got %v", err)
	}
	if got := g.TargetCID(); got != "c0" {
		t.Fatalf("target cid changed to %q", got)
	}
	if got := g.Proposed(); !reflect.DeepEqual(got, []uint32{1, 2, 3}) {
		t.Fatalf("proposal changed to %v", got)
	}
}

func TestNegotiationRequiresSession(t *testing.T) {
	g := impl.NewVersionNegotiationGuard(baseConfig())
	if _, err := g.OnVersionNegotiation(vnPeer, vnPacket("c0", []uint32{2})); !errors.Is(err, impl.ErrNoSession) {
		t.Fatalf("negotiation want ErrNoSession, got %v", err)
	}
	if err := g.MarkAuthenticated(); !errors.Is(err, impl.ErrNoSession) {
		t.Fatalf("authenticate want ErrNoSession, got %v", err)
	}
}

func TestNegotiationSelectsByPriority(t *testing.T) {
	g := openedGuard(t, baseConfig())
	report, err := g.OnVersionNegotiation(vnPeer, vnPacket("c0", []uint32{3, 2}))
	if err != nil {
		t.Fatalf("negotiation: %v", err)
	}
	if report.Verdict != impl.VerdictAccepted || report.Selected != 2 {
		t.Fatalf("report = %+v, want accepted 2", report)
	}
	if report.CurrentVersion != 2 || g.CurrentVersion() != 2 {
		t.Fatalf("current version = %d/%d, want 2", report.CurrentVersion, g.CurrentVersion())
	}
	if report.Candidates != 2 {
		t.Fatalf("candidates = %d, want 2", report.Candidates)
	}
}

func TestNegotiationPrefersPriorityOverListOrder(t *testing.T) {
	cfg := baseConfig()
	cfg.LocalPriority = []uint32{3, 2}
	g := openedGuard(t, cfg)
	report, err := g.OnVersionNegotiation(vnPeer, vnPacket("c0", []uint32{2, 3}))
	if err != nil {
		t.Fatalf("negotiation: %v", err)
	}
	if report.Verdict != impl.VerdictAccepted || report.Selected != 3 {
		t.Fatalf("report = %+v, want accepted 3", report)
	}
}

func TestNegotiationIgnoresUnusableCandidates(t *testing.T) {
	cfg := baseConfig()
	cfg.LocalPriority = []uint32{3, 2, 4}
	cfg.DisabledVersions = []uint32{3}
	g := openedGuard(t, cfg)
	report, err := g.OnVersionNegotiation(vnPeer, vnPacket("c0", []uint32{9, 3, 2}))
	if err != nil {
		t.Fatalf("negotiation: %v", err)
	}
	if report.Verdict != impl.VerdictAccepted || report.Selected != 2 {
		t.Fatalf("report = %+v, want accepted 2", report)
	}
	if report.Candidates != 1 {
		t.Fatalf("candidates = %d, want 1", report.Candidates)
	}
}

func TestNegotiationHonorsLowerBound(t *testing.T) {
	cfg := baseConfig()
	cfg.VersionLowerBound = 2
	cfg.LocalPriority = []uint32{1, 3}
	g := openedGuard(t, cfg)
	report, err := g.OnVersionNegotiation(vnPeer, vnPacket("c0", []uint32{1, 3}))
	if err != nil {
		t.Fatalf("negotiation: %v", err)
	}
	if report.Selected != 3 || report.Candidates != 1 {
		t.Fatalf("report = %+v, want selected 3 with 1 candidate", report)
	}
}

func TestNegotiationDeduplicatesCandidates(t *testing.T) {
	cfg := baseConfig()
	cfg.LocalPriority = []uint32{3, 2}
	g := openedGuard(t, cfg)
	report, err := g.OnVersionNegotiation(vnPeer, vnPacket("c0", []uint32{2, 2, 3, 3}))
	if err != nil {
		t.Fatalf("negotiation: %v", err)
	}
	if report.Selected != 3 || report.Candidates != 2 {
		t.Fatalf("report = %+v, want selected 3 with 2 candidates", report)
	}
}

func TestNegotiationRejectsOtherPeer(t *testing.T) {
	g := openedGuard(t, baseConfig())
	report, err := g.OnVersionNegotiation("10.0.0.9", vnPacket("c0", []uint32{2}))
	if err != nil {
		t.Fatalf("negotiation: %v", err)
	}
	if report.Verdict != impl.VerdictWrongPeer {
		t.Fatalf("verdict = %q, want wrong_peer", report.Verdict)
	}
	if g.CurrentVersion() != 1 || g.Switched() {
		t.Fatalf("state changed: version=%d switched=%v", g.CurrentVersion(), g.Switched())
	}
}

func TestMarkAuthenticatedIdempotent(t *testing.T) {
	g := openedGuard(t, baseConfig())
	if err := g.MarkAuthenticated(); err != nil {
		t.Fatalf("first authenticate: %v", err)
	}
	if err := g.MarkAuthenticated(); err != nil {
		t.Fatalf("second authenticate: %v", err)
	}
	if !g.Authenticated() {
		t.Fatalf("authenticated flag not set")
	}
	if got := g.Stats().Adjudications; got != 0 {
		t.Fatalf("adjudications = %d, want 0", got)
	}
}

func TestAllowedVersionsFilters(t *testing.T) {
	cfg := baseConfig()
	cfg.VersionLowerBound = 2
	cfg.LocalPriority = []uint32{2, 4, 3}
	cfg.DisabledVersions = []uint32{3}
	g := impl.NewVersionNegotiationGuard(cfg)
	if err := g.OpenConnection(vnPeer, "c0", []uint32{4, 1, 2, 3}); err != nil {
		t.Fatalf("open connection: %v", err)
	}
	if got := g.AllowedVersions(); !reflect.DeepEqual(got, []uint32{2, 4}) {
		t.Fatalf("allowed = %v, want [2 4]", got)
	}
}

func TestConcurrentNegotiationSwitchesOnce(t *testing.T) {
	g := openedGuard(t, baseConfig())
	packet := vnPacket("c0", []uint32{2})
	var wg sync.WaitGroup
	var mu sync.Mutex
	accepted := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			report, err := g.OnVersionNegotiation(vnPeer, packet)
			if err == nil && report.Verdict == impl.VerdictAccepted {
				mu.Lock()
				accepted++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if accepted != 1 {
		t.Fatalf("accepted reports = %d, want 1", accepted)
	}
	stats := g.Stats()
	if stats.Switches != 1 {
		t.Fatalf("switches = %d, want 1", stats.Switches)
	}
	if g.CurrentVersion() != 2 {
		t.Fatalf("current version = %d, want 2", g.CurrentVersion())
	}
}

func TestSnapshotRestorePreservesLedger(t *testing.T) {
	g := openedGuard(t, baseConfig())
	if _, err := g.OnVersionNegotiation(vnPeer, vnPacket("c0", []uint32{2})); err != nil {
		t.Fatalf("negotiation: %v", err)
	}
	snap, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewVersionNegotiationGuard(baseConfig())
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored.CurrentVersion() != 2 || !restored.Switched() {
		t.Fatalf("restored version=%d switched=%v", restored.CurrentVersion(), restored.Switched())
	}
	if got := restored.Proposed(); !reflect.DeepEqual(got, []uint32{1, 2, 3}) {
		t.Fatalf("restored proposed = %v", got)
	}
	if got := restored.Stats().Switches; got != 1 {
		t.Fatalf("restored switches = %d, want 1", got)
	}

	auth := openedGuard(t, baseConfig())
	if err := auth.MarkAuthenticated(); err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	authSnap, err := auth.Snapshot()
	if err != nil {
		t.Fatalf("auth snapshot: %v", err)
	}
	authRestored := impl.NewVersionNegotiationGuard(baseConfig())
	if err := authRestored.Restore(authSnap); err != nil {
		t.Fatalf("auth restore: %v", err)
	}
	if !authRestored.Authenticated() {
		t.Fatalf("authentication flag did not survive restore")
	}

	if err := restored.Restore(impl.VNState{Version: 2}); !errors.Is(err, impl.ErrStateVersion) {
		t.Fatalf("bad version restore want ErrStateVersion, got %v", err)
	}
}

func TestStatsAccumulate(t *testing.T) {
	g := openedGuard(t, baseConfig())
	if _, err := g.OnVersionNegotiation("10.0.0.9", vnPacket("c0", []uint32{2})); err != nil {
		t.Fatalf("wrong peer adjudication: %v", err)
	}
	report, err := g.OnVersionNegotiation(vnPeer, vnPacket("c0", []uint32{2}))
	if err != nil {
		t.Fatalf("valid adjudication: %v", err)
	}
	if report.Verdict != impl.VerdictAccepted {
		t.Fatalf("verdict = %q, want accepted", report.Verdict)
	}
	stats := g.Stats()
	if stats.Adjudications != 2 || stats.WrongPeer != 1 || stats.Switches != 1 {
		t.Fatalf("stats = %+v, want adjudications 2 wrong_peer 1 switches 1", stats)
	}
}
