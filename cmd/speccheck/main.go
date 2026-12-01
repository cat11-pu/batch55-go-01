// Command speccheck 按任务书的 11 条裁决规则逐条做表驱动核对，
// 只使用 ArgvScreen 的公开 API 与标准库；任何不符即以非零状态退出。
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	task "gsb/batch55-go-vuln-06"
)

var failures int

func check(cond bool, format string, args ...any) {
	if !cond {
		failures++
		fmt.Fprintf(os.Stderr, "SPEC FAIL: "+format+"\n", args...)
	}
}

func wantErr(err, target error) {
	check(err != nil && errors.Is(err, target), "want %v, got %v", target, err)
}

func main() {
	checkNormalize()
	checkRegister()
	checkLimits()
	checkCheckOrdering()
	checkNeedsShell()
	checkSnapshotRestoreStats()

	if failures > 0 {
		fmt.Fprintf(os.Stderr, "speccheck: %d failure(s)\n", failures)
		os.Exit(1)
	}
	fmt.Println("SPECCHECK ALL RULES OK")
}

func checkNormalize() {
	s := task.NewScreen(task.Policy{})
	ok := func(in, want string) {
		got, err := s.Normalize(in)
		check(err == nil && got == want, "Normalize(%q) = %q, %v; want %q, nil", in, got, err, want)
	}
	bad := func(in string) {
		got, err := s.Normalize(in)
		wantErr(err, task.ErrInvalidInput)
		check(got == "", "Normalize(%q) returned %q on error", in, got)
	}

	ok("git", "git")
	ok("  git  ", "git")
	ok("/bin/sh", "sh")
	ok("./sh", "sh")
	ok("sh", "sh")
	ok("/usr/local/bin/../git", "git")
	ok("a/b/c", "c")
	bad("")
	bad("   \t ")
	bad("a\x00b")
	bad("/bin/")
	bad("/")
	bad(".")
	bad("..")
	bad("a/.")
	bad("a/..")
}

func checkRegister() {
	s := task.NewScreen(task.Policy{})
	badName := []string{"", "a/b", "a b", "a\tb", "a\nb", "a;b", "a&b", "a|b", "a$b", "a`b", "a\rb"}
	for _, name := range badName {
		wantErr(s.RegisterCommand(name, task.Spec{}), task.ErrInvalidInput)
	}
	wantErr(s.RegisterCommand("git", task.Spec{MaxArgs: -1}), task.ErrInvalidInput)
	check(s.RegisterCommand("git", task.Spec{}) == nil, "register git")
	wantErr(s.RegisterCommand("git", task.Spec{}), task.ErrDuplicateCommand)
	wantErr(s.RegisterCommand("git", task.Spec{MaxArgs: 3}), task.ErrDuplicateCommand)
	check(s.Allowed("git") && s.Allowed("/path/to/git") && s.Allowed("./git"), "git reachable via path forms")
	check(!s.Allowed("curl") && !s.Allowed("") && !s.Allowed("/bin/"), "unallowed/invalid")
}

func checkLimits() {
	s := task.NewScreen(task.Policy{})
	a, l := s.Limits()
	check(a == 32 && l == 1024, "default limits want 32/1024 got %d/%d", a, l)

	s = task.NewScreen(task.Policy{MaxArgs: 5, MaxArgLen: 64})
	a, l = s.Limits()
	check(a == 5 && l == 64, "policy limits want 5/64 got %d/%d", a, l)

	s = task.NewScreen(task.Policy{MaxArgs: -3, MaxArgLen: 0})
	a, l = s.Limits()
	check(a == 32 && l == 1024, "non-positive policy must fall back got %d/%d", a, l)
}

