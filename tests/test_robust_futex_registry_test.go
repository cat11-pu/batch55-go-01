package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-sys-05"
)

func newFutexTable(t *testing.T) *impl.RobustFutexTable {
	t.Helper()
	return impl.NewRobustFutexTable(impl.FutexConfig{MaxWords: 16, MaxWaiters: 8})
}

func mustRegister(t *testing.T, tb *impl.RobustFutexTable, id uint64, initial uint32) {
	t.Helper()
	if err := tb.RegisterWord(id, initial); err != nil {
		t.Fatalf("register word %d: %v", id, err)
	}
}

func mustAcquire(t *testing.T, tb *impl.RobustFutexTable, id uint64, tid int) {
	t.Helper()
	if err := tb.Acquire(id, tid); err != nil {
		t.Fatalf("acquire word %d by %d: %v", id, tid, err)
	}
}

func mustWait(t *testing.T, tb *impl.RobustFutexTable, id uint64, tid int, expected uint32) {
	t.Helper()
	if err := tb.Wait(id, tid, expected); err != nil {
		t.Fatalf("wait word %d by %d: %v", id, tid, err)
	}
}

func equalInts(got, want []int) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestRegisterWordStoresValue(t *testing.T) {
	tb := newFutexTable(t)
	mustRegister(t, tb, 1, 0x00000004)
	value, ok := tb.Lookup(1)
	if !ok || value != 0x00000004 {
		t.Fatalf("value = %#x/%v, want 0x4", value, ok)
	}
	owner, ok := tb.Owner(1)
	if !ok || owner != 4 {
		t.Fatalf("owner = %d/%v, want 4", owner, ok)
	}
	if got := tb.Stats().Words; got != 1 {
		t.Fatalf("words = %d, want 1", got)
	}
}

func TestRegisterWordRejectsDuplicate(t *testing.T) {
	tb := newFutexTable(t)
	mustRegister(t, tb, 1, 0)
	if err := tb.RegisterWord(1, 0); !errors.Is(err, impl.ErrWordExists) {
		t.Fatalf("want ErrWordExists, got %v", err)
	}
}

func TestRegisterWordRejectsZeroID(t *testing.T) {
	tb := newFutexTable(t)
	if err := tb.RegisterWord(0, 0); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestAcquireSetsOwner(t *testing.T) {
	tb := newFutexTable(t)
	mustRegister(t, tb, 1, 0)
	mustAcquire(t, tb, 1, 7)
	value, ok := tb.Lookup(1)
	if !ok || value != 7 {
		t.Fatalf("value = %#x/%v, want 7", value, ok)
	}
	if owner, ok := tb.Owner(1); !ok || owner != 7 {
		t.Fatalf("owner = %d/%v, want 7", owner, ok)
	}
	if got := tb.Stats().Acquires; got != 1 {
		t.Fatalf("acquires = %d, want 1", got)
	}
}

func TestAcquireRejectsHeldWord(t *testing.T) {
	tb := newFutexTable(t)
	mustRegister(t, tb, 1, 0)
	mustAcquire(t, tb, 1, 7)
	if err := tb.Acquire(1, 9); !errors.Is(err, impl.ErrHeld) {
		t.Fatalf("want ErrHeld, got %v", err)
	}
}

func TestAcquireRejectsOutOfRangeTID(t *testing.T) {
	tb := newFutexTable(t)
	mustRegister(t, tb, 1, 0)
	if err := tb.Acquire(1, int(impl.OwnerDiedBit)); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
	if _, ok := tb.Owner(1); ok {
		t.Fatal("word must stay unowned")
	}
}

func TestWaitEnqueuesFIFO(t *testing.T) {
	tb := newFutexTable(t)
	mustRegister(t, tb, 1, 0)
	mustAcquire(t, tb, 1, 7)
	mustWait(t, tb, 1, 8, 7)
	mustWait(t, tb, 1, 9, 7)
	if got := tb.Waiters(1); !equalInts(got, []int{8, 9}) {
		t.Fatalf("waiters = %v, want [8 9]", got)
	}
	if got := tb.Stats().Waits; got != 2 {
		t.Fatalf("waits = %d, want 2", got)
	}
}

func TestWakePopsHeadOnly(t *testing.T) {
	tb := newFutexTable(t)
	mustRegister(t, tb, 1, 0)
	mustAcquire(t, tb, 1, 7)
	mustWait(t, tb, 1, 8, 7)
	mustWait(t, tb, 1, 9, 7)
	first, err := tb.Wake(1)
	if err != nil || first != 8 {
		t.Fatalf("first wake = %d/%v, want 8", first, err)
	}
	if got := tb.Waiters(1); !equalInts(got, []int{9}) {
		t.Fatalf("waiters after wake = %v, want [9]", got)
	}
	second, err := tb.Wake(1)
	if err != nil || second != 9 {
		t.Fatalf("second wake = %d/%v, want 9", second, err)
	}
	if _, err := tb.Wake(1); !errors.Is(err, impl.ErrNoWaiters) {
		t.Fatalf("empty wake: want ErrNoWaiters, got %v", err)
	}
}

func TestWaitQueueLimit(t *testing.T) {
	tb := impl.NewRobustFutexTable(impl.FutexConfig{MaxWords: 4, MaxWaiters: 2})
	mustRegister(t, tb, 1, 0)
	mustAcquire(t, tb, 1, 7)
	mustWait(t, tb, 1, 8, 7)
	mustWait(t, tb, 1, 9, 7)
	if err := tb.Wait(1, 10, 7); !errors.Is(err, impl.ErrQueueFull) {
		t.Fatalf("want ErrQueueFull, got %v", err)
	}
	if got := tb.Waiters(1); !equalInts(got, []int{8, 9}) {
		t.Fatalf("waiters = %v, want [8 9]", got)
	}
}

func TestRequeueRejectsInvalidInput(t *testing.T) {
	tb := newFutexTable(t)
	mustRegister(t, tb, 1, 0)
	mustRegister(t, tb, 2, 0)
	mustAcquire(t, tb, 1, 7)
	mustWait(t, tb, 1, 11, 7)
	if _, err := tb.Requeue(1, 2, 0, 7); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("zero count: want ErrInvalidInput, got %v", err)
	}
	if _, err := tb.Requeue(1, 1, 1, 7); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("same word: want ErrInvalidInput, got %v", err)
	}
}

