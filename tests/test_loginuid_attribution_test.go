package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-sys-26"
)

func mustAttribution(t *testing.T, procs ...[3]int) *impl.LoginAttribution {
	t.Helper()
	a := impl.NewLoginAttribution()
	for _, p := range procs {
		if err := a.Create(p[0], p[1], p[2]); err != nil {
			t.Fatalf("create %v: %v", p, err)
		}
	}
	return a
}

func TestCreateValidatesArguments(t *testing.T) {
	a := impl.NewLoginAttribution()
	if err := a.Create(0, 0, 1000); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("pid 0: want ErrInvalidInput, got %v", err)
	}
	if err := a.Create(1, 0, -1); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("uid -1: want ErrInvalidInput, got %v", err)
	}
	if err := a.Create(1, 99, 1000); !errors.Is(err, impl.ErrUnknownProcess) {
		t.Fatalf("unknown parent: want ErrUnknownProcess, got %v", err)
	}
	if err := a.Create(1, 0, 1000); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := a.Create(1, 0, 1000); !errors.Is(err, impl.ErrDuplicateProcess) {
		t.Fatalf("duplicate: want ErrDuplicateProcess, got %v", err)
	}
}

func TestCreateStartsUnset(t *testing.T) {
	a := mustAttribution(t, [3]int{1, 0, 1000})
	info, ok := a.Info(1)
	if !ok {
		t.Fatal("process 1 should exist")
	}
	if info.PID != 1 || info.UID != 1000 || info.ParentPID != 0 {
		t.Fatalf("info = %+v", info)
	}
	if info.LoginuidSet || info.SessionSet {
		t.Fatalf("new process must start unset: %+v", info)
	}
	if info.Source != "" || info.RewriteCount != 0 {
		t.Fatalf("info = %+v", info)
	}
	if a.IsSet(1) {
		t.Fatal("IsSet should be false")
	}
	if v, set := a.Loginuid(1); v != 0 || set {
		t.Fatalf("loginuid = %d, set=%v", v, set)
	}
	if v, set := a.Session(1); v != 0 || set {
		t.Fatalf("session = %d, set=%v", v, set)
	}
}

func TestSetLoginuidFirstWrite(t *testing.T) {
	a := mustAttribution(t, [3]int{1, 0, 1000})
	if err := a.SetLoginuid(1, 1000, false); err != nil {
		t.Fatalf("set loginuid: %v", err)
	}
	if v, set := a.Loginuid(1); v != 1000 || !set {
		t.Fatalf("loginuid = %d, set=%v", v, set)
	}
	info, _ := a.Info(1)
	if info.Source != "self" || info.RewriteCount != 1 {
		t.Fatalf("info = %+v", info)
	}
}

func TestSetLoginuidRejectsBadInput(t *testing.T) {
	a := mustAttribution(t, [3]int{1, 0, 1000})
	if err := a.SetLoginuid(1, -2, false); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative value: want ErrInvalidInput, got %v", err)
	}
	if a.IsSet(1) || a.RewriteCount(1) != 0 {
		t.Fatal("rejected write must not change state")
	}
	if err := a.SetLoginuid(99, 1000, false); !errors.Is(err, impl.ErrUnknownProcess) {
		t.Fatalf("unknown pid: want ErrUnknownProcess, got %v", err)
	}
}

func TestSetLoginuidLockedForSelf(t *testing.T) {
	a := mustAttribution(t, [3]int{1, 0, 1000})
	if err := a.SetLoginuid(1, 1000, false); err != nil {
		t.Fatalf("first set: %v", err)
	}
	if err := a.SetLoginuid(1, 1001, false); !errors.Is(err, impl.ErrLoginuidLocked) {
		t.Fatalf("self rewrite: want ErrLoginuidLocked, got %v", err)
	}
	if v, _ := a.Loginuid(1); v != 1000 {
		t.Fatalf("loginuid = %d, want 1000", v)
	}
	if got := a.RewriteCount(1); got != 1 {
		t.Fatalf("rewrite count = %d, want 1", got)
	}
}