func checkCheckOrdering() {
	s := task.NewScreen(task.Policy{})
	mustReg(s, "git", task.Spec{})

	v, err := s.Check(nil)
	wantErr(err, task.ErrInvalidInput)
	check(v.Index == 0, "empty argv index want 0 got %d", v.Index)

	v, err = s.Check([]string{"", "status"})
	wantErr(err, task.ErrInvalidInput)
	check(v.Index == 0, "empty exe index want 0 got %d", v.Index)

	v, err = s.Check([]string{"git", "status", "--short"})
	check(err == nil && v.Normalized == "git" && v.Index == -1,
		"happy path got v=%+v err=%v", v, err)

	for _, exe := range []string{"git", "./git", "/usr/bin/git"} {
		v, err = s.Check([]string{exe, "status"})
		check(err == nil && v.Normalized == "git" && v.Index == -1,
			"path form %q got v=%+v err=%v", exe, v, err)
	}

	v, err = s.Check([]string{"curl", "-s", "https://example"})
	wantErr(err, task.ErrCommandNotAllowed)
	check(v.Normalized == "curl", "unknown normalized want curl got %q", v.Normalized)

	// 规则 5：可执行名自身带元字符，Index 0。
	for _, exe := range []string{"sh;rm", "a&b", "a|b", "a$b", "a`b", "a\nb", "a\rb"} {
		v, err = s.Check([]string{exe})
		wantErr(err, task.ErrShellMetachar)
		check(v.Index == 0 && v.Normalized == exe, "exe meta %q got v=%+v err=%v", exe, v, err)
	}

	// 规则 6：个数配额，Index 指向第一个超出的 argv 位置。
	q := task.NewScreen(task.Policy{MaxArgs: 2})
	mustReg(q, "git", task.Spec{})
	v, err = q.Check([]string{"git", "a", "b", "c"})
	wantErr(err, task.ErrArgQuota)
	check(v.Index == 3, "count quota want index 3 got %d", v.Index)

	d := task.NewScreen(task.Policy{})
	mustReg(d, "git", task.Spec{})
	big := append([]string{"git"}, makeArgs(33)...)
	v, err = d.Check(big)
	wantErr(err, task.ErrArgQuota)
	check(v.Index == 33, "default count quota want index 33 got %d", v.Index)

	// 单条命令 MaxArgs 优先于策略；0 表示继承策略/默认。
	p := task.NewScreen(task.Policy{MaxArgs: 10})
	mustReg(p, "git", task.Spec{MaxArgs: 2})
	v, err = p.Check([]string{"git", "a", "b", "c"})
	wantErr(err, task.ErrArgQuota)
	check(v.Index == 3, "per-cmd maxargs want 3 got %d", v.Index)
	mustReg(p, "go", task.Spec{})
	goArgs := append([]string{"go"}, makeArgs(11)...)
	v, err = p.Check(goArgs)
	wantErr(err, task.ErrArgQuota)
	check(v.Index == 11, "inherit policy maxargs want 11 got %d", v.Index)

	// 规则 7：长度配额与“长度先于元字符”。
	l := task.NewScreen(task.Policy{MaxArgLen: 5})
	mustReg(l, "git", task.Spec{})
	v, err = l.Check([]string{"git", strings.Repeat("a", 6)})
	wantErr(err, task.ErrArgQuota)
	check(v.Index == 1, "length quota want 1 got %d", v.Index)
	v, err = l.Check([]string{"git", "a;bcccc"})
	wantErr(err, task.ErrArgQuota)
	check(v.Index == 1, "length-before-meta want quota idx1 got v=%+v err=%v", v, err)
	v, err = l.Check([]string{"git", "a;b"})
	wantErr(err, task.ErrShellMetachar)
	check(v.Index == 1, "short meta still shell error got v=%+v", v)

	// 规则 8：七类元字符各自命中，且取第一个。
	metas := []string{"x;y", "x&y", "x|y", "x$y", "x`y", "x\ny", "x\ry"}
	for i, arg := range metas {
		v, err = s.Check([]string{"git", arg})
		wantErr(err, task.ErrShellMetachar)
		check(v.Index == 1, "meta[%d]=%q want index 1 got %d", i, arg, v.Index)
	}
	v, err = s.Check([]string{"git", "safe", "first;bad", "second|bad"})
	wantErr(err, task.ErrShellMetachar)
	check(v.Index == 2, "first hit want 2 got %d", v.Index)

	// 规则 9：闭集拒绝间接执行者；即使后续参数含元字符，也先在 exe 查表阶段拒绝。
	for _, argv := range [][]string{
		{"env", "FOO=bar", "git", "status"},
		{"/usr/bin/env", "git"},
		{"xargs", "rm", "-rf"},
		{"xargs", "a;b"},
		{"find", ".", "-exec", "rm", "{}", ";"},
	} {
		v, err = s.Check(argv)
		wantErr(err, task.ErrCommandNotAllowed)
		check(v.Normalized == baseName(argv[0]), "indirect %v normalized %q", argv, v.Normalized)
	}

	// 纯安全参数（含选项、路径、通配字符以外的符号）放行。
	for _, argv := range [][]string{
		{"git", "status", "--short", "--branch"},
		{"git", "log", "-n", "5", "v1.2.3"},
		{"git", "diff", "--", "src/main.go"},
		{"git", "commit", "-m", "chore: update deps"},
	} {
		v, err := s.Check(argv)
		check(err == nil && v.Index == -1, "safe argv %v got v=%+v err=%v", argv, v, err)
	}
}

