package selfcheck_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"testing"

	task "gsb/batch55-go-sys-04"
)

func newTable(maxPoints int) *task.PropagationPeerTable {
	return task.NewPropagationPeerTable(task.PeerTableConfig{MaxPoints: maxPoints})
}

func mustAdd(t *testing.T, tb *task.PropagationPeerTable, spec task.MountSpec) {
	t.Helper()
	if err := tb.AddMount(spec); err != nil {
		t.Fatalf("AddMount(%+v) unexpected error: %v", spec, err)
	}
}

func wantErr(t *testing.T, err error, target error, label string) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("%s: want %v, got %v", label, target, err)
	}
}

func idsContain(ids []uint64, want uint64) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

func sameIDs(got, want []uint64) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// canonicalSharedTree builds the shared /srv group with two bind peers and
// returns (table, sourceID, peerIDs).
func canonicalSharedTree(t *testing.T) (*task.PropagationPeerTable, uint64, []uint64) {
	t.Helper()
	tb := newTable(64)
	mustAdd(t, tb, task.MountSpec{ID: 1, Name: "/srv", Type: task.PropShared})
	if err := tb.Bind(1, 2, 0, "/backup"); err != nil {
		t.Fatalf("bind /backup: %v", err)
	}
	if err := tb.Bind(1, 3, 0, "/mirror"); err != nil {
		t.Fatalf("bind /mirror: %v", err)
	}
	return tb, 1, []uint64{2, 3}
}

func TestAddMountValidationMatrix(t *testing.T) {
	tb := newTable(16)

	wantErr(t, tb.AddMount(task.MountSpec{ID: 1, Name: "/x", Type: task.PropType("global")}), task.ErrInvalidType, "bad type")
	wantErr(t, tb.AddMount(task.MountSpec{ID: 0, Name: "/x", Type: task.PropShared}), task.ErrInvalidInput, "zero id")
	wantErr(t, tb.AddMount(task.MountSpec{ID: 10, Name: "noid", Type: task.PropShared}), task.ErrInvalidInput, "root without slash")
	wantErr(t, tb.AddMount(task.MountSpec{ID: 11, Name: "/", Type: task.PropShared}), task.ErrInvalidInput, "root only slash")
	wantErr(t, tb.AddMount(task.MountSpec{ID: 12, Name: "", ParentID: 1, Type: task.PropPrivate}), task.ErrInvalidInput, "empty child name")
	wantErr(t, tb.AddMount(task.MountSpec{ID: 13, Name: "a/b", ParentID: 1, Type: task.PropPrivate}), task.ErrInvalidInput, "child name with slash")

	mustAdd(t, tb, task.MountSpec{ID: 1, Name: "/srv", Type: task.PropShared})
	wantErr(t, tb.AddMount(task.MountSpec{ID: 1, Name: "/other", Type: task.PropShared}), task.ErrMountExists, "duplicate id")
	wantErr(t, tb.AddMount(task.MountSpec{ID: 2, Name: "/srv", Type: task.PropPrivate}), task.ErrMountExists, "duplicate root path")

	mustAdd(t, tb, task.MountSpec{ID: 3, Name: "data", ParentID: 1, Type: task.PropPrivate})
	wantErr(t, tb.AddMount(task.MountSpec{ID: 4, Name: "data", ParentID: 99, Type: task.PropPrivate}), task.ErrNoMount, "missing parent")
	wantErr(t, tb.AddMount(task.MountSpec{ID: 5, Name: "data", ParentID: 1, Type: task.PropPrivate}), task.ErrMountExists, "duplicate child path")

	// Same segment name under different parents is a distinct path.
	mustAdd(t, tb, task.MountSpec{ID: 6, Name: "/opt", Type: task.PropPrivate})
	mustAdd(t, tb, task.MountSpec{ID: 7, Name: "data", ParentID: 6, Type: task.PropPrivate})
	info, ok := tb.Lookup(7)
	if !ok || info.Path != "/opt/data" {
		t.Fatalf("lookup 7 = %+v ok=%v", info, ok)
	}
}

func TestDefaultLimitIs64(t *testing.T) {
	tb := task.NewPropagationPeerTable(task.PeerTableConfig{})
	for i := uint64(1); i <= 64; i++ {
		mustAdd(t, tb, task.MountSpec{ID: i, Name: fmt.Sprintf("/p%d", i), Type: task.PropPrivate})
	}
	err := tb.AddMount(task.MountSpec{ID: 65, Name: "/p65", Type: task.PropPrivate})
	wantErr(t, err, task.ErrMountLimit, "default cap 64")
}

