package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-sys-03"
)

var rootUserNS = impl.NamespaceRef{Kind: impl.NsUser, Inode: 1}

func newRegistry(t *testing.T) *impl.NamespaceOwnerRegistry {
	t.Helper()
	return impl.NewNamespaceOwnerRegistry(impl.RegistryConfig{MaxMembers: 16})
}

func createNamespace(t *testing.T, r *impl.NamespaceOwnerRegistry, spec impl.NamespaceSpec) {
	t.Helper()
	if err := r.Create(spec); err != nil {
		t.Fatalf("create %+v: %v", spec.Ref, err)
	}
}

func createRootUser(t *testing.T, r *impl.NamespaceOwnerRegistry) {
	t.Helper()
	createNamespace(t, r, impl.NamespaceSpec{Ref: rootUserNS})
}

func ownedPidNS(inode uint64) impl.NamespaceSpec {
	return impl.NamespaceSpec{
		Ref:   impl.NamespaceRef{Kind: impl.NsPID, Inode: inode},
		Owner: rootUserNS,
	}
}

func TestCreateUserNamespace(t *testing.T) {
	r := newRegistry(t)
	createRootUser(t, r)
	info, ok := r.Lookup(rootUserNS)
	if !ok {
		t.Fatal("root user namespace should be registered")
	}
	if info.Ref != rootUserNS || info.Members != 0 {
		t.Fatalf("info = %+v", info)
	}
	if info.Owner != (impl.NamespaceRef{}) {
		t.Fatalf("root owner = %+v, want zero", info.Owner)
	}
	if got := r.Count(impl.NsUser); got != 1 {
		t.Fatalf("user namespaces = %d, want 1", got)
	}
	if got := r.Stats().Created; got != 1 {
		t.Fatalf("created = %d, want 1", got)
	}
}

