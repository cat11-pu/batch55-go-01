package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-game-21"
)

func newTrack(t *testing.T, factions map[string]int64) *impl.ReputationTrack {
	t.Helper()
	track := impl.NewReputationTrack(impl.RepConfig{})
	for id, cap := range factions {
		if err := track.RegisterFaction(id, cap); err != nil {
			t.Fatalf("register %s: %v", id, err)
		}
	}
	return track
}

func allocationFor(result impl.AwardResult, faction string) int64 {
	for _, allocation := range result.Allocations {
		if allocation.Faction == faction {
			return allocation.Amount
		}
	}
	return -1
}

func TestRegisterFactionStores(t *testing.T) {
	track := newTrack(t, map[string]int64{"guild": 100})
	if err := track.RegisterFaction("guild", 50); !errors.Is(err, impl.ErrDuplicateFaction) {
		t.Fatalf("want ErrDuplicateFaction, got %v", err)
	}
}

func TestRegisterFactionRejectsBadCap(t *testing.T) {
	track := impl.NewReputationTrack(impl.RepConfig{})
	if err := track.RegisterFaction("", 10); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty id: want ErrInvalidInput, got %v", err)
	}
	if err := track.RegisterFaction("guild", -1); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative cap: want ErrInvalidInput, got %v", err)
	}
}

func TestSetAlliesRejectsUnknown(t *testing.T) {
	track := newTrack(t, map[string]int64{"guild": 100})
	if err := track.SetAllies("guild", map[string]int{"missing": 1}); !errors.Is(err, impl.ErrUnknownFaction) {
		t.Fatalf("unknown ally: want ErrUnknownFaction, got %v", err)
	}
	if err := track.SetAllies("missing", map[string]int{"guild": 1}); !errors.Is(err, impl.ErrUnknownFaction) {
		t.Fatalf("unknown main: want ErrUnknownFaction, got %v", err)
	}
}

func TestSetAlliesRejectsBadWeight(t *testing.T) {
	track := newTrack(t, map[string]int64{"guild": 100, "ally": 100})
	if err := track.SetAllies("guild", map[string]int{"ally": 0}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("zero weight: want ErrInvalidInput, got %v", err)
	}
	if err := track.SetAllies("guild", map[string]int{"guild": 2}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("self ally: want ErrInvalidInput, got %v", err)
	}
}

func TestAwardMainOnly(t *testing.T) {
	track := newTrack(t, map[string]int64{"guild": 100})
	result, err := track.Award("c1", "guild", 40)
	if err != nil {
		t.Fatalf("award: %v", err)
	}
	if result.MainGain != 40 || result.Overflow != 0 || result.TotalGain != 40 {
		t.Fatalf("result = %+v, want main 40 overflow 0", result)
	}
	if got := track.Standing("c1", "guild"); got != 40 {
		t.Fatalf("standing = %d, want 40", got)
	}
	if got := track.WeeklyLeft("c1", "guild"); got != 60 {
		t.Fatalf("weekly left = %d, want 60", got)
	}
}

func TestAwardCapsMainAtWeeklyLimit(t *testing.T) {
	track := newTrack(t, map[string]int64{"guild": 50})
	result, err := track.Award("c1", "guild", 80)
	if err != nil {
		t.Fatalf("award: %v", err)
	}
	if result.MainGain != 50 || result.Overflow != 30 {
		t.Fatalf("result = %+v, want main 50 overflow 30", result)
	}
	if got := track.Standing("c1", "guild"); got != 50 {
		t.Fatalf("standing = %d, want 50", got)
	}
	if got := track.WeeklyLeft("c1", "guild"); got != 0 {
		t.Fatalf("weekly left = %d, want 0", got)
	}
}

func TestAwardOverflowToSingleAlly(t *testing.T) {
	track := newTrack(t, map[string]int64{"guild": 50, "ally": 1000})
	if err := track.SetAllies("guild", map[string]int{"ally": 1}); err != nil {
		t.Fatalf("set allies: %v", err)
	}
	result, err := track.Award("c1", "guild", 100)
	if err != nil {
		t.Fatalf("award: %v", err)
	}
	if result.MainGain != 50 || result.Overflow != 50 {
		t.Fatalf("result = %+v, want main 50 overflow 50", result)
	}
	if got := allocationFor(result, "guild"); got != 50 {
		t.Fatalf("guild allocation = %d, want 50", got)
	}
	if got := allocationFor(result, "ally"); got != 50 {
		t.Fatalf("ally allocation = %d, want 50", got)
	}
	if got := track.Standing("c1", "ally"); got != 50 {
		t.Fatalf("ally standing = %d, want 50", got)
	}
}

