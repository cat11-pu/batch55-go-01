package task

import (
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-net-07"
)

func TestFinalResponseAckAndDrain(t *testing.T) {
	tx := newInviteTx(500 * time.Millisecond)
	if err := tx.Send(inviteRequest(), txBase); err != nil {
		t.Fatalf("send: %v", err)
	}
	if err := tx.Receive(impl.Response{Code: 180}, txBase.Add(time.Second)); err != nil {
		t.Fatalf("receive 180: %v", err)
	}
	if got := tx.State(); got != impl.TxProceeding {
		t.Fatalf("state = %q, want proceeding", got)
	}
	if events := tx.Tick(txBase.Add(2 * time.Second)); len(events) != 0 {
		t.Fatalf("events after 1xx = %+v, want none (A stopped)", events)
	}
	if err := tx.Receive(impl.Response{Code: 486}, txBase.Add(3*time.Second)); err != nil {
		t.Fatalf("receive 486: %v", err)
	}
	if got := tx.State(); got != impl.TxCompleted {
		t.Fatalf("state = %q, want completed", got)
	}
	if stats := tx.Stats(); stats.AcksSent != 1 {
		t.Fatalf("acks = %d, want 1", stats.AcksSent)
	}
	name, at := tx.NextTimer(txBase.Add(3 * time.Second))
	if name != impl.TimerD || !at.Equal(txBase.Add(35*time.Second)) {
		t.Fatalf("next timer = %q at %v, want D at +35s", name, at)
	}
	// 重传的 486 只重发 ACK，不重置 D、不改写完成时刻。
	for i := 0; i < 3; i++ {
		if err := tx.Receive(impl.Response{Code: 486}, txBase.Add(10*time.Second)); err != nil {
			t.Fatalf("receive retransmitted 486: %v", err)
		}
	}
	if stats := tx.Stats(); stats.AcksSent != 4 {
		t.Fatalf("acks = %d, want 4", stats.AcksSent)
	}
	name, at = tx.NextTimer(txBase.Add(10 * time.Second))
	if name != impl.TimerD || !at.Equal(txBase.Add(35*time.Second)) {
		t.Fatalf("D reset by retransmission: %q at %v", name, at)
	}
	events := tx.Tick(txBase.Add(35 * time.Second))
	if len(events) != 1 || events[0].Kind != impl.EventDrained || events[0].Timer != impl.TimerD {
		t.Fatalf("events = %+v, want one D drained", events)
	}
	if got := tx.State(); got != impl.TxTerminated {
		t.Fatalf("state = %q, want terminated", got)
	}
}

func Test2xxTerminatesWithoutAck(t *testing.T) {
	tx := newInviteTx(500 * time.Millisecond)
	if err := tx.Send(inviteRequest(), txBase); err != nil {
		t.Fatalf("send: %v", err)
	}
	if err := tx.Receive(impl.Response{Code: 200}, txBase.Add(time.Second)); err != nil {
		t.Fatalf("receive 200: %v", err)
	}
	if got := tx.State(); got != impl.TxTerminated {
		t.Fatalf("state = %q, want terminated", got)
	}
	if stats := tx.Stats(); stats.AcksSent != 0 {
		t.Fatalf("acks = %d, want 0 for 2xx", stats.AcksSent)
	}
	if name, at := tx.NextTimer(txBase.Add(time.Second)); name != "" || !at.IsZero() {
		t.Fatalf("next timer = %q at %v, want none", name, at)
	}
}

func TestReliableTransportSkipsCompleted(t *testing.T) {
	tx := impl.NewSipInviteTx(impl.TxConfig{T1: 500 * time.Millisecond, T2: 4 * time.Second, Reliable: true})
	if err := tx.Send(inviteRequest(), txBase); err != nil {
		t.Fatalf("send: %v", err)
	}
	if err := tx.Receive(impl.Response{Code: 486}, txBase.Add(3*time.Second)); err != nil {
		t.Fatalf("receive 486: %v", err)
	}
	if got := tx.State(); got != impl.TxTerminated {
		t.Fatalf("state = %q, want terminated (D=0 on reliable)", got)
	}
	if stats := tx.Stats(); stats.AcksSent != 1 {
		t.Fatalf("acks = %d, want 1", stats.AcksSent)
	}
}

