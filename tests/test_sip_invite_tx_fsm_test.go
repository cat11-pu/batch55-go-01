package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-net-07"
)

var txBase = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func inviteRequest() impl.Request {
	return impl.Request{Method: "INVITE", URI: "sip:alice@example.com", Branch: "z9hG4bK-invite-1"}
}

func newInviteTx(t1 time.Duration) *impl.SipInviteTx {
	return impl.NewSipInviteTx(impl.TxConfig{T1: t1, T2: 4 * time.Second})
}

func TestSendStartsCalling(t *testing.T) {
	tx := newInviteTx(500 * time.Millisecond)
	if err := tx.Send(inviteRequest(), txBase); err != nil {
		t.Fatalf("send: %v", err)
	}
	if got := tx.State(); got != impl.TxCalling {
		t.Fatalf("state = %q, want %q", got, impl.TxCalling)
	}
	if stats := tx.Stats(); stats.InvitesSent != 1 || stats.Retransmits != 0 {
		t.Fatalf("stats = %+v", stats)
	}
	name, at := tx.NextTimer(txBase)
	if name != impl.TimerA || !at.Equal(txBase.Add(500*time.Millisecond)) {
		t.Fatalf("next timer = %q at %v", name, at)
	}
}

func TestSendTwiceRejected(t *testing.T) {
	tx := newInviteTx(500 * time.Millisecond)
	if err := tx.Send(inviteRequest(), txBase); err != nil {
		t.Fatalf("send: %v", err)
	}
	if err := tx.Send(inviteRequest(), txBase.Add(time.Second)); !errors.Is(err, impl.ErrAlreadySent) {
		t.Fatalf("second send = %v, want ErrAlreadySent", err)
	}
	if stats := tx.Stats(); stats.InvitesSent != 1 {
		t.Fatalf("invites = %d, want 1", stats.InvitesSent)
	}
}

func TestSendValidatesRequest(t *testing.T) {
	tx := newInviteTx(500 * time.Millisecond)
	bad := inviteRequest()
	bad.Method = "REGISTER"
	if err := tx.Send(bad, txBase); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("wrong method = %v, want ErrInvalidRequest", err)
	}
	bad = inviteRequest()
	bad.URI = ""
	if err := tx.Send(bad, txBase); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty uri = %v, want ErrInvalidRequest", err)
	}
	bad = inviteRequest()
	bad.Branch = ""
	if err := tx.Send(bad, txBase); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty branch = %v, want ErrInvalidRequest", err)
	}
	if got := tx.State(); got != impl.TxIdle {
		t.Fatalf("state = %q, want idle", got)
	}
}

func TestTickBeforeRetransmitWindow(t *testing.T) {
	tx := newInviteTx(500 * time.Millisecond)
	if err := tx.Send(inviteRequest(), txBase); err != nil {
		t.Fatalf("send: %v", err)
	}
	events := tx.Tick(txBase.Add(499 * time.Millisecond))
	if len(events) != 0 {
		t.Fatalf("events = %+v, want none", events)
	}
	if stats := tx.Stats(); stats.Retransmits != 0 {
		t.Fatalf("retransmits = %d, want 0", stats.Retransmits)
	}
}

func TestTickRetransmitsAtT1(t *testing.T) {
	tx := newInviteTx(500 * time.Millisecond)
	if err := tx.Send(inviteRequest(), txBase); err != nil {
		t.Fatalf("send: %v", err)
	}
	events := tx.Tick(txBase.Add(500 * time.Millisecond))
	if len(events) != 1 {
		t.Fatalf("events = %+v, want one retransmit", events)
	}
	if events[0].Kind != impl.EventRetransmit || events[0].Timer != impl.TimerA {
		t.Fatalf("event = %+v", events[0])
	}
	if stats := tx.Stats(); stats.Retransmits != 1 {
		t.Fatalf("retransmits = %d, want 1", stats.Retransmits)
	}
	name, at := tx.NextTimer(txBase.Add(500 * time.Millisecond))
	if name != impl.TimerA || !at.Equal(txBase.Add(1500*time.Millisecond)) {
		t.Fatalf("next timer = %q at %v", name, at)
	}
}

func TestRetransmitIntervalDoubles(t *testing.T) {
	tx := newInviteTx(500 * time.Millisecond)
	if err := tx.Send(inviteRequest(), txBase); err != nil {
		t.Fatalf("send: %v", err)
	}
	tx.Tick(txBase.Add(500 * time.Millisecond))
	if got := tx.TimerValue(impl.TimerA); got != time.Second {
		t.Fatalf("timer A = %v, want 1s", got)
	}
	events := tx.Tick(txBase.Add(1500 * time.Millisecond))
	if len(events) != 1 {
		t.Fatalf("events = %+v, want one", events)
	}
	if got := tx.TimerValue(impl.TimerA); got != 2*time.Second {
		t.Fatalf("timer A = %v, want 2s", got)
	}
	if stats := tx.Stats(); stats.Retransmits != 2 {
		t.Fatalf("retransmits = %d, want 2", stats.Retransmits)
	}
}

