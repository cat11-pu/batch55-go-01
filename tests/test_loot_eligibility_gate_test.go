package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-game-16"
)

func newLoot(t *testing.T) *impl.LootEligibility {
	t.Helper()
	l, err := impl.NewLootEligibility(impl.LootConfig{MaxDistance: 10, MaxLevelDiff: 5})
	if err != nil {
		t.Fatalf("new loot ledger: %v", err)
	}
	if l == nil {
		t.Fatal("new loot ledger returned nil")
	}
	return l
}

func setRoster(t *testing.T, l *impl.LootEligibility, members ...impl.RosterMember) {
	t.Helper()
	if err := l.SetRoster(members); err != nil {
		t.Fatalf("set roster: %v", err)
	}
}

func TestNewLootEligibilityRejectsInvalidConfig(t *testing.T) {
	if _, err := impl.NewLootEligibility(impl.LootConfig{MaxDistance: 0, MaxLevelDiff: 5}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("want ErrInvalidConfig for zero distance, got %v", err)
	}
	l, err := impl.NewLootEligibility(impl.LootConfig{MaxDistance: 10, MaxLevelDiff: 5})
	if err != nil || l == nil {
		t.Fatalf("valid config: ledger=%v err=%v", l, err)
	}
}

func TestSetRosterRejectsDuplicateIDs(t *testing.T) {
	l := newLoot(t)
	err := l.SetRoster([]impl.RosterMember{
		{ID: "a", Level: 60, Distance: 1},
		{ID: "a", Level: 61, Distance: 2},
	})
	if !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for duplicate member, got %v", err)
	}
}

func TestSetRosterRejectsInvalidLevel(t *testing.T) {
	l := newLoot(t)
	err := l.SetRoster([]impl.RosterMember{{ID: "a", Level: 0, Distance: 1}})
	if !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for zero level, got %v", err)
	}
}

func TestEligibleFiltersByDistance(t *testing.T) {
	l := newLoot(t)
	setRoster(t, l,
		impl.RosterMember{ID: "a", Level: 60, Distance: 5},
		impl.RosterMember{ID: "b", Level: 60, Distance: 12},
	)
	if err := l.AddDrop(impl.Drop{ID: "d1", Dungeon: "raid", Level: 60, Count: 1, Slot: "head"}); err != nil {
		t.Fatalf("add drop: %v", err)
	}
	got, err := l.Eligible("d1")
	if err != nil {
		t.Fatalf("eligible: %v", err)
	}
	if len(got) != 1 || got[0] != "a" {
		t.Fatalf("distance 12 must be filtered out, got %v", got)
	}
}

func TestEligibleFiltersByLevelDifference(t *testing.T) {
	l := newLoot(t)
	setRoster(t, l,
		impl.RosterMember{ID: "a", Level: 62, Distance: 1},
		impl.RosterMember{ID: "b", Level: 75, Distance: 1},
	)
	if err := l.AddDrop(impl.Drop{ID: "d1", Dungeon: "raid", Level: 65, Count: 1, Slot: "head"}); err != nil {
		t.Fatalf("add drop: %v", err)
	}
	got, err := l.Eligible("d1")
	if err != nil {
		t.Fatalf("eligible: %v", err)
	}
	if len(got) != 1 || got[0] != "a" {
		t.Fatalf("level diff 10 must be filtered out, got %v", got)
	}
}

func TestEligibleExcludesLockedMember(t *testing.T) {
	l := newLoot(t)
	setRoster(t, l,
		impl.RosterMember{ID: "a", Level: 60, Distance: 1},
		impl.RosterMember{ID: "b", Level: 60, Distance: 1},
	)
	if err := l.AddDrop(impl.Drop{ID: "d1", Dungeon: "raid", Level: 60, Count: 1, Slot: "head"}); err != nil {
		t.Fatalf("add drop: %v", err)
	}
	if _, err := l.Assign("d1"); err != nil {
		t.Fatalf("assign: %v", err)
	}
	if err := l.AddDrop(impl.Drop{ID: "d2", Dungeon: "raid", Level: 60, Count: 1, Slot: "chest"}); err != nil {
		t.Fatalf("add second drop: %v", err)
	}
	got, err := l.Eligible("d2")
	if err != nil {
		t.Fatalf("eligible: %v", err)
	}
	if len(got) != 1 || got[0] != "b" {
		t.Fatalf("member a is locked for raid, got %v", got)
	}
}

