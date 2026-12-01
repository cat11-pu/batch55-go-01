package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-sys-14"
)

func testTree(t *testing.T) *impl.DelegationTree {
	t.Helper()
	return impl.NewDelegationTree([]string{"cpu", "memory", "io"})
}

func TestNewDelegationTreeHasRoot(t *testing.T) {
	tr := testTree(t)
	groups := tr.Groups()
	if len(groups) != 1 || groups[0] != "/" {
		t.Fatalf("groups = %v, want only root", groups)
	}
	if got := tr.Delegated("/"); len(got) != 0 {
		t.Fatalf("root delegated = %v, want empty", got)
	}
	if got := tr.Enabled("/"); len(got) != 0 {
		t.Fatalf("root enabled = %v, want empty", got)
	}
	if got := tr.Processes("/"); len(got) != 0 {
		t.Fatalf("root processes = %v, want empty", got)
	}
	if got := tr.Stats().Groups; got != 1 {
		t.Fatalf("stats groups = %d, want 1", got)
	}
}

func TestCreateGroupBuildsChildren(t *testing.T) {
	tr := testTree(t)
	if err := tr.CreateGroup("/a", "/"); err != nil {
		t.Fatalf("create /a: %v", err)
	}
	if err := tr.CreateGroup("/a/b", "/a"); err != nil {
		t.Fatalf("create /a/b: %v", err)
	}
	groups := tr.Groups()
	want := []string{"/", "/a", "/a/b"}
	if len(groups) != len(want) {
		t.Fatalf("groups = %v, want %v", groups, want)
	}
	for i := range want {
		if groups[i] != want[i] {
			t.Fatalf("groups = %v, want %v", groups, want)
		}
	}
	if got := tr.Stats().Groups; got != 3 {
		t.Fatalf("stats groups = %d, want 3", got)
	}
}

func TestCreateGroupRejectsBadPaths(t *testing.T) {
	tr := testTree(t)
	if err := tr.CreateGroup("a", "/"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("relative path: want ErrInvalidInput, got %v", err)
	}
	if err := tr.CreateGroup("/a/b", "/"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("non direct child: want ErrInvalidInput, got %v", err)
	}
	if err := tr.CreateGroup("/nope", "/missing"); !errors.Is(err, impl.ErrNoSuchGroup) {
		t.Fatalf("missing parent: want ErrNoSuchGroup, got %v", err)
	}
	if err := tr.CreateGroup("/a", "/"); err != nil {
		t.Fatalf("create /a: %v", err)
	}
	if err := tr.CreateGroup("/a", "/"); !errors.Is(err, impl.ErrDuplicateGroup) {
		t.Fatalf("duplicate: want ErrDuplicateGroup, got %v", err)
	}
	if got := len(tr.Groups()); got != 2 {
		t.Fatalf("groups = %d, want 2", got)
	}
}

func TestCreateGroupRejectsParentWithProcesses(t *testing.T) {
	tr := testTree(t)
	if err := tr.AddProcess("/", "100"); err != nil {
		t.Fatalf("add root process: %v", err)
	}
	if err := tr.CreateGroup("/a", "/"); !errors.Is(err, impl.ErrBusyParent) {
		t.Fatalf("busy parent: want ErrBusyParent, got %v", err)
	}
	if got := len(tr.Groups()); got != 1 {
		t.Fatalf("groups = %d, want 1", got)
	}
}

func TestDelegateValidatesControllers(t *testing.T) {
	tr := testTree(t)
	if err := tr.Delegate("/", []string{"memory"}); err != nil {
		t.Fatalf("delegate memory: %v", err)
	}
	if err := tr.Delegate("/", []string{"bogus"}); !errors.Is(err, impl.ErrInvalidController) {
		t.Fatalf("unknown controller: want ErrInvalidController, got %v", err)
	}
	got := tr.Delegated("/")
	if len(got) != 1 || got[0] != "memory" {
		t.Fatalf("delegated = %v, want [memory]", got)
	}
	if err := tr.Delegate("/missing", []string{"cpu"}); !errors.Is(err, impl.ErrNoSuchGroup) {
		t.Fatalf("missing group: want ErrNoSuchGroup, got %v", err)
	}
}

