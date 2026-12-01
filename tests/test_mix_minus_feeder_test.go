package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch55-go-av-02"
)

const testBlockSize = 4

func newFeeder(capacity int) *impl.MixMinusFeeder {
	return impl.NewMixMinusFeeder(impl.RoomConfig{Capacity: capacity, BlockSize: testBlockSize})
}

func mustRegister(t *testing.T, m *impl.MixMinusFeeder, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if err := m.Register(id); err != nil {
			t.Fatalf("register %s: %v", id, err)
		}
	}
}

func mustSubmit(t *testing.T, m *impl.MixMinusFeeder, id string, value float64) {
	t.Helper()
	block := make([]float64, testBlockSize)
	for i := range block {
		block[i] = value
	}
	if err := m.Submit(id, block); err != nil {
		t.Fatalf("submit %s: %v", id, err)
	}
}

func assertBlock(t *testing.T, label string, got, want []float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: want %d samples, got %d", label, len(want), len(got))
	}
	for i := range want {
		if math.Abs(got[i]-want[i]) > 1e-9 {
			t.Fatalf("%s: sample %d want %v, got %v", label, i, want[i], got[i])
		}
	}
}

func TestRegisterRejectsInvalidParticipants(t *testing.T) {
	m := newFeeder(4)
	if err := m.Register(""); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty id: want ErrInvalidInput, got %v", err)
	}
	mustRegister(t, m, "alice")
	if err := m.Register("alice"); !errors.Is(err, impl.ErrDuplicateParticipant) {
		t.Fatalf("duplicate: want ErrDuplicateParticipant, got %v", err)
	}
	if got := m.Stats().Registers; got != 1 {
		t.Fatalf("want 1 successful register, got %d", got)
	}
	if used, capacity := m.Room(); used != 1 || capacity != 4 {
		t.Fatalf("want room 1/4, got %d/%d", used, capacity)
	}
}

func TestRegisterEnforcesCapacity(t *testing.T) {
	m := newFeeder(2)
	mustRegister(t, m, "alice", "bob")
	if err := m.Register("carol"); !errors.Is(err, impl.ErrRoomFull) {
		t.Fatalf("want ErrRoomFull, got %v", err)
	}
}

func TestParticipantDefaults(t *testing.T) {
	m := newFeeder(4)
	mustRegister(t, m, "alice")
	p, ok := m.Participant("alice")
	if !ok {
		t.Fatal("alice must be registered")
	}
	if p.ID != "alice" || p.GainDB != 0 || p.Muted || !p.Online || p.Version != 0 {
		t.Fatalf("unexpected defaults: %+v", p)
	}
	if _, ok := m.Participant("ghost"); ok {
		t.Fatal("ghost must not be found")
	}
}

func TestSetGainUpdatesVersionAndLedger(t *testing.T) {
	m := newFeeder(4)
	mustRegister(t, m, "alice", "bob")
	if err := m.SetGain("bob", -6); err != nil {
		t.Fatalf("set gain: %v", err)
	}
	if got := m.Version("bob"); got != 1 {
		t.Fatalf("want version 1 after one change, got %d", got)
	}
	p, _ := m.Participant("bob")
	if p.GainDB != -6 {
		t.Fatalf("want gain -6 dB, got %v", p.GainDB)
	}
	entries, err := m.Ledger("bob", 0)
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("want 1 ledger entry, got %d", len(entries))
	}
	e := entries[0]
	if e.Source != "bob" || e.Kind != "gain" || e.GainDB != -6 || e.Version != 1 || e.Seq != 1 {
		t.Fatalf("unexpected ledger entry: %+v", e)
	}
	empty, err := m.Ledger("bob", 1)
	if err != nil {
		t.Fatalf("ledger since 1: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("want no entries after version 1, got %d", len(empty))
	}
}

func TestSetGainRejectsUnknownAndOutOfRange(t *testing.T) {
	m := newFeeder(4)
	mustRegister(t, m, "alice")
	if err := m.SetGain("ghost", 0); !errors.Is(err, impl.ErrUnknownParticipant) {
		t.Fatalf("unknown: want ErrUnknownParticipant, got %v", err)
	}
	for _, gain := range []float64{25, -97, math.NaN()} {
		if err := m.SetGain("alice", gain); !errors.Is(err, impl.ErrInvalidGain) {
			t.Fatalf("gain %v: want ErrInvalidGain, got %v", gain, err)
		}
	}
	if got := m.Version("alice"); got != 0 {
		t.Fatalf("rejected gains must not bump version, got %d", got)
	}
}