func TestMountLimitHardChecks(t *testing.T) {
	tb := newTable(2)
	mustAdd(t, tb, task.MountSpec{ID: 1, Name: "/srv", Type: task.PropShared})
	mustAdd(t, tb, task.MountSpec{ID: 2, Name: "/data", Type: task.PropPrivate})
	wantErr(t, tb.AddMount(task.MountSpec{ID: 3, Name: "/log", Type: task.PropPrivate}), task.ErrMountLimit, "add limit")
	wantErr(t, tb.Bind(1, 4, 0, "/backup"), task.ErrMountLimit, "bind limit")
	wantErr(t, tb.RecursiveBind(1, 5, 0, "/tree"), task.ErrMountLimit, "recursive bind limit")
}

func TestGroupAndMasterAssignment(t *testing.T) {
	tb := newTable(16)
	mustAdd(t, tb, task.MountSpec{ID: 1, Name: "/srv", Type: task.PropShared})
	mustAdd(t, tb, task.MountSpec{ID: 2, Name: "/backup", Type: task.PropShared})
	if tb.PeerGroup(1) == 0 || tb.PeerGroup(1) == tb.PeerGroup(2) {
		t.Fatalf("each shared add owns a fresh group: g1=%d g2=%d", tb.PeerGroup(1), tb.PeerGroup(2))
	}

	wantErr(t, tb.AddMount(task.MountSpec{ID: 3, Name: "d1", ParentID: 1, Type: task.PropSlave}), task.ErrMasterInvalid, "slave without master")
	wantErr(t, tb.AddMount(task.MountSpec{ID: 4, Name: "d2", ParentID: 1, Type: task.PropSlave, MasterID: 99}), task.ErrMasterInvalid, "slave missing master")
	mustAdd(t, tb, task.MountSpec{ID: 5, Name: "/priv", Type: task.PropPrivate})
	wantErr(t, tb.AddMount(task.MountSpec{ID: 6, Name: "d3", ParentID: 1, Type: task.PropSlave, MasterID: 5}), task.ErrMasterInvalid, "slave of private")
	mustAdd(t, tb, task.MountSpec{ID: 7, Name: "/proc", Type: task.PropUnbindable})
	wantErr(t, tb.AddMount(task.MountSpec{ID: 8, Name: "d4", ParentID: 1, Type: task.PropSlave, MasterID: 7}), task.ErrMasterInvalid, "slave of unbindable")

	mustAdd(t, tb, task.MountSpec{ID: 9, Name: "data", ParentID: 1, Type: task.PropSlave, MasterID: 1})
	if got := tb.PeerGroup(9); got != tb.PeerGroup(1) {
		t.Fatalf("slave group = %d, want master group %d", got, tb.PeerGroup(1))
	}
	if info, _ := tb.Lookup(9); info.MasterID != 1 || info.Type != task.PropSlave {
		t.Fatalf("slave info = %+v", info)
	}
	for _, id := range []uint64{5, 7} {
		info, _ := tb.Lookup(id)
		if info.Group != 0 || info.MasterID != 0 {
			t.Fatalf("private/unbindable %d info = %+v", id, info)
		}
	}
}

func TestAttachValidationAndSortedReceivers(t *testing.T) {
	tb, root, _ := canonicalSharedTree(t)

	var err error
	_, err = tb.Attach(task.AttachRequest{PointID: root, MountID: 0, Name: "x"})
	wantErr(t, err, task.ErrInvalidInput, "zero mount id")
	_, err = tb.Attach(task.AttachRequest{PointID: root, MountID: 100, Name: ""})
	wantErr(t, err, task.ErrInvalidInput, "empty attach name")
	_, err = tb.Attach(task.AttachRequest{PointID: root, MountID: 100, Name: "a/b"})
	wantErr(t, err, task.ErrInvalidInput, "slashed attach name")
	_, err = tb.Attach(task.AttachRequest{PointID: 999, MountID: 100, Name: "x"})
	wantErr(t, err, task.ErrNoMount, "attach missing point")

	// Peer IDs 9, 2, 5 join root's group; returned receiver list must be ascending.
	for _, spec := range []struct {
		id, newID uint64
		name      string
	}{
		{id: 9, newID: 9, name: "/p9"},
		{id: 5, newID: 5, name: "/p5"},
	} {
		if err := tb.Bind(root, spec.newID, 0, spec.name); err != nil {
			t.Fatalf("bind %d: %v", spec.newID, err)
		}
	}
	receivers, err := tb.Attach(task.AttachRequest{PointID: root, MountID: 200, Name: "data"})
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	want := []uint64{2, 3, 5, 9}
	if !sameIDs(receivers, want) {
		t.Fatalf("receivers = %v, want %v", receivers, want)
	}
	for _, id := range want {
		if got := tb.Children(id); !sameIDs(got, []uint64{200}) {
			t.Fatalf("Children(%d) = %v, want [200]", id, got)
		}
	}
	if got := tb.Children(root); !sameIDs(got, []uint64{200}) {
		t.Fatalf("source children = %v", got)
	}
}