func TestEligibleExcludesUniqueHolder(t *testing.T) {
	l := newLoot(t)
	setRoster(t, l,
		impl.RosterMember{ID: "a", Level: 60, Distance: 1},
		impl.RosterMember{ID: "b", Level: 60, Distance: 1},
	)
	if err := l.AddDrop(impl.Drop{ID: "d1", Dungeon: "d1", Level: 60, Count: 1, Unique: "ring-1", Slot: "ring"}); err != nil {
		t.Fatalf("add drop: %v", err)
	}
	if _, err := l.Assign("d1"); err != nil {
		t.Fatalf("assign: %v", err)
	}
	if err := l.AddDrop(impl.Drop{ID: "d2", Dungeon: "d2", Level: 60, Count: 1, Unique: "ring-1", Slot: "ring"}); err != nil {
		t.Fatalf("add second drop: %v", err)
	}
	got, err := l.Eligible("d2")
	if err != nil {
		t.Fatalf("eligible: %v", err)
	}
	if len(got) != 1 || got[0] != "b" {
		t.Fatalf("member a already holds ring-1, got %v", got)
	}
}

func TestAssignRotatesWithinDrop(t *testing.T) {
	l := newLoot(t)
	setRoster(t, l,
		impl.RosterMember{ID: "a", Level: 60, Distance: 1},
		impl.RosterMember{ID: "b", Level: 60, Distance: 1},
		impl.RosterMember{ID: "c", Level: 60, Distance: 1},
	)
	if err := l.AddDrop(impl.Drop{ID: "d1", Dungeon: "raid", Level: 60, Count: 3, Slot: "gem"}); err != nil {
		t.Fatalf("add drop: %v", err)
	}
	res, err := l.Assign("d1")
	if err != nil {
		t.Fatalf("assign: %v", err)
	}
	if res.Shortfall != 0 {
		t.Fatalf("shortfall: want 0, got %d", res.Shortfall)
	}
	if len(res.Awards) != 3 {
		t.Fatalf("want three awards, got %+v", res.Awards)
	}
	for i, want := range []string{"a", "b", "c"} {
		if res.Awards[i].MemberID != want || res.Awards[i].Quantity != 1 {
			t.Fatalf("award %d: want %s x1, got %+v", i, want, res.Awards[i])
		}
	}
}

func TestAssignSkipsIneligibleAndWraps(t *testing.T) {
	l := newLoot(t)
	setRoster(t, l,
		impl.RosterMember{ID: "a", Level: 60, Distance: 99},
		impl.RosterMember{ID: "b", Level: 60, Distance: 1},
		impl.RosterMember{ID: "c", Level: 60, Distance: 1},
	)
	if err := l.AddDrop(impl.Drop{ID: "d1", Dungeon: "raid", Level: 60, Count: 4, Slot: "gem"}); err != nil {
		t.Fatalf("add drop: %v", err)
	}
	res, err := l.Assign("d1")
	if err != nil {
		t.Fatalf("assign: %v", err)
	}
	if len(res.Awards) != 2 || res.Awards[0].MemberID != "b" || res.Awards[0].Quantity != 2 || res.Awards[1].MemberID != "c" || res.Awards[1].Quantity != 2 {
		t.Fatalf("rotation must skip a and alternate b/c, got %+v", res.Awards)
	}
}

func TestAssignRejectsSecondSettlement(t *testing.T) {
	l := newLoot(t)
	setRoster(t, l, impl.RosterMember{ID: "a", Level: 60, Distance: 1})
	if err := l.AddDrop(impl.Drop{ID: "d1", Dungeon: "raid", Level: 60, Count: 1, Slot: "gem"}); err != nil {
		t.Fatalf("add drop: %v", err)
	}
	if _, err := l.Assign("d1"); err != nil {
		t.Fatalf("first assign: %v", err)
	}
	if _, err := l.Assign("d1"); !errors.Is(err, impl.ErrDropResolved) {
		t.Fatalf("want ErrDropResolved, got %v", err)
	}
}

func TestAssignNoEligible(t *testing.T) {
	l := newLoot(t)
	setRoster(t, l, impl.RosterMember{ID: "a", Level: 100, Distance: 1})
	if err := l.AddDrop(impl.Drop{ID: "d1", Dungeon: "raid", Level: 60, Count: 1, Slot: "gem"}); err != nil {
		t.Fatalf("add drop: %v", err)
	}
	if _, err := l.Assign("d1"); !errors.Is(err, impl.ErrNoEligible) {
		t.Fatalf("want ErrNoEligible, got %v", err)
	}
}

