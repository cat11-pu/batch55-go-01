package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-net-03"
)

var ptoTick = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func newTracker() *impl.PtoTracker {
	return impl.NewPtoTracker(impl.TrackerConfig{
		InitialRTT:          200 * time.Millisecond,
		InitialRTTVar:       200 * time.Millisecond,
		PacketThreshold:     3,
		TimeThresholdNum:    9,
		TimeThresholdDen:    8,
		MaxPTO:              60 * time.Second,
		AmplificationFactor: 3,
	})
}

func mustSent(t *testing.T, p *impl.PtoTracker, space uint8, pn uint64, now time.Time, size int) {
	t.Helper()
	if err := p.Sent(space, pn, now, size); err != nil {
		t.Fatalf("sent %d/%d: %v", space, pn, err)
	}
}

func mustAcked(t *testing.T, p *impl.PtoTracker, space uint8, pn uint64, now time.Time) {
	t.Helper()
	if err := p.Acked(space, pn, now); err != nil {
		t.Fatalf("acked %d/%d: %v", space, pn, err)
	}
}

func hasPN(list []uint64, pn uint64) bool {
	for _, v := range list {
		if v == pn {
			return true
		}
	}
	return false
}

func TestDetectWithoutAckReturnsNothing(t *testing.T) {
	p := newTracker()
	for pn := uint64(1); pn <= 3; pn++ {
		mustSent(t, p, impl.SpaceApp, pn, ptoTick, 1200)
	}
	report, err := p.Detect(impl.SpaceApp, ptoTick)
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if report.HasAck || len(report.Lost) != 0 {
		t.Fatalf("report = %+v", report)
	}
	if stats := p.Stats(); stats.Lost != 0 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestPacketThresholdMarksOldPackets(t *testing.T) {
	p := newTracker()
	for pn := uint64(1); pn <= 10; pn++ {
		mustSent(t, p, impl.SpaceApp, pn, ptoTick, 1200)
	}
	mustAcked(t, p, impl.SpaceApp, 10, ptoTick.Add(10*time.Millisecond))
	report, err := p.Detect(impl.SpaceApp, ptoTick.Add(20*time.Millisecond))
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if !report.HasAck || report.LargestAcked != 10 {
		t.Fatalf("report = %+v", report)
	}
	for pn := uint64(1); pn <= 7; pn++ {
		if !hasPN(report.Lost, pn) {
			t.Fatalf("pn %d missing from lost %v", pn, report.Lost)
		}
	}
	for _, pn := range []uint64{8, 9} {
		if hasPN(report.Lost, pn) {
			t.Fatalf("pn %d must not be lost yet: %v", pn, report.Lost)
		}
	}
	if stats := p.Stats(); stats.Lost != 7 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestTimeThresholdMarksStalePacket(t *testing.T) {
	p := newTracker()
	mustSent(t, p, impl.SpaceApp, 1, ptoTick, 1200)
	mustAcked(t, p, impl.SpaceApp, 1, ptoTick.Add(100*time.Millisecond))
	mustSent(t, p, impl.SpaceApp, 2, ptoTick.Add(200*time.Millisecond), 1200)
	report, err := p.Detect(impl.SpaceApp, ptoTick.Add(2*time.Second))
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if !hasPN(report.Lost, 2) {
		t.Fatalf("lost = %v, want pn 2", report.Lost)
	}
}

func TestAckRangeTracksAcked(t *testing.T) {
	p := newTracker()
	for _, pn := range []uint64{3, 5, 7} {
		mustSent(t, p, impl.SpaceApp, pn, ptoTick, 1200)
		mustAcked(t, p, impl.SpaceApp, pn, ptoTick.Add(10*time.Millisecond))
	}
	lo, hi := p.AckRange(impl.SpaceApp)
	if lo != 3 || hi != 7 {
		t.Fatalf("ack range = (%d,%d), want (3,7)", lo, hi)
	}
}

func TestAckRangeEmpty(t *testing.T) {
	p := newTracker()
	mustSent(t, p, impl.SpaceApp, 4, ptoTick, 1200)
	lo, hi := p.AckRange(impl.SpaceApp)
	if lo != 0 || hi != 0 {
		t.Fatalf("ack range = (%d,%d), want (0,0)", lo, hi)
	}
}

func TestNextDeadlineSingleSpace(t *testing.T) {
	p := newTracker()
	mustSent(t, p, impl.SpaceApp, 1, ptoTick, 1200)
	if got := p.NextDeadline(ptoTick); !got.Equal(ptoTick.Add(time.Second)) {
		t.Fatalf("deadline = %v, want %v", got, ptoTick.Add(time.Second))
	}
}

func TestOnTimeoutReturnsRetransmitAction(t *testing.T) {
	p := newTracker()
	if err := p.Received(1200); err != nil {
		t.Fatalf("received: %v", err)
	}
	mustSent(t, p, impl.SpaceApp, 1, ptoTick, 1200)
	action, err := p.OnTimeout(ptoTick.Add(time.Second))
	if err != nil {
		t.Fatalf("on timeout: %v", err)
	}
	if action.Space != impl.SpaceApp || action.ProbeCount != 2 || action.Backoff != 1 {
		t.Fatalf("action = %+v", action)
	}
	if !action.Deadline.After(ptoTick.Add(time.Second)) {
		t.Fatalf("deadline = %v, want after first timeout", action.Deadline)
	}
}

func TestOnTimeoutWithoutInFlight(t *testing.T) {
	p := newTracker()
	if _, err := p.OnTimeout(ptoTick); !errors.Is(err, impl.ErrNoInFlight) {
		t.Fatalf("on timeout = %v, want ErrNoInFlight", err)
	}
}

func TestAmplificationBudgetPositive(t *testing.T) {
	p := newTracker()
	if err := p.Received(1200); err != nil {
		t.Fatalf("received: %v", err)
	}
	mustSent(t, p, impl.SpaceInitial, 1, ptoTick, 1200)
	if got := p.AmplificationBudget(impl.SpaceInitial); got != 2400 {
		t.Fatalf("budget = %d, want 2400", got)
	}
}

func TestAmplificationUnlimitedAfterValidation(t *testing.T) {
	p := newTracker()
	if err := p.Received(1200); err != nil {
		t.Fatalf("received: %v", err)
	}
	p.MarkValidated()
	mustSent(t, p, impl.SpaceInitial, 1, ptoTick, 5000)
	if got := p.AmplificationBudget(impl.SpaceInitial); got != -1 {
		t.Fatalf("budget = %d, want -1", got)
	}
}

func TestHandshakeAckValidatesAddress(t *testing.T) {
	p := newTracker()
	mustSent(t, p, impl.SpaceHandshake, 1, ptoTick, 1200)
	mustAcked(t, p, impl.SpaceHandshake, 1, ptoTick.Add(10*time.Millisecond))
	if got := p.AmplificationBudget(impl.SpaceInitial); got != -1 {
		t.Fatalf("budget = %d, want -1 after handshake ack", got)
	}
	if stats := p.Stats(); stats.Acked != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestInvalidSpaceRejected(t *testing.T) {
	p := newTracker()
	if err := p.Sent(9, 1, ptoTick, 1200); !errors.Is(err, impl.ErrInvalidSpace) {
		t.Fatalf("sent = %v, want ErrInvalidSpace", err)
	}
	if _, err := p.Detect(9, ptoTick); !errors.Is(err, impl.ErrInvalidSpace) {
		t.Fatalf("detect = %v, want ErrInvalidSpace", err)
	}
	if got := p.AmplificationBudget(9); got != 0 {
		t.Fatalf("budget = %d, want 0", got)
	}
	if lo, hi := p.AckRange(9); lo != 0 || hi != 0 {
		t.Fatalf("ack range = (%d,%d), want (0,0)", lo, hi)
	}
}

func TestDuplicateSendAndUnknownAck(t *testing.T) {
	p := newTracker()
	mustSent(t, p, impl.SpaceApp, 1, ptoTick, 1200)
	if err := p.Sent(impl.SpaceApp, 1, ptoTick, 1200); !errors.Is(err, impl.ErrPacketExists) {
		t.Fatalf("duplicate sent = %v, want ErrPacketExists", err)
	}
	if err := p.Acked(impl.SpaceApp, 5, ptoTick); !errors.Is(err, impl.ErrUnknownPacket) {
		t.Fatalf("unknown ack = %v, want ErrUnknownPacket", err)
	}
}

func TestSnapshotRestoreKeepsState(t *testing.T) {
	p := newTracker()
	mustSent(t, p, impl.SpaceApp, 1, ptoTick, 1200)
	mustAcked(t, p, impl.SpaceApp, 1, ptoTick.Add(100*time.Millisecond))
	mustSent(t, p, impl.SpaceApp, 3, ptoTick.Add(200*time.Millisecond), 1200)
	state, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := newTracker()
	if err := restored.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if lo, hi := restored.AckRange(impl.SpaceApp); lo != 1 || hi != 1 {
		t.Fatalf("ack range = (%d,%d), want (1,1)", lo, hi)
	}
	if got := restored.NextDeadline(ptoTick.Add(300 * time.Millisecond)); !got.After(ptoTick.Add(200 * time.Millisecond)) {
		t.Fatalf("deadline = %v, want after pn 3 sent time", got)
	}
	if err := restored.Sent(impl.SpaceApp, 3, ptoTick.Add(400*time.Millisecond), 1200); !errors.Is(err, impl.ErrPacketExists) {
		t.Fatalf("sent restored pn = %v, want ErrPacketExists", err)
	}
	if stats := restored.Stats(); stats.Sent != 2 || stats.Acked != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	p := newTracker()
	mustSent(t, p, impl.SpaceInitial, 1, ptoTick, 1200)
	state, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	state.Version = 7
	if err := p.Restore(state); !errors.Is(err, impl.ErrSnapshotVersion) {
		t.Fatalf("restore = %v, want ErrSnapshotVersion", err)
	}
	if err := p.Sent(impl.SpaceInitial, 2, ptoTick, 1200); err != nil {
		t.Fatalf("tracker unusable after rejected restore: %v", err)
	}
}
