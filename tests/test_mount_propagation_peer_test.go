package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-sys-04"
)

func newPeerTable(t *testing.T) *impl.PropagationPeerTable {
	t.Helper()
	return impl.NewPropagationPeerTable(impl.PeerTableConfig{MaxPoints: 16})
}

func addMount(t *testing.T, tb *impl.PropagationPeerTable, spec impl.MountSpec) {
	t.Helper()
	if err := tb.AddMount(spec); err != nil {
		t.Fatalf("add mount %d: %v", spec.ID, err)
	}
}

func addSharedRoot(t *testing.T, tb *impl.PropagationPeerTable) uint64 {
	t.Helper()
	addMount(t, tb, impl.MountSpec{ID: 1, Name: "/srv", Type: impl.PropShared})
	return 1
}

func containsID(ids []uint64, want uint64) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

func TestAddMountRegistersSharedPoint(t *testing.T) {
	tb := newPeerTable(t)
	addSharedRoot(t, tb)
	info, ok := tb.Lookup(1)
	if !ok {
		t.Fatal("mount 1 should be registered")
	}
	if info.Path != "/srv" || info.Type != impl.PropShared {
		t.Fatalf("info = %+v", info)
	}
	group := tb.PeerGroup(1)
	if group == 0 {
		t.Fatal("shared mount should own a peer group")
	}
	members := tb.Members(group)
	if len(members) != 1 || members[0] != 1 {
		t.Fatalf("members = %v, want [1]", members)
	}
}

func TestAddMountRejectsDuplicateID(t *testing.T) {
	tb := newPeerTable(t)
	addSharedRoot(t, tb)
	err := tb.AddMount(impl.MountSpec{ID: 1, Name: "/data", Type: impl.PropShared})
	if !errors.Is(err, impl.ErrMountExists) {
		t.Fatalf("want ErrMountExists, got %v", err)
	}
}

func TestAddMountRejectsInvalidType(t *testing.T) {
	tb := newPeerTable(t)
	err := tb.AddMount(impl.MountSpec{ID: 5, Name: "/srv", Type: impl.PropType("global")})
	if !errors.Is(err, impl.ErrInvalidType) {
		t.Fatalf("want ErrInvalidType, got %v", err)
	}
}

func TestAddMountRequiresParent(t *testing.T) {
	tb := newPeerTable(t)
	err := tb.AddMount(impl.MountSpec{ID: 2, Name: "data", ParentID: 9, Type: impl.PropShared})
	if !errors.Is(err, impl.ErrNoMount) {
		t.Fatalf("want ErrNoMount, got %v", err)
	}
}

func TestAddMountSlaveRequiresMaster(t *testing.T) {
	tb := newPeerTable(t)
	addSharedRoot(t, tb)
	if err := tb.AddMount(impl.MountSpec{ID: 2, Name: "d1", ParentID: 1, Type: impl.PropSlave}); !errors.Is(err, impl.ErrMasterInvalid) {
		t.Fatalf("missing master: want ErrMasterInvalid, got %v", err)
	}
	addMount(t, tb, impl.MountSpec{ID: 3, Name: "/data", Type: impl.PropPrivate})
	if err := tb.AddMount(impl.MountSpec{ID: 4, Name: "d2", ParentID: 1, Type: impl.PropSlave, MasterID: 3}); !errors.Is(err, impl.ErrMasterInvalid) {
		t.Fatalf("private master: want ErrMasterInvalid, got %v", err)
	}
}

func TestAddMountLimit(t *testing.T) {
	tb := impl.NewPropagationPeerTable(impl.PeerTableConfig{MaxPoints: 2})
	addMount(t, tb, impl.MountSpec{ID: 1, Name: "/srv", Type: impl.PropShared})
	addMount(t, tb, impl.MountSpec{ID: 2, Name: "/data", Type: impl.PropPrivate})
	err := tb.AddMount(impl.MountSpec{ID: 3, Name: "/log", Type: impl.PropPrivate})
	if !errors.Is(err, impl.ErrMountLimit) {
		t.Fatalf("want ErrMountLimit, got %v", err)
	}
}

func TestAttachRecordsMountOnSource(t *testing.T) {
	tb := newPeerTable(t)
	root := addSharedRoot(t, tb)
	if _, err := tb.Attach(impl.AttachRequest{PointID: root, MountID: 50, Name: "data"}); err != nil {
		t.Fatalf("attach: %v", err)
	}
	children := tb.Children(root)
	if len(children) != 1 || children[0] != 50 {
		t.Fatalf("children = %v, want [50]", children)
	}
	if got := tb.Events(); got != 1 {
		t.Fatalf("events = %d, want 1", got)
	}
}

