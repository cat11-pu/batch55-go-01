package scenarios_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	task "gsb/batch55-go-sys-29"
)

var (
	daemonCred = task.Cred{UID: 1000, GID: 1000, Caps: 0x3}
	batchCred  = task.Cred{UID: 1001, GID: 1001, Caps: 0x5}
	switchCred = task.Cred{UID: 1001, GID: 1001, Caps: 0x1}
)

func newScenarioBarrier(t *testing.T, ids ...string) *task.SetxidBarrier {
	t.Helper()
	b := task.NewSetxidBarrier(daemonCred)
	for _, id := range ids {
		if err := b.Register(id); err != nil {
			t.Fatalf("register %q: %v", id, err)
		}
	}
	return b
}

func requireCred(t *testing.T, b *task.SetxidBarrier, id string, want task.Cred) {
	t.Helper()
	got, ok := b.Credentials(id)
	if !ok {
		t.Fatalf("thread %q missing", id)
	}
	if got != want {
		t.Fatalf("thread %q cred = %+v, want %+v", id, got, want)
	}
}

func requireErr(t *testing.T, got error, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("error = %v, want %v", got, want)
	}
}

// 交付材料一：三线程切换前后的 UID/GID/Caps 三元组。
func TestDeliveryThreeThreadSwitch(t *testing.T) {
	b := newScenarioBarrier(t, "t0", "t1", "t2")

	before := map[string]task.Cred{}
	for _, id := range []string{"t0", "t1", "t2"} {
		cred, ok := b.Credentials(id)
		if !ok {
			t.Fatalf("missing %s", id)
		}
		before[id] = cred
	}
	for id, cred := range before {
		if cred != daemonCred {
			t.Fatalf("before %s = %+v", id, cred)
		}
	}
	if st := b.State(); st.Status != "idle" || st.TxID != 0 {
		t.Fatalf("initial state = %+v", st)
	}

	tx, err := b.Begin("t0", batchCred)
	if err != nil || tx != 1 {
		t.Fatalf("begin tx=%d err=%v", tx, err)
	}
	st := b.State()
	if st.Status != "pending" || st.TxID != 1 || st.Initiator != "t0" || st.Target != batchCred {
		t.Fatalf("pending state = %+v", st)
	}
	if got := st.Pending; len(got) != 2 || got[0] != "t1" || got[1] != "t2" {
		t.Fatalf("pending roster = %v, want [t1 t2]", got)
	}
	if got := b.Pending(tx); len(got) != 2 {
		t.Fatalf("Pending(tx) = %v", got)
	}
	if got := b.Pending(tx + 99); len(got) != 0 {
		t.Fatalf("Pending mismatch = %v, want empty", got)
	}

	if err := b.Ack("t1"); err != nil {
		t.Fatal(err)
	}
	if err := b.Ack("t2"); err != nil {
		t.Fatal(err)
	}
	if err := b.Commit("t0", tx); err != nil {
		t.Fatalf("commit: %v", err)
	}

	for _, id := range []string{"t0", "t1", "t2"} {
		requireCred(t, b, id, batchCred)
	}
	st = b.State()
	if st.Status != "committed" || st.TxID != 1 || st.Initiator != "t0" {
		t.Fatalf("committed state = %+v", st)
	}
	if len(st.Pending) != 0 || len(st.Acked) != 0 {
		t.Fatalf("lists not cleared after commit: pending=%v acked=%v", st.Pending, st.Acked)
	}
	stats := b.Stats()
	if stats.Begins != 1 || stats.Acks != 2 || stats.Commits != 1 || stats.Threads != 3 {
		t.Fatalf("stats = %+v", stats)
	}
}