func TestDelegatedReturnsSortedCopy(t *testing.T) {
	tr := testTree(t)
	if err := tr.Delegate("/", []string{"io", "cpu"}); err != nil {
		t.Fatalf("delegate: %v", err)
	}
	got := tr.Delegated("/")
	if len(got) != 2 || got[0] != "cpu" || got[1] != "io" {
		t.Fatalf("delegated = %v, want [cpu io]", got)
	}
	got[0] = "memory"
	again := tr.Delegated("/")
	if len(again) != 2 || again[0] != "cpu" {
		t.Fatalf("delegated mutated through return value: %v", again)
	}
	if err := tr.Delegate("/", []string{"cpu", "io"}); err != nil {
		t.Fatalf("delegate again: %v", err)
	}
	if got := len(tr.Delegated("/")); got != 2 {
		t.Fatalf("delegated count = %d, want 2", got)
	}
}

func TestEnableRootController(t *testing.T) {
	tr := testTree(t)
	if err := tr.EnableController("/", "memory"); err != nil {
		t.Fatalf("enable memory: %v", err)
	}
	got := tr.Enabled("/")
	if len(got) != 1 || got[0] != "memory" {
		t.Fatalf("enabled = %v, want [memory]", got)
	}
	if err := tr.EnableController("/", "memory"); err != nil {
		t.Fatalf("enable again: %v", err)
	}
	if got := len(tr.Enabled("/")); got != 1 {
		t.Fatalf("enabled count = %d, want 1", got)
	}
	if got := tr.Stats().Enabled; got != 1 {
		t.Fatalf("stats enabled = %d, want 1", got)
	}
}

func TestEnableChildWithParentDelegation(t *testing.T) {
	tr := testTree(t)
	if err := tr.CreateGroup("/a", "/"); err != nil {
		t.Fatalf("create /a: %v", err)
	}
	if err := tr.Delegate("/", []string{"memory"}); err != nil {
		t.Fatalf("delegate: %v", err)
	}
	if err := tr.EnableController("/a", "memory"); err != nil {
		t.Fatalf("enable on child: %v", err)
	}
	got := tr.Enabled("/a")
	if len(got) != 1 || got[0] != "memory" {
		t.Fatalf("child enabled = %v, want [memory]", got)
	}
	if got := len(tr.Enabled("/")); got != 0 {
		t.Fatalf("root enabled = %d, want 0", got)
	}
}

func TestEnableRejectsUnknownController(t *testing.T) {
	tr := testTree(t)
	if err := tr.EnableController("/", "bogus"); !errors.Is(err, impl.ErrInvalidController) {
		t.Fatalf("unknown controller: want ErrInvalidController, got %v", err)
	}
	if got := len(tr.Enabled("/")); got != 0 {
		t.Fatalf("enabled = %d, want 0", got)
	}
}

func TestEnableRejectsGroupWithProcesses(t *testing.T) {
	tr := testTree(t)
	if err := tr.CreateGroup("/a", "/"); err != nil {
		t.Fatalf("create /a: %v", err)
	}
	if err := tr.Delegate("/", []string{"memory"}); err != nil {
		t.Fatalf("delegate: %v", err)
	}
	if err := tr.AddProcess("/a", "100"); err != nil {
		t.Fatalf("add process: %v", err)
	}
	if err := tr.EnableController("/a", "memory"); !errors.Is(err, impl.ErrHasProcesses) {
		t.Fatalf("group with processes: want ErrHasProcesses, got %v", err)
	}
	if got := len(tr.Enabled("/a")); got != 0 {
		t.Fatalf("enabled = %d, want 0", got)
	}
}

