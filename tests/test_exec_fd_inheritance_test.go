package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-sys-12"
)

func newFdGraph(t *testing.T) *impl.FdInheritanceGraph {
	t.Helper()
	return impl.NewFdInheritanceGraph()
}

func addFdProcess(t *testing.T, g *impl.FdInheritanceGraph, spec impl.ProcessSpec) {
	t.Helper()
	if err := g.AddProcess(spec); err != nil {
		t.Fatalf("add process %q: %v", spec.Name, err)
	}
}

func openDesc(t *testing.T, g *impl.FdInheritanceGraph, proc string, fd int, name string) uint64 {
	t.Helper()
	desc, err := g.OpenFd(proc, fd, name)
	if err != nil {
		t.Fatalf("open fd %d on %s: %v", fd, proc, err)
	}
	if desc == 0 {
		t.Fatalf("open fd %d on %s returned zero description", fd, proc)
	}
	return desc
}

func TestAddProcessRejectsDuplicate(t *testing.T) {
	g := newFdGraph(t)
	addFdProcess(t, g, impl.ProcessSpec{Name: "parent"})
	if err := g.AddProcess(impl.ProcessSpec{Name: "parent"}); !errors.Is(err, impl.ErrProcessExists) {
		t.Fatalf("duplicate: want ErrProcessExists, got %v", err)
	}
	if err := g.AddProcess(impl.ProcessSpec{Name: ""}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty name: want ErrInvalidInput, got %v", err)
	}
}

func TestAddProcessUnknownParent(t *testing.T) {
	g := newFdGraph(t)
	err := g.AddProcess(impl.ProcessSpec{Name: "child", Parent: "ghost"})
	if !errors.Is(err, impl.ErrUnknownProcess) {
		t.Fatalf("want ErrUnknownProcess, got %v", err)
	}
	if got := g.ProcessCount(); got != 0 {
		t.Fatalf("process count = %d, want 0", got)
	}
}