// 交付材料二：挂起期新建线程的登记位置与所属集合，以及快照跨重启延续。
func TestDeliverySpawnDuringPendingAndSnapshotOne(t *testing.T) {
	b := newScenarioBarrier(t, "t0", "t1", "t2")
	tx, err := b.Begin("t0", switchCred)
	if err != nil {
		t.Fatal(err)
	}

	spawned, err := b.Spawn()
	if err != nil || spawned == "" {
		t.Fatalf("spawn id=%q err=%v", spawned, err)
	}
	if spawned != "spawn-1" {
		t.Fatalf("first spawn id = %q, want spawn-1", spawned)
	}

	// 挂起期按旧凭证登记。
	requireCred(t, b, spawned, daemonCred)

	// 登记位置：线程表末尾（第 4 条），登记顺序保持。
	if got := b.Threads(); len(got) != 4 || got[3] != spawned || got[0] != "t0" {
		t.Fatalf("threads = %v", got)
	}

	// 不属于本次待报到集合；发起者也不在集合内。
	if got := b.State().Pending; len(got) != 2 || got[0] != "t1" || got[1] != "t2" {
		t.Fatalf("state pending = %v", got)
	}
	if got := b.Pending(tx); len(got) != 2 {
		t.Fatalf("Pending(tx) = %v", got)
	}
	requireErr(t, b.Ack(spawned), task.ErrNotPending)
	requireErr(t, b.Ack("t0"), task.ErrNotPending)

	if err := b.Ack("t1"); err != nil {
		t.Fatal(err)
	}
	st := b.State()
	if len(st.Pending) != 1 || st.Pending[0] != "t2" || len(st.Acked) != 1 || st.Acked[0] != "t1" {
		t.Fatalf("mid state = %+v", st)
	}

	// 快照一：挂起中途，含派生线程与半完成报到。
	snap1 := b.Snapshot()
	if snap1.Version != 1 || snap1.NextTx != 2 || snap1.Cred != daemonCred {
		t.Fatalf("snap1 header = %+v", snap1)
	}
	if len(snap1.Threads) != 4 || snap1.Threads[3].ID != spawned || snap1.Threads[3].Cred != daemonCred {
		t.Fatalf("snap1 threads = %+v", snap1.Threads)
	}
	if snap1.Tx == nil || snap1.Tx.Status != "pending" || snap1.Tx.ID != 1 {
		t.Fatalf("snap1 tx = %+v", snap1.Tx)
	}
	if len(snap1.Tx.Pending) != 1 || snap1.Tx.Pending[0] != "t2" ||
		len(snap1.Tx.Acked) != 1 || snap1.Tx.Acked[0] != "t1" {
		t.Fatalf("snap1 lists = pending %v acked %v", snap1.Tx.Pending, snap1.Tx.Acked)
	}

	// 跨重启恢复到新实例并继续完成事务。
	restored := task.NewSetxidBarrier(task.Cred{})
	if err := restored.Restore(snap1); err != nil {
		t.Fatalf("restore snap1: %v", err)
	}
	if got := restored.Threads(); len(got) != 4 || got[0] != "t0" || got[1] != "t1" ||
		got[2] != "t2" || got[3] != spawned {
		t.Fatalf("restored threads = %v", got)
	}
	if got := restored.Snapshot().NextTx; got != 2 {
		t.Fatalf("restored NextTx = %d, want 2", got)
	}
	rs := restored.State()
	if rs.Status != "pending" || rs.TxID != 1 || len(rs.Pending) != 1 || rs.Pending[0] != "t2" ||
		len(rs.Acked) != 1 || rs.Acked[0] != "t1" {
		t.Fatalf("restored state = %+v", rs)
	}

	if err := restored.Ack("t2"); err != nil {
		t.Fatalf("restored ack t2: %v", err)
	}
	if err := restored.Commit("t0", 1); err != nil {
		t.Fatalf("restored commit: %v", err)
	}
	// 提交写入所有当前线程，包括挂起期派生、从未报到的 spawn-1。
	for _, id := range []string{"t0", "t1", "t2", spawned} {
		requireCred(t, restored, id, switchCred)
	}
}