func TestUnbindableRejectsAllEventsAndCopies(t *testing.T) {
	tb := newTable(16)
	mustAdd(t, tb, task.MountSpec{ID: 1, Name: "/srv", Type: task.PropShared})
	mustAdd(t, tb, task.MountSpec{ID: 2, Name: "/proc", Type: task.PropUnbindable})

	_, err := tb.Attach(task.AttachRequest{PointID: 2, MountID: 52, Name: "tasks"})
	wantErr(t, err, task.ErrUnbindable, "attach unbindable")
	wantErr(t, tb.Bind(2, 20, 0, "/proc-copy"), task.ErrUnbindable, "bind unbindable")
	wantErr(t, tb.RecursiveBind(2, 21, 0, "/proc-tree"), task.ErrUnbindable, "recursive bind unbindable")
	if got := tb.Children(2); len(got) != 0 {
		t.Fatalf("unbindable receipts = %v", got)
	}
	if got := tb.Events(); got != 0 {
		t.Fatalf("events = %d, want 0 (all rejected)", got)
	}
}

func TestDuplicateEventOnceOnly(t *testing.T) {
	tb, root, peers := canonicalSharedTree(t)
	req := task.AttachRequest{PointID: root, MountID: 500, Name: "data"}
	if _, err := tb.Attach(req); err != nil {
		t.Fatalf("first attach: %v", err)
	}
	eventsAfterFirst := tb.Events()
	_, err := tb.Attach(req)
	wantErr(t, err, task.ErrDuplicateEvent, "duplicate at source")
	// Same MountID submitted from a peer that already carries it is also duplicate.
	_, err = tb.Attach(task.AttachRequest{PointID: peers[0], MountID: 500, Name: "data"})
	wantErr(t, err, task.ErrDuplicateEvent, "duplicate at peer")
	if tb.Events() != eventsAfterFirst {
		t.Fatalf("events grew after duplicate: %d vs %d", tb.Events(), eventsAfterFirst)
	}
	for _, id := range append([]uint64{root}, peers...) {
		if got := tb.Children(id); !sameIDs(got, []uint64{500}) {
			t.Fatalf("Children(%d) = %v, want exactly [500]", id, got)
		}
	}

	// Detach fully reverses the event; the same MountID can then be attached again.
	affected, err := tb.Detach(task.DetachRequest{PointID: root, MountID: 500})
	if err != nil {
		t.Fatalf("detach: %v", err)
	}
	if len(affected) != 3 {
		t.Fatalf("affected = %v, want 3 points", affected)
	}
	if _, err := tb.Attach(req); err != nil {
		t.Fatalf("reattach after detach should succeed: %v", err)
	}
	if got := tb.Events(); got != 3 { // attach + detach + attach
		t.Fatalf("events = %d, want 3", got)
	}
}

func TestDetachUnknownAndRemoval(t *testing.T) {
	tb, root, _ := canonicalSharedTree(t)
	_, err := tb.Detach(task.DetachRequest{PointID: root, MountID: 999})
	wantErr(t, err, task.ErrNotAttached, "detach unknown")

	_, err = tb.Attach(task.AttachRequest{PointID: root, MountID: 600, Name: "data"})
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	affected, err := tb.Detach(task.DetachRequest{PointID: root, MountID: 600})
	if err != nil {
		t.Fatalf("detach: %v", err)
	}
	if !sameIDs(affected, []uint64{1, 2, 3}) {
		t.Fatalf("affected = %v, want [1 2 3]", affected)
	}
	for _, id := range []uint64{1, 2, 3} {
		if got := tb.Children(id); len(got) != 0 {
			t.Fatalf("Children(%d) after detach = %v", id, got)
		}
	}
	_, err = tb.Detach(task.DetachRequest{PointID: root, MountID: 600})
	wantErr(t, err, task.ErrNotAttached, "detach again")
}

// buildSlaveChain creates /srv shared group g with slave data->master /srv,
// chained slave log->data and a sibling slave cache->/srv.
func buildSlaveChain(t *testing.T) *task.PropagationPeerTable {
	t.Helper()
	tb := newTable(64)
	mustAdd(t, tb, task.MountSpec{ID: 1, Name: "/srv", Type: task.PropShared})
	mustAdd(t, tb, task.MountSpec{ID: 2, Name: "data", ParentID: 1, Type: task.PropSlave, MasterID: 1})
	mustAdd(t, tb, task.MountSpec{ID: 3, Name: "log", ParentID: 2, Type: task.PropSlave, MasterID: 2})
	mustAdd(t, tb, task.MountSpec{ID: 4, Name: "cache", ParentID: 1, Type: task.PropSlave, MasterID: 1})
	return tb
}

