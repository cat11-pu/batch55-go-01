package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-sys-20"
)

func idTriple(v int) impl.Identity {
	return impl.Identity{Real: v, Effective: v, Saved: v}
}

func mustAllow(t *testing.T, uid, gid impl.Identity) *impl.TransitionAllowlist {
	t.Helper()
	a, err := impl.NewTransitionAllowlist(uid, gid)
	if err != nil {
		t.Fatalf("new allowlist: %v", err)
	}
	return a
}

func TestNewRejectsNegativeIdentity(t *testing.T) {
	if _, err := impl.NewTransitionAllowlist(impl.Identity{Real: -1}, idTriple(0)); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative uid: want ErrInvalidInput, got %v", err)
	}
	if _, err := impl.NewTransitionAllowlist(idTriple(0), impl.Identity{Saved: -3}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative gid: want ErrInvalidInput, got %v", err)
	}
}

func TestUnloadedPolicyAllowsTransitions(t *testing.T) {
	a := mustAllow(t, idTriple(1000), idTriple(2000))
	if err := a.SetUID(1001); err != nil {
		t.Fatalf("SetUID before load: %v", err)
	}
	if err := a.SetGID(2001); err != nil {
		t.Fatalf("SetGID before load: %v", err)
	}
	if err := a.SetResUID(1005, 1006, 1007); err != nil {
		t.Fatalf("SetResUID before load: %v", err)
	}
	if err := a.SetResGID(2005, 2006, 2007); err != nil {
		t.Fatalf("SetResGID before load: %v", err)
	}
	if err := a.Exec(1009); err != nil {
		t.Fatalf("Exec before load: %v", err)
	}
	if got := a.Stats(); got.Allowed != 5 || got.Denied != 0 {
		t.Fatalf("stats = %+v", got)
	}
	uid, gid := a.Identities()
	if uid != idTriple(1009) || gid != (impl.Identity{Real: 2005, Effective: 2006, Saved: 2007}) {
		t.Fatalf("identities = %+v / %+v", uid, gid)
	}
}

func TestLoadRejectsInvalidPair(t *testing.T) {
	a := mustAllow(t, idTriple(1000), idTriple(2000))
	if err := a.LoadUID([]impl.IDPair{{Parent: -1, Child: 1001}}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative parent: want ErrInvalidInput, got %v", err)
	}
	if err := a.LoadGID([]impl.IDPair{{Parent: 0, Child: -2}}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative child: want ErrInvalidInput, got %v", err)
	}
	if a.UIDPolicyLoaded() || a.GIDPolicyLoaded() {
		t.Fatal("failed load must not mark policy loaded")
	}
	if err := a.SetUID(4321); err != nil {
		t.Fatalf("unloaded uid must stay unrestricted: %v", err)
	}
}

func TestLoadUIDMarksControlledState(t *testing.T) {
	a := mustAllow(t, idTriple(1000), idTriple(2000))
	if err := a.LoadUID([]impl.IDPair{{Parent: 1000, Child: 1001}}); err != nil {
		t.Fatalf("load uid: %v", err)
	}
	if !a.UIDPolicyLoaded() || a.GIDPolicyLoaded() {
		t.Fatalf("loaded flags = %v/%v", a.UIDPolicyLoaded(), a.GIDPolicyLoaded())
	}
	if err := a.SetUID(999); !errors.Is(err, impl.ErrDenied) {
		t.Fatalf("unlisted target: want ErrDenied, got %v", err)
	}
	if err := a.SetUID(1001); err != nil {
		t.Fatalf("listed target: %v", err)
	}
}

func TestSetUIDAllowedUpdatesAllThree(t *testing.T) {
	a := mustAllow(t, idTriple(1000), idTriple(2000))
	_ = a.LoadUID([]impl.IDPair{{Parent: 1000, Child: 1001}})
	if err := a.SetUID(1001); err != nil {
		t.Fatalf("SetUID: %v", err)
	}
	uid, gid := a.Identities()
	if uid != idTriple(1001) {
		t.Fatalf("uid = %+v, want all 1001", uid)
	}
	if gid != idTriple(2000) {
		t.Fatalf("gid = %+v, want unchanged", gid)
	}
}