func TestRetransmitCappedAtT2(t *testing.T) {
	tx := impl.NewSipInviteTx(impl.TxConfig{T1: time.Second, T2: 3 * time.Second})
	if err := tx.Send(inviteRequest(), txBase); err != nil {
		t.Fatalf("send: %v", err)
	}
	if events := tx.Tick(txBase.Add(time.Second)); len(events) != 1 {
		t.Fatalf("events at 1s = %+v", events)
	}
	if got := tx.TimerValue(impl.TimerA); got != 2*time.Second {
		t.Fatalf("timer A = %v, want 2s", got)
	}
	if events := tx.Tick(txBase.Add(3 * time.Second)); len(events) != 1 {
		t.Fatalf("events at 3s = %+v", events)
	}
	if got := tx.TimerValue(impl.TimerA); got != 3*time.Second {
		t.Fatalf("timer A = %v, want capped 3s", got)
	}
	if events := tx.Tick(txBase.Add(6 * time.Second)); len(events) != 1 {
		t.Fatalf("events at 6s = %+v", events)
	}
	if got := tx.TimerValue(impl.TimerA); got != 3*time.Second {
		t.Fatalf("timer A = %v, want capped 3s", got)
	}
	if stats := tx.Stats(); stats.Retransmits != 3 {
		t.Fatalf("retransmits = %d, want 3", stats.Retransmits)
	}
}

func TestTimerBExpiryTerminates(t *testing.T) {
	tx := newInviteTx(500 * time.Millisecond)
	if err := tx.Send(inviteRequest(), txBase); err != nil {
		t.Fatalf("send: %v", err)
	}
	events := tx.Tick(txBase.Add(32 * time.Second))
	if len(events) != 1 || events[0].Kind != impl.EventTimeout || events[0].Timer != impl.TimerB {
		t.Fatalf("events = %+v, want one B timeout", events)
	}
	if got := tx.State(); got != impl.TxTerminated {
		t.Fatalf("state = %q, want terminated", got)
	}
	if stats := tx.Stats(); stats.Timeouts != 1 {
		t.Fatalf("timeouts = %d, want 1", stats.Timeouts)
	}
	name, at := tx.NextTimer(txBase.Add(32 * time.Second))
	if name != "" || !at.IsZero() {
		t.Fatalf("next timer = %q at %v, want none", name, at)
	}
	if events := tx.Tick(txBase.Add(33 * time.Second)); len(events) != 0 {
		t.Fatalf("events after termination = %+v", events)
	}
}

func TestTimerValueTable(t *testing.T) {
	tx := impl.NewSipInviteTx(impl.TxConfig{T1: 200 * time.Millisecond, T2: 2 * time.Second})
	if got := tx.TimerValue(impl.TimerA); got != 200*time.Millisecond {
		t.Fatalf("timer A = %v, want 200ms", got)
	}
	if got := tx.TimerValue(impl.TimerB); got != 12800*time.Millisecond {
		t.Fatalf("timer B = %v, want 12.8s", got)
	}
	if got := tx.TimerValue(impl.TimerD); got != 32*time.Second {
		t.Fatalf("timer D = %v, want 32s", got)
	}
	if got := tx.TimerValue("X"); got != 0 {
		t.Fatalf("unknown timer = %v, want 0", got)
	}
	reliable := impl.NewSipInviteTx(impl.TxConfig{T1: 200 * time.Millisecond, Reliable: true})
	if got := reliable.TimerValue(impl.TimerD); got != 0 {
		t.Fatalf("reliable timer D = %v, want 0", got)
	}
}

func TestSetT1BeforeSend(t *testing.T) {
	tx := newInviteTx(time.Second)
	if err := tx.SetT1(250 * time.Millisecond); err != nil {
		t.Fatalf("set t1: %v", err)
	}
	if got := tx.TimerValue(impl.TimerA); got != 250*time.Millisecond {
		t.Fatalf("timer A = %v, want 250ms", got)
	}
	if got := tx.TimerValue(impl.TimerB); got != 16*time.Second {
		t.Fatalf("timer B = %v, want 16s", got)
	}
	if err := tx.SetT1(0); !errors.Is(err, impl.ErrInvalidT1) {
		t.Fatalf("zero t1 = %v, want ErrInvalidT1", err)
	}
	if err := tx.SetT1(-time.Millisecond); !errors.Is(err, impl.ErrInvalidT1) {
		t.Fatalf("negative t1 = %v, want ErrInvalidT1", err)
	}
	if err := tx.Send(inviteRequest(), txBase); err != nil {
		t.Fatalf("send: %v", err)
	}
	if err := tx.SetT1(time.Second); !errors.Is(err, impl.ErrTransactionActive) {
		t.Fatalf("set t1 while calling = %v, want ErrTransactionActive", err)
	}
	if got := tx.TimerValue(impl.TimerA); got != 250*time.Millisecond {
		t.Fatalf("timer A changed to %v", got)
	}
}