func TestSetMuteIsIdempotent(t *testing.T) {
	m := newFeeder(4)
	mustRegister(t, m, "alice", "bob")
	if err := m.SetMute("bob", true); err != nil {
		t.Fatalf("mute: %v", err)
	}
	if err := m.SetMute("bob", true); err != nil {
		t.Fatalf("mute again: %v", err)
	}
	if got := m.Version("bob"); got != 1 {
		t.Fatalf("repeated mute must stay at version 1, got %d", got)
	}
	entries, _ := m.Ledger("bob", 0)
	if len(entries) != 1 {
		t.Fatalf("want 1 ledger entry, got %d", len(entries))
	}
	if err := m.SetMute("bob", false); err != nil {
		t.Fatalf("unmute: %v", err)
	}
	if got := m.Version("bob"); got != 2 {
		t.Fatalf("want version 2 after unmute, got %d", got)
	}
}

func TestRenderExcludesListener(t *testing.T) {
	m := newFeeder(4)
	mustRegister(t, m, "alice", "bob", "carol")
	mustSubmit(t, m, "alice", 1)
	mustSubmit(t, m, "bob", 2)
	mustSubmit(t, m, "carol", 4)
	for listener, want := range map[string]float64{"alice": 6, "bob": 5, "carol": 3} {
		got, err := m.Render(listener)
		if err != nil {
			t.Fatalf("render %s: %v", listener, err)
		}
		assertBlock(t, listener, got, []float64{want, want, want, want})
	}
	if got := m.Stats().Renders; got != 3 {
		t.Fatalf("want 3 renders, got %d", got)
	}
}

func TestRenderAppliesGain(t *testing.T) {
	m := newFeeder(4)
	mustRegister(t, m, "alice", "bob", "carol")
	mustSubmit(t, m, "bob", 2)
	mustSubmit(t, m, "carol", 4)
	if err := m.SetGain("bob", -6); err != nil {
		t.Fatalf("set gain: %v", err)
	}
	got, err := m.Render("alice")
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	want := 4 + 2*math.Pow(10, -6.0/20.0)
	assertBlock(t, "alice", got, []float64{want, want, want, want})
}

func TestRenderExcludesMutedSource(t *testing.T) {
	m := newFeeder(4)
	mustRegister(t, m, "alice", "bob", "carol")
	mustSubmit(t, m, "bob", 2)
	mustSubmit(t, m, "carol", 4)
	if err := m.SetMute("carol", true); err != nil {
		t.Fatalf("mute: %v", err)
	}
	got, err := m.Render("alice")
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	assertBlock(t, "alice", got, []float64{2, 2, 2, 2})
}

func TestRenderRejectsUnknownListener(t *testing.T) {
	m := newFeeder(4)
	mustRegister(t, m, "alice")
	if _, err := m.Render("ghost"); !errors.Is(err, impl.ErrUnknownParticipant) {
		t.Fatalf("want ErrUnknownParticipant, got %v", err)
	}
}

func TestSubmitRejectsWrongBlockSize(t *testing.T) {
	m := newFeeder(4)
	mustRegister(t, m, "alice")
	for _, block := range [][]float64{{}, {1}, {1, 2, 3, 4, 5}} {
		if err := m.Submit("alice", block); !errors.Is(err, impl.ErrInvalidBlock) {
			t.Fatalf("len %d: want ErrInvalidBlock, got %v", len(block), err)
		}
	}
	if err := m.Submit("ghost", make([]float64, testBlockSize)); !errors.Is(err, impl.ErrUnknownParticipant) {
		t.Fatalf("unknown submit: want ErrUnknownParticipant, got %v", err)
	}
}

