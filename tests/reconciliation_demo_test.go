package task

import (
	"fmt"
	"math"
	"testing"

	impl "gsb/batch55-go-av-02"
)

func blockSum(block []float64) float64 {
	sum := 0.0
	for _, sample := range block {
		sum += sample
	}
	return sum
}

// TestReconciliationRecord 产出 N-1 混音对账记录：
// 三路逐听者块内样本和、增益变更版本与账本、重连补放清单。
func TestReconciliationRecord(t *testing.T) {
	const blockSize = 4
	m := impl.NewMixMinusFeeder(impl.RoomConfig{Capacity: 5, BlockSize: blockSize})
	mustRegister(t, m, "alice", "bob", "carol")
	mustSubmit(t, m, "alice", 1)
	mustSubmit(t, m, "bob", 2)
	mustSubmit(t, m, "carol", 4)

	t.Log("==== 对账 1：三路场景逐听者 N-1 块内样本和（块长 4） ====")
	for _, listener := range []string{"alice", "bob", "carol"} {
		mix, err := m.Render(listener)
		if err != nil {
			t.Fatalf("render %s: %v", listener, err)
		}
		t.Logf("听者=%-5s 每样本值=%v 块内样本和=%.1f", listener, mix, blockSum(mix))
	}

	t.Log("==== 对账 2：bob 路增益 0dB -> -6dB 的版本与账本 ====")
	t.Logf("变更前 bob 版本=%d", m.Version("bob"))
	if err := m.SetGain("bob", -6); err != nil {
		t.Fatalf("set gain: %v", err)
	}
	t.Logf("变更后 bob 版本=%d", m.Version("bob"))
	entries, err := m.Ledger("bob", 0)
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	for _, e := range entries {
		t.Logf("账本 seq=%d source=%s version=%d kind=%s gainDB=%.1f muted=%v",
			e.Seq, e.Source, e.Version, e.Kind, e.GainDB, e.Muted)
	}
	mix, err := m.Render("alice")
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	wantPerSample := 4.0 + 2.0*math.Pow(10, -6.0/20.0)
	t.Logf("增益后 alice 收到的每样本值=%.6f（期望 %.6f），块内样本和=%.6f",
		mix[0], wantPerSample, blockSum(mix))

	t.Log("==== 对账 3：bob 离线期间其他路变更，重连补放清单 ====")
	if err := m.Leave("bob"); err != nil {
		t.Fatalf("leave: %v", err)
	}
	if err := m.SetMute("carol", true); err != nil {
		t.Fatalf("mute carol: %v", err)
	}
	if err := m.SetGain("carol", -12); err != nil {
		t.Fatalf("gain carol: %v", err)
	}
	if err := m.SetMute("carol", false); err != nil {
		t.Fatalf("unmute carol: %v", err)
	}
	if err := m.SetGain("alice", 6); err != nil {
		t.Fatalf("gain alice: %v", err)
	}
	carried := impl.ContributionState{
		Versions: map[string]int{"alice": 0, "bob": 1, "carol": 0},
		Gains:    map[string]float64{"alice": 0, "bob": -6, "carol": 0},
		Muted:    map[string]bool{"alice": false, "bob": false, "carol": false},
	}
	replayed, err := m.Reconnect("bob", carried)
	if err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	t.Logf("重连补放条目数=%d（bob 自身 seq=1 版本=1 已在携带版本中，跳过）", len(replayed))
	for _, e := range replayed {
		t.Logf("补放 seq=%d source=%s version=%d kind=%s gainDB=%.1f muted=%v",
			e.Seq, e.Source, e.Version, e.Kind, e.GainDB, e.Muted)
	}
	bob, _ := m.Participant("bob")
	t.Logf("重连后 bob 在线=%v，房间当前增益仍以账本为准：bob=%.1fdB carol=%.1fdB alice=%.1fdB",
		bob.Online, mustParticipant(t, m, "bob").GainDB,
		mustParticipant(t, m, "carol").GainDB, mustParticipant(t, m, "alice").GainDB)

	t.Log("==== 对账 4：自静音只影响他人，本人 N-1 不变 ====")
	before, err := m.Render("alice")
	if err != nil {
		t.Fatalf("render before: %v", err)
	}
	if err := m.SetMute("alice", true); err != nil {
		t.Fatalf("self mute: %v", err)
	}
	selfView, err := m.Render("alice")
	if err != nil {
		t.Fatalf("render self: %v", err)
	}
	otherView, err := m.Render("bob")
	if err != nil {
		t.Fatalf("render other: %v", err)
	}
	t.Logf("alice 静音后：本人块和=%.6f（静音前 %.6f，应一致），bob 块和=%.6f（不含 alice 路）",
		blockSum(selfView), blockSum(before), blockSum(otherView))

	t.Log("==== 对账 5：快照跨重启后渲染一致 ====")
	snap := m.Snapshot()
	restarted := impl.NewMixMinusFeeder(impl.RoomConfig{Capacity: 5, BlockSize: blockSize})
	if err := restarted.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	again, err := restarted.Render("bob")
	if err != nil {
		t.Fatalf("render after restore: %v", err)
	}
	t.Logf("重启恢复后 bob 块和=%.6f，与恢复前 %.6f 一致", blockSum(again), blockSum(otherView))
	if fmt.Sprintf("%v", again) != fmt.Sprintf("%v", otherView) {
		t.Fatal("snapshot round trip changed the mix")
	}
}

func mustParticipant(t *testing.T, m *impl.MixMinusFeeder, id string) impl.Participant {
	t.Helper()
	p, ok := m.Participant(id)
	if !ok {
		t.Fatalf("participant %s missing", id)
	}
	return p
}