func TestDeniedSetUIDLeavesTriple(t *testing.T) {
	a := mustAllow(t, idTriple(1000), idTriple(2000))
	_ = a.LoadUID([]impl.IDPair{{Parent: 1000, Child: 1001}})
	if err := a.SetUID(1002); !errors.Is(err, impl.ErrDenied) {
		t.Fatalf("want ErrDenied, got %v", err)
	}
	uid, _ := a.Identities()
	if uid != idTriple(1000) {
		t.Fatalf("uid = %+v, want unchanged", uid)
	}
	if got := a.Stats(); got.Allowed != 0 || got.Denied != 1 {
		t.Fatalf("stats = %+v", got)
	}
}

func TestSetResUIDAllAllowed(t *testing.T) {
	a := mustAllow(t, idTriple(1000), idTriple(2000))
	_ = a.LoadUID([]impl.IDPair{{Parent: 1000, Child: 1001}, {Parent: 1000, Child: 1002}})
	if err := a.SetResUID(1001, 1002, 1001); err != nil {
		t.Fatalf("SetResUID: %v", err)
	}
	uid, _ := a.Identities()
	want := impl.Identity{Real: 1001, Effective: 1002, Saved: 1001}
	if uid != want {
		t.Fatalf("uid = %+v, want %+v", uid, want)
	}
}

func TestSetResUIDDenialIsAtomic(t *testing.T) {
	a := mustAllow(t, idTriple(1000), idTriple(2000))
	_ = a.LoadUID([]impl.IDPair{{Parent: 1000, Child: 1001}})
	if err := a.SetResUID(1002, 1001, 1001); !errors.Is(err, impl.ErrDenied) {
		t.Fatalf("want ErrDenied, got %v", err)
	}
	uid, _ := a.Identities()
	if uid != idTriple(1000) {
		t.Fatalf("uid changed on denial: %+v", uid)
	}
	if err := a.SetResUID(1001, 1001, 1001); err != nil {
		t.Fatalf("retry with allowed triple: %v", err)
	}
}

func TestSetGIDUsesSeparateList(t *testing.T) {
	a := mustAllow(t, idTriple(1000), idTriple(2000))
	if err := a.LoadGID([]impl.IDPair{{Parent: 2000, Child: 2001}}); err != nil {
		t.Fatalf("load gid: %v", err)
	}
	if err := a.SetGID(2001); err != nil {
		t.Fatalf("SetGID: %v", err)
	}
	if err := a.SetGID(2002); !errors.Is(err, impl.ErrDenied) {
		t.Fatalf("want ErrDenied, got %v", err)
	}
	if err := a.SetUID(9000); err != nil {
		t.Fatalf("uid list must stay unrestricted: %v", err)
	}
	uid, gid := a.Identities()
	if uid != idTriple(9000) || gid != idTriple(2001) {
		t.Fatalf("identities = %+v / %+v", uid, gid)
	}
}

func TestExecDeniedByUIDPolicy(t *testing.T) {
	a := mustAllow(t, idTriple(1000), idTriple(2000))
	_ = a.LoadUID([]impl.IDPair{{Parent: 1000, Child: 1001}})
	if err := a.Exec(1001); err != nil {
		t.Fatalf("Exec to listed target: %v", err)
	}
	if err := a.Exec(1002); !errors.Is(err, impl.ErrDenied) {
		t.Fatalf("want ErrDenied, got %v", err)
	}
	uid, _ := a.Identities()
	if uid != idTriple(1001) {
		t.Fatalf("uid = %+v, want unchanged 1001", uid)
	}
}

func TestSelfTransitionAlwaysAllowed(t *testing.T) {
	a := mustAllow(t, idTriple(1000), idTriple(2000))
	_ = a.LoadUID([]impl.IDPair{{Parent: 1000, Child: 1001}})
	if err := a.SetUID(1000); err != nil {
		t.Fatalf("self setuid: %v", err)
	}
	if err := a.Exec(1000); err != nil {
		t.Fatalf("self exec: %v", err)
	}
	if got := a.Stats(); got.Allowed != 2 || got.Denied != 0 {
		t.Fatalf("stats = %+v", got)
	}
}