func TestReceiveRejectsInvalidCodes(t *testing.T) {
	tx := newInviteTx(500 * time.Millisecond)
	if err := tx.Receive(impl.Response{Code: 180}, txBase); !errors.Is(err, impl.ErrNotSent) {
		t.Fatalf("receive before send = %v, want ErrNotSent", err)
	}
	if err := tx.Send(inviteRequest(), txBase); err != nil {
		t.Fatalf("send: %v", err)
	}
	if err := tx.Receive(impl.Response{Code: 99}, txBase); !errors.Is(err, impl.ErrInvalidResponse) {
		t.Fatalf("code 99 = %v, want ErrInvalidResponse", err)
	}
	if err := tx.Receive(impl.Response{Code: 700}, txBase); !errors.Is(err, impl.ErrInvalidResponse) {
		t.Fatalf("code 700 = %v, want ErrInvalidResponse", err)
	}
	if got := tx.State(); got != impl.TxCalling {
		t.Fatalf("state = %q, want calling", got)
	}
	if stats := tx.Stats(); stats.Responses != 0 {
		t.Fatalf("responses = %d, want 0", stats.Responses)
	}
}

func TestReceiveAfterTermination(t *testing.T) {
	tx := newInviteTx(500 * time.Millisecond)
	if err := tx.Send(inviteRequest(), txBase); err != nil {
		t.Fatalf("send: %v", err)
	}
	tx.Tick(txBase.Add(32 * time.Second))
	if err := tx.Receive(impl.Response{Code: 180}, txBase.Add(33*time.Second)); !errors.Is(err, impl.ErrTransactionTerminated) {
		t.Fatalf("receive = %v, want ErrTransactionTerminated", err)
	}
}

func TestTickCatchesUpMultipleIntervals(t *testing.T) {
	tx := impl.NewSipInviteTx(impl.TxConfig{T1: 100 * time.Millisecond, T2: time.Second})
	if err := tx.Send(inviteRequest(), txBase); err != nil {
		t.Fatalf("send: %v", err)
	}
	events := tx.Tick(txBase.Add(700 * time.Millisecond))
	if len(events) != 3 {
		t.Fatalf("events = %d (%+v), want 3", len(events), events)
	}
	for _, ev := range events {
		if ev.Kind != impl.EventRetransmit || ev.Timer != impl.TimerA {
			t.Fatalf("event = %+v", ev)
		}
	}
	if stats := tx.Stats(); stats.Retransmits != 3 {
		t.Fatalf("retransmits = %d, want 3", stats.Retransmits)
	}
	name, at := tx.NextTimer(txBase.Add(700 * time.Millisecond))
	if name != impl.TimerA || !at.Equal(txBase.Add(1500*time.Millisecond)) {
		t.Fatalf("next timer = %q at %v", name, at)
	}
}

func TestSnapshotRestoreCalling(t *testing.T) {
	tx := newInviteTx(500 * time.Millisecond)
	if err := tx.Send(inviteRequest(), txBase); err != nil {
		t.Fatalf("send: %v", err)
	}
	tx.Tick(txBase.Add(500 * time.Millisecond))
	tx.Tick(txBase.Add(1500 * time.Millisecond))
	snap, err := tx.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := newInviteTx(500 * time.Millisecond)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.State(); got != impl.TxCalling {
		t.Fatalf("state = %q, want calling", got)
	}
	if got := restored.TimerValue(impl.TimerA); got != 2*time.Second {
		t.Fatalf("timer A = %v, want 2s", got)
	}
	name, at := restored.NextTimer(txBase.Add(1500 * time.Millisecond))
	if name != impl.TimerA || !at.Equal(txBase.Add(3500*time.Millisecond)) {
		t.Fatalf("next timer = %q at %v", name, at)
	}
	if events := restored.Tick(txBase.Add(3500 * time.Millisecond)); len(events) != 1 {
		t.Fatalf("events after restore = %+v", events)
	}
	if stats := restored.Stats(); stats.Retransmits != 3 {
		t.Fatalf("retransmits = %d, want 3", stats.Retransmits)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	tx := newInviteTx(500 * time.Millisecond)
	if err := tx.Restore(impl.TxSnapshot{Version: 9}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("restore = %v, want ErrInvalidInput", err)
	}
}
