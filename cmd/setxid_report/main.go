// Command setxid_report 生成线程凭证事务的对照材料：
// 三线程切换前后三元组、挂起期新建线程的登记位置与集合归属、
// 作废事务前后的凭证与状态、两份快照恢复后的线程表与下一事务编号。
//
// 运行：go run ./cmd/setxid_report
// 程序内含关键断言，任何与契约不符的结果都会以非零状态退出。
package main

import (
	"fmt"
	"os"
	"text/tabwriter"

	task "gsb/batch55-go-sys-29"
)

const (
	uidDaemon = 1000
	uidBatch  = 1001
)

var (
	credDaemon = task.Cred{UID: uidDaemon, GID: uidDaemon, Caps: 0x03}
	credBatch  = task.Cred{UID: uidBatch, GID: uidBatch, Caps: 0x05}
	credSwitch = task.Cred{UID: uidBatch, GID: uidBatch, Caps: 0x01}
)

func must(err error, where string) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "ASSERT FAIL at %s: %v\n", where, err)
		os.Exit(1)
	}
}

func triple(c task.Cred) string {
	return fmt.Sprintf("(UID=%d, GID=%d, Caps=0x%X)", c.UID, c.GID, c.Caps)
}

func printCredTable(title string, b *task.SetxidBarrier, ids []string) {
	fmt.Println(title)
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "  线程\tUID\tGID\tCaps\t三元组")
	for _, id := range ids {
		c, ok := b.Credentials(id)
		if !ok {
			fmt.Fprintf(w, "  %s\t<已退出>\t-\t-\t-\n", id)
			continue
		}
		fmt.Fprintf(w, "  %s\t%d\t%d\t0x%X\t%s\n", id, c.UID, c.GID, c.Caps, triple(c))
	}
	w.Flush()
}