func TestOpenFdAndLookup(t *testing.T) {
	g := newFdGraph(t)
	addFdProcess(t, g, impl.ProcessSpec{Name: "parent"})
	desc := openDesc(t, g, "parent", 3, "audit-log")
	entry, ok := g.Lookup("parent", 3)
	if !ok {
		t.Fatal("fd 3 should exist")
	}
	if entry.FD != 3 || entry.Desc != desc || entry.CloseOnExec {
		t.Fatalf("entry = %+v", entry)
	}
	if name, ok := g.DescName(desc); !ok || name != "audit-log" {
		t.Fatalf("desc name = %q, %v", name, ok)
	}
	if got := g.DescriptionRefs(desc); got != 1 {
		t.Fatalf("refs = %d, want 1", got)
	}
	if got := g.DescCount(); got != 1 {
		t.Fatalf("desc count = %d, want 1", got)
	}
	stats := g.Stats()
	if stats.Opens != 1 || stats.DescsCreated != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestOpenFdDuplicateFD(t *testing.T) {
	g := newFdGraph(t)
	addFdProcess(t, g, impl.ProcessSpec{Name: "parent"})
	openDesc(t, g, "parent", 3, "audit-log")
	if _, err := g.OpenFd("parent", 3, "second"); !errors.Is(err, impl.ErrFDExists) {
		t.Fatalf("want ErrFDExists, got %v", err)
	}
}

func TestReadFdUnknownFD(t *testing.T) {
	g := newFdGraph(t)
	addFdProcess(t, g, impl.ProcessSpec{Name: "parent"})
	if _, err := g.ReadFd("parent", 9); !errors.Is(err, impl.ErrBadFD) {
		t.Fatalf("want ErrBadFD, got %v", err)
	}
}

func TestCloseFdLastRefDestroys(t *testing.T) {
	g := newFdGraph(t)
	addFdProcess(t, g, impl.ProcessSpec{Name: "parent"})
	desc := openDesc(t, g, "parent", 3, "audit-log")
	if err := g.CloseFd("parent", 3); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, ok := g.Lookup("parent", 3); ok {
		t.Fatal("fd 3 should be gone")
	}
	if got := g.DescriptionRefs(desc); got != 0 {
		t.Fatalf("refs = %d, want 0", got)
	}
	if got := g.DescCount(); got != 0 {
		t.Fatalf("desc count = %d, want 0", got)
	}
	stats := g.Stats()
	if stats.Closes != 1 || stats.DescsDestroyed != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestForkCopiesFDTable(t *testing.T) {
	g := newFdGraph(t)
	addFdProcess(t, g, impl.ProcessSpec{Name: "parent"})
	desc := openDesc(t, g, "parent", 3, "audit-log")
	if err := g.Fork("parent", "child"); err != nil {
		t.Fatalf("fork: %v", err)
	}
	entry, ok := g.Lookup("child", 3)
	if !ok || entry.Desc != desc {
		t.Fatalf("child entry = %+v, %v", entry, ok)
	}
	if got := g.DescriptionRefs(desc); got != 2 {
		t.Fatalf("refs = %d, want 2", got)
	}
	if got := g.ProcessCount(); got != 2 {
		t.Fatalf("process count = %d, want 2", got)
	}
	if got := g.DescCount(); got != 1 {
		t.Fatalf("desc count = %d, want 1", got)
	}
}

func TestForkRejectsUnknownParent(t *testing.T) {
	g := newFdGraph(t)
	addFdProcess(t, g, impl.ProcessSpec{Name: "parent"})
	if err := g.Fork("ghost", "child"); !errors.Is(err, impl.ErrUnknownProcess) {
		t.Fatalf("unknown parent: want ErrUnknownProcess, got %v", err)
	}
	addFdProcess(t, g, impl.ProcessSpec{Name: "child"})
	if err := g.Fork("parent", "child"); !errors.Is(err, impl.ErrProcessExists) {
		t.Fatalf("existing child: want ErrProcessExists, got %v", err)
	}
}

func TestDup2RemapsFD(t *testing.T) {
	g := newFdGraph(t)
	addFdProcess(t, g, impl.ProcessSpec{Name: "parent"})
	desc := openDesc(t, g, "parent", 3, "audit-log")
	if err := g.Dup2("parent", 3, 5); err != nil {
		t.Fatalf("dup2: %v", err)
	}
	entry, ok := g.Lookup("parent", 5)
	if !ok || entry.Desc != desc || entry.CloseOnExec {
		t.Fatalf("entry = %+v, %v", entry, ok)
	}
	if got := g.DescriptionRefs(desc); got != 2 {
		t.Fatalf("refs = %d, want 2", got)
	}
	if got := g.Stats().Dups; got != 1 {
		t.Fatalf("dups = %d, want 1", got)
	}
}

func TestDup2ReplacesTarget(t *testing.T) {
	g := newFdGraph(t)
	addFdProcess(t, g, impl.ProcessSpec{Name: "parent"})
	first := openDesc(t, g, "parent", 3, "audit-log")
	second := openDesc(t, g, "parent", 5, "trace-log")
	if first == second {
		t.Fatal("descriptions must be distinct")
	}
	if err := g.Dup2("parent", 3, 5); err != nil {
		t.Fatalf("dup2: %v", err)
	}
	entry, ok := g.Lookup("parent", 5)
	if !ok || entry.Desc != first {
		t.Fatalf("entry = %+v, %v", entry, ok)
	}
	if got := g.DescriptionRefs(first); got != 2 {
		t.Fatalf("first refs = %d, want 2", got)
	}
	if got := g.DescriptionRefs(second); got != 0 {
		t.Fatalf("second refs = %d, want 0", got)
	}
	if got := g.DescCount(); got != 1 {
		t.Fatalf("desc count = %d, want 1", got)
	}
}

func TestExecKeepsAllowedFDs(t *testing.T) {
	g := newFdGraph(t)
	addFdProcess(t, g, impl.ProcessSpec{Name: "parent"})
	openDesc(t, g, "parent", 3, "audit-log")
	openDesc(t, g, "parent", 5, "trace-log")
	result, err := g.Exec("parent", impl.ExecPolicy{MinFD: 3, MaxFD: 9})
	if err != nil {
		t.Fatalf("exec: %v", err)
	}
	if !reflect.DeepEqual(result.Inherited, []int{3, 5}) {
		t.Fatalf("inherited = %v", result.Inherited)
	}
	if len(result.Closed) != 0 || len(result.Leaks) != 0 {
		t.Fatalf("closed=%v leaks=%v", result.Closed, result.Leaks)
	}
	if _, ok := g.Lookup("parent", 3); !ok {
		t.Fatal("fd 3 should survive exec")
	}
	if got := g.Stats().Execs; got != 1 {
		t.Fatalf("execs = %d, want 1", got)
	}
}

func TestExecClosesOutOfRangeAndCountsLeak(t *testing.T) {
	g := newFdGraph(t)
	addFdProcess(t, g, impl.ProcessSpec{Name: "parent"})
	openDesc(t, g, "parent", 20, "audit-log")
	result, err := g.Exec("parent", impl.ExecPolicy{MinFD: 3, MaxFD: 9})
	if err != nil {
		t.Fatalf("exec: %v", err)
	}
	if len(result.Inherited) != 0 {
		t.Fatalf("inherited = %v", result.Inherited)
	}
	if !reflect.DeepEqual(result.Closed, []int{20}) || !reflect.DeepEqual(result.Leaks, []int{20}) {
		t.Fatalf("closed=%v leaks=%v", result.Closed, result.Leaks)
	}
	if got := g.Stats().Leaks; got != 1 {
		t.Fatalf("leaks = %d, want 1", got)
	}
	if got := g.DescCount(); got != 0 {
		t.Fatalf("desc count = %d, want 0", got)
	}
}

func TestExecDropsCloseOnExec(t *testing.T) {
	g := newFdGraph(t)
	addFdProcess(t, g, impl.ProcessSpec{Name: "parent"})
	openDesc(t, g, "parent", 4, "audit-log")
	if err := g.MarkCloseOnExec("parent", 4); err != nil {
		t.Fatalf("mark close-on-exec: %v", err)
	}
	result, err := g.Exec("parent", impl.ExecPolicy{MinFD: 3, MaxFD: 9})
	if err != nil {
		t.Fatalf("exec: %v", err)
	}
	if len(result.Inherited) != 0 {
		t.Fatalf("inherited = %v", result.Inherited)
	}
	if !reflect.DeepEqual(result.Closed, []int{4}) {
		t.Fatalf("closed = %v", result.Closed)
	}
	if len(result.Leaks) != 0 || g.Stats().Leaks != 0 {
		t.Fatalf("close-on-exec must not be a leak: %v", result.Leaks)
	}
}

func TestExitReleasesProcess(t *testing.T) {
	g := newFdGraph(t)
	addFdProcess(t, g, impl.ProcessSpec{Name: "parent"})
	openDesc(t, g, "parent", 3, "audit-log")
	openDesc(t, g, "parent", 4, "trace-log")
	if err := g.Exit("parent"); err != nil {
		t.Fatalf("exit: %v", err)
	}
	if got := g.ProcessCount(); got != 0 {
		t.Fatalf("process count = %d, want 0", got)
	}
	if got := g.DescCount(); got != 0 {
		t.Fatalf("desc count = %d, want 0", got)
	}
	if _, ok := g.Lookup("parent", 3); ok {
		t.Fatal("fd table should be gone")
	}
	if got := g.Stats().Exits; got != 1 {
		t.Fatalf("exits = %d, want 1", got)
	}
}

func TestSnapshotRestore(t *testing.T) {
	g := newFdGraph(t)
	addFdProcess(t, g, impl.ProcessSpec{Name: "parent"})
	desc := openDesc(t, g, "parent", 3, "audit-log")
	if err := g.Fork("parent", "child"); err != nil {
		t.Fatalf("fork: %v", err)
	}
	state, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Version != 1 {
		t.Fatalf("version = %d, want 1", state.Version)
	}
	q := newFdGraph(t)
	if err := q.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := q.ProcessCount(); got != 2 {
		t.Fatalf("process count = %d, want 2", got)
	}
	if got := q.DescCount(); got != 1 {
		t.Fatalf("desc count = %d, want 1", got)
	}
	if got := q.DescriptionRefs(desc); got != 2 {
		t.Fatalf("refs = %d, want 2", got)
	}
	entry, ok := q.Lookup("child", 3)
	if !ok || entry.Desc != desc {
		t.Fatalf("child entry = %+v, %v", entry, ok)
	}
	if name, ok := q.DescName(desc); !ok || name != "audit-log" {
		t.Fatalf("desc name = %q, %v", name, ok)
	}
	if got := q.Stats().Forks; got != 1 {
		t.Fatalf("restored forks = %d, want 1", got)
	}
}