func TestCreateRejectsZeroInode(t *testing.T) {
	r := newRegistry(t)
	spec := impl.NamespaceSpec{Ref: impl.NamespaceRef{Kind: impl.NsUser, Inode: 0}}
	if err := r.Create(spec); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestCreateRejectsInvalidKind(t *testing.T) {
	r := newRegistry(t)
	spec := impl.NamespaceSpec{Ref: impl.NamespaceRef{Kind: impl.NsKind("cgroup"), Inode: 5}}
	if err := r.Create(spec); !errors.Is(err, impl.ErrInvalidKind) {
		t.Fatalf("want ErrInvalidKind, got %v", err)
	}
}

func TestCreateRejectsDuplicate(t *testing.T) {
	r := newRegistry(t)
	createRootUser(t, r)
	if err := r.Create(impl.NamespaceSpec{Ref: rootUserNS}); !errors.Is(err, impl.ErrNamespaceExists) {
		t.Fatalf("want ErrNamespaceExists, got %v", err)
	}
}

func TestCreateRequiresExistingOwner(t *testing.T) {
	r := newRegistry(t)
	createRootUser(t, r)
	missing := impl.NamespaceSpec{
		Ref:   impl.NamespaceRef{Kind: impl.NsPID, Inode: 10},
		Owner: impl.NamespaceRef{Kind: impl.NsUser, Inode: 99},
	}
	if err := r.Create(missing); !errors.Is(err, impl.ErrNoNamespace) {
		t.Fatalf("missing owner: want ErrNoNamespace, got %v", err)
	}
	wrongKind := impl.NamespaceSpec{
		Ref:   impl.NamespaceRef{Kind: impl.NsPID, Inode: 11},
		Owner: impl.NamespaceRef{Kind: impl.NsPID, Inode: 1},
	}
	if err := r.Create(wrongKind); !errors.Is(err, impl.ErrInvalidKind) {
		t.Fatalf("owner kind: want ErrInvalidKind, got %v", err)
	}
}

func TestJoinAddsMember(t *testing.T) {
	r := newRegistry(t)
	createRootUser(t, r)
	createNamespace(t, r, ownedPidNS(10))
	ref := ownedPidNS(10).Ref
	if err := r.Join(ref, impl.Caller{PID: 100, UserNS: rootUserNS, Capable: true}); err != nil {
		t.Fatalf("join: %v", err)
	}
	if got := r.Members(ref); got != 1 {
		t.Fatalf("members = %d, want 1", got)
	}
	if got := r.Stats().Joined; got != 1 {
		t.Fatalf("joined = %d, want 1", got)
	}
	if got := r.Active(); got != 1 {
		t.Fatalf("active = %d, want 1", got)
	}
}

func TestJoinIdempotent(t *testing.T) {
	r := newRegistry(t)
	createRootUser(t, r)
	createNamespace(t, r, ownedPidNS(10))
	ref := ownedPidNS(10).Ref
	caller := impl.Caller{PID: 100, UserNS: rootUserNS, Capable: true}
	if err := r.Join(ref, caller); err != nil {
		t.Fatalf("first join: %v", err)
	}
	if err := r.Join(ref, caller); err != nil {
		t.Fatalf("second join: %v", err)
	}
	if got := r.Members(ref); got != 1 {
		t.Fatalf("members = %d, want 1", got)
	}
	if got := r.Stats().Joined; got != 1 {
		t.Fatalf("joined = %d, want 1", got)
	}
}

func TestJoinRejectsUnknownNamespace(t *testing.T) {
	r := newRegistry(t)
	ref := impl.NamespaceRef{Kind: impl.NsPID, Inode: 77}
	if err := r.Join(ref, impl.Caller{PID: 100, UserNS: rootUserNS, Capable: true}); !errors.Is(err, impl.ErrNoNamespace) {
		t.Fatalf("want ErrNoNamespace, got %v", err)
	}
}

func TestJoinRequiresCapability(t *testing.T) {
	r := newRegistry(t)
	createRootUser(t, r)
	createNamespace(t, r, ownedPidNS(10))
	ref := ownedPidNS(10).Ref
	err := r.Join(ref, impl.Caller{PID: 100, UserNS: rootUserNS, Capable: false})
	if !errors.Is(err, impl.ErrPermission) {
		t.Fatalf("want ErrPermission, got %v", err)
	}
	if got := r.Members(ref); got != 0 {
		t.Fatalf("members = %d, want 0", got)
	}
	if got := r.Stats().Denied; got != 1 {
		t.Fatalf("denied = %d, want 1", got)
	}
}

func TestJoinRejectsUnknownCallerUserNS(t *testing.T) {
	r := newRegistry(t)
	createRootUser(t, r)
	createNamespace(t, r, ownedPidNS(10))
	ref := ownedPidNS(10).Ref
	caller := impl.Caller{PID: 100, UserNS: impl.NamespaceRef{Kind: impl.NsUser, Inode: 99}, Capable: true}
	if err := r.Join(ref, caller); !errors.Is(err, impl.ErrNoNamespace) {
		t.Fatalf("want ErrNoNamespace, got %v", err)
	}
}

func TestExitRemovesMember(t *testing.T) {
	r := newRegistry(t)
	createRootUser(t, r)
	createNamespace(t, r, ownedPidNS(10))
	ref := ownedPidNS(10).Ref
	caller := impl.Caller{UserNS: rootUserNS, Capable: true}
	caller.PID = 100
	if err := r.Join(ref, caller); err != nil {
		t.Fatalf("join 100: %v", err)
	}
	caller.PID = 200
	if err := r.Join(ref, caller); err != nil {
		t.Fatalf("join 200: %v", err)
	}
	if err := r.Exit(ref, 100); err != nil {
		t.Fatalf("exit 100: %v", err)
	}
	if got := r.Members(ref); got != 1 {
		t.Fatalf("members = %d, want 1", got)
	}
	if got := r.Active(); got != 1 {
		t.Fatalf("active = %d, want 1", got)
	}
	if got := r.Stats().Exited; got != 1 {
		t.Fatalf("exited = %d, want 1", got)
	}
	if _, ok := r.Lookup(ref); !ok {
		t.Fatal("namespace should still exist with one member left")
	}
}

func TestExitUnknownMember(t *testing.T) {
	r := newRegistry(t)
	createRootUser(t, r)
	createNamespace(t, r, ownedPidNS(10))
	ref := ownedPidNS(10).Ref
	if err := r.Exit(ref, 999); !errors.Is(err, impl.ErrNoMember) {
		t.Fatalf("want ErrNoMember, got %v", err)
	}
}

func TestMembersIsolation(t *testing.T) {
	r := newRegistry(t)
	createRootUser(t, r)
	createNamespace(t, r, ownedPidNS(20))
	createNamespace(t, r, ownedPidNS(21))
	first := ownedPidNS(20).Ref
	second := ownedPidNS(21).Ref
	if err := r.Join(first, impl.Caller{PID: 1, UserNS: rootUserNS, Capable: true}); err != nil {
		t.Fatalf("join first: %v", err)
	}
	if err := r.Join(second, impl.Caller{PID: 2, UserNS: rootUserNS, Capable: true}); err != nil {
		t.Fatalf("join second: %v", err)
	}
	if got := r.Members(first); got != 1 {
		t.Fatalf("first members = %d, want 1", got)
	}
	if got := r.Members(second); got != 1 {
		t.Fatalf("second members = %d, want 1", got)
	}
	if got := r.Active(); got != 2 {
		t.Fatalf("active = %d, want 2", got)
	}
	if got := r.Count(impl.NsPID); got != 2 {
		t.Fatalf("pid namespaces = %d, want 2", got)
	}
}

func TestStatsCounters(t *testing.T) {
	r := newRegistry(t)
	createRootUser(t, r)
	createNamespace(t, r, impl.NamespaceSpec{
		Ref:   impl.NamespaceRef{Kind: impl.NsMnt, Inode: 30},
		Owner: rootUserNS,
	})
	if err := r.Join(impl.NamespaceRef{Kind: impl.NsMnt, Inode: 30}, impl.Caller{PID: 7, UserNS: rootUserNS, Capable: true}); err != nil {
		t.Fatalf("join: %v", err)
	}
	stats := r.Stats()
	if stats.Created != 2 || stats.Joined != 1 || stats.Namespaces != 2 || stats.Members != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if got := r.Count(impl.NsMnt); got != 1 {
		t.Fatalf("mnt namespaces = %d, want 1", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	r := newRegistry(t)
	createRootUser(t, r)
	createNamespace(t, r, ownedPidNS(10))
	ref := ownedPidNS(10).Ref
	if err := r.Join(ref, impl.Caller{PID: 100, UserNS: rootUserNS, Capable: true}); err != nil {
		t.Fatalf("join: %v", err)
	}
	snap, err := r.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := newRegistry(t)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	info, ok := restored.Lookup(ref)
	if !ok || info.Members != 1 {
		t.Fatalf("lookup after restore = %+v/%v", info, ok)
	}
	if err := restored.Join(ref, impl.Caller{PID: 200, UserNS: rootUserNS, Capable: true}); err != nil {
		t.Fatalf("join after restore: %v", err)
	}
	if got := restored.Members(ref); got != 2 {
		t.Fatalf("members after restore = %d, want 2", got)
	}
	if err := restored.Restore(impl.RegistryState{Version: 99}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("bad version: want ErrInvalidInput, got %v", err)
	}
}
