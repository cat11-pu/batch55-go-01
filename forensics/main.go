// 名字复用取证程序：复现删除重建、钉扎校验、并发创建与快照恢复。
// 仅依赖标准库与本模块，输出一份可复核的取证记录。
package main

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	task "gsb/batch55-go-sys-16"
)

func main() {
	fmt.Println("================ 名字复用取证记录 ================")

	// ---- 证据 1 & 2：删除 data(u1)，以 u2 重建，再用钉扎 u1 打开 ----
	b := task.NewDeviceIdentityBinding()
	must(b.Create("data", "u1"), "Create(data, u1)")

	must(b.Delete("data"), "Delete(data)")

	ts, ok := b.Tombstone("u1")
	fmt.Printf("[墓碑] u1 存在=%v 名字=%q 删除序号=%d\n", ok, ts.Name, ts.DeleteSeq)

	if err := b.Create("data", "u1"); errors.Is(err, task.ErrUuidTaken) {
		fmt.Printf("[墓碑占用] 用已删除的 u1 重建 -> %v（uuid 永不释放）\n", err)
	} else {
		fmt.Printf("[异常] 墓碑 uuid 重建未被拒绝: %v\n", err)
	}

	must(b.Create("data", "u2"), "Create(data, u2) 同名换新 uuid 重建")

	if _, err := b.Open("data", "u1"); errors.Is(err, task.ErrUuidMismatch) {
		fmt.Printf("[钉扎校验] 名字 data 解析成功但钉扎 u1 与当前 u2 不一致 -> 错误码 %v\n", err)
	} else {
		fmt.Printf("[异常] 钉扎不一致未返回 ErrUuidMismatch: %v\n", err)
	}

	dev, err := b.Open("data", "u2")
	must(err, "Open(data, u2) 正确钉扎")
	fmt.Printf("[正确打开] 设备 %+v，OpenCount(data)=%d（失败打开不计）\n", dev, b.OpenCount("data"))

	if _, err := b.Open("data", "u1"); errors.Is(err, task.ErrUuidMismatch) {
		fmt.Printf("[无回落] 再次用旧 uuid u1 打开仍 -> %v，OpenCount(data)=%d\n", err, b.OpenCount("data"))
	}

	// 已删除设备不能再被打开或再次删除（用另一台设备演示删除路径）。
	must(b.Create("tmp", "u9"), "Create(tmp, u9)")
	must(b.Delete("tmp"), "Delete(tmp)")
	if _, err := b.Open("tmp", "u9"); errors.Is(err, task.ErrUnknownName) {
		fmt.Printf("[删除后打开] Open(tmp, u9) -> %v\n", err)
	}
	if err := b.Delete("tmp"); errors.Is(err, task.ErrUnknownName) {
		fmt.Printf("[重复删除] 再次 Delete(tmp) -> %v\n", err)
	}

	// ---- 证据 3：同名并发创建，恰好一个成功 ----
	cb := task.NewDeviceIdentityBinding()
	const goroutines = 16
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]error, goroutines)
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		i := i
		go func() {
			defer wg.Done()
			<-start
			results[i] = cb.Create("shared", fmt.Sprintf("cu%d", i))
		}()
	}
	close(start)
	wg.Wait()

	var success, busy, other int
	for _, err := range results {
		switch {
		case err == nil:
			success++
		case errors.Is(err, task.ErrNameBusy):
			busy++
		default:
			other++
			fmt.Printf("[异常] 并发创建出现非预期错误: %v\n", err)
		}
	}
	list := cb.List()
	emptyUUID := false
	for _, d := range list {
		if d.UUID == "" {
			emptyUUID = true
		}
	}
	fmt.Printf("[并发创建] 成功=%d ErrNameBusy=%d 其他=%d；List 条数=%d；存在空 uuid 条目=%v\n",
		success, busy, other, len(list), emptyUUID)
	for _, d := range list {
		fmt.Printf("           List 条目: name=%q uuid=%q\n", d.Name, d.UUID)
	}

	// ---- 证据 4：快照恢复前后 UUIDs 逐项比对 ----
	sb := task.NewDeviceIdentityBinding()
	must(sb.Create("vol-a", "ua"), "Create(vol-a, ua)")
	must(sb.Create("vol-b", "ub"), "Create(vol-b, ub)")
	if _, err := sb.Open("vol-a", "ua"); err != nil {
		fmt.Printf("[异常] 打开 vol-a: %v\n", err)
	}
	must(sb.Delete("vol-b"), "Delete(vol-b) 留下 ub 墓碑")
	must(sb.Create("vol-c", "uc"), "Create(vol-c, uc)")

	before := sb.UUIDs()
	snap := sb.Snapshot()

	dst := task.NewDeviceIdentityBinding()
	must(dst.Restore(snap), "Restore(snapshot v1)")
	after := dst.UUIDs()

	fmt.Printf("[快照] 版本=%d 设备数=%d 墓碑数=%d 删除序号=%d 打开计数 vol-a=%d\n",
		snap.Version, len(snap.Devices), len(snap.Tombstones), snap.Deletions, snap.Opens["vol-a"])
	fmt.Printf("[UUIDs] 恢复前=%v\n", before)
	fmt.Printf("[UUIDs] 恢复后=%v\n", after)

	maxLen := len(before)
	if len(after) > maxLen {
		maxLen = len(after)
	}
	allMatch := len(before) == len(after)
	for i := 0; i < maxLen; i++ {
		var x, y string
		hasX, hasY := i < len(before), i < len(after)
		if hasX {
			x = before[i]
		}
		if hasY {
			y = after[i]
		}
		match := hasX && hasY && x == y
		if !match {
			allMatch = false
		}
		fmt.Printf("        逐项[%d] 前=%q 后=%q 一致=%v\n", i, x, y, match)
	}
	fmt.Printf("[结论] UUIDs 逐项完全一致=%v；恢复后 Open(vol-a,ua) 可打开=%v；List 条数=%d\n",
		allMatch, canOpen(dst, "vol-a", "ua"), len(dst.List()))

	if err := dst.Restore(task.BindingSnapshot{Version: 2}); errors.Is(err, task.ErrInvalidInput) {
		fmt.Printf("[版本闸门] Restore(v2) -> %v\n", err)
	}

	fmt.Println("================ 取证结束 ================")
}

func must(err error, action string) {
	if err != nil {
		fmt.Printf("[致命] %s 失败: %v\n", action, err)
		panic(strings.Join([]string{action, err.Error()}, ": "))
	}
}

func canOpen(b *task.DeviceIdentityBinding, name, uuid string) bool {
	_, err := b.Open(name, uuid)
	return err == nil
}