func TestAttachPropagatesToPeer(t *testing.T) {
	tb := newPeerTable(t)
	root := addSharedRoot(t, tb)
	if err := tb.Bind(root, 2, 0, "/backup"); err != nil {
		t.Fatalf("bind peer: %v", err)
	}
	receivers, err := tb.Attach(impl.AttachRequest{PointID: root, MountID: 50, Name: "data"})
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	if !containsID(receivers, 2) {
		t.Fatalf("receivers = %v, want peer 2", receivers)
	}
	children := tb.Children(2)
	if len(children) != 1 || children[0] != 50 {
		t.Fatalf("peer children = %v, want [50]", children)
	}
}

func TestAttachRejectsEmptyName(t *testing.T) {
	tb := newPeerTable(t)
	root := addSharedRoot(t, tb)
	if _, err := tb.Attach(impl.AttachRequest{PointID: root, MountID: 51}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestAttachRejectsUnbindablePoint(t *testing.T) {
	tb := newPeerTable(t)
	addSharedRoot(t, tb)
	addMount(t, tb, impl.MountSpec{ID: 2, Name: "/proc", Type: impl.PropUnbindable})
	if _, err := tb.Attach(impl.AttachRequest{PointID: 2, MountID: 52, Name: "x"}); !errors.Is(err, impl.ErrUnbindable) {
		t.Fatalf("want ErrUnbindable, got %v", err)
	}
}

func TestDetachRemovesFromPeers(t *testing.T) {
	tb := newPeerTable(t)
	root := addSharedRoot(t, tb)
	if err := tb.Bind(root, 2, 0, "/backup"); err != nil {
		t.Fatalf("bind peer: %v", err)
	}
	if _, err := tb.Attach(impl.AttachRequest{PointID: root, MountID: 60, Name: "data"}); err != nil {
		t.Fatalf("attach: %v", err)
	}
	receivers, err := tb.Detach(impl.DetachRequest{PointID: root, MountID: 60})
	if err != nil {
		t.Fatalf("detach: %v", err)
	}
	if !containsID(receivers, 2) {
		t.Fatalf("receivers = %v, want peer 2", receivers)
	}
	if got := tb.Children(root); len(got) != 0 {
		t.Fatalf("source children = %v, want empty", got)
	}
	if got := tb.Children(2); len(got) != 0 {
		t.Fatalf("peer children = %v, want empty", got)
	}
	if got := tb.Events(); got != 2 {
		t.Fatalf("events = %d, want 2", got)
	}
}

func TestDetachRejectsUnknownMount(t *testing.T) {
	tb := newPeerTable(t)
	root := addSharedRoot(t, tb)
	if _, err := tb.Detach(impl.DetachRequest{PointID: root, MountID: 99}); !errors.Is(err, impl.ErrNotAttached) {
		t.Fatalf("want ErrNotAttached, got %v", err)
	}
}

func TestBindCopiesGroup(t *testing.T) {
	tb := newPeerTable(t)
	root := addSharedRoot(t, tb)
	if err := tb.Bind(root, 2, 0, "/backup"); err != nil {
		t.Fatalf("bind: %v", err)
	}
	info, ok := tb.Lookup(2)
	if !ok || info.Type != impl.PropShared {
		t.Fatalf("copy info = %+v/%v", info, ok)
	}
	if info.Group != tb.PeerGroup(root) {
		t.Fatalf("copy group = %d, want %d", info.Group, tb.PeerGroup(root))
	}
	if got := len(tb.Members(info.Group)); got != 2 {
		t.Fatalf("members = %d, want 2", got)
	}
}

func TestRecursiveBindValidation(t *testing.T) {
	tb := newPeerTable(t)
	root := addSharedRoot(t, tb)
	if err := tb.RecursiveBind(77, 10, 0, "/x"); !errors.Is(err, impl.ErrNoMount) {
		t.Fatalf("missing source: want ErrNoMount, got %v", err)
	}
	if err := tb.RecursiveBind(root, root, 0, "/x"); !errors.Is(err, impl.ErrMountExists) {
		t.Fatalf("duplicate id: want ErrMountExists, got %v", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	tb := newPeerTable(t)
	root := addSharedRoot(t, tb)
	if err := tb.Bind(root, 2, 0, "/backup"); err != nil {
		t.Fatalf("bind: %v", err)
	}
	if _, err := tb.Attach(impl.AttachRequest{PointID: root, MountID: 70, Name: "data"}); err != nil {
		t.Fatalf("attach: %v", err)
	}
	state, err := tb.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Version != 1 {
		t.Fatalf("version = %d, want 1", state.Version)
	}
	restored := newPeerTable(t)
	if err := restored.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Children(2); len(got) != 1 || got[0] != 70 {
		t.Fatalf("restored peer children = %v, want [70]", got)
	}
	if got := restored.Events(); got != 1 {
		t.Fatalf("restored events = %d, want 1", got)
	}
	if err := restored.Restore(impl.PeerTableState{Version: 7}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("bad version: want ErrInvalidInput, got %v", err)
	}
}