func TestSlaveOriginDoesNotBackpropagate(t *testing.T) {
	tb := buildSlaveChain(t)

	beforeMaster := tb.Children(1)
	if len(beforeMaster) != 0 {
		t.Fatalf("master precondition: %v", beforeMaster)
	}
	receivers, err := tb.Attach(task.AttachRequest{PointID: 2, MountID: 6001, Name: "shard"})
	if err != nil {
		t.Fatalf("slave attach: %v", err)
	}
	if !sameIDs(receivers, []uint64{3}) {
		t.Fatalf("slave-origin receivers = %v, want only downstream [3]", receivers)
	}
	if got := tb.Children(1); len(got) != 0 {
		t.Fatalf("master side new entries = %v, want 0", got)
	}
	if got := tb.Children(2); !sameIDs(got, []uint64{6001}) {
		t.Fatalf("slave source receipts = %v", got)
	}
	if got := tb.Children(3); !sameIDs(got, []uint64{6001}) {
		t.Fatalf("downstream slave receipts = %v", got)
	}
	if got := tb.Children(4); len(got) != 0 {
		t.Fatalf("sibling slave must not receive slave-origin event: %v", got)
	}
}

func TestMasterOriginReachesFullSlaveClosure(t *testing.T) {
	tb := buildSlaveChain(t)
	receivers, err := tb.Attach(task.AttachRequest{PointID: 1, MountID: 6002, Name: "data"})
	if err != nil {
		t.Fatalf("master attach: %v", err)
	}
	if !sameIDs(receivers, []uint64{2, 3, 4}) {
		t.Fatalf("master receivers = %v, want [2 3 4]", receivers)
	}
	for _, id := range []uint64{2, 3, 4} {
		if got := tb.Children(id); !idsContain(got, 6002) {
			t.Fatalf("slave %d missing 6002: %v", id, got)
		}
	}
}

func TestPrivateAttachIsLocalOnly(t *testing.T) {
	tb := newTable(16)
	mustAdd(t, tb, task.MountSpec{ID: 1, Name: "/srv", Type: task.PropShared})
	mustAdd(t, tb, task.MountSpec{ID: 2, Name: "/priv", Type: task.PropPrivate})
	if _, err := tb.Attach(task.AttachRequest{PointID: 2, MountID: 700, Name: "x"}); err != nil {
		t.Fatalf("private attach: %v", err)
	}
	if got := tb.Children(2); !sameIDs(got, []uint64{700}) {
		t.Fatalf("private receipts = %v", got)
	}
	if got := tb.Children(1); len(got) != 0 {
		t.Fatalf("private event leaked to shared: %v", got)
	}
}

func TestBindCopiesTypeGroupAndMasterButNotSubtree(t *testing.T) {
	tb := buildSlaveChain(t)
	g := tb.PeerGroup(2)
	if err := tb.Bind(2, 20, 0, "/data-copy"); err != nil {
		t.Fatalf("bind slave: %v", err)
	}
	info, ok := tb.Lookup(20)
	if !ok {
		t.Fatal("bind copy missing")
	}
	if info.Type != task.PropSlave || info.Group != g || info.MasterID != 1 {
		t.Fatalf("bind copy info = %+v, want slave group %d master 1", info, g)
	}
	// Source subtree (id 3) is not copied: only one new point exists in the group
	// set reachable via the copy's master edge behavior.
	if members := tb.Members(g); len(members) != 5 { // ids 1,2,3,4 (group inherited) + 20
		t.Fatalf("members of group %d = %v, want 5", g, members)
	}
	// The slave copy is another downstream of master 1 and receives master events.
	receivers, err := tb.Attach(task.AttachRequest{PointID: 1, MountID: 800, Name: "data"})
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	if !idsContain(receivers, 20) {
		t.Fatalf("bind slave copy should receive master event: %v", receivers)
	}
	if got := tb.Children(20); !sameIDs(got, []uint64{800}) {
		t.Fatalf("copy receipts = %v", got)
	}

	wantErr(t, tb.Bind(1, 20, 0, "/dup"), task.ErrMountExists, "bind duplicate new id")
	wantErr(t, tb.Bind(1, 21, 0, "/srv"), task.ErrMountExists, "bind duplicate path")
	wantErr(t, tb.Bind(999, 22, 0, "/x"), task.ErrNoMount, "bind missing source")
	wantErr(t, tb.Bind(1, 23, 0, "no-slash-root"), task.ErrInvalidInput, "bind bad root name")
}