func TestLeaveStopsContribution(t *testing.T) {
	m := newFeeder(4)
	mustRegister(t, m, "alice", "bob", "carol")
	mustSubmit(t, m, "bob", 2)
	mustSubmit(t, m, "carol", 4)
	if err := m.Leave("bob"); err != nil {
		t.Fatalf("leave: %v", err)
	}
	p, ok := m.Participant("bob")
	if !ok || p.Online {
		t.Fatalf("bob must stay registered but offline, got %+v ok=%v", p, ok)
	}
	got, err := m.Render("alice")
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	assertBlock(t, "alice", got, []float64{4, 4, 4, 4})
	if err := m.Submit("bob", make([]float64, testBlockSize)); !errors.Is(err, impl.ErrOffline) {
		t.Fatalf("offline submit: want ErrOffline, got %v", err)
	}
	if err := m.Leave("ghost"); !errors.Is(err, impl.ErrUnknownParticipant) {
		t.Fatalf("leave ghost: want ErrUnknownParticipant, got %v", err)
	}
}

func TestReconnectSameVersionReturnsNothing(t *testing.T) {
	m := newFeeder(4)
	mustRegister(t, m, "alice", "bob")
	if err := m.SetGain("alice", -3); err != nil {
		t.Fatalf("set gain: %v", err)
	}
	if err := m.Leave("bob"); err != nil {
		t.Fatalf("leave: %v", err)
	}
	carried := impl.ContributionState{
		Versions: map[string]int{"alice": 1},
		Gains:    map[string]float64{"alice": -3},
		Muted:    map[string]bool{"alice": false},
	}
	replayed, err := m.Reconnect("bob", carried)
	if err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	if len(replayed) != 0 {
		t.Fatalf("want no replay when versions match, got %+v", replayed)
	}
	p, _ := m.Participant("bob")
	if !p.Online {
		t.Fatal("bob must be online after reconnect")
	}
	if got := m.Version("alice"); got != 1 {
		t.Fatalf("reconnect must not change alice version, got %d", got)
	}
}

func TestReconnectRejectsBadState(t *testing.T) {
	m := newFeeder(4)
	mustRegister(t, m, "alice", "bob")
	if _, err := m.Reconnect("ghost", impl.ContributionState{}); !errors.Is(err, impl.ErrUnknownParticipant) {
		t.Fatalf("unknown: want ErrUnknownParticipant, got %v", err)
	}
	if _, err := m.Reconnect("alice", impl.ContributionState{}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("online participant: want ErrInvalidInput, got %v", err)
	}
	if err := m.Leave("bob"); err != nil {
		t.Fatalf("leave: %v", err)
	}
	ahead := impl.ContributionState{Versions: map[string]int{"alice": 7}}
	if _, err := m.Reconnect("bob", ahead); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("ahead version: want ErrInvalidVersion, got %v", err)
	}
	p, _ := m.Participant("bob")
	if p.Online {
		t.Fatal("failed reconnect must leave bob offline")
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	m := newFeeder(4)
	mustRegister(t, m, "alice", "bob", "carol")
	mustSubmit(t, m, "bob", 2)
	mustSubmit(t, m, "carol", 4)
	if err := m.SetGain("bob", -6); err != nil {
		t.Fatalf("set gain: %v", err)
	}
	if err := m.Leave("carol"); err != nil {
		t.Fatalf("leave: %v", err)
	}
	snap := m.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("want snapshot version 1, got %d", snap.Version)
	}
	restored := newFeeder(4)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Version("bob"); got != 1 {
		t.Fatalf("want bob version 1 after restore, got %d", got)
	}
	p, _ := restored.Participant("carol")
	if p.Online {
		t.Fatal("carol must stay offline after restore")
	}
	got, err := restored.Render("alice")
	if err != nil {
		t.Fatalf("render after restore: %v", err)
	}
	want := 2 * math.Pow(10, -6.0/20.0)
	assertBlock(t, "alice", got, []float64{want, want, want, want})
	other := impl.NewMixMinusFeeder(impl.RoomConfig{Capacity: 8, BlockSize: testBlockSize})
	if err := other.Restore(snap); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("config mismatch: want ErrSnapshotMismatch, got %v", err)
	}
	bad := snap
	bad.Version = 2
	if err := restored.Restore(bad); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("bad version: want ErrSnapshotMismatch, got %v", err)
	}
}
