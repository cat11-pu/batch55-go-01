package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-sys-29"
)

const (
	uidDaemon = 1000
	uidBatch  = 1001
)

func newBarrier(t *testing.T, ids ...string) *impl.SetxidBarrier {
	t.Helper()
	b := impl.NewSetxidBarrier(impl.Cred{UID: uidDaemon, GID: uidDaemon, Caps: 0x3})
	for _, id := range ids {
		if err := b.Register(id); err != nil {
			t.Fatalf("register %q: %v", id, err)
		}
	}
	return b
}

func mustBegin(t *testing.T, b *impl.SetxidBarrier, initiator string, target impl.Cred) uint64 {
	t.Helper()
	tx, err := b.Begin(initiator, target)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if tx == 0 {
		t.Fatal("begin returned zero transaction id")
	}
	return tx
}

func TestRegisterValidatesThread(t *testing.T) {
	b := impl.NewSetxidBarrier(impl.Cred{UID: uidDaemon, GID: uidDaemon})
	if err := b.Register(""); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty id: want ErrInvalidInput, got %v", err)
	}
	if err := b.Register("t0"); err != nil {
		t.Fatalf("register t0: %v", err)
	}
	if err := b.Register("t0"); !errors.Is(err, impl.ErrDuplicateThread) {
		t.Fatalf("duplicate: want ErrDuplicateThread, got %v", err)
	}
	if got := b.Threads(); len(got) != 1 || got[0] != "t0" {
		t.Fatalf("threads = %v, want [t0]", got)
	}
}

func TestInitialCredentials(t *testing.T) {
	b := impl.NewSetxidBarrier(impl.Cred{UID: uidDaemon, GID: uidDaemon, Caps: 0x3})
	if err := b.Register("t0"); err != nil {
		t.Fatalf("register: %v", err)
	}
	cred, ok := b.Credentials("t0")
	if !ok {
		t.Fatal("thread t0 not found")
	}
	if cred.UID != uidDaemon || cred.GID != uidDaemon || cred.Caps != 0x3 {
		t.Fatalf("cred = %+v", cred)
	}
	if _, ok := b.Credentials("ghost"); ok {
		t.Fatal("unknown thread reported as present")
	}
}

func TestBeginRejectsPendingTransaction(t *testing.T) {
	b := newBarrier(t, "t0", "t1", "t2")
	if _, err := b.Begin("t0", impl.Cred{UID: uidBatch, GID: uidBatch}); err != nil {
		t.Fatalf("first begin: %v", err)
	}
	if _, err := b.Begin("t1", impl.Cred{UID: uidBatch + 1, GID: uidBatch + 1}); !errors.Is(err, impl.ErrTxPending) {
		t.Fatalf("second begin: want ErrTxPending, got %v", err)
	}
}

func TestBeginValidatesInitiatorAndTarget(t *testing.T) {
	b := newBarrier(t, "t0")
	if _, err := b.Begin("ghost", impl.Cred{UID: uidBatch, GID: uidBatch}); !errors.Is(err, impl.ErrUnknownThread) {
		t.Fatalf("unknown initiator: want ErrUnknownThread, got %v", err)
	}
	if _, err := b.Begin("t0", impl.Cred{UID: -1, GID: uidBatch}); !errors.Is(err, impl.ErrInvalidTarget) {
		t.Fatalf("negative uid: want ErrInvalidTarget, got %v", err)
	}
	if _, err := b.Begin("t0", impl.Cred{UID: uidBatch, GID: -1}); !errors.Is(err, impl.ErrInvalidTarget) {
		t.Fatalf("negative gid: want ErrInvalidTarget, got %v", err)
	}
	if _, err := b.Begin("t0", impl.Cred{UID: uidDaemon, GID: uidDaemon, Caps: 0x3}); !errors.Is(err, impl.ErrNoChange) {
		t.Fatalf("unchanged: want ErrNoChange, got %v", err)
	}
}