func TestRecursiveBindReusesSourceGroupAndFlattensSubtree(t *testing.T) {
	tb := newTable(64)
	mustAdd(t, tb, task.MountSpec{ID: 1, Name: "/srv", Type: task.PropShared})
	mustAdd(t, tb, task.MountSpec{ID: 2, Name: "data", ParentID: 1, Type: task.PropSlave, MasterID: 1})
	mustAdd(t, tb, task.MountSpec{ID: 3, Name: "log", ParentID: 2, Type: task.PropPrivate})
	originalIDs := map[uint64]bool{1: true, 2: true, 3: true}

	if err := tb.RecursiveBind(1, 10, 0, "/srv-rollback"); err != nil {
		t.Fatalf("recursive bind: %v", err)
	}
	copyGroup := tb.PeerGroup(10)
	if copyGroup != tb.PeerGroup(1) || copyGroup == 0 {
		t.Fatalf("copy group %d should reuse source group %d", copyGroup, tb.PeerGroup(1))
	}
	members := tb.Members(copyGroup)
	copiedIDs := make([]uint64, 0)
	paths := map[string]bool{}
	for _, id := range members {
		info, ok := tb.Lookup(id)
		if !ok {
			t.Fatalf("member %d missing", id)
		}
		if originalIDs[id] {
			continue
		}
		copiedIDs = append(copiedIDs, id)
		if info.Type != task.PropShared {
			t.Fatalf("copied %d type = %s, want shared", id, info.Type)
		}
		if info.Group != copyGroup {
			t.Fatalf("copied %d group = %d, want %d", id, info.Group, copyGroup)
		}
		paths[info.Path] = true
	}
	if len(copiedIDs) != 3 || !idsContain(copiedIDs, 10) {
		t.Fatalf("copied subtree ids = %v, want 3 ids including 10", copiedIDs)
	}
	for _, wantPath := range []string{"/srv-rollback", "/srv-rollback/data", "/srv-rollback/data/log"} {
		if !paths[wantPath] {
			t.Fatalf("copied paths %v missing %q", sortedKeys(paths), wantPath)
		}
	}

	// All copies are shared peers in one group, so an event at the copied root
	// reaches the copied descendants (and, reusing the group, the original root).
	receivers, err := tb.Attach(task.AttachRequest{PointID: 10, MountID: 7001, Name: "snap"})
	if err != nil {
		t.Fatalf("attach at copy root: %v", err)
	}
	for _, id := range copiedIDs {
		if id == 10 {
			continue
		}
		if !idsContain(receivers, id) {
			t.Fatalf("copied descendant %d not reached: receivers=%v", id, receivers)
		}
	}
	if !idsContain(receivers, 1) {
		t.Fatalf("reused group should connect copy to original /srv: %v", receivers)
	}
}

func TestRecursiveBindPrivateSourceCreatesNewGroup(t *testing.T) {
	tb := newTable(64)
	mustAdd(t, tb, task.MountSpec{ID: 1, Name: "/app", Type: task.PropPrivate})
	mustAdd(t, tb, task.MountSpec{ID: 2, Name: "cfg", ParentID: 1, Type: task.PropPrivate})

	if err := tb.RecursiveBind(1, 20, 0, "/app-copy"); err != nil {
		t.Fatalf("recursive bind private: %v", err)
	}
	newGroup := tb.PeerGroup(20)
	if newGroup == 0 || newGroup == tb.PeerGroup(1) {
		t.Fatalf("private source group 0 should yield a fresh group, got copy group %d", newGroup)
	}
	members := tb.Members(newGroup)
	if len(members) != 2 || !idsContain(members, 20) {
		t.Fatalf("new group members = %v, want exactly the 2 copies including 20", members)
	}
	for _, id := range members {
		if id == 1 || id == 2 {
			t.Fatalf("original private point %d must not join the new copy group", id)
		}
	}
	for _, id := range members {
		info, _ := tb.Lookup(id)
		if info.Type != task.PropShared || info.Group != newGroup {
			t.Fatalf("copy %d = %+v", id, info)
		}
	}
	receivers, err := tb.Attach(task.AttachRequest{PointID: 20, MountID: 7100, Name: "x"})
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	if len(receivers) != 1 || receivers[0] == 1 {
		t.Fatalf("private-subtree copy event receivers = %v, want only sibling copy", receivers)
	}
	if got := tb.Children(1); len(got) != 0 {
		t.Fatalf("original private tree leaked: %v", got)
	}
}