func TestSetLoginuidAuditRewrite(t *testing.T) {
	a := mustAttribution(t, [3]int{1, 0, 1000})
	if err := a.SetLoginuid(1, 1000, false); err != nil {
		t.Fatalf("first set: %v", err)
	}
	if err := a.SetLoginuid(1, 1001, true); err != nil {
		t.Fatalf("audit rewrite: %v", err)
	}
	if v, _ := a.Loginuid(1); v != 1001 {
		t.Fatalf("loginuid = %d, want 1001", v)
	}
	info, _ := a.Info(1)
	if info.Source != "audit" || info.RewriteCount != 2 {
		t.Fatalf("info = %+v", info)
	}
}

func TestForkCopiesSetValue(t *testing.T) {
	a := mustAttribution(t, [3]int{1, 0, 1000})
	if err := a.SetLoginuid(1, 1000, false); err != nil {
		t.Fatalf("set loginuid: %v", err)
	}
	if err := a.Fork(1, 2); err != nil {
		t.Fatalf("fork: %v", err)
	}
	info, ok := a.Info(2)
	if !ok {
		t.Fatal("child should exist")
	}
	if info.ParentPID != 1 || info.UID != 1000 {
		t.Fatalf("child info = %+v", info)
	}
	if !info.LoginuidSet || info.Loginuid != 1000 {
		t.Fatalf("child loginuid = %+v", info)
	}
	if info.Source != "inherit" || info.RewriteCount != 0 {
		t.Fatalf("child source = %+v", info)
	}
	if err := a.Fork(1, 2); !errors.Is(err, impl.ErrDuplicateProcess) {
		t.Fatalf("duplicate child: want ErrDuplicateProcess, got %v", err)
	}
	if err := a.Fork(98, 3); !errors.Is(err, impl.ErrUnknownProcess) {
		t.Fatalf("unknown parent: want ErrUnknownProcess, got %v", err)
	}
}

func TestForkCopiesSession(t *testing.T) {
	a := mustAttribution(t, [3]int{1, 0, 1000})
	if err := a.SetSession(1, 7, false); err != nil {
		t.Fatalf("set session: %v", err)
	}
	if err := a.Fork(1, 2); err != nil {
		t.Fatalf("fork: %v", err)
	}
	if v, set := a.Session(2); v != 7 || !set {
		t.Fatalf("child session = %d, set=%v", v, set)
	}
}

func TestExecKeepsAttribution(t *testing.T) {
	a := mustAttribution(t, [3]int{1, 0, 1000})
	if err := a.SetLoginuid(1, 1000, false); err != nil {
		t.Fatalf("set loginuid: %v", err)
	}
	if err := a.SetSession(1, 7, false); err != nil {
		t.Fatalf("set session: %v", err)
	}
	before, _ := a.Info(1)
	if err := a.Exec(1); err != nil {
		t.Fatalf("exec: %v", err)
	}
	after, _ := a.Info(1)
	if after != before {
		t.Fatalf("exec changed attribution: before=%+v after=%+v", before, after)
	}
	if err := a.Exec(99); !errors.Is(err, impl.ErrUnknownProcess) {
		t.Fatalf("unknown exec: want ErrUnknownProcess, got %v", err)
	}
}

func TestSessionFirstSet(t *testing.T) {
	a := mustAttribution(t, [3]int{1, 0, 1000})
	if err := a.SetSession(1, 5, false); err != nil {
		t.Fatalf("set session: %v", err)
	}
	if v, set := a.Session(1); v != 5 || !set {
		t.Fatalf("session = %d, set=%v", v, set)
	}
	if got := a.RewriteCount(1); got != 1 {
		t.Fatalf("rewrite count = %d, want 1", got)
	}
	if got := a.Stats().SessionSet; got != 1 {
		t.Fatalf("session set count = %d, want 1", got)
	}
	if err := a.SetSession(1, -1, false); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative session: want ErrInvalidInput, got %v", err)
	}
}

