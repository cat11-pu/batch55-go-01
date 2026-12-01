package task

import (
	"testing"

	impl "gsb/batch55-go-net-14"
)

// TestAdjudicationRecord 覆盖交付要求的协商裁决记录：
// 同源有效报文的选中版本与候选数、来源不符报文的分类计数、
// 以及快照恢复后第二次有效报文仍然只发生一次切换。
func TestAdjudicationRecord(t *testing.T) {
	g := openedGuard(t, baseConfig())

	// 先到一份来源不符的报文，只能落入 WrongPeer 分类，连接状态不变。
	wrongPeerReport, err := g.OnVersionNegotiation("10.0.0.9", vnPacket("c0", []uint32{3, 2}))
	if err != nil {
		t.Fatalf("wrong peer adjudication: %v", err)
	}
	if wrongPeerReport.Verdict != impl.VerdictWrongPeer {
		t.Fatalf("wrong peer verdict = %q, want wrong_peer", wrongPeerReport.Verdict)
	}
	if g.CurrentVersion() != 1 || g.Switched() {
		t.Fatalf("wrong peer packet changed state: version=%d switched=%v",
			g.CurrentVersion(), g.Switched())
	}
	if got := g.Stats().WrongPeer; got != 1 {
		t.Fatalf("wrong_peer count = %d, want 1", got)
	}

	// 同源有效报文被接受，记录选中版本与本次可用候选数量。
	accepted, err := g.OnVersionNegotiation(vnPeer, vnPacket("c0", []uint32{3, 2}))
	if err != nil {
		t.Fatalf("valid adjudication: %v", err)
	}
	if accepted.Verdict != impl.VerdictAccepted {
		t.Fatalf("verdict = %q, want accepted", accepted.Verdict)
	}
	if accepted.Selected != 2 || accepted.CurrentVersion != 2 {
		t.Fatalf("selected = %d current = %d, want 2/2", accepted.Selected, accepted.CurrentVersion)
	}
	if accepted.Candidates != 2 {
		t.Fatalf("candidates = %d, want 2", accepted.Candidates)
	}
	if g.CurrentVersion() != 2 || !g.Switched() {
		t.Fatalf("accepted packet did not switch: version=%d switched=%v",
			g.CurrentVersion(), g.Switched())
	}

	beforeSnapshot := g.Stats()
	if beforeSnapshot.Switches != 1 {
		t.Fatalf("switches before snapshot = %d, want 1", beforeSnapshot.Switches)
	}

	// 跨进程重启：快照恢复后再收到第二份有效报文，切换标记不回退，
	// 该报文只能判 Replay，切换计数仍然是 1。
	snap, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := impl.NewVersionNegotiationGuard(baseConfig())
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !restored.Switched() || restored.CurrentVersion() != 2 {
		t.Fatalf("restored state rolled back: version=%d switched=%v",
			restored.CurrentVersion(), restored.Switched())
	}

	replay, err := restored.OnVersionNegotiation(vnPeer, vnPacket("c0", []uint32{3, 2}))
	if err != nil {
		t.Fatalf("post-restore adjudication: %v", err)
	}
	if replay.Verdict != impl.VerdictReplay {
		t.Fatalf("post-restore verdict = %q, want replay", replay.Verdict)
	}
	if restored.CurrentVersion() != 2 {
		t.Fatalf("post-restore version = %d, want 2", restored.CurrentVersion())
	}
	restoredStats := restored.Stats()
	if restoredStats.Switches != 1 {
		t.Fatalf("post-restore switches = %d, want 1", restoredStats.Switches)
	}
	if restoredStats.Replay != 1 {
		t.Fatalf("post-restore replay count = %d, want 1", restoredStats.Replay)
	}
	if restoredStats.WrongPeer != 1 {
		t.Fatalf("post-restore wrong_peer count = %d, want 1", restoredStats.WrongPeer)
	}
}