func TestRecursiveBindValidationAndAtomicLimit(t *testing.T) {
	tb := newTable(3)
	mustAdd(t, tb, task.MountSpec{ID: 1, Name: "/srv", Type: task.PropShared})
	mustAdd(t, tb, task.MountSpec{ID: 2, Name: "data", ParentID: 1, Type: task.PropPrivate})

	wantErr(t, tb.RecursiveBind(77, 10, 0, "/x"), task.ErrNoMount, "missing source")
	wantErr(t, tb.RecursiveBind(1, 1, 0, "/x"), task.ErrMountExists, "new id equals existing")
	wantErr(t, tb.RecursiveBind(1, 10, 0, "/srv"), task.ErrMountExists, "root path collision")
	wantErr(t, tb.RecursiveBind(1, 10, 0, "/copy"), task.ErrMountLimit, "subtree exceeds cap")
	if _, ok := tb.Lookup(10); ok {
		t.Fatal("failed recursive bind must not leave root copy")
	}
	if got := tb.Members(tb.PeerGroup(1)); len(got) != 1 {
		t.Fatalf("group should be untouched after failed ops: %v", got)
	}

	mustAdd(t, tb, task.MountSpec{ID: 9, Name: "/proc", Type: task.PropUnbindable})
	wantErr(t, tb.RecursiveBind(9, 11, 0, "/proc-copy"), task.ErrUnbindable, "unbindable source")
}

func TestSetTypeTransitions(t *testing.T) {
	tb := buildSlaveChain(t)

	wantErr(t, tb.SetType(999, task.PropShared), task.ErrNoMount, "settype missing")
	wantErr(t, tb.SetType(1, task.PropType("weird")), task.ErrInvalidType, "settype bad type")
	// Shared root has no master.
	wantErr(t, tb.SetType(1, task.PropSlave), task.ErrMasterInvalid, "shared -> slave without master")

	// Slave 2 leaves its group when turned private; master relation is cleared.
	if err := tb.SetType(2, task.PropPrivate); err != nil {
		t.Fatalf("set private: %v", err)
	}
	if g := tb.PeerGroup(2); g != 0 {
		t.Fatalf("private group = %d, want 0", g)
	}
	info, _ := tb.Lookup(2)
	if info.MasterID != 0 {
		t.Fatalf("private should clear master, got %d", info.MasterID)
	}
	wantErr(t, tb.SetType(2, task.PropSlave), task.ErrMasterInvalid, "private without master -> slave")

	// Turning the master (id 1) private invalidates slave re-validation for id 4.
	if err := tb.SetType(1, task.PropPrivate); err != nil {
		t.Fatalf("set root private: %v", err)
	}
	wantErr(t, tb.SetType(4, task.PropSlave), task.ErrMasterInvalid, "slave whose master left group")

	// A shared peer converted to unbindable stops receiving group events.
	tb2, root, peers := canonicalSharedTree(t)
	if err := tb2.SetType(peers[0], task.PropUnbindable); err != nil {
		t.Fatalf("set unbindable: %v", err)
	}
	if g := tb2.PeerGroup(peers[0]); g != 0 {
		t.Fatalf("unbindable group = %d, want 0", g)
	}
	_, err := tb2.Attach(task.AttachRequest{PointID: peers[0], MountID: 900, Name: "x"})
	wantErr(t, err, task.ErrUnbindable, "attach converted unbindable")
	receivers, err := tb2.Attach(task.AttachRequest{PointID: root, MountID: 901, Name: "data"})
	if err != nil {
		t.Fatalf("attach after conversion: %v", err)
	}
	if idsContain(receivers, peers[0]) {
		t.Fatalf("unbindable peer must not receive: %v", receivers)
	}
	if got := tb2.Children(peers[0]); len(got) != 0 {
		t.Fatalf("unbindable peer receipts = %v", got)
	}

	// Private -> shared allocates a fresh group and starts propagating.
	tb3 := newTable(16)
	mustAdd(t, tb3, task.MountSpec{ID: 1, Name: "/p", Type: task.PropPrivate})
	if err := tb3.SetType(1, task.PropShared); err != nil {
		t.Fatalf("private -> shared: %v", err)
	}
	if g := tb3.PeerGroup(1); g == 0 {
		t.Fatal("converted shared should own a group")
	}
	if err := tb3.Bind(1, 2, 0, "/p-peer"); err != nil {
		t.Fatalf("bind after conversion: %v", err)
	}
	receivers, err = tb3.Attach(task.AttachRequest{PointID: 1, MountID: 902, Name: "x"})
	if err != nil || !sameIDs(receivers, []uint64{2}) {
		t.Fatalf("converted shared propagation receivers = %v err=%v", receivers, err)
	}
}