func TestDisableControllerKeepsChildEnabled(t *testing.T) {
	tr := testTree(t)
	if err := tr.CreateGroup("/a", "/"); err != nil {
		t.Fatalf("create /a: %v", err)
	}
	if err := tr.CreateGroup("/a/b", "/a"); err != nil {
		t.Fatalf("create /a/b: %v", err)
	}
	if err := tr.Delegate("/", []string{"memory"}); err != nil {
		t.Fatalf("delegate root: %v", err)
	}
	if err := tr.Delegate("/a", []string{"memory"}); err != nil {
		t.Fatalf("delegate /a: %v", err)
	}
	if err := tr.EnableController("/a", "memory"); err != nil {
		t.Fatalf("enable /a: %v", err)
	}
	if err := tr.EnableController("/a/b", "memory"); err != nil {
		t.Fatalf("enable /a/b: %v", err)
	}
	if err := tr.DisableController("/a", "memory"); err != nil {
		t.Fatalf("disable /a: %v", err)
	}
	if got := len(tr.Enabled("/a")); got != 0 {
		t.Fatalf("enabled /a = %d, want 0", got)
	}
	got := tr.Enabled("/a/b")
	if len(got) != 1 || got[0] != "memory" {
		t.Fatalf("enabled /a/b = %v, want [memory]", got)
	}
	if got := tr.Stats().Enabled; got != 1 {
		t.Fatalf("stats enabled = %d, want 1", got)
	}
}

func TestAddProcessRejectsDuplicate(t *testing.T) {
	tr := testTree(t)
	if err := tr.CreateGroup("/a", "/"); err != nil {
		t.Fatalf("create /a: %v", err)
	}
	if err := tr.CreateGroup("/b", "/"); err != nil {
		t.Fatalf("create /b: %v", err)
	}
	if err := tr.AddProcess("/a", "100"); err != nil {
		t.Fatalf("add process: %v", err)
	}
	if err := tr.AddProcess("/a", "100"); !errors.Is(err, impl.ErrProcessExists) {
		t.Fatalf("duplicate pid: want ErrProcessExists, got %v", err)
	}
	if err := tr.AddProcess("/b", "100"); !errors.Is(err, impl.ErrProcessExists) {
		t.Fatalf("pid on other group: want ErrProcessExists, got %v", err)
	}
	if err := tr.AddProcess("/missing", "1"); !errors.Is(err, impl.ErrNoSuchGroup) {
		t.Fatalf("missing group: want ErrNoSuchGroup, got %v", err)
	}
	got := tr.Processes("/a")
	if len(got) != 1 || got[0] != "100" {
		t.Fatalf("processes = %v, want [100]", got)
	}
	if got := tr.Stats().Processes; got != 1 {
		t.Fatalf("stats processes = %d, want 1", got)
	}
}

func TestMoveProcess(t *testing.T) {
	tr := testTree(t)
	if err := tr.CreateGroup("/a", "/"); err != nil {
		t.Fatalf("create /a: %v", err)
	}
	if err := tr.CreateGroup("/b", "/"); err != nil {
		t.Fatalf("create /b: %v", err)
	}
	if err := tr.AddProcess("/a", "100"); err != nil {
		t.Fatalf("add process: %v", err)
	}
	if err := tr.MoveProcess("100", "/a", "/b"); err != nil {
		t.Fatalf("move process: %v", err)
	}
	if got := len(tr.Processes("/a")); got != 0 {
		t.Fatalf("source processes = %d, want 0", got)
	}
	got := tr.Processes("/b")
	if len(got) != 1 || got[0] != "100" {
		t.Fatalf("target processes = %v, want [100]", got)
	}
	if err := tr.MoveProcess("100", "/a", "/b"); !errors.Is(err, impl.ErrUnknownProcess) {
		t.Fatalf("pid not in source: want ErrUnknownProcess, got %v", err)
	}
	if err := tr.MoveProcess("100", "/b", "/missing"); !errors.Is(err, impl.ErrNoSuchGroup) {
		t.Fatalf("missing target: want ErrNoSuchGroup, got %v", err)
	}
	if err := tr.MoveProcess("100", "/b", "/b"); err != nil {
		t.Fatalf("same group move: %v", err)
	}
	if got := len(tr.Processes("/b")); got != 1 {
		t.Fatalf("target processes after same-group move = %d, want 1", got)
	}
}