func TestAssignAppliesLockout(t *testing.T) {
	l := newLoot(t)
	setRoster(t, l,
		impl.RosterMember{ID: "a", Level: 60, Distance: 1},
		impl.RosterMember{ID: "b", Level: 60, Distance: 1},
	)
	if err := l.AddDrop(impl.Drop{ID: "d1", Dungeon: "raid", Level: 60, Count: 1, Slot: "gem"}); err != nil {
		t.Fatalf("add drop: %v", err)
	}
	if _, err := l.Assign("d1"); err != nil {
		t.Fatalf("assign: %v", err)
	}
	locks := l.Lockouts("a")
	if len(locks) != 1 || locks[0].Dungeon != "raid" || locks[0].Drops != 1 {
		t.Fatalf("lockout for a: want raid x1, got %+v", locks)
	}
	if held := l.Held("a"); len(held) != 0 {
		t.Fatalf("non-unique drop must not be held, got %+v", held)
	}
	if got := l.Stats().LockedMembers; got != 1 {
		t.Fatalf("locked members: want 1, got %d", got)
	}
}

func TestAssignUniqueOnlyOneCopyPerMember(t *testing.T) {
	l := newLoot(t)
	setRoster(t, l,
		impl.RosterMember{ID: "a", Level: 60, Distance: 1},
		impl.RosterMember{ID: "b", Level: 60, Distance: 1},
	)
	if err := l.AddDrop(impl.Drop{ID: "d1", Dungeon: "d1", Level: 60, Count: 3, Unique: "ring-9", Slot: "ring"}); err != nil {
		t.Fatalf("add drop: %v", err)
	}
	res, err := l.Assign("d1")
	if err != nil {
		t.Fatalf("assign: %v", err)
	}
	if len(res.Awards) != 2 || res.Awards[0].MemberID != "a" || res.Awards[1].MemberID != "b" {
		t.Fatalf("unique ring must go to a then b, got %+v", res.Awards)
	}
	if res.Shortfall != 1 {
		t.Fatalf("shortfall: want 1, got %d", res.Shortfall)
	}
	held := l.Held("a")
	if len(held) != 1 || held[0].ID != "ring-9" || held[0].Slot != "ring" {
		t.Fatalf("held for a: want ring-9/ring, got %+v", held)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	l := newLoot(t)
	setRoster(t, l,
		impl.RosterMember{ID: "a", Level: 60, Distance: 1},
		impl.RosterMember{ID: "b", Level: 60, Distance: 1},
		impl.RosterMember{ID: "c", Level: 60, Distance: 1},
	)
	if err := l.AddDrop(impl.Drop{ID: "d1", Dungeon: "raid", Level: 60, Count: 2, Slot: "gem"}); err != nil {
		t.Fatalf("add drop: %v", err)
	}
	if _, err := l.Assign("d1"); err != nil {
		t.Fatalf("assign: %v", err)
	}
	if err := l.AddDrop(impl.Drop{ID: "d2", Dungeon: "raid", Level: 60, Count: 1, Slot: "gem"}); err != nil {
		t.Fatalf("add second drop: %v", err)
	}
	snap := l.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version: want 1, got %d", snap.Version)
	}
	fresh := newLoot(t)
	if err := fresh.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	got, err := fresh.Eligible("d2")
	if err != nil {
		t.Fatalf("eligible after restore: %v", err)
	}
	if len(got) != 1 || got[0] != "c" {
		t.Fatalf("a/b must stay locked after restore, got %v", got)
	}
	locks := fresh.Lockouts("a")
	if len(locks) != 1 || locks[0].Dungeon != "raid" || locks[0].Drops != 1 {
		t.Fatalf("lockout after restore: %+v", locks)
	}
}

func TestRestoreRejectsInvalidSnapshot(t *testing.T) {
	l := newLoot(t)
	setRoster(t, l,
		impl.RosterMember{ID: "a", Level: 60, Distance: 1},
		impl.RosterMember{ID: "b", Level: 60, Distance: 1},
	)
	if err := l.AddDrop(impl.Drop{ID: "d1", Dungeon: "raid", Level: 60, Count: 1, Slot: "gem"}); err != nil {
		t.Fatalf("add drop: %v", err)
	}
	if _, err := l.Assign("d1"); err != nil {
		t.Fatalf("assign: %v", err)
	}
	fresh := newLoot(t)

	badVersion := l.Snapshot()
	badVersion.Version = 2
	if err := fresh.Restore(badVersion); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot for version 2, got %v", err)
	}

	badRotation := l.Snapshot()
	badRotation.Rotation = 99
	if err := fresh.Restore(badRotation); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot for out-of-range rotation, got %v", err)
	}
}
