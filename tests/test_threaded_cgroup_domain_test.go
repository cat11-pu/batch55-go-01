package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-sys-23"
)

func mustDomain(t *testing.T) *impl.ThreadedDomain {
	t.Helper()
	return impl.NewThreadedDomain()
}

func mustNode(t *testing.T, d *impl.ThreadedDomain, parent string, typ impl.NodeType) string {
	t.Helper()
	id, err := d.Create(parent, typ)
	if err != nil {
		t.Fatalf("create %v under %s: %v", typ, parent, err)
	}
	return id
}

func TestNewHasRootDomain(t *testing.T) {
	d := mustDomain(t)
	root, ok := d.Node("root")
	if !ok {
		t.Fatal("root missing")
	}
	if root.Type != impl.NodeDomain || root.Parent != "" || len(root.Children) != 0 {
		t.Fatalf("root = %+v", root)
	}
	stats := d.Stats()
	if stats.Nodes != 1 || stats.Domain != 1 || stats.Threaded != 0 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestCreateUnknownParent(t *testing.T) {
	d := mustDomain(t)
	if _, err := d.Create("missing", impl.NodeDomain); !errors.Is(err, impl.ErrUnknownNode) {
		t.Fatalf("want ErrUnknownNode, got %v", err)
	}
}

func TestCreateRejectsInvalidType(t *testing.T) {
	d := mustDomain(t)
	if _, err := d.Create("root", impl.NodeType(7)); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestCreateThreadedRequiresDomainThreadedParent(t *testing.T) {
	d := mustDomain(t)
	if _, err := d.CreateThreaded("root"); !errors.Is(err, impl.ErrThreadedParent) {
		t.Fatalf("CreateThreaded under domain: want ErrThreadedParent, got %v", err)
	}
	if _, err := d.Create("root", impl.NodeThreaded); !errors.Is(err, impl.ErrThreadedParent) {
		t.Fatalf("Create threaded under domain: want ErrThreadedParent, got %v", err)
	}
}

func TestCreateThreadedSubtree(t *testing.T) {
	d := mustDomain(t)
	dt := mustNode(t, d, "root", impl.NodeDomainThreaded)
	th, err := d.CreateThreaded(dt)
	if err != nil {
		t.Fatalf("CreateThreaded: %v", err)
	}
	nested := mustNode(t, d, th, impl.NodeThreaded)
	if typ, ok := d.EffectiveType(nested); !ok || typ != impl.NodeThreaded {
		t.Fatalf("nested type = %v ok=%v", typ, ok)
	}
	stats := d.Stats()
	if stats.Nodes != 4 || stats.Domain != 1 || stats.DomainThreaded != 1 || stats.Threaded != 2 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestNodeInfoReportsParentAndChildren(t *testing.T) {
	d := mustDomain(t)
	dt := mustNode(t, d, "root", impl.NodeDomainThreaded)
	th, _ := d.CreateThreaded(dt)
	parent, ok := d.Node(dt)
	if !ok || len(parent.Children) != 1 || parent.Children[0] != th {
		t.Fatalf("parent = %+v", parent)
	}
	child, ok := d.Node(th)
	if !ok || child.Parent != dt || child.Type != impl.NodeThreaded {
		t.Fatalf("child = %+v", child)
	}
}

func TestAttachProcessToDomainNode(t *testing.T) {
	d := mustDomain(t)
	node := mustNode(t, d, "root", impl.NodeDomain)
	if err := d.AttachProcess(node, 100); err != nil {
		t.Fatalf("attach: %v", err)
	}
	info, _ := d.Node(node)
	if len(info.Processes) != 1 || info.Processes[0] != 100 {
		t.Fatalf("processes = %+v", info.Processes)
	}
	if got := d.Stats().Processes; got != 1 {
		t.Fatalf("processes = %d, want 1", got)
	}
	if err := d.ValidateSubtree("root"); err != nil {
		t.Fatalf("validate: %v", err)
	}
}

func TestAttachProcessMovesAcrossNodes(t *testing.T) {
	d := mustDomain(t)
	first := mustNode(t, d, "root", impl.NodeDomain)
	second := mustNode(t, d, "root", impl.NodeDomain)
	if err := d.AttachProcess(first, 100); err != nil {
		t.Fatalf("attach first: %v", err)
	}
	if err := d.AttachProcess(second, 100); err != nil {
		t.Fatalf("attach second: %v", err)
	}
	left, _ := d.Node(first)
	right, _ := d.Node(second)
	if len(left.Processes) != 0 {
		t.Fatalf("first processes = %+v", left.Processes)
	}
	if len(right.Processes) != 1 || right.Processes[0] != 100 {
		t.Fatalf("second processes = %+v", right.Processes)
	}
	if got := d.Stats().Processes; got != 1 {
		t.Fatalf("processes = %d, want 1", got)
	}
}

func TestAttachThreadRequiresThreadedNode(t *testing.T) {
	d := mustDomain(t)
	if err := d.AttachThread("root", 100, 101); !errors.Is(err, impl.ErrNotThreaded) {
		t.Fatalf("root: want ErrNotThreaded, got %v", err)
	}
	dt := mustNode(t, d, "root", impl.NodeDomainThreaded)
	if err := d.AttachThread(dt, 100, 101); !errors.Is(err, impl.ErrNotThreaded) {
		t.Fatalf("domain threaded: want ErrNotThreaded, got %v", err)
	}
}

func TestAttachThreadAndList(t *testing.T) {
	d := mustDomain(t)
	dt := mustNode(t, d, "root", impl.NodeDomainThreaded)
	th, _ := d.CreateThreaded(dt)
	if err := d.AttachThread(th, 100, 101); err != nil {
		t.Fatalf("attach: %v", err)
	}
	if err := d.AttachThread(th, 100, 102); err != nil {
		t.Fatalf("attach second: %v", err)
	}
	refs := d.Threads(th)
	if len(refs) != 2 || refs[0] != (impl.ThreadRef{PID: 100, TID: 101}) || refs[1] != (impl.ThreadRef{PID: 100, TID: 102}) {
		t.Fatalf("threads = %+v", refs)
	}
	if got := d.Stats().Threads; got != 2 {
		t.Fatalf("threads = %d, want 2", got)
	}
}

func TestMigrateThreadMovesRef(t *testing.T) {
	d := mustDomain(t)
	dt := mustNode(t, d, "root", impl.NodeDomainThreaded)
	first, _ := d.CreateThreaded(dt)
	second, _ := d.CreateThreaded(dt)
	if err := d.AttachThread(first, 100, 101); err != nil {
		t.Fatalf("attach: %v", err)
	}
	if err := d.MigrateThread(second, 100, 101); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got := len(d.Threads(first)); got != 0 {
		t.Fatalf("source threads = %d, want 0", got)
	}
	if got := d.Threads(second); len(got) != 1 || got[0] != (impl.ThreadRef{PID: 100, TID: 101}) {
		t.Fatalf("target threads = %+v", got)
	}
	if err := d.MigrateThread(second, 100, 101); err != nil {
		t.Fatalf("idempotent migrate: %v", err)
	}
	if err := d.MigrateThread(second, 9, 9); !errors.Is(err, impl.ErrUnknownThread) {
		t.Fatalf("unknown thread: want ErrUnknownThread, got %v", err)
	}
}

func TestSetTypeConvertsSubtreeToThreaded(t *testing.T) {
	d := mustDomain(t)
	parent := mustNode(t, d, "root", impl.NodeDomain)
	child := mustNode(t, d, parent, impl.NodeDomain)
	grand := mustNode(t, d, child, impl.NodeDomain)
	if err := d.SetType(parent, impl.NodeDomainThreaded); err != nil {
		t.Fatalf("set type: %v", err)
	}
	if typ, _ := d.EffectiveType(parent); typ != impl.NodeDomainThreaded {
		t.Fatalf("parent type = %v", typ)
	}
	if typ, _ := d.EffectiveType(child); typ != impl.NodeThreaded {
		t.Fatalf("child type = %v", typ)
	}
	if typ, _ := d.EffectiveType(grand); typ != impl.NodeThreaded {
		t.Fatalf("grand type = %v", typ)
	}
	stats := d.Stats()
	if stats.DomainThreaded != 1 || stats.Threaded != 2 {
		t.Fatalf("stats = %+v", stats)
	}
	if err := d.ValidateSubtree(parent); err != nil {
		t.Fatalf("validate: %v", err)
	}
}

func TestSetTypeFailsWhenDescendantHoldsProcesses(t *testing.T) {
	d := mustDomain(t)
	parent := mustNode(t, d, "root", impl.NodeDomain)
	child := mustNode(t, d, parent, impl.NodeDomain)
	if err := d.AttachProcess(child, 100); err != nil {
		t.Fatalf("attach: %v", err)
	}
	if err := d.SetType(parent, impl.NodeDomainThreaded); !errors.Is(err, impl.ErrProcessesAttached) {
		t.Fatalf("want ErrProcessesAttached, got %v", err)
	}
	if typ, _ := d.EffectiveType(parent); typ != impl.NodeDomain {
		t.Fatalf("parent type changed: %v", typ)
	}
	if typ, _ := d.EffectiveType(child); typ != impl.NodeDomain {
		t.Fatalf("child type changed: %v", typ)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	d := mustDomain(t)
	dt := mustNode(t, d, "root", impl.NodeDomainThreaded)
	th, _ := d.CreateThreaded(dt)
	plain := mustNode(t, d, "root", impl.NodeDomain)
	if err := d.AttachProcess(plain, 200); err != nil {
		t.Fatalf("attach process: %v", err)
	}
	if err := d.AttachThread(th, 200, 201); err != nil {
		t.Fatalf("attach thread: %v", err)
	}
	snap := d.Snapshot()

	other := mustDomain(t)
	if err := other.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if other.Stats() != d.Stats() {
		t.Fatalf("stats = %+v, want %+v", other.Stats(), d.Stats())
	}
	got, ok := other.Node(th)
	if !ok || got.Parent != dt || len(got.Threads) != 1 {
		t.Fatalf("threaded node = %+v", got)
	}
	if err := other.ValidateSubtree("root"); err != nil {
		t.Fatalf("validate restored: %v", err)
	}
	if err := other.AttachThread(th, 200, 202); err != nil {
		t.Fatalf("attach after restore: %v", err)
	}
	if got := other.Stats().Threads; got != 2 {
		t.Fatalf("threads after attach = %d, want 2", got)
	}
}

func TestRestoreRejectsBadVersion(t *testing.T) {
	d := mustDomain(t)
	dt := mustNode(t, d, "root", impl.NodeDomainThreaded)
	_, _ = d.CreateThreaded(dt)
	snap := d.Snapshot()
	snap.Version = 2
	if err := d.Restore(snap); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 2: want ErrInvalidInput, got %v", err)
	}
	snap = d.Snapshot()
	snap.Nodes = append(snap.Nodes, impl.NodeInfo{ID: "bad", Parent: "root", Type: impl.NodeThreaded})
	if err := d.Restore(snap); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("threaded under domain: want ErrInvalidInput, got %v", err)
	}
}