func TestReclaimClearsSubtree(t *testing.T) {
	tr := testTree(t)
	if err := tr.CreateGroup("/a", "/"); err != nil {
		t.Fatalf("create /a: %v", err)
	}
	if err := tr.CreateGroup("/a/b", "/a"); err != nil {
		t.Fatalf("create /a/b: %v", err)
	}
	if err := tr.Delegate("/", []string{"cpu", "memory"}); err != nil {
		t.Fatalf("delegate root: %v", err)
	}
	if err := tr.Delegate("/a", []string{"cpu"}); err != nil {
		t.Fatalf("delegate /a: %v", err)
	}
	if err := tr.EnableController("/a", "memory"); err != nil {
		t.Fatalf("enable /a: %v", err)
	}
	if err := tr.EnableController("/a/b", "cpu"); err != nil {
		t.Fatalf("enable /a/b: %v", err)
	}
	if err := tr.Reclaim("/a"); err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if got := len(tr.Delegated("/a")); got != 0 {
		t.Fatalf("delegated /a = %v, want empty", tr.Delegated("/a"))
	}
	if got := len(tr.Enabled("/a")); got != 0 {
		t.Fatalf("enabled /a = %v, want empty", tr.Enabled("/a"))
	}
	if got := len(tr.Delegated("/a/b")); got != 0 {
		t.Fatalf("delegated /a/b = %v, want empty", tr.Delegated("/a/b"))
	}
	if got := len(tr.Enabled("/a/b")); got != 0 {
		t.Fatalf("enabled /a/b = %v, want empty", tr.Enabled("/a/b"))
	}
	if got := len(tr.Groups()); got != 3 {
		t.Fatalf("groups after reclaim = %d, want 3", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	tr := testTree(t)
	if err := tr.CreateGroup("/a", "/"); err != nil {
		t.Fatalf("create /a: %v", err)
	}
	if err := tr.CreateGroup("/a/b", "/a"); err != nil {
		t.Fatalf("create /a/b: %v", err)
	}
	if err := tr.Delegate("/", []string{"cpu", "memory"}); err != nil {
		t.Fatalf("delegate root: %v", err)
	}
	if err := tr.Delegate("/a", []string{"cpu"}); err != nil {
		t.Fatalf("delegate /a: %v", err)
	}
	if err := tr.EnableController("/a", "memory"); err != nil {
		t.Fatalf("enable /a: %v", err)
	}
	if err := tr.EnableController("/a/b", "cpu"); err != nil {
		t.Fatalf("enable /a/b: %v", err)
	}
	if err := tr.AddProcess("/a/b", "200"); err != nil {
		t.Fatalf("add process: %v", err)
	}
	snap := tr.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewDelegationTree([]string{"cpu", "memory", "io"})
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := len(restored.Groups()); got != 3 {
		t.Fatalf("restored groups = %d, want 3", got)
	}
	if got := restored.Delegated("/"); len(got) != 2 || got[0] != "cpu" || got[1] != "memory" {
		t.Fatalf("restored root delegated = %v, want [cpu memory]", got)
	}
	if got := restored.Enabled("/a"); len(got) != 1 || got[0] != "memory" {
		t.Fatalf("restored /a enabled = %v, want [memory]", got)
	}
	if got := restored.Processes("/a/b"); len(got) != 1 || got[0] != "200" {
		t.Fatalf("restored processes = %v, want [200]", got)
	}
	if err := restored.Restore(impl.DelegationSnapshot{Version: 0}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("bad version: want ErrInvalidInput, got %v", err)
	}
	if got := len(restored.Groups()); got != 3 {
		t.Fatalf("groups after failed restore = %d, want 3", got)
	}
}