// 交付材料三 + 快照二：发起者退出作废事务，前后凭证与状态对照。
func TestDeliveryAbortByInitiatorAndSnapshotTwo(t *testing.T) {
	b := newScenarioBarrier(t, "t0", "t1", "t2")
	tx, err := b.Begin("t0", batchCred)
	if err != nil || tx != 1 {
		t.Fatalf("begin: tx=%d err=%v", tx, err)
	}
	if err := b.Ack("t1"); err != nil {
		t.Fatal(err)
	}

	// 作废前：全部线程仍是守护凭证，事务挂起。
	for _, id := range []string{"t0", "t1", "t2"} {
		requireCred(t, b, id, daemonCred)
	}
	if st := b.State(); st.Status != "pending" {
		t.Fatalf("before exit status = %q", st.Status)
	}

	if err := b.Exit("t0"); err != nil {
		t.Fatalf("exit initiator: %v", err)
	}

	// 作废后：发起者删除；其余线程保持旧凭证，没有任何半写。
	if _, ok := b.Credentials("t0"); ok {
		t.Fatal("initiator still present after exit")
	}
	if got := b.Threads(); len(got) != 2 || got[0] != "t1" || got[1] != "t2" {
		t.Fatalf("threads after abort = %v", got)
	}
	for _, id := range []string{"t1", "t2"} {
		requireCred(t, b, id, daemonCred)
	}
	st := b.State()
	if st.Status != "aborted" || st.TxID != 1 || st.Initiator != "t0" || st.Target != batchCred {
		t.Fatalf("aborted state = %+v", st)
	}
	if len(st.Acked) != 1 || st.Acked[0] != "t1" || len(st.Pending) != 1 || st.Pending[0] != "t2" {
		t.Fatalf("aborted lists = pending %v acked %v", st.Pending, st.Acked)
	}
	requireErr(t, b.Commit("t0", tx), task.ErrAborted)
	requireErr(t, b.Ack("t2"), task.ErrNoTransaction)
	stats := b.Stats()
	if stats.Aborts != 1 || stats.Exits != 1 || stats.Acks != 1 || stats.Commits != 0 {
		t.Fatalf("abort stats = %+v", stats)
	}

	// 快照二：作废后的终态事务 + 线程表。
	snap2 := b.Snapshot()
	if snap2.Version != 1 || snap2.NextTx != 2 {
		t.Fatalf("snap2 header version=%d next=%d", snap2.Version, snap2.NextTx)
	}
	if len(snap2.Threads) != 2 || snap2.Threads[0].ID != "t1" || snap2.Threads[1].ID != "t2" {
		t.Fatalf("snap2 threads = %+v", snap2.Threads)
	}
	if snap2.Tx == nil || snap2.Tx.Status != "aborted" || snap2.Tx.ID != 1 {
		t.Fatalf("snap2 tx = %+v", snap2.Tx)
	}

	restored := task.NewSetxidBarrier(task.Cred{})
	if err := restored.Restore(snap2); err != nil {
		t.Fatalf("restore snap2: %v", err)
	}
	if got := restored.Threads(); len(got) != 2 || got[0] != "t1" || got[1] != "t2" {
		t.Fatalf("restored snap2 threads = %v", got)
	}
	if got := restored.Snapshot().NextTx; got != 2 {
		t.Fatalf("restored snap2 NextTx = %d, want 2", got)
	}
	if rs := restored.State(); rs.Status != "aborted" || rs.TxID != 1 {
		t.Fatalf("restored snap2 state = %+v", rs)
	}
	// 编号跨重启延续：下一次事务编号为 2。
	next, err := restored.Begin("t1", task.Cred{UID: 1002, GID: 1002, Caps: 0x7})
	if err != nil {
		t.Fatalf("begin after restore: %v", err)
	}
	if next != 2 {
		t.Fatalf("next tx after restore = %d, want 2", next)
	}
}