func TestRegisterRobustRejectsDuplicate(t *testing.T) {
	tb := newFutexTable(t)
	mustRegister(t, tb, 1, 0)
	if err := tb.RegisterRobust(7, 1); err != nil {
		t.Fatalf("first register: %v", err)
	}
	if err := tb.RegisterRobust(7, 1); !errors.Is(err, impl.ErrAlreadyRegistered) {
		t.Fatalf("want ErrAlreadyRegistered, got %v", err)
	}
}

func TestExitThreadReportsMarkedWord(t *testing.T) {
	tb := newFutexTable(t)
	mustRegister(t, tb, 1, 0)
	mustAcquire(t, tb, 1, 7)
	if err := tb.RegisterRobust(7, 1); err != nil {
		t.Fatalf("register robust: %v", err)
	}
	mustWait(t, tb, 1, 8, 7)
	marked, err := tb.ExitThread(7)
	if err != nil {
		t.Fatalf("exit thread: %v", err)
	}
	if len(marked) != 1 || marked[0] != 1 {
		t.Fatalf("marked = %v, want [1]", marked)
	}
	stats := tb.Stats()
	if stats.Marked != 1 || stats.Exits != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestTakeoverRejectsNonWaiter(t *testing.T) {
	tb := newFutexTable(t)
	mustRegister(t, tb, 1, 0)
	mustAcquire(t, tb, 1, 7)
	if err := tb.RegisterRobust(7, 1); err != nil {
		t.Fatalf("register robust: %v", err)
	}
	mustWait(t, tb, 1, 8, 7)
	if _, err := tb.ExitThread(7); err != nil {
		t.Fatalf("exit thread: %v", err)
	}
	if err := tb.Takeover(1, 9); !errors.Is(err, impl.ErrNotWaiter) {
		t.Fatalf("want ErrNotWaiter, got %v", err)
	}
}

func TestConfirmRejectsWrongOwner(t *testing.T) {
	tb := newFutexTable(t)
	mustRegister(t, tb, 1, 0)
	mustAcquire(t, tb, 1, 7)
	if err := tb.RegisterRobust(7, 1); err != nil {
		t.Fatalf("register robust: %v", err)
	}
	mustWait(t, tb, 1, 8, 7)
	if _, err := tb.ExitThread(7); err != nil {
		t.Fatalf("exit thread: %v", err)
	}
	if err := tb.Takeover(1, 8); err != nil {
		t.Fatalf("takeover: %v", err)
	}
	if err := tb.Confirm(1, 9); !errors.Is(err, impl.ErrNotOwner) {
		t.Fatalf("want ErrNotOwner, got %v", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	tb := newFutexTable(t)
	mustRegister(t, tb, 1, 0)
	mustAcquire(t, tb, 1, 7)
	if err := tb.RegisterRobust(7, 1); err != nil {
		t.Fatalf("register robust: %v", err)
	}
	mustWait(t, tb, 1, 8, 7)
	mustWait(t, tb, 1, 9, 7)
	snap, err := tb.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("version = %d, want 1", snap.Version)
	}
	restored := newFutexTable(t)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if value, ok := restored.Lookup(1); !ok || value != 7 {
		t.Fatalf("restored value = %#x/%v, want 7", value, ok)
	}
	if got := restored.Waiters(1); !equalInts(got, []int{8, 9}) {
		t.Fatalf("restored waiters = %v, want [8 9]", got)
	}
	marked, err := restored.ExitThread(7)
	if err != nil || len(marked) != 1 || marked[0] != 1 {
		t.Fatalf("restored chain exit = %v/%v", marked, err)
	}
}