func TestAwardRejectsBadInput(t *testing.T) {
	track := newTrack(t, map[string]int64{"guild": 100})
	if _, err := track.Award("c1", "missing", 10); !errors.Is(err, impl.ErrUnknownFaction) {
		t.Fatalf("unknown faction: want ErrUnknownFaction, got %v", err)
	}
	if _, err := track.Award("c1", "guild", 0); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("zero amount: want ErrInvalidAmount, got %v", err)
	}
	if _, err := track.Award("c1", "guild", -5); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("negative amount: want ErrInvalidAmount, got %v", err)
	}
}

func TestAwardAccumulates(t *testing.T) {
	track := newTrack(t, map[string]int64{"guild": 100})
	if _, err := track.Award("c1", "guild", 10); err != nil {
		t.Fatalf("first award: %v", err)
	}
	if _, err := track.Award("c1", "guild", 5); err != nil {
		t.Fatalf("second award: %v", err)
	}
	if got := track.Standing("c1", "guild"); got != 15 {
		t.Fatalf("standing = %d, want 15", got)
	}
}

func TestTierCrossesOnce(t *testing.T) {
	track := newTrack(t, map[string]int64{"guild": 100000})
	if _, err := track.Award("c1", "guild", 1999); err != nil {
		t.Fatalf("first award: %v", err)
	}
	if got := track.Tier("c1", "guild"); got != impl.TierNeutral {
		t.Fatalf("tier = %d, want neutral", got)
	}
	result, err := track.Award("c1", "guild", 2)
	if err != nil {
		t.Fatalf("second award: %v", err)
	}
	if len(result.Promotions) != 1 || result.Promotions[0] != "guild" {
		t.Fatalf("promotions = %v, want [guild]", result.Promotions)
	}
	if got := track.Tier("c1", "guild"); got != impl.TierFriendly {
		t.Fatalf("tier = %d, want friendly", got)
	}
}

func TestWeeklyLeftTracks(t *testing.T) {
	track := newTrack(t, map[string]int64{"guild": 100})
	if _, err := track.Award("c1", "guild", 30); err != nil {
		t.Fatalf("first award: %v", err)
	}
	if _, err := track.Award("c1", "guild", 30); err != nil {
		t.Fatalf("second award: %v", err)
	}
	if got := track.WeeklyLeft("c1", "guild"); got != 40 {
		t.Fatalf("weekly left = %d, want 40", got)
	}
}

func TestResetWeekRestoresCap(t *testing.T) {
	track := newTrack(t, map[string]int64{"guild": 100})
	if _, err := track.Award("c1", "guild", 100); err != nil {
		t.Fatalf("award: %v", err)
	}
	if got := track.WeeklyLeft("c1", "guild"); got != 0 {
		t.Fatalf("weekly left before reset = %d, want 0", got)
	}
	if got := track.ResetWeek(); got != 1 {
		t.Fatalf("reset = %d, want 1", got)
	}
	if got := track.WeeklyLeft("c1", "guild"); got != 100 {
		t.Fatalf("weekly left after reset = %d, want 100", got)
	}
}

func TestSnapshotRestore(t *testing.T) {
	track := newTrack(t, map[string]int64{"guild": 10000})
	if _, err := track.Award("c1", "guild", 2500); err != nil {
		t.Fatalf("award: %v", err)
	}
	snap, err := track.Snapshot("c1")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := impl.NewReputationTrack(impl.RepConfig{})
	if err := restored.Restore("c1", snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Standing("c1", "guild"); got != 2500 {
		t.Fatalf("standing = %d, want 2500", got)
	}
	if got := restored.Tier("c1", "guild"); got != impl.TierFriendly {
		t.Fatalf("tier = %d, want friendly", got)
	}
}

func TestRestoreRejectsVersion(t *testing.T) {
	track := impl.NewReputationTrack(impl.RepConfig{})
	if err := track.Restore("c1", impl.RepState{Version: 7}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot, got %v", err)
	}
}

func TestStatsCounters(t *testing.T) {
	track := newTrack(t, map[string]int64{"guild": 10000})
	if _, err := track.Award("c1", "guild", 2500); err != nil {
		t.Fatalf("first award: %v", err)
	}
	if _, err := track.Award("c2", "guild", 10); err != nil {
		t.Fatalf("second award: %v", err)
	}
	if _, err := track.Award("c1", "guild", 10); err != nil {
		t.Fatalf("third award: %v", err)
	}
	stats := track.Stats()
	if stats.Characters != 2 || stats.Awards != 3 || stats.Promotions != 1 {
		t.Fatalf("stats = %+v, want characters 2 awards 3 promotions 1", stats)
	}
}