func TestChildrenReturnsDefensiveCopy(t *testing.T) {
	tb, root, _ := canonicalSharedTree(t)
	if _, err := tb.Attach(task.AttachRequest{PointID: root, MountID: 1, Name: "a"}); err != nil {
		t.Fatal(err)
	}
	got := tb.Children(root)
	got[0] = 999999
	if again := tb.Children(root); !sameIDs(again, []uint64{1}) {
		t.Fatalf("internal receipts mutated through returned slice: %v", again)
	}
	info, _ := tb.Lookup(root)
	info.Receipts[0] = 42
	if again := tb.Children(root); !sameIDs(again, []uint64{1}) {
		t.Fatalf("internal receipts mutated through Lookup copy: %v", again)
	}
}

func TestSnapshotRestoreRoundTripAndJSON(t *testing.T) {
	tb := newTable(64)
	mustAdd(t, tb, task.MountSpec{ID: 1, Name: "/srv", Type: task.PropShared})
	mustAdd(t, tb, task.MountSpec{ID: 2, Name: "data", ParentID: 1, Type: task.PropSlave, MasterID: 1})
	if err := tb.RecursiveBind(1, 10, 0, "/srv-copy"); err != nil {
		t.Fatalf("recursive bind: %v", err)
	}
	if _, err := tb.Attach(task.AttachRequest{PointID: 1, MountID: 70, Name: "data"}); err != nil {
		t.Fatalf("attach: %v", err)
	}
	state, err := tb.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Version != 1 {
		t.Fatalf("version = %d", state.Version)
	}

	// Mutate after snapshot; restore must roll back to the snapshot point.
	if _, err := tb.Attach(task.AttachRequest{PointID: 1, MountID: 71, Name: "log"}); err != nil {
		t.Fatal(err)
	}
	if err := tb.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := tb.Events(); got != 1 {
		t.Fatalf("restored events = %d, want 1", got)
	}
	if got := tb.Children(1); !sameIDs(got, []uint64{70}) {
		t.Fatalf("restored root receipts = %v", got)
	}

	// JSON cross-restart round trip into a brand new table.
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	var decoded task.PeerTableState
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}
	fresh := newTable(64)
	if err := fresh.Restore(decoded); err != nil {
		t.Fatalf("json restore: %v", err)
	}
	if got := fresh.Events(); got != 1 {
		t.Fatalf("fresh events = %d", got)
	}
	if got := fresh.Children(1); !sameIDs(got, []uint64{70}) {
		t.Fatalf("fresh root receipts = %v", got)
	}
	// The recursive copy group and generated descendant ids survive and propagate.
	copyRoot := uint64(10)
	g := fresh.PeerGroup(copyRoot)
	if g == 0 || g != fresh.PeerGroup(1) {
		t.Fatalf("restored copy group = %d root group = %d", g, fresh.PeerGroup(1))
	}
	info, ok := fresh.Lookup(copyRoot)
	if !ok || info.Path != "/srv-copy" || info.Type != task.PropShared {
		t.Fatalf("restored copy info = %+v ok=%v", info, ok)
	}
	receivers, err := fresh.Attach(task.AttachRequest{PointID: copyRoot, MountID: 72, Name: "x"})
	if err != nil {
		t.Fatalf("attach after restore: %v", err)
	}
	if len(receivers) == 0 {
		t.Fatal("restored topology should still propagate")
	}

	// Bad version rejected and leaves current table untouched.
	before := tb.Events()
	wantErr(t, tb.Restore(task.PeerTableState{Version: 7}), task.ErrInvalidInput, "bad version")
	if tb.Events() != before {
		t.Fatal("failed restore must not mutate table")
	}
}

func TestSnapshotIsDeepCopy(t *testing.T) {
	tb, root, _ := canonicalSharedTree(t)
	if _, err := tb.Attach(task.AttachRequest{PointID: root, MountID: 1, Name: "a"}); err != nil {
		t.Fatal(err)
	}
	state, _ := tb.Snapshot()
	state.Points[root].Receipts[0] = 999
	state.Points[root] = task.MountRecord{ID: root}
	if got := tb.Children(root); !sameIDs(got, []uint64{1}) {
		t.Fatalf("snapshot aliases internal state: %v", got)
	}
}