func TestBeginAssignsIncreasingTxIDs(t *testing.T) {
	b := newBarrier(t, "t0")
	first := mustBegin(t, b, "t0", impl.Cred{UID: uidBatch, GID: uidBatch})
	if first != 1 {
		t.Fatalf("first tx = %d, want 1", first)
	}
	if err := b.Commit("t0", first); err != nil {
		t.Fatalf("commit: %v", err)
	}
	second := mustBegin(t, b, "t0", impl.Cred{UID: uidBatch + 1, GID: uidBatch + 1})
	if second != 2 {
		t.Fatalf("second tx = %d, want 2", second)
	}
}

func TestAckRequiresActiveTransaction(t *testing.T) {
	b := newBarrier(t, "t0")
	if err := b.Ack("t0"); !errors.Is(err, impl.ErrNoTransaction) {
		t.Fatalf("ack idle: want ErrNoTransaction, got %v", err)
	}
}

func TestAckDuplicateRejected(t *testing.T) {
	b := newBarrier(t, "t0", "t1", "t2")
	mustBegin(t, b, "t0", impl.Cred{UID: uidBatch, GID: uidBatch})
	if err := b.Ack("t1"); err != nil {
		t.Fatalf("ack: %v", err)
	}
	if err := b.Ack("t1"); !errors.Is(err, impl.ErrAlreadyAcked) {
		t.Fatalf("duplicate ack: want ErrAlreadyAcked, got %v", err)
	}
	if got := b.State().Acked; len(got) != 1 || got[0] != "t1" {
		t.Fatalf("acked = %v, want [t1]", got)
	}
}

func TestCommitRequiresAllAcks(t *testing.T) {
	b := newBarrier(t, "t0", "t1", "t2")
	tx := mustBegin(t, b, "t0", impl.Cred{UID: uidBatch, GID: uidBatch})
	if err := b.Ack("t1"); err != nil {
		t.Fatalf("ack: %v", err)
	}
	if err := b.Commit("t0", tx); !errors.Is(err, impl.ErrIncomplete) {
		t.Fatalf("incomplete commit: want ErrIncomplete, got %v", err)
	}
	cred, _ := b.Credentials("t2")
	if cred.UID != uidDaemon {
		t.Fatalf("cred changed before commit: %+v", cred)
	}
}

func TestCommitRejectsNonInitiator(t *testing.T) {
	b := newBarrier(t, "t0", "t1", "t2")
	tx := mustBegin(t, b, "t0", impl.Cred{UID: uidBatch, GID: uidBatch})
	if err := b.Ack("t1"); err != nil {
		t.Fatalf("ack t1: %v", err)
	}
	if err := b.Ack("t2"); err != nil {
		t.Fatalf("ack t2: %v", err)
	}
	if err := b.Commit("t1", tx); !errors.Is(err, impl.ErrNotInitiator) {
		t.Fatalf("non initiator: want ErrNotInitiator, got %v", err)
	}
	cred, _ := b.Credentials("t1")
	if cred.UID != uidDaemon {
		t.Fatalf("cred changed after rejected commit: %+v", cred)
	}
}

func TestCommitRejectsStaleTx(t *testing.T) {
	b := newBarrier(t, "t0", "t1")
	tx := mustBegin(t, b, "t0", impl.Cred{UID: uidBatch, GID: uidBatch})
	if err := b.Ack("t1"); err != nil {
		t.Fatalf("ack: %v", err)
	}
	if err := b.Commit("t0", tx+7); !errors.Is(err, impl.ErrStaleTx) {
		t.Fatalf("stale tx: want ErrStaleTx, got %v", err)
	}
}