func checkNeedsShell() {
	s := task.NewScreen(task.Policy{})
	trueCases := [][]string{
		{"git", "log", "--grep=a b"},
		{"git", "x\"y"},
		{"git", "x'y"},
		{`git`, `a\b`},
		{"git", "a*b"},
		{"git", "a?b"},
		{"git", "a[b]"},
		{"git", "a;b"},
		{"git", "a&b"},
		{"git", "a|b"},
		{"git", "a$b"},
		{"git", "a`b"},
		{"git", "a\nb"},
		{"git", "a\tb"},
	}
	for _, argv := range trueCases {
		check(s.NeedsShell(argv), "NeedsShell(%v) want true", argv)
	}
	falseCases := [][]string{
		nil,
		{"git"},
		{"git", "status", "--short"},
		{"git", "log", "v1.2.3", "src/main.go"},
		{"git", "commit", "-m", "chore-update"},
	}
	for _, argv := range falseCases {
		check(!s.NeedsShell(argv), "NeedsShell(%v) want false", argv)
	}
}

func checkSnapshotRestoreStats() {
	s := task.NewScreen(task.Policy{})
	mustReg(s, "zebra", task.Spec{MaxArgs: 3})
	mustReg(s, "alpha", task.Spec{})

	snap, err := s.Snapshot()
	check(err == nil && snap.Version == 1, "snapshot version/err: %+v %v", snap, err)
	check(len(snap.Commands) == 2 &&
		snap.Commands[0].Name == "alpha" && snap.Commands[1].Name == "zebra" &&
		snap.Commands[1].MaxArgs == 3, "sorted snapshot got %+v", snap.Commands)

	// 版本不符：ErrStateMismatch 且不改写现有集合。
	before := s.Stats()
	for _, version := range []int{0, 2, -1, 99} {
		err := s.Restore(task.ScreenState{Version: version, Commands: []task.CommandRecord{{Name: "hack"}}})
		wantErr(err, task.ErrStateMismatch)
	}
	check(s.Allowed("alpha") && s.Allowed("zebra") && !s.Allowed("hack"), "failed version restore mutated set")
	check(s.Stats() == before, "failed restore changed stats")

	// 非法记录恢复：ErrInvalidInput 且保持原集合。
	wantErr(s.Restore(task.ScreenState{Version: 1, Commands: []task.CommandRecord{{Name: "bad/name"}}}),
		task.ErrInvalidInput)
	check(s.Allowed("alpha"), "invalid-record restore mutated set")

	// 用快照恢复到新屏幕，裁决一致。
	other := task.NewScreen(task.Policy{})
	check(other.Restore(snap) == nil, "restore snapshot")
	check(other.Allowed("zebra") && !other.Allowed("ghost"), "restored whitelist")
	for _, argv := range [][]string{
		{"alpha", "status"},
		{"zebra", "a", "b", "c", "d"},
		{"zebra", "a;b"},
		{"ghost"},
	} {
		v1, e1 := s.Check(argv)
		v2, e2 := other.Check(argv)
		check(sameErr(e1, e2) && v1 == v2, "restore divergence %v: %+v/%v vs %+v/%v", argv, v1, e1, v2, e2)
	}

	// Stats：每次 Check 整次加一，放行/拒绝分别累计。
	st := s.Stats()
	check(st.Checks == 4 && st.Allowed == 1 && st.Denied == 3,
		"stats after battery want 4/1/3 got %+v", st)
}

func makeArgs(n int) []string {
	args := make([]string, n)
	for i := range args {
		args[i] = "arg"
	}
	return args
}

func baseName(exe string) string {
	return strings.TrimPrefix(exe, exe[:strings.LastIndex(exe, "/")+1])
}

func mustReg(s *task.ArgvScreen, name string, spec task.Spec) {
	if err := s.RegisterCommand(name, spec); err != nil {
		fmt.Fprintf(os.Stderr, "register %s: %v\n", name, err)
		os.Exit(1)
	}
}

func sameErr(a, b error) bool {
	if a == nil || b == nil {
		return a == b
	}
	return errors.Is(a, b) && errors.Is(b, a)
}