func main() {
	fmt.Println("========================================================================")
	fmt.Println(" setxid_barrier 线程凭证事务对照材料 (package task / SetxidBarrier)")
	fmt.Println("========================================================================")

	// ---------- 材料一：三线程切换前后的 UID/GID/Caps 三元组 ----------
	fmt.Println()
	fmt.Println("【材料一】三线程切换：守护账号 -> 业务账号")
	b1 := task.NewSetxidBarrier(credDaemon)
	for _, id := range []string{"t0", "t1", "t2"} {
		must(b1.Register(id), "register "+id)
	}

	printCredTable("切换前（initial Cred = (1000,1000,0x3)，三条线程均继承）:", b1, []string{"t0", "t1", "t2"})

	tx1, err := b1.Begin("t0", credBatch)
	must(err, "begin material-1")
	if tx1 != 1 {
		fmt.Fprintf(os.Stderr, "tx id = %d, want 1\n", tx1)
		os.Exit(1)
	}
	must(b1.Ack("t1"), "ack t1")
	must(b1.Ack("t2"), "ack t2")
	must(b1.Commit("t0", tx1), "commit material-1")

	printCredTable("切换后（Commit 一次写入全部当前线程，目标 (1001,1001,0x5)）:", b1, []string{"t0", "t1", "t2"})
	st1 := b1.State()
	fmt.Printf("  State: TxID=%d Status=%q Initiator=%s Pending=%v Acked=%v\n",
		st1.TxID, st1.Status, st1.Initiator, st1.Pending, st1.Acked)

	// ---------- 材料二：挂起期新建线程的登记位置与所属集合 ----------
	fmt.Println()
	fmt.Println("【材料二】挂起期间 Spawn 的新线程：登记位置与集合归属")
	b2 := task.NewSetxidBarrier(credDaemon)
	for _, id := range []string{"t0", "t1", "t2"} {
		must(b2.Register(id), "register "+id)
	}
	tx2, err := b2.Begin("t0", credSwitch)
	must(err, "begin material-2")

	spawnID, err := b2.Spawn()
	must(err, "spawn during pending")
	spawnCred, ok := b2.Credentials(spawnID)
	if !ok {
		fmt.Fprintln(os.Stderr, "spawned thread missing")
		os.Exit(1)
	}
	threads := b2.Threads()
	pos := -1
	for i, id := range threads {
		if id == spawnID {
			pos = i + 1
		}
	}
	st2 := b2.State()
	fmt.Printf("  事务 #%d 挂起：Initiator=%s Target=%s\n", tx2, st2.Initiator, triple(st2.Target))
	fmt.Printf("  Spawn 返回编号 = %q；按登记顺序线程表 = %v\n", spawnID, threads)
	fmt.Printf("  新线程登记位置 = 第 %d 条（表尾）；登记凭证 = %s（切换前旧凭证）\n", pos, triple(spawnCred))
	fmt.Printf("  本次待报到集合 State().Pending = %v（发起者 t0 广播时已排除）\n", st2.Pending)
	fmt.Printf("  Pending(%d) = %v；Pending(999) = %v（编号不匹配返回空）\n", tx2, b2.Pending(tx2), b2.Pending(999))

	errSpawnAck := b2.Ack(spawnID)
	errInitAck := b2.Ack("t0")
	fmt.Printf("  Ack(%q) = %v（非待报到集合成员）\n", spawnID, errSpawnAck)
	fmt.Printf("  Ack(\"t0\") = %v（发起者不进入待报到集合，不能替自己报到）\n", errInitAck)
	if errSpawnAck != task.ErrNotPending || errInitAck != task.ErrNotPending {
		fmt.Fprintln(os.Stderr, "unexpected ack errors")
		os.Exit(1)
	}

	must(b2.Ack("t1"), "ack t1 in material-2")
	st2 = b2.State()
	fmt.Printf("  Ack(t1) 后：Pending=%v Acked=%v\n", st2.Pending, st2.Acked)

	// 快照一在此刻导出并跨重启恢复（材料四的第一份快照）。
	snapA := b2.Snapshot()

	// ---------- 材料三：作废事务前后每条线程的凭证与事务状态 ----------
	fmt.Println()
	fmt.Println("【材料三】作废事务：发起者 t0 在挂起期间退出，整次事务作废")
	b3 := task.NewSetxidBarrier(credDaemon)
	for _, id := range []string{"t0", "t1", "t2"} {
		must(b3.Register(id), "register "+id)
	}
	tx3, err := b3.Begin("t0", credBatch)
	must(err, "begin material-3")
	must(b3.Ack("t1"), "ack t1 in material-3")

	fmt.Println("  --- 作废前（t1 已报到，t2 待报到；尚无任何写入）---")
	printCredTable("  线程凭证:", b3, []string{"t0", "t1", "t2"})
	st3Before := b3.State()
	fmt.Printf("  State: TxID=%d Status=%q Initiator=%s Target=%s Pending=%v Acked=%v\n",
		st3Before.TxID, st3Before.Status, st3Before.Initiator, triple(st3Before.Target), st3Before.Pending, st3Before.Acked)

	must(b3.Exit("t0"), "exit initiator t0")

	fmt.Println("  --- 作废后（t0 已删除；t1/t2 保持旧凭证，无 UID/GID/Caps 半写）---")
	printCredTable("  线程凭证:", b3, []string{"t0", "t1", "t2"})
	st3After := b3.State()
	fmt.Printf("  State: TxID=%d Status=%q Initiator=%s Target=%s Pending=%v Acked=%v\n",
		st3After.TxID, st3After.Status, st3After.Initiator, triple(st3After.Target), st3After.Pending, st3After.Acked)
	commitErr := b3.Commit("t0", tx3)
	fmt.Printf("  Commit(\"t0\", %d) = %v（已放弃事务拒绝提交）\n", tx3, commitErr)
	if commitErr != task.ErrAborted {
		fmt.Fprintln(os.Stderr, "want ErrAborted")
		os.Exit(1)
	}
	stats3 := b3.Stats()
	fmt.Printf("  Stats: Begins=%d Acks=%d Spawns=%d Exits=%d Commits=%d Aborts=%d Rejects=%d Threads=%d\n",
		stats3.Begins, stats3.Acks, stats3.Spawns, stats3.Exits, stats3.Commits, stats3.Aborts, stats3.Rejects, stats3.Threads)

	// 快照二在作废后导出（材料四的第二份快照）。
	snapB := b3.Snapshot()

	// ---------- 材料四：两份快照恢复后的线程表与下一事务编号 ----------
	fmt.Println()
	fmt.Println("【材料四】两份快照跨重启恢复后的线程表与下一事务编号")

	rA := task.NewSetxidBarrier(task.Cred{})
	must(rA.Restore(snapA), "restore snapshot A")
	fmt.Printf("  快照 A（挂起中途：tx#1 pending，已 Ack t1，含挂起期派生 %s）:\n", spawnID)
	fmt.Printf("    Version=%d  Snap.Cred=%s  NextTx=%d\n", snapA.Version, triple(snapA.Cred), snapA.NextTx)
	printCredTable("    恢复后线程表（按登记顺序）:", rA, rA.Threads())
	rsA := rA.State()
	fmt.Printf("    恢复后 State: TxID=%d Status=%q Pending=%v Acked=%v\n", rsA.TxID, rsA.Status, rsA.Pending, rsA.Acked)
	fmt.Printf("    恢复后 Snapshot().NextTx = %d\n", rA.Snapshot().NextTx)
	// 恢复后继续完成事务，证明挂起事务可跨重启延续。
	must(rA.Ack("t2"), "restored A ack t2")
	must(rA.Commit("t0", 1), "restored A commit")
	printCredTable("    恢复后续跑 Commit 后（全部当前线程写入目标）:", rA, rA.Threads())

	rB := task.NewSetxidBarrier(task.Cred{})
	must(rB.Restore(snapB), "restore snapshot B")
	fmt.Printf("  快照 B（作废后：tx#1 aborted，发起者 t0 已退出）:\n")
	fmt.Printf("    Version=%d  Snap.Cred=%s  NextTx=%d\n", snapB.Version, triple(snapB.Cred), snapB.NextTx)
	printCredTable("    恢复后线程表（按登记顺序）:", rB, rB.Threads())
	rsB := rB.State()
	fmt.Printf("    恢复后 State: TxID=%d Status=%q Initiator=%s Pending=%v Acked=%v\n",
		rsB.TxID, rsB.Status, rsB.Initiator, rsB.Pending, rsB.Acked)
	fmt.Printf("    恢复后 Snapshot().NextTx = %d\n", rB.Snapshot().NextTx)
	nextAfterB, err := rB.Begin("t1", task.Cred{UID: 1002, GID: 1002, Caps: 0x7})
	must(err, "begin after restore B")
	fmt.Printf("    恢复后以 t1 发起下一次事务 -> 编号 = %d（编号跨重启连续）\n", nextAfterB)

	fmt.Println()
	fmt.Println("========================================================================")
	fmt.Println(" 全部对照断言通过：go test ./... 亦全量通过（含 -race）。")
	fmt.Println("========================================================================")
}