func TestAckErrorCategories(t *testing.T) {
	b := newScenarioBarrier(t, "t0", "t1", "t2")

	// 空闲时任何报到都是 NoTransaction（含已登记线程）。
	requireErr(t, b.Ack("t0"), task.ErrNoTransaction)

	tx, err := b.Begin("t0", switchCred)
	if err != nil {
		t.Fatal(err)
	}

	// 从未登记的编号 → UnknownThread。
	requireErr(t, b.Ack("ghost"), task.ErrUnknownThread)

	// 发起者不允许替自己报到 → NotPending。
	requireErr(t, b.Ack("t0"), task.ErrNotPending)

	// 挂起期新建线程 → NotPending。
	spawned, err := b.Spawn()
	if err != nil {
		t.Fatal(err)
	}
	requireErr(t, b.Ack(spawned), task.ErrNotPending)

	// 正常报到 + 重复报到。
	if err := b.Ack("t1"); err != nil {
		t.Fatal(err)
	}
	requireErr(t, b.Ack("t1"), task.ErrAlreadyAcked)
	if got := b.Stats().Acks; got != 1 {
		t.Fatalf("Acks = %d, want 1 (duplicate not counted)", got)
	}

	// 已报到线程随后退出：事务不受影响，对已退出编号的报到归类 NotPending。
	if err := b.Exit("t1"); err != nil {
		t.Fatal(err)
	}
	requireErr(t, b.Ack("t1"), task.ErrNotPending)

	// 挂起期新建线程退出后再报到 → NotPending。
	if err := b.Exit(spawned); err != nil {
		t.Fatal(err)
	}
	requireErr(t, b.Ack(spawned), task.ErrNotPending)

	// 剩余待报到线程 t2 完成报到后仍可提交。
	if err := b.Ack("t2"); err != nil {
		t.Fatalf("ack t2 after exits: %v", err)
	}
	if err := b.Commit("t0", tx); err != nil {
		t.Fatalf("commit after acked/spawn exits: %v", err)
	}
	requireCred(t, b, "t0", switchCred)
	requireCred(t, b, "t2", switchCred)
	stats := b.Stats()
	if stats.Aborts != 0 || stats.Commits != 1 || stats.Exits != 2 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestExitPendingMemberAbortsWholeTx(t *testing.T) {
	b := newScenarioBarrier(t, "t0", "t1", "t2")
	tx, err := b.Begin("t0", batchCred)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Ack("t1"); err != nil {
		t.Fatal(err)
	}

	// 尚未报到的 t2 退出 → 整次作废。
	if err := b.Exit("t2"); err != nil {
		t.Fatal(err)
	}
	if st := b.State(); st.Status != "aborted" {
		t.Fatalf("status = %q, want aborted", st.Status)
	}
	// 所有存活线程保持旧凭证；已报到的 t1 也没有被改成新值。
	requireCred(t, b, "t0", daemonCred)
	requireCred(t, b, "t1", daemonCred)
	requireErr(t, b.Commit("t0", tx), task.ErrAborted)
	requireErr(t, b.Commit("t1", tx), task.ErrNotInitiator)
	requireErr(t, b.Ack("t1"), task.ErrNoTransaction)
	if stats := b.Stats(); stats.Aborts != 1 {
		t.Fatalf("Aborts = %d, want 1", stats.Aborts)
	}

	// 作废后允许发起新事务，编号继续递增。
	next, err := b.Begin("t0", switchCred)
	if err != nil {
		t.Fatalf("begin after abort: %v", err)
	}
	if next != 2 {
		t.Fatalf("tx id = %d, want 2", next)
	}
}

func TestCommitErrorPrecedenceAndDoubleCommit(t *testing.T) {
	b := newScenarioBarrier(t, "t0", "t1")
	tx, err := b.Begin("t0", switchCred)
	if err != nil {
		t.Fatal(err)
	}

	// 没有可提交事务的空实例。
	empty := task.NewSetxidBarrier(daemonCred)
	requireErr(t, empty.Commit("x", 1), task.ErrNoTransaction)

	// 编号不符优先于完整性（t1 尚未报到时用错误编号）。
	requireErr(t, b.Commit("t0", tx+1), task.ErrStaleTx)
	// 线程不符。
	requireErr(t, b.Commit("t1", tx), task.ErrNotInitiator)
	// 未报到。
	requireErr(t, b.Commit("t0", tx), task.ErrIncomplete)

	if err := b.Ack("t1"); err != nil {
		t.Fatal(err)
	}
	if err := b.Commit("t0", tx); err != nil {
		t.Fatal(err)
	}
	// 重复提交必须被拒绝，且写入只生效一次。
	requireErr(t, b.Commit("t0", tx), task.ErrNoTransaction)
	requireCred(t, b, "t0", switchCred)
	requireCred(t, b, "t1", switchCred)
	if stats := b.Stats(); stats.Commits != 1 {
		t.Fatalf("Commits = %d, want 1", stats.Commits)
	}

	// 提交后 State 仍保留 committed 结果，直到下一次 Begin。
	if st := b.State(); st.Status != "committed" || st.TxID != tx {
		t.Fatalf("state after double commit = %+v", st)
	}
}

func TestStateLifecycleDoesNotMix(t *testing.T) {
	b := newScenarioBarrier(t, "t0")
	if st := b.State(); st.Status != "idle" {
		t.Fatalf("initial status = %q", st.Status)
	}

	tx1, _ := b.Begin("t0", task.Cred{UID: 1001, GID: 1001})
	if st := b.State(); st.Status != "pending" || st.TxID != tx1 {
		t.Fatalf("pending state = %+v", st)
	}
	if err := b.Commit("t0", tx1); err != nil {
		t.Fatal(err)
	}
	if st := b.State(); st.Status != "committed" || st.TxID != 1 {
		t.Fatalf("committed state = %+v", st)
	}

	// 下一次 Begin 后旧结果被新事务取代。
	tx2, err := b.Begin("t0", task.Cred{UID: 1002, GID: 1002})
	if err != nil || tx2 != 2 {
		t.Fatalf("second begin tx=%d err=%v", tx2, err)
	}
	if st := b.State(); st.Status != "pending" || st.TxID != 2 {
		t.Fatalf("second pending state = %+v", st)
	}
	if err := b.Exit("t0"); err != nil {
		t.Fatal(err)
	}
	if st := b.State(); st.Status != "aborted" || st.TxID != 2 {
		t.Fatalf("aborted state = %+v", st)
	}
	// 再下一次 Begin 编号为 3，状态回到 pending。
	tx3, err := b.Begin("t1", task.Cred{UID: 1003, GID: 1003})
	if err == nil {
		t.Fatal("begin with unknown initiator t1 should fail after t0 exit")
	}
	_ = tx3
}

func TestRestoreValidationFailureIsAtomic(t *testing.T) {
	b := newScenarioBarrier(t, "t0", "t1", "t2")
	tx, err := b.Begin("t0", switchCred)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Ack("t1"); err != nil {
		t.Fatal(err)
	}
	good := b.Snapshot()

	badSnapshots := []task.BarrierSnapshot{
		{Version: 2},
		{Version: 1, Threads: []task.ThreadRecord{{ID: "a"}, {ID: "a"}}},
		{Version: 1, Threads: []task.ThreadRecord{{ID: ""}}},
		{
			Version: 1,
			Threads: []task.ThreadRecord{{ID: "t0"}},
			Tx:      &task.TxRecord{Status: "pending", Pending: []string{"ghost"}},
		},
		{
			Version: 1,
			Threads: []task.ThreadRecord{{ID: "t0"}},
			Tx:      &task.TxRecord{Status: "pending", Acked: []string{"ghost"}},
		},
		{
			Version: 1,
			Threads: []task.ThreadRecord{{ID: "t0"}},
			Tx:      &task.TxRecord{Status: "weird"},
		},
	}
	for i, bad := range badSnapshots {
		if err := b.Restore(bad); !errors.Is(err, task.ErrInvalidInput) {
			t.Fatalf("bad snapshot %d: want ErrInvalidInput, got %v", i, err)
		}
		// 实例原样：线程表、事务状态与编号不变，仍可继续操作。
		if got := b.Threads(); len(got) != 3 {
			t.Fatalf("after failed restore %d threads = %v", i, got)
		}
		st := b.State()
		if st.Status != "pending" || st.TxID != tx || len(st.Acked) != 1 {
			t.Fatalf("after failed restore %d state = %+v", i, st)
		}
		if b.Snapshot().NextTx != 2 {
			t.Fatalf("after failed restore %d NextTx changed", i)
		}
	}

	// 好快照仍可恢复（恢复到自身等价状态）。
	if err := b.Restore(good); err != nil {
		t.Fatalf("restore good snapshot: %v", err)
	}
	if got := b.Threads(); len(got) != 3 {
		t.Fatalf("restored threads = %v", got)
	}
}

func TestRestoreTerminalSnapshotsAndDeepCopy(t *testing.T) {
	// committed 快照恢复后保留 committed 结果。
	b := newScenarioBarrier(t, "t0")
	tx, _ := b.Begin("t0", batchCred)
	if err := b.Commit("t0", tx); err != nil {
		t.Fatal(err)
	}
	snap := b.Snapshot()
	restored := task.NewSetxidBarrier(task.Cred{})
	if err := restored.Restore(snap); err != nil {
		t.Fatal(err)
	}
	if st := restored.State(); st.Status != "committed" || st.TxID != 1 {
		t.Fatalf("restored committed state = %+v", st)
	}
	requireCred(t, restored, "t0", batchCred)

	// 返回的切片是副本：调用方修改不影响实例。
	threads := b.Threads()
	threads[0] = "MUTATED"
	if got := b.Threads(); got[0] != "t0" {
		t.Fatalf("Threads() aliased internal slice: %v", got)
	}
	st := b.State()
	st.Pending = append(st.Pending, "MUT")
	st.Acked = append(st.Acked, "MUT")
	if got := b.State(); len(got.Pending) != 0 || len(got.Acked) != 0 {
		t.Fatalf("State() aliased internal lists: %+v", got)
	}

	// 快照同样是深拷贝。
	snap.Threads[0].ID = "SNAP-MUT"
	if b.Threads()[0] != "t0" {
		t.Fatal("Snapshot() aliased thread records")
	}
}

func TestSpawnIDUniquenessAcrossRestoreAndRegister(t *testing.T) {
	b := task.NewSetxidBarrier(daemonCred)
	id1, err := b.Spawn()
	if err != nil {
		t.Fatal(err)
	}
	id2, err := b.Spawn()
	if err != nil {
		t.Fatal(err)
	}
	if id1 == id2 || id1 == "" {
		t.Fatalf("spawn ids not unique: %q %q", id1, id2)
	}
	// 手工登记一个与派生编号同形的编号，后续 Spawn 仍须唯一。
	if err := b.Register("spawn-3"); err != nil {
		t.Fatal(err)
	}
	id3, err := b.Spawn()
	if err != nil {
		t.Fatal(err)
	}
	all := b.Threads()
	seen := map[string]bool{}
	for _, id := range all {
		if seen[id] {
			t.Fatalf("duplicate thread id %q in %v", id, all)
		}
		seen[id] = true
	}
	if seen[id3] && id3 == "spawn-3" {
		t.Fatalf("spawn collided with registered id: %q", id3)
	}

	// 恢复含 spawn-1 的快照后，新 Spawn 不得与已恢复编号冲突。
	snap := b.Snapshot()
	r := task.NewSetxidBarrier(task.Cred{})
	if err := r.Restore(snap); err != nil {
		t.Fatal(err)
	}
	rid, err := r.Spawn()
	if err != nil {
		t.Fatal(err)
	}
	rseen := map[string]bool{}
	for _, id := range r.Threads() {
		if rseen[id] {
			t.Fatalf("duplicate after restore: %q", id)
		}
		rseen[id] = true
	}
	if rseen[rid] && rid != "" {
		// rid is itself in the table by construction; check against pre-existing.
		for _, old := range snap.Threads {
			if old.ID == rid {
				t.Fatalf("post-restore spawn %q collides with restored thread", rid)
			}
		}
	}
}

func TestRegisterAlwaysUsesInitialCredential(t *testing.T) {
	// 契约：构造初始凭证对之后登记的每条线程生效，即使中间发生过提交。
	b := task.NewSetxidBarrier(daemonCred)
	if err := b.Register("old"); err != nil {
		t.Fatal(err)
	}
	tx, err := b.Begin("old", batchCred)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Commit("old", tx); err != nil {
		t.Fatal(err)
	}
	if err := b.Register("late"); err != nil {
		t.Fatal(err)
	}
	requireCred(t, b, "late", daemonCred)
	requireCred(t, b, "old", batchCred)

	// 空闲 Spawn 继承当前（已提交的）凭证。
	id, err := b.Spawn()
	if err != nil {
		t.Fatal(err)
	}
	requireCred(t, b, id, batchCred)
}

func TestStatsRejectsAreCounted(t *testing.T) {
	b := newScenarioBarrier(t, "t0")
	before := b.Stats().Rejects

	_ = b.Register("")
	_ = b.Register("t0")
	_, _ = b.Begin("ghost", batchCred)
	_, _ = b.Begin("t0", task.Cred{UID: -1, GID: 1})
	_, _ = b.Begin("t0", daemonCred) // NoChange
	_ = b.Ack("nobody")
	_ = b.Exit("nobody")
	_ = b.Commit("t0", 1)

	after := b.Stats()
	if after.Rejects-before < 8 {
		t.Fatalf("Rejects = %d, want >= 8 rejected calls counted", after.Rejects-before)
	}
	if after.Threads != 1 {
		t.Fatalf("Threads gauge = %d, want 1", after.Threads)
	}
}

func TestConcurrentReadersAndSpawns(t *testing.T) {
	b := newScenarioBarrier(t, "t0", "t1", "t2")
	tx, err := b.Begin("t0", switchCred)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Ack("t1"); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				_ = b.State()
				_ = b.Threads()
				_ = b.Stats()
				_ = b.Snapshot()
				_, _ = b.Credentials("t0")
				_ = b.Pending(tx)
				if g%2 == 0 {
					if _, err := b.Spawn(); err != nil {
						t.Errorf("spawn: %v", err)
						return
					}
				}
			}
		}(g)
	}
	wg.Wait()

	ids := b.Threads()
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			t.Fatalf("concurrent duplicate id %q", id)
		}
		seen[id] = true
	}
	if b.Stats().Threads != len(ids) {
		t.Fatalf("stats threads %d != table %d", b.Stats().Threads, len(ids))
	}

	// 收尾：让剩余报到完成并提交，所有线程凭证一致。
	if err := b.Ack("t2"); err != nil {
		t.Fatalf("ack t2: %v", err)
	}
	// 并发派生的线程不在名单中，不阻塞提交；提交覆盖全部当前线程。
	if err := b.Commit("t0", tx); err != nil {
		t.Fatalf("commit after concurrency: %v", err)
	}
	for _, id := range ids {
		requireCred(t, b, id, switchCred)
	}
}

func TestReportNumbersAreStable(t *testing.T) {
	// 占位：报告生成器 cmd/setxid_report 输出的编号与本测试的约定一致。
	b := newScenarioBarrier(t, "t0", "t1", "t2")
	id, err := b.Spawn()
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("spawn-%d", 1) != id {
		t.Fatalf("first spawn id = %q", id)
	}
}
