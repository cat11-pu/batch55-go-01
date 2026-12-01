package task

import (
	"errors"
	"reflect"
	"testing"
	"time"

	impl "gsb/batch55-go-net-17"
)

var learnNow = time.Unix(1700000000, 0)

const (
	macOne = "02:00:00:00:00:01"
	macTwo = "02:00:00:00:00:02"
)

func quotaConfig() impl.QuotaConfig {
	return impl.QuotaConfig{DefaultQuota: 4}
}

func learnOK(t *testing.T, m *impl.MacLearningQuota, port, mac string, now time.Time) impl.LearnReport {
	t.Helper()
	report, err := m.Learn(port, mac, now)
	if err != nil {
		t.Fatalf("learn %s on %s: %v", mac, port, err)
	}
	if report.Verdict != impl.VerdictAccept {
		t.Fatalf("learn %s verdict = %q, want accept", mac, report.Verdict)
	}
	return report
}

func TestLearnBindsNewMac(t *testing.T) {
	m := impl.NewMacLearningQuota(quotaConfig())
	report := learnOK(t, m, "p1", macOne, learnNow)
	if report.Used != 1 || report.MAC != macOne || report.Port != "p1" {
		t.Fatalf("report = %+v", report)
	}
	binding, ok := m.Binding(macOne)
	if !ok || binding.Port != "p1" || binding.Sticky {
		t.Fatalf("binding = %+v present=%v", binding, ok)
	}
	if !binding.LastSeen.Equal(learnNow) {
		t.Fatalf("last seen = %v, want %v", binding.LastSeen, learnNow)
	}
	if got := m.Stats().Learns; got != 1 {
		t.Fatalf("learns = %d, want 1", got)
	}
}

func TestLearnRefreshesSamePort(t *testing.T) {
	m := impl.NewMacLearningQuota(quotaConfig())
	learnOK(t, m, "p1", macOne, learnNow)
	later := learnNow.Add(60 * time.Second)
	report := learnOK(t, m, "p1", macOne, later)
	if report.Used != 1 {
		t.Fatalf("used = %d, want 1", report.Used)
	}
	binding, _ := m.Binding(macOne)
	if !binding.LastSeen.Equal(later) {
		t.Fatalf("last seen = %v, want %v", binding.LastSeen, later)
	}
	if got := m.Stats().Learns; got != 2 {
		t.Fatalf("learns = %d, want 2", got)
	}
}

func TestLearnRejectsMalformedMac(t *testing.T) {
	m := impl.NewMacLearningQuota(quotaConfig())
	bad := []string{"", "aa:bb", "zz:00:00:00:00:01", "02:00:00:00:00:01:02", "020000000001", "02-00-00-00-00-01"}
	for _, mac := range bad {
		if _, err := m.Learn("p1", mac, learnNow); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("mac %q want ErrInvalidInput, got %v", mac, err)
		}
	}
	if got := m.Stats().Learns; got != 0 {
		t.Fatalf("learns = %d, want 0", got)
	}
}

func TestLearnRejectsMulticastAndBroadcast(t *testing.T) {
	m := impl.NewMacLearningQuota(quotaConfig())
	bad := []string{"ff:ff:ff:ff:ff:ff", "01:00:5e:00:00:01", "00:00:00:00:00:00"}
	for _, mac := range bad {
		if _, err := m.Learn("p1", mac, learnNow); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("mac %q want ErrInvalidInput, got %v", mac, err)
		}
	}
}

func TestLearnRejectsEmptyPort(t *testing.T) {
	m := impl.NewMacLearningQuota(quotaConfig())
	if _, err := m.Learn("   ", macOne, learnNow); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("blank port want ErrInvalidInput, got %v", err)
	}
}

func TestSetPortQuotaValidates(t *testing.T) {
	m := impl.NewMacLearningQuota(quotaConfig())
	if err := m.SetPortQuota("p1", 0); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("zero quota want ErrInvalidInput, got %v", err)
	}
	if err := m.SetPortQuota("p1", -3); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative quota want ErrInvalidInput, got %v", err)
	}
	if err := m.SetPortQuota(" ", 3); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("blank port want ErrInvalidInput, got %v", err)
	}
	if err := m.SetPortQuota("p1", 3); err != nil {
		t.Fatalf("set quota: %v", err)
	}
	state := m.PortState("p1", learnNow)
	if state.Quota != 3 || state.Used != 0 {
		t.Fatalf("port state = %+v, want quota 3 used 0", state)
	}
}

func TestAgeRemovesDynamicEntries(t *testing.T) {
	m := impl.NewMacLearningQuota(quotaConfig())
	learnOK(t, m, "p1", macOne, learnNow)
	learnOK(t, m, "p1", macTwo, learnNow)
	removed := m.Age(learnNow.Add(301 * time.Second))
	if removed != 2 {
		t.Fatalf("removed = %d, want 2", removed)
	}
	if m.Used("p1") != 0 {
		t.Fatalf("used = %d, want 0", m.Used("p1"))
	}
	if _, ok := m.Binding(macOne); ok {
		t.Fatalf("binding should be aged out")
	}
	if got := m.Stats().Aged; got != 2 {
		t.Fatalf("aged = %d, want 2", got)
	}
}

