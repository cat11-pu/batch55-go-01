// Command selfcheck 在真实 ArgvScreen 上验证并发登记/裁决互斥、
// 计数整次累加、快照排序与 JSON 跨重启恢复后的裁决一致性。
// 建议用 `go run -race ./cmd/selfcheck` 运行。
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	task "gsb/batch55-go-vuln-06"
)

func main() {
	screen := task.NewScreen(task.Policy{MaxArgs: 8, MaxArgLen: 64})
	must(screen.RegisterCommand("git", task.Spec{MaxArgs: 4}))
	must(screen.RegisterCommand("tar", task.Spec{}))

	var expectedChecks int64
	var wg sync.WaitGroup

	// 并发登记：每个 goroutine 登记自己的闭集命令，并验证重复登记错误。
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				name := fmt.Sprintf("cmd-%d-%02d", g, i)
				must(screen.RegisterCommand(name, task.Spec{}))
				if err := screen.RegisterCommand(name, task.Spec{}); !errors.Is(err, task.ErrDuplicateCommand) {
					fail("duplicate register %s: want ErrDuplicateCommand, got %v", name, err)
				}
				atomic.AddInt64(&expectedChecks, 1)
				verdict, err := screen.Check([]string{name, "a", "b"})
				if err != nil || verdict.Normalized != name || verdict.Index != -1 {
					fail("check registered %s: v=%+v err=%v", name, verdict, err)
				}
			}
		}(g)
	}

	// 并发裁决：覆盖放行、元字符、未登记、长度超限四类路径。
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				atomic.AddInt64(&expectedChecks, 1)
				switch i % 4 {
				case 0:
					verdict, err := screen.Check([]string{"git", "status", "--short"})
					if err != nil || verdict.Index != -1 {
						fail("concurrent git happy: v=%+v err=%v", verdict, err)
					}
				case 1:
					_, err := screen.Check([]string{"git", "log", "a;b"})
					if !errors.Is(err, task.ErrShellMetachar) {
						fail("concurrent meta: want ErrShellMetachar, got %v", err)
					}
				case 2:
					_, err := screen.Check([]string{"curl", "-s", "https://example"})
					if !errors.Is(err, task.ErrCommandNotAllowed) {
						fail("concurrent unknown: want ErrCommandNotAllowed, got %v", err)
					}
				case 3:
					_, err := screen.Check([]string{"git", strings.Repeat("x", 65)})
					if !errors.Is(err, task.ErrArgQuota) {
						fail("concurrent length quota: want ErrArgQuota, got %v", err)
					}
				}
			}
		}()
	}

	// 并发快照：版本必须为 1 且记录按名排序。
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			snap, err := screen.Snapshot()
			if err != nil || snap.Version != 1 {
				fail("snapshot: snap=%+v err=%v", snap, err)
			}
			for j := 1; j < len(snap.Commands); j++ {
				if snap.Commands[j-1].Name >= snap.Commands[j].Name {
					fail("snapshot not sorted: %+v", snap.Commands)
				}
			}
			_, _ = screen.Limits()
			_ = screen.Stats()
		}
	}()

	wg.Wait()

	stats := screen.Stats()
	if stats.Checks != int(expectedChecks) {
		fail("check count mismatch: stats.Checks=%d expected=%d", stats.Checks, expectedChecks)
	}
	if stats.Allowed+stats.Denied != stats.Checks {
		fail("stats invariant broken: %+v", stats)
	}
	fmt.Printf("[1] concurrency OK: checks=%d allowed=%d denied=%d\n",
		stats.Checks, stats.Allowed, stats.Denied)

	// 快照 -> JSON（模拟跨重启落盘）-> 新屏幕 Restore，裁决结果必须一致。
	snap, err := screen.Snapshot()
	must(err)
	data, err := json.Marshal(snap)
	must(err)
	var persisted task.ScreenState
	must(json.Unmarshal(data, &persisted))

	restarted := task.NewScreen(task.Policy{MaxArgs: 8, MaxArgLen: 64})
	must(restarted.Restore(persisted))
	if !restarted.Allowed("cmd-0-00") || !restarted.Allowed("git") || restarted.Allowed("curl") {
		fail("restored whitelist mismatch")
	}

	battery := [][]string{
		{"git", "status", "--short"},
		{"git", "a", "b", "c", "d", "e"},
		{"git", "a;b"},
		{"git", strings.Repeat("x", 65)},
		{"curl"},
		{"cmd-3-27", "x"},
		{"cmd-7-49", "a", "b"},
		{"tar", "-cf", "a.tar", "dir"},
		{"/bin/sh", "-c", "id"},
	}
	for _, argv := range battery {
		v1, e1 := screen.Check(argv)
		v2, e2 := restarted.Check(argv)
		if !sameError(e1, e2) || v1 != v2 {
			fail("post-restore divergence for %q:\n before v=%+v err=%v\n after  v=%+v err=%v",
				argv, v1, e1, v2, e2)
		}
	}
	fmt.Printf("[2] snapshot/JSON restore OK: %d records, verdicts identical\n", len(persisted.Commands))

	// 版本不符必须 ErrStateMismatch，且不得改动现有白名单。
	before := screen.Stats()
	if err := screen.Restore(task.ScreenState{Version: 2, Commands: []task.CommandRecord{{Name: "hack"}}}); !errors.Is(err, task.ErrStateMismatch) {
		fail("version mismatch: want ErrStateMismatch, got %v", err)
	}
	if screen.Allowed("hack") || !screen.Allowed("git") {
		fail("failed Restore mutated whitelist")
	}
	if screen.Stats() != before {
		fail("Restore(version mismatch) changed stats")
	}
	fmt.Println("[3] version mismatch rejected without mutation OK")

	// 并发 Restore 与 Check 互斥：在稳定的 git 白名单上反复恢复同一快照并裁决。
	stable := task.NewScreen(task.Policy{})
	must(stable.RegisterCommand("git", task.Spec{}))
	gitSnap, err := stable.Snapshot()
	must(err)
	var stableChecks int64
	var rwg sync.WaitGroup
	for g := 0; g < 4; g++ {
		rwg.Add(1)
		go func() {
			defer rwg.Done()
			for i := 0; i < 300; i++ {
				atomic.AddInt64(&stableChecks, 1)
				if i%2 == 0 {
					v, err := stable.Check([]string{"git", "status"})
					if err != nil || v.Index != -1 {
						fail("stable git check during restore: %+v %v", v, err)
					}
				} else {
					if _, err := stable.Check([]string{"env"}); !errors.Is(err, task.ErrCommandNotAllowed) {
						fail("stable env check during restore: %v", err)
					}
				}
			}
		}()
	}
	rwg.Add(1)
	go func() {
		defer rwg.Done()
		for i := 0; i < 100; i++ {
			must(stable.Restore(gitSnap))
		}
	}()
	rwg.Wait()
	st := stable.Stats()
	if st.Checks != int(stableChecks) || st.Allowed+st.Denied != st.Checks {
		fail("stable stats broken: stats=%+v expected=%d", st, stableChecks)
	}
	fmt.Printf("[4] concurrent Restore/Check mutex OK: checks=%d stats=%+v\n", st.Checks, st)

	fmt.Println("SELFCHECK ALL PASSED")
}

func sameError(a, b error) bool {
	if a == nil || b == nil {
		return a == b
	}
	return errors.Is(a, b) && errors.Is(b, a)
}

func must(err error) {
	if err != nil {
		fail("setup: %v", err)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "selfcheck failed: "+format+"\n", args...)
	os.Exit(1)
}