func TestSnapshotRestoreContinuesEventSequence(t *testing.T) {
	newTx := func() *impl.SipInviteTx {
		return impl.NewSipInviteTx(impl.TxConfig{T1: 100 * time.Millisecond, T2: 400 * time.Millisecond})
	}
	origin := newTx()
	if err := origin.Send(inviteRequest(), txBase); err != nil {
		t.Fatalf("send: %v", err)
	}
	origin.Tick(txBase.Add(100 * time.Millisecond))
	origin.Tick(txBase.Add(300 * time.Millisecond))
	snap, err := origin.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := newTx()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	// 恢复后与原事务逐步对比 Tick 事件序列，直到 B 超时终止。
	steps := []time.Duration{350, 700, 1100, 1500, 1900, 2300, 6400, 7000}
	for _, ms := range steps {
		at := txBase.Add(ms * time.Millisecond)
		wantEvents, gotEvents := origin.Tick(at), restored.Tick(at)
		if len(wantEvents) != len(gotEvents) {
			t.Fatalf("tick at %v: origin %d events, restored %d", at, len(wantEvents), len(gotEvents))
		}
		for i := range wantEvents {
			if wantEvents[i] != gotEvents[i] {
				t.Fatalf("tick at %v event %d: origin %+v, restored %+v", at, i, wantEvents[i], gotEvents[i])
			}
		}
		if origin.State() != restored.State() {
			t.Fatalf("tick at %v: origin state %q, restored %q", at, origin.State(), restored.State())
		}
	}
	if origin.Stats() != restored.Stats() {
		t.Fatalf("stats diverged: origin %+v, restored %+v", origin.Stats(), restored.Stats())
	}
	if got := restored.State(); got != impl.TxTerminated {
		t.Fatalf("state = %q, want terminated", got)
	}
}

func TestSnapshotRestoreCompletedKeepsDeadline(t *testing.T) {
	tx := newInviteTx(500 * time.Millisecond)
	if err := tx.Send(inviteRequest(), txBase); err != nil {
		t.Fatalf("send: %v", err)
	}
	if err := tx.Receive(impl.Response{Code: 486}, txBase.Add(time.Second)); err != nil {
		t.Fatalf("receive 486: %v", err)
	}
	snap, err := tx.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := newInviteTx(500 * time.Millisecond)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	name, at := restored.NextTimer(txBase.Add(time.Second))
	if name != impl.TimerD || !at.Equal(txBase.Add(33*time.Second)) {
		t.Fatalf("next timer = %q at %v, want D at +33s", name, at)
	}
	events := restored.Tick(txBase.Add(33 * time.Second))
	if len(events) != 1 || events[0].Kind != impl.EventDrained {
		t.Fatalf("events = %+v, want D drained", events)
	}
	if got := restored.State(); got != impl.TxTerminated {
		t.Fatalf("state = %q, want terminated", got)
	}
}

func TestConcurrentSendReceiveTick(t *testing.T) {
	tx := impl.NewSipInviteTx(impl.TxConfig{T1: time.Millisecond, T2: 4 * time.Millisecond})
	if err := tx.Send(inviteRequest(), txBase); err != nil {
		t.Fatalf("send: %v", err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				now := txBase.Add(time.Duration(i*200+j) * time.Millisecond)
				tx.Tick(now)
				tx.Receive(impl.Response{Code: 180}, now)
				tx.Receive(impl.Response{Code: 486}, now)
				tx.State()
				tx.NextTimer(now)
				tx.Stats()
				tx.TimerValue(impl.TimerA)
				if j%50 == 0 {
					if snap, err := tx.Snapshot(); err == nil {
						clone := impl.NewSipInviteTx(impl.TxConfig{})
						_ = clone.Restore(snap)
					}
				}
			}
		}(i)
	}
	wg.Wait()
	// 并发阶段时间戳交错，事务可能停在 Completed 等 D；推进到一小时后必然终止。
	tx.Tick(txBase.Add(time.Hour))
	if got := tx.State(); got != impl.TxTerminated {
		t.Fatalf("state = %q, want terminated after final drain", got)
	}
	if events := tx.Tick(txBase.Add(2 * time.Hour)); len(events) != 0 {
		t.Fatalf("events after termination = %+v, want none", events)
	}
}