func TestBySessionGroupsSorted(t *testing.T) {
	a := mustAttribution(t, [3]int{3, 0, 1000}, [3]int{1, 0, 1000}, [3]int{2, 0, 1000})
	if err := a.SetSession(3, 5, false); err != nil {
		t.Fatalf("set session 3: %v", err)
	}
	if err := a.SetSession(1, 5, false); err != nil {
		t.Fatalf("set session 1: %v", err)
	}
	got := a.BySession(5)
	if len(got) != 2 || got[0] != 1 || got[1] != 3 {
		t.Fatalf("by session = %v, want [1 3]", got)
	}
	if got := a.BySession(9); len(got) != 0 {
		t.Fatalf("by session 9 = %v, want empty", got)
	}
}

func TestUnknownProcessQueries(t *testing.T) {
	a := impl.NewLoginAttribution()
	if err := a.Create(1, 0, 1000); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, ok := a.Info(1); !ok {
		t.Fatal("known process should exist")
	}
	if v, set := a.Loginuid(99); v != 0 || set {
		t.Fatalf("loginuid = %d, set=%v", v, set)
	}
	if v, set := a.Session(99); v != 0 || set {
		t.Fatalf("session = %d, set=%v", v, set)
	}
	if a.IsSet(99) {
		t.Fatal("IsSet for unknown pid should be false")
	}
	if _, ok := a.Info(99); ok {
		t.Fatal("Info for unknown pid should be false")
	}
	if got := a.RewriteCount(99); got != 0 {
		t.Fatalf("rewrite count = %d, want 0", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	a := mustAttribution(t, [3]int{1, 0, 1000}, [3]int{2, 0, 1001})
	if err := a.SetLoginuid(1, 1000, false); err != nil {
		t.Fatalf("set loginuid: %v", err)
	}
	if err := a.SetSession(1, 7, false); err != nil {
		t.Fatalf("set session: %v", err)
	}
	if err := a.Fork(1, 3); err != nil {
		t.Fatalf("fork: %v", err)
	}
	before := a.Stats()
	snap := a.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewLoginAttribution()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	info, ok := restored.Info(1)
	if !ok || !info.LoginuidSet || info.Loginuid != 1000 || info.RewriteCount != 2 {
		t.Fatalf("restored info = %+v, ok=%v", info, ok)
	}
	child, ok := restored.Info(3)
	if !ok || child.ParentPID != 1 || child.Loginuid != 1000 || child.Source != "inherit" {
		t.Fatalf("restored child = %+v, ok=%v", child, ok)
	}
	if got := restored.BySession(7); len(got) != 2 || got[0] != 1 || got[1] != 3 {
		t.Fatalf("restored by session = %v", got)
	}
	if got := restored.Stats(); got != before {
		t.Fatalf("restored stats = %+v, want %+v", got, before)
	}
}

func TestRestoreRejectsBadVersion(t *testing.T) {
	a := impl.NewLoginAttribution()
	if err := a.Restore(impl.AttributionSnapshot{Version: 2}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 2: want ErrInvalidInput, got %v", err)
	}
	if err := a.Restore(impl.AttributionSnapshot{}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 0: want ErrInvalidInput, got %v", err)
	}
	if got := a.Stats().Processes; got != 0 {
		t.Fatalf("processes after failed restore = %d, want 0", got)
	}
}

func TestStatsCounters(t *testing.T) {
	a := mustAttribution(t, [3]int{1, 0, 1000}, [3]int{2, 0, 1001}, [3]int{3, 0, 1002})
	if err := a.SetLoginuid(1, 1000, false); err != nil {
		t.Fatalf("set loginuid 1: %v", err)
	}
	if err := a.SetLoginuid(2, 1001, false); err != nil {
		t.Fatalf("set loginuid 2: %v", err)
	}
	if err := a.SetSession(1, 7, false); err != nil {
		t.Fatalf("set session 1: %v", err)
	}
	if err := a.Fork(2, 4); err != nil {
		t.Fatalf("fork: %v", err)
	}
	stats := a.Stats()
	if stats.Processes != 4 || stats.LoginuidSet != 3 || stats.SessionSet != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.Rewrites != 3 || stats.Forked != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}