func TestPolicyReloadReplacesEntries(t *testing.T) {
	a := mustAllow(t, idTriple(1000), idTriple(2000))
	_ = a.LoadUID([]impl.IDPair{{Parent: 1000, Child: 1001}})
	_ = a.LoadUID([]impl.IDPair{{Parent: 1000, Child: 1002}})
	if err := a.SetUID(1001); !errors.Is(err, impl.ErrDenied) {
		t.Fatalf("old entry still active: %v", err)
	}
	if err := a.SetUID(1002); err != nil {
		t.Fatalf("new entry rejected: %v", err)
	}
}

func TestStatsCountsAllowedAndDenied(t *testing.T) {
	a := mustAllow(t, idTriple(1000), idTriple(2000))
	if err := a.SetUID(1001); err != nil {
		t.Fatalf("SetUID: %v", err)
	}
	_ = a.LoadUID([]impl.IDPair{{Parent: 1001, Child: 1002}})
	if err := a.SetResUID(1002, 1002, 1002); err != nil {
		t.Fatalf("SetResUID: %v", err)
	}
	if err := a.SetGID(2001); err != nil {
		t.Fatalf("SetGID: %v", err)
	}
	if err := a.SetUID(1003); !errors.Is(err, impl.ErrDenied) {
		t.Fatalf("want ErrDenied, got %v", err)
	}
	got := a.Stats()
	if got.Allowed != 3 || got.Denied != 1 || got.UIDEntries != 1 || got.GIDEntries != 0 {
		t.Fatalf("stats = %+v", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	a := mustAllow(t, idTriple(1000), idTriple(2000))
	_ = a.LoadUID([]impl.IDPair{{Parent: 1000, Child: 1001}})
	_ = a.LoadGID([]impl.IDPair{{Parent: 2000, Child: 2001}})
	if err := a.SetUID(1001); err != nil {
		t.Fatalf("SetUID: %v", err)
	}
	if err := a.SetResGID(2001, 2001, 2001); err != nil {
		t.Fatalf("SetResGID: %v", err)
	}
	snap := a.Snapshot()

	b := mustAllow(t, idTriple(7), idTriple(8))
	if err := b.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	au, ag := a.Identities()
	bu, bg := b.Identities()
	if au != bu || ag != bg {
		t.Fatalf("identities = %+v/%+v, want %+v/%+v", bu, bg, au, ag)
	}
	if b.Stats() != a.Stats() {
		t.Fatalf("stats = %+v, want %+v", b.Stats(), a.Stats())
	}
	if err := a.SetUID(1002); !errors.Is(err, impl.ErrDenied) {
		t.Fatalf("source: want ErrDenied, got %v", err)
	}
	if err := b.SetUID(1002); !errors.Is(err, impl.ErrDenied) {
		t.Fatalf("restored: want ErrDenied, got %v", err)
	}
	if b.Stats().Denied != a.Stats().Denied {
		t.Fatalf("denial counters diverged: %d vs %d", b.Stats().Denied, a.Stats().Denied)
	}
	if !b.UIDPolicyLoaded() || !b.GIDPolicyLoaded() {
		t.Fatalf("loaded flags lost: %v/%v", b.UIDPolicyLoaded(), b.GIDPolicyLoaded())
	}
}

func TestRestoreRejectsBadSnapshot(t *testing.T) {
	a := mustAllow(t, idTriple(1000), idTriple(2000))
	snap := a.Snapshot()
	snap.Version = 2
	if err := a.Restore(snap); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 2: want ErrInvalidInput, got %v", err)
	}
	snap = a.Snapshot()
	snap.UID = impl.Identity{Real: -5}
	if err := a.Restore(snap); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative identity: want ErrInvalidInput, got %v", err)
	}
}