func TestAgeKeepsRecentEntries(t *testing.T) {
	m := impl.NewMacLearningQuota(quotaConfig())
	learnOK(t, m, "p1", macOne, learnNow)
	if removed := m.Age(learnNow.Add(299 * time.Second)); removed != 0 {
		t.Fatalf("removed = %d, want 0", removed)
	}
	if _, ok := m.Binding(macOne); !ok {
		t.Fatalf("binding should remain")
	}
}

func TestAgeUsesLastSeen(t *testing.T) {
	m := impl.NewMacLearningQuota(quotaConfig())
	learnOK(t, m, "p1", macOne, learnNow)
	learnOK(t, m, "p1", macOne, learnNow.Add(200*time.Second))
	if removed := m.Age(learnNow.Add(450 * time.Second)); removed != 0 {
		t.Fatalf("removed = %d at 450s, want 0", removed)
	}
	if removed := m.Age(learnNow.Add(501 * time.Second)); removed != 1 {
		t.Fatalf("removed = %d at 501s, want 1", removed)
	}
}

func TestMarkStickyRequiresValidMac(t *testing.T) {
	m := impl.NewMacLearningQuota(quotaConfig())
	if err := m.MarkSticky("not-a-mac"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("bad mac want ErrInvalidInput, got %v", err)
	}
	if err := m.MarkSticky(macOne); err != nil {
		t.Fatalf("mark sticky: %v", err)
	}
	learnOK(t, m, "p1", macOne, learnNow)
	binding, ok := m.Binding(macOne)
	if !ok || !binding.Sticky {
		t.Fatalf("binding = %+v present=%v, want sticky", binding, ok)
	}
}

func TestPortsListsLearnedPorts(t *testing.T) {
	m := impl.NewMacLearningQuota(quotaConfig())
	learnOK(t, m, "p2", macOne, learnNow)
	learnOK(t, m, "p1", macTwo, learnNow)
	if got := m.Ports(); !reflect.DeepEqual(got, []string{"p1", "p2"}) {
		t.Fatalf("ports = %v, want [p1 p2]", got)
	}
}

func TestStatsCountAcceptedLearns(t *testing.T) {
	m := impl.NewMacLearningQuota(quotaConfig())
	learnOK(t, m, "p1", macOne, learnNow)
	learnOK(t, m, "p1", macOne, learnNow)
	if _, err := m.Learn("p1", "bad", learnNow); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("bad mac want ErrInvalidInput, got %v", err)
	}
	stats := m.Stats()
	if stats.Learns != 2 || stats.Moves != 0 || stats.QuotaDrops != 0 {
		t.Fatalf("stats = %+v, want learns 2", stats)
	}
}

func TestSnapshotRestoreKeepsBindings(t *testing.T) {
	m := impl.NewMacLearningQuota(quotaConfig())
	learnOK(t, m, "p1", macOne, learnNow)
	learnOK(t, m, "p1", macTwo, learnNow)
	if err := m.MarkSticky(macOne); err != nil {
		t.Fatalf("mark sticky: %v", err)
	}
	snap, err := m.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewMacLearningQuota(quotaConfig())
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored.Used("p1") != 2 {
		t.Fatalf("restored used = %d, want 2", restored.Used("p1"))
	}
	binding, ok := restored.Binding(macOne)
	if !ok || !binding.Sticky || binding.Port != "p1" {
		t.Fatalf("restored binding = %+v present=%v", binding, ok)
	}
	if got := restored.Ports(); !reflect.DeepEqual(got, []string{"p1"}) {
		t.Fatalf("restored ports = %v", got)
	}
	learnOK(t, restored, "p1", macOne, learnNow.Add(time.Second))
}

func TestRestoreRejectsBadVersion(t *testing.T) {
	m := impl.NewMacLearningQuota(quotaConfig())
	if err := m.Restore(impl.QuotaState{Version: 2}); !errors.Is(err, impl.ErrStateVersion) {
		t.Fatalf("bad version want ErrStateVersion, got %v", err)
	}
}

func TestIsDisabledAndEnablePort(t *testing.T) {
	m := impl.NewMacLearningQuota(quotaConfig())
	if m.IsDisabled("p9", learnNow) {
		t.Fatalf("unknown port should not be disabled")
	}
	if err := m.EnablePort("p9", learnNow); err != nil {
		t.Fatalf("enable unknown port: %v", err)
	}
	state := m.PortState("p9", learnNow)
	if state.Used != 0 || state.Quota != 4 || state.Violations != 0 {
		t.Fatalf("port state = %+v", state)
	}
	if err := m.EnablePort("  ", learnNow); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("blank port want ErrInvalidInput, got %v", err)
	}
}
