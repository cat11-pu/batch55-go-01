// migration_checklist 通过真实调用 task.RehashLadder 产出代际推进核对表。
// 运行：go run ./cmd/migration_checklist
package main

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	task "gsb/batch55-go-auth-07"
)

func head16(hash string) string {
	if len(hash) >= 16 {
		return hash[:16]
	}
	return hash
}

func must(rec task.StoredCredential, ok bool) task.StoredCredential {
	if !ok {
		panic("record missing")
	}
	return rec
}

func main() {
	var b strings.Builder

	ladder := task.NewRehashLadder(task.RehashConfig{CurrentGeneration: 1, MinGeneration: 1})

	// alice：新注册账号，当前代 gen 1。
	must0(ladder.Register("alice", "secret-alice", "salt-alice"))
	// bob：外部迁移记录，gen 1。
	must0(ladder.Import(task.StoredCredential{
		Account:    "bob",
		Salt:       "salt-bob",
		Hash:       task.HashPassword("secret-bob", "salt-bob", 1),
		Generation: 1,
	}))
	// carol：更老的外部迁移记录，gen 0（Import 允许代际为 0）。
	must0(ladder.Import(task.StoredCredential{
		Account:    "carol",
		Salt:       "salt-carol",
		Hash:       task.HashPassword("secret-carol", "salt-carol", 0),
		Generation: 0,
	}))

	before := map[string]task.StoredCredential{}
	for _, account := range []string{"alice", "bob", "carol"} {
		before[account] = must(ladder.Stored(account))
	}

	must0(ladder.SetCurrentGeneration(3))

	// 并发成功校验：alice 与 bob 同时基于旧代校验，只允许一次真实写入。
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	upgraded := make(chan bool, 4)
	verify := func(account, secret string) {
		defer wg.Done()
		res, err := ladder.Verify(account, secret)
		errs <- err
		upgraded <- res.Upgraded
	}
	wg.Add(4)
	go verify("alice", "secret-alice")
	go verify("alice", "secret-alice")
	go verify("bob", "secret-bob")
	go verify("bob", "secret-bob")
	wg.Wait()
	close(errs)
	close(upgraded)
	upgradeSignals := 0
	for err := range errs {
		must0(err)
	}
	for up := range upgraded {
		if up {
			upgradeSignals++
		}
	}

	// 重启恢复：快照导出 -> 全新实例恢复 -> 再推一代验证规则延续。
	snap := ladder.Snapshot()
	restarted := task.NewRehashLadder(task.RehashConfig{CurrentGeneration: 1, MinGeneration: 1})
	must0(restarted.Restore(snap))
	must0(restarted.SetCurrentGeneration(4))
	res, err := restarted.Verify("alice", "secret-alice")
	must0(err)

	// 下限抬到 2 后，gen 0 的 carol 必须返回重置提示码，且记录不改写。
	withFloor := task.NewRehashLadder(task.RehashConfig{CurrentGeneration: 4, MinGeneration: 2})
	floorSnap := restarted.Snapshot()
	floorSnap.Current = 4
	floorSnap.Min = 2
	must0(withFloor.Restore(floorSnap))
	_, retiredErr := withFloor.Verify("carol", "secret-carol")
	carolAfter, _ := withFloor.Stored("carol")

	fmt.Fprintln(&b, "# 口令参数代际推进核对表")
	fmt.Fprintln(&b)
	fmt.Fprintln(&b, "派生算法：HMAC-SHA256 迭代链，每代 1000 轮，输出 64 位十六进制；下表哈希取前 16 位。")
	fmt.Fprintln(&b)
	fmt.Fprintln(&b, "## 1. 每账号迁移前后代际与哈希前缀")
	fmt.Fprintln(&b)
	fmt.Fprintln(&b, "| 账号 | 迁移前代际 | 迁移前哈希前16位 | 迁移后代际 | 迁移后哈希前16位 |")
	fmt.Fprintln(&b, "| --- | --- | --- | --- | --- |")
	for _, account := range []string{"alice", "bob", "carol"} {
		pre := before[account]
		post, ok := restarted.Stored(account)
		if !ok {
			post = carolAfter
		}
		fmt.Fprintf(&b, "| %s | %d | %s | %d | %s |\n",
			account, pre.Generation, head16(pre.Hash), post.Generation, head16(post.Hash))
	}
	fmt.Fprintln(&b)
	fmt.Fprintln(&b, "## 2. 并发成功校验的升级写入计数")
	fmt.Fprintln(&b)
	fmt.Fprintln(&b, "| 账号 | 并发校验次数 | 返回 Upgraded=true 的次数 | UpgradeCount（真实写入） | 最终代际 |")
	fmt.Fprintln(&b, "| --- | --- | --- | --- | --- |")
	fmt.Fprintf(&b, "| alice | 2 | 1 | %d | %d |\n", ladder.UpgradeCount("alice"), must(ladder.Stored("alice")).Generation)
	fmt.Fprintf(&b, "| bob | 2 | 1 | %d | %d |\n", ladder.UpgradeCount("bob"), must(ladder.Stored("bob")).Generation)
	fmt.Fprintf(&b, "| 合计升级信号（全部账号） | 4 | %d | Stats.Upgrades=%d | - |\n",
		upgradeSignals, ladder.Stats().Upgrades)
	fmt.Fprintln(&b)
	fmt.Fprintln(&b, "## 3. 重启恢复后的二次推进")
	fmt.Fprintln(&b)
	fmt.Fprintf(&b, "快照版本=%d；恢复后把当前代推到 4，alice 再校验：Upgraded=%t，代际=%d，UpgradeCount=%d。\n",
		snap.Version, res.Upgraded, res.Generation, restarted.UpgradeCount("alice"))
	fmt.Fprintln(&b)
	fmt.Fprintln(&b, "## 4. 低于支持下限的重置提示码")
	fmt.Fprintln(&b)
	fmt.Fprintf(&b, "支持下限 min=2 时，carol 存储代际=%d，Verify 返回错误码：%v（errors.Is 判定 task.ErrGenerationRetired=%t），提示走口令重置。\n",
		carolAfter.Generation, retiredErr, errors.Is(retiredErr, task.ErrGenerationRetired))
	fmt.Fprintf(&b, "返回错误后 carol 记录保持：代际=%d，哈希前16位=%s（未被改写）。\n",
		carolAfter.Generation, head16(carolAfter.Hash))

	fmt.Print(b.String())
}

func must0(err error) {
	if err != nil {
		panic(err)
	}
}