func TestCommitAppliesToAllThreads(t *testing.T) {
	b := newBarrier(t, "t0", "t1", "t2")
	tx := mustBegin(t, b, "t0", impl.Cred{UID: uidBatch, GID: uidBatch, Caps: 0x1})
	if err := b.Ack("t1"); err != nil {
		t.Fatalf("ack t1: %v", err)
	}
	if err := b.Ack("t2"); err != nil {
		t.Fatalf("ack t2: %v", err)
	}
	if err := b.Commit("t0", tx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	for _, id := range []string{"t0", "t1", "t2"} {
		cred, ok := b.Credentials(id)
		if !ok || cred.UID != uidBatch || cred.GID != uidBatch || cred.Caps != 0x1 {
			t.Fatalf("cred %s = %+v, ok=%v", id, cred, ok)
		}
	}
	if state := b.State(); state.Status != "committed" {
		t.Fatalf("status = %q, want committed", state.Status)
	}
}

func TestSpawnInheritsCurrentCredentials(t *testing.T) {
	b := newBarrier(t, "t0")
	id, err := b.Spawn()
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}
	if id == "" {
		t.Fatal("spawn returned empty id")
	}
	cred, ok := b.Credentials(id)
	if !ok || cred.UID != uidDaemon || cred.GID != uidDaemon {
		t.Fatalf("spawned cred = %+v, ok=%v", cred, ok)
	}
	if got := b.Stats().Spawns; got != 1 {
		t.Fatalf("spawns = %d, want 1", got)
	}
}

func TestExitRemovesThread(t *testing.T) {
	b := newBarrier(t, "t0", "t1")
	if err := b.Exit("t1"); err != nil {
		t.Fatalf("exit: %v", err)
	}
	if _, ok := b.Credentials("t1"); ok {
		t.Fatal("exited thread still present")
	}
	if got := b.Threads(); len(got) != 1 || got[0] != "t0" {
		t.Fatalf("threads = %v, want [t0]", got)
	}
	if err := b.Exit("t1"); !errors.Is(err, impl.ErrUnknownThread) {
		t.Fatalf("exit unknown: want ErrUnknownThread, got %v", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	b := newBarrier(t, "t0", "t1")
	snap := b.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewSetxidBarrier(impl.Cred{})
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Threads(); len(got) != 2 || got[0] != "t0" || got[1] != "t1" {
		t.Fatalf("restored threads = %v", got)
	}
	cred, ok := restored.Credentials("t1")
	if !ok || cred.UID != uidDaemon {
		t.Fatalf("restored cred = %+v, ok=%v", cred, ok)
	}
	if err := restored.Restore(impl.BarrierSnapshot{Version: 2}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 2: want ErrInvalidInput, got %v", err)
	}
	dup := impl.BarrierSnapshot{
		Version: 1,
		Cred:    impl.Cred{UID: uidDaemon, GID: uidDaemon},
		Threads: []impl.ThreadRecord{
			{ID: "a", Cred: impl.Cred{UID: uidDaemon, GID: uidDaemon}},
			{ID: "a", Cred: impl.Cred{UID: uidDaemon, GID: uidDaemon}},
		},
	}
	if err := restored.Restore(dup); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("duplicate threads: want ErrInvalidInput, got %v", err)
	}
}

func TestStatsCounters(t *testing.T) {
	b := newBarrier(t, "t0")
	if err := b.Ack("t0"); !errors.Is(err, impl.ErrNoTransaction) {
		t.Fatalf("ack idle: want ErrNoTransaction, got %v", err)
	}
	tx := mustBegin(t, b, "t0", impl.Cred{UID: uidBatch, GID: uidBatch})
	if err := b.Ack("ghost"); !errors.Is(err, impl.ErrUnknownThread) {
		t.Fatalf("ack ghost: want ErrUnknownThread, got %v", err)
	}
	if err := b.Commit("t0", tx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	id, err := b.Spawn()
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}
	if err := b.Exit(id); err != nil {
		t.Fatalf("exit: %v", err)
	}
	stats := b.Stats()
	if stats.Begins != 1 || stats.Commits != 1 || stats.Spawns != 1 || stats.Exits != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.Rejects < 2 {
		t.Fatalf("rejects = %d, want >= 2", stats.Rejects)
	}
	if stats.Threads != 1 {
		t.Fatalf("threads gauge = %d, want 1", stats.Threads)
	}
}