func TestConcurrentAccess(t *testing.T) {
	tb := newTable(4096)
	var wg sync.WaitGroup

	// Concurrent registrations with unique IDs.
	for i := uint64(1); i <= 200; i++ {
		wg.Add(1)
		go func(id uint64) {
			defer wg.Done()
			_ = tb.AddMount(task.MountSpec{ID: id, Name: fmt.Sprintf("/m%d", id), Type: task.PropShared})
		}(i)
	}
	// Readers + event traffic on a stable shared group once root exists.
	mustAdd(t, tb, task.MountSpec{ID: 1000, Name: "/group-root", Type: task.PropShared})
	for i := uint64(1001); i <= 1020; i++ {
		mustAdd(t, tb, task.MountSpec{ID: i, Name: fmt.Sprintf("/peer%d", i), ParentID: 0, Type: task.PropShared})
		// Each shared AddMount creates its own group; instead bind copies into root group.
	}
	for i := uint64(1001); i <= 1020; i++ {
		// The above registered separate groups; create proper peers via Bind.
		if err := tb.Bind(1000, 2000+i, 0, fmt.Sprintf("/gpeer%d", i)); err != nil {
			t.Errorf("bind %d: %v", i, err)
		}
	}
	for m := uint64(3000); m < 3100; m++ {
		wg.Add(1)
		go func(mountID uint64) {
			defer wg.Done()
			if _, err := tb.Attach(task.AttachRequest{PointID: 1000, MountID: mountID, Name: "ev"}); err != nil {
				t.Errorf("attach %d: %v", mountID, err)
				return
			}
			if _, err := tb.Detach(task.DetachRequest{PointID: 1000, MountID: mountID}); err != nil {
				t.Errorf("detach %d: %v", mountID, err)
			}
		}(m)
	}
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = tb.Members(tb.PeerGroup(1000))
			_ = tb.Events()
			_, _ = tb.Snapshot()
		}()
	}
	wg.Wait()

	state, err := tb.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	restored := newTable(4096)
	if err := restored.Restore(state); err != nil {
		t.Fatalf("restore after concurrency: %v", err)
	}
	if got := restored.Events(); got != 200 { // 100 attach + 100 detach
		t.Fatalf("events after concurrent run = %d, want 200", got)
	}
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// TestDeliverableChecklistNumbers pins the four facts required by the handoff.
func TestDeliverableChecklistNumbers(t *testing.T) {
	// 1. One shared-group attach leaves exactly one entry on source and each peer.
	tb, root, peers := canonicalSharedTree(t)
	if _, err := tb.Attach(task.AttachRequest{PointID: root, MountID: 5001, Name: "data"}); err != nil {
		t.Fatal(err)
	}
	counts := map[uint64]int{}
	for _, id := range append([]uint64{root}, peers...) {
		counts[id] = len(tb.Children(id))
	}
	for id, n := range counts {
		if n != 1 {
			t.Fatalf("shared attach: point %d entries = %d, want 1", id, n)
		}
	}

	// 2. Unbindable attach is rejected with ErrUnbindable.
	ub := newTable(16)
	mustAdd(t, ub, task.MountSpec{ID: 1, Name: "/srv", Type: task.PropShared})
	mustAdd(t, ub, task.MountSpec{ID: 2, Name: "/proc", Type: task.PropUnbindable})
	_, err := ub.Attach(task.AttachRequest{PointID: 2, MountID: 5201, Name: "tasks"})
	wantErr(t, err, task.ErrUnbindable, "unbindable error code")
	if err.Error() != "unbindable mount" {
		t.Fatalf("error message = %q", err.Error())
	}

	// 3. Slave-origin attach adds zero entries on the master side.
	sl := buildSlaveChain(t)
	before := len(sl.Children(1))
	if _, err := sl.Attach(task.AttachRequest{PointID: 2, MountID: 6001, Name: "shard"}); err != nil {
		t.Fatal(err)
	}
	after := len(sl.Children(1))
	if after-before != 0 {
		t.Fatalf("master new entries after slave attach = %d, want 0", after-before)
	}

	// 4. Recursive bind of a shared-source subtree lands the whole copy in the
	// source's existing group.
	rb := newTable(64)
	mustAdd(t, rb, task.MountSpec{ID: 1, Name: "/srv", Type: task.PropShared})
	mustAdd(t, rb, task.MountSpec{ID: 2, Name: "data", ParentID: 1, Type: task.PropSlave, MasterID: 1})
	mustAdd(t, rb, task.MountSpec{ID: 3, Name: "log", ParentID: 2, Type: task.PropPrivate})
	if err := rb.RecursiveBind(1, 10, 0, "/srv-rollback"); err != nil {
		t.Fatal(err)
	}
	group := rb.PeerGroup(10)
	if group != rb.PeerGroup(1) || group == 0 {
		t.Fatalf("recursive subtree group = %d, source group = %d", group, rb.PeerGroup(1))
	}
}
