package task

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

func TestForkCapturesParentStateAtForkTime(t *testing.T) {
	a := NewLoginAttribution()
	if err := a.Create(100, 0, 1000); err != nil {
		t.Fatal(err)
	}
	if err := a.SetLoginuid(100, 1000, false); err != nil {
		t.Fatal(err)
	}
	if err := a.SetSession(100, 42, false); err != nil {
		t.Fatal(err)
	}
	if err := a.Fork(100, 101); err != nil {
		t.Fatal(err)
	}
	if err := a.SetLoginuid(100, 4242, true); err != nil {
		t.Fatal(err)
	}

	parent, _ := a.Info(100)
	child, _ := a.Info(101)
	if parent.Loginuid != 4242 || parent.Source != "audit" || parent.RewriteCount != 3 {
		t.Fatalf("parent = %+v", parent)
	}
	if child.Loginuid != 1000 || !child.LoginuidSet || child.Source != "inherit" || child.RewriteCount != 0 {
		t.Fatalf("child = %+v", child)
	}
	if child.Session != 42 || !child.SessionSet {
		t.Fatalf("child session = %+v", child)
	}
	if got := a.BySession(42); len(got) != 2 || got[0] != 100 || got[1] != 101 {
		t.Fatalf("by session = %v", got)
	}

	beforeExec, _ := a.Info(100)
	if err := a.Exec(100); err != nil {
		t.Fatal(err)
	}
	afterExec, _ := a.Info(100)
	if afterExec != beforeExec {
		t.Fatalf("exec changed parent: before=%+v after=%+v", beforeExec, afterExec)
	}
}

func TestExecDoesNotPopulateUnsetAttribution(t *testing.T) {
	a := NewLoginAttribution()
	if err := a.Create(200, 0, 0); err != nil {
		t.Fatal(err)
	}
	before, _ := a.Info(200)
	if err := a.Exec(200); err != nil {
		t.Fatal(err)
	}
	after, _ := a.Info(200)
	if after != before {
		t.Fatalf("before=%+v after=%+v", before, after)
	}
	if after.LoginuidSet || after.SessionSet || after.RewriteCount != 0 {
		t.Fatalf("unset attribution changed: %+v", after)
	}
}

func TestConcurrentFirstLoginuidWriteHasSingleWinner(t *testing.T) {
	a := NewLoginAttribution()
	if err := a.Create(1, 0, 1000); err != nil {
		t.Fatal(err)
	}

	const writers = 64
	var successes atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(value int) {
			defer wg.Done()
			err := a.SetLoginuid(1, value, false)
			switch {
			case err == nil:
				successes.Add(1)
			case errors.Is(err, ErrLoginuidLocked):
			default:
				t.Errorf("unexpected error: %v", err)
			}
		}(1000 + i)
	}
	wg.Wait()

	if got := successes.Load(); got != 1 {
		t.Fatalf("successful writes = %d, want 1", got)
	}
	info, _ := a.Info(1)
	if !info.LoginuidSet || info.Source != "self" || info.RewriteCount != 1 {
		t.Fatalf("info = %+v", info)
	}
}

func TestSnapshotRestoreAllowsChildBeforeParentInPIDOrder(t *testing.T) {
	a := NewLoginAttribution()
	if err := a.Create(100, 0, 1000); err != nil {
		t.Fatal(err)
	}
	if err := a.Create(2, 100, 1001); err != nil {
		t.Fatal(err)
	}

	snap := a.Snapshot()
	if len(snap.Procs) != 2 || snap.Procs[0].PID != 2 || snap.Procs[1].PID != 100 {
		t.Fatalf("snapshot order = %+v", snap.Procs)
	}
	restored := NewLoginAttribution()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if info, ok := restored.Info(2); !ok || info.ParentPID != 100 {
		t.Fatalf("restored child = %+v, ok=%v", info, ok)
	}
}
