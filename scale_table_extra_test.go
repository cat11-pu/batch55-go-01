package task_test

import (
	"errors"
	"testing"

	scale "gsb/batch55-go-game-03"
)

func extraConfig() scale.EncounterConfig {
	return scale.EncounterConfig{
		Tiers: []scale.ScaleTier{
			{PartySize: 1, HealthPermille: 1000, DamagePermille: 1000},
			{PartySize: 3, HealthPermille: 1500, DamagePermille: 1200},
			{PartySize: 5, HealthPermille: 1800, DamagePermille: 1400},
			{PartySize: 8, HealthPermille: 2000, DamagePermille: 1500},
		},
		Drops: []scale.DropEntry{
			{ItemID: "relic", Quantity: 1, Quality: 3},
			{ItemID: "core", Quantity: 1, Quality: 2},
		},
		RewardQuality: 3,
	}
}

func TestExtraFloorTruncationAndMinimumOne(t *testing.T) {
	table, err := scale.NewScaleTable(scale.EncounterConfig{
		Tiers: []scale.ScaleTier{{PartySize: 1, HealthPermille: 1, DamagePermille: 1}},
	})
	if err != nil {
		t.Fatalf("new table: %v", err)
	}
	profile, err := table.Lock(1, 1, 1)
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	if profile.MaxHealth != 1 || profile.MaxDamage != 1 {
		t.Fatalf("permille 1 with base 1 must clamp to 1: %+v", profile)
	}
	cases := []struct {
		base, want int
	}{
		{1, 1}, {999, 1}, {1000, 1}, {1001, 1}, {1999, 1}, {2000, 2}, {2999, 2},
	}
	for _, c := range cases {
		got, err := table.ScaleHealth(c.base)
		if err != nil || got != c.want {
			t.Fatalf("ScaleHealth(%d) = %d, %v; want %d", c.base, got, err, c.want)
		}
	}

	standard, err := scale.NewScaleTable(extraConfig())
	if err != nil {
		t.Fatalf("new standard: %v", err)
	}
	if _, err := standard.Lock(3, 100, 100); err != nil {
		t.Fatalf("lock tier 3: %v", err)
	}
	if got, err := standard.ScaleHealth(333); err != nil || got != 499 {
		t.Fatalf("health 333@1500 = %d, %v; want floor 499 (499.5 truncated)", got, err)
	}
	if got, err := standard.ScaleDamage(77); err != nil || got != 92 {
		t.Fatalf("damage 77@1200 = %d, %v; want floor 92 (92.4 truncated)", got, err)
	}
}

func TestExtraPartyChangeDoesNotMoveLockOrHeal(t *testing.T) {
	table, err := scale.NewScaleTable(extraConfig())
	if err != nil {
		t.Fatalf("new table: %v", err)
	}
	if err := table.SetPartySize(5); err != nil {
		t.Fatalf("set party 5: %v", err)
	}
	profile, err := table.Lock(5, 1000, 100)
	if err != nil {
		t.Fatalf("lock 5: %v", err)
	}
	if profile.MaxHealth != 1800 || profile.MaxDamage != 140 {
		t.Fatalf("five tier profile: %+v", profile)
	}
	if left, err := table.Hit(700); err != nil || left != 1100 {
		t.Fatalf("hit 700: left=%d err=%v want 1100", left, err)
	}
	if err := table.SetPartySize(3); err != nil {
		t.Fatalf("set party 3 after leave: %v", err)
	}
	if table.PartySize() != 3 {
		t.Fatalf("current party size: want 3, got %d", table.PartySize())
	}
	tier, ok := table.LockedTier()
	if !ok || tier.PartySize != 5 || tier.HealthPermille != 1800 || tier.DamagePermille != 1400 {
		t.Fatalf("locked tier must stay at five-person tier: %+v ok=%v", tier, ok)
	}
	if table.LockedPartySize() != 5 || table.MaxHealth() != 1800 || table.MaxDamage() != 140 {
		t.Fatalf("lock readings moved after party change: party=%d maxH=%d maxD=%d",
			table.LockedPartySize(), table.MaxHealth(), table.MaxDamage())
	}
	if table.CurrentHealth() != 1100 {
		t.Fatalf("damage must not be healed by party change: current=%d want 1100", table.CurrentHealth())
	}
	if err := table.SetPartySize(0); !errors.Is(err, scale.ErrInvalidInput) {
		t.Fatalf("SetPartySize(0): want ErrInvalidInput, got %v", err)
	}
	if table.PartySize() != 3 {
		t.Fatalf("rejected SetPartySize must keep 3: got %d", table.PartySize())
	}
	if left, err := table.Hit(200); err != nil || left != 900 {
		t.Fatalf("follow-up hit 200: left=%d err=%v want 900", left, err)
	}
	st := table.Stats()
	if st.Locks != 1 || st.Hits != 2 || st.DamageDealt != 900 {
		t.Fatalf("stats after party change: %+v", st)
	}
}

func TestExtraSnapshotCarriesPartyChangeStateAcrossRestart(t *testing.T) {
	table, err := scale.NewScaleTable(extraConfig())
	if err != nil {
		t.Fatalf("new table: %v", err)
	}
	if err := table.SetPartySize(5); err != nil {
		t.Fatalf("set party: %v", err)
	}
	if _, err := table.Lock(5, 1000, 100); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if _, err := table.Hit(700); err != nil {
		t.Fatalf("hit 700: %v", err)
	}
	if err := table.SetPartySize(3); err != nil {
		t.Fatalf("party leave: %v", err)
	}
	if _, err := table.Hit(200); err != nil {
		t.Fatalf("hit 200: %v", err)
	}
	snap := table.Snapshot()

	restarted, err := scale.NewScaleTable(extraConfig())
	if err != nil {
		t.Fatalf("new restarted table: %v", err)
	}
	if err := restarted.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restarted.PartySize() != 3 || restarted.LockedPartySize() != 5 {
		t.Fatalf("party readings: current=%d locked=%d", restarted.PartySize(), restarted.LockedPartySize())
	}
	tier, ok := restarted.LockedTier()
	if !ok || tier.PartySize != 5 || tier.HealthPermille != 1800 || tier.DamagePermille != 1400 {
		t.Fatalf("restored tier: %+v ok=%v", tier, ok)
	}
	if restarted.MaxHealth() != 1800 || restarted.MaxDamage() != 140 || restarted.CurrentHealth() != 900 {
		t.Fatalf("restored numbers: maxH=%d maxD=%d cur=%d",
			restarted.MaxHealth(), restarted.MaxDamage(), restarted.CurrentHealth())
	}
	if st := restarted.Stats(); st.Locks != 1 || st.Hits != 2 || st.DamageDealt != 900 {
		t.Fatalf("restored stats: %+v", st)
	}
	if got, err := restarted.ScaleHealth(100); err != nil || got != 180 {
		t.Fatalf("restored scale health: %d %v", got, err)
	}
}

func TestExtraRestoreRejectsInvalidSnapshotsAndKeepsState(t *testing.T) {
	table, err := scale.NewScaleTable(extraConfig())
	if err != nil {
		t.Fatalf("new table: %v", err)
	}
	if _, err := table.Lock(3, 100, 100); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if _, err := table.Hit(40); err != nil {
		t.Fatalf("hit: %v", err)
	}
	good := table.Snapshot()

	invalid := []scale.ScaleSnapshot{
		{Version: 0},
		{Version: 1, Locked: false, MaxHealth: 100},
		{Version: 1, Locked: false, CurrentHealth: 5},
		{Version: 1, Locked: false, HealthPermille: 1500},
		{Version: 1, Locked: true, LockedPartySize: 3, HealthPermille: 1500, DamagePermille: 1200,
			MaxHealth: 150, MaxDamage: 120, CurrentHealth: -1},
		{Version: 1, Locked: true, LockedPartySize: 9, HealthPermille: 1500, DamagePermille: 1200,
			MaxHealth: 150, MaxDamage: 120, CurrentHealth: 10},
		{Version: 1, Locked: true, LockedPartySize: 4, HealthPermille: 1600, DamagePermille: 1300,
			MaxHealth: 160, MaxDamage: 130, CurrentHealth: 100},
		{Version: 1, Locked: true, LockedPartySize: 3, HealthPermille: 1500, DamagePermille: 1200,
			MaxHealth: 0, MaxDamage: 120, CurrentHealth: 0},
	}
	for i, snap := range invalid {
		if err := table.Restore(snap); !errors.Is(err, scale.ErrInvalidSnapshot) {
			t.Fatalf("invalid[%d] %+v: want ErrInvalidSnapshot, got %v", i, snap, err)
		}
	}
	if table.MaxHealth() != 150 || table.CurrentHealth() != 110 || table.LockedPartySize() != 3 {
		t.Fatalf("failed restores must not mutate state: max=%d cur=%d lockedParty=%d",
			table.MaxHealth(), table.CurrentHealth(), table.LockedPartySize())
	}
	if err := table.Restore(good); err != nil {
		t.Fatalf("restore good snapshot after failures: %v", err)
	}

	fresh, err := scale.NewScaleTable(extraConfig())
	if err != nil {
		t.Fatalf("fresh table: %v", err)
	}
	unlocked := scale.ScaleSnapshot{Version: 1, Locked: false, PartySize: 2}
	if err := fresh.Restore(unlocked); err != nil {
		t.Fatalf("valid unlocked snapshot: %v", err)
	}
	if fresh.Locked() || fresh.PartySize() != 2 {
		t.Fatalf("unlocked restore state: locked=%v party=%d", fresh.Locked(), fresh.PartySize())
	}
}

func TestExtraRestoreAcceptsClampedPartyLock(t *testing.T) {
	table, err := scale.NewScaleTable(extraConfig())
	if err != nil {
		t.Fatalf("new table: %v", err)
	}
	if _, err := table.Lock(4, 100, 100); err != nil {
		t.Fatalf("lock party 4 clamps to tier 3: %v", err)
	}
	if _, err := table.Hit(10); err != nil {
		t.Fatalf("hit: %v", err)
	}
	snap := table.Snapshot()
	if snap.LockedPartySize != 4 || snap.HealthPermille != 1500 || snap.DamagePermille != 1200 ||
		snap.MaxHealth != 150 || snap.CurrentHealth != 140 {
		t.Fatalf("clamped snapshot: %+v", snap)
	}
	restarted, err := scale.NewScaleTable(extraConfig())
	if err != nil {
		t.Fatalf("restarted: %v", err)
	}
	if err := restarted.Restore(snap); err != nil {
		t.Fatalf("restore clamped snapshot: %v", err)
	}
	tier, ok := restarted.LockedTier()
	if !ok || tier.PartySize != 3 {
		t.Fatalf("restored applicable tier should be threshold 3: %+v ok=%v", tier, ok)
	}
	if restarted.LockedPartySize() != 4 || restarted.CurrentHealth() != 140 {
		t.Fatalf("restored clamped readings: lockedParty=%d cur=%d",
			restarted.LockedPartySize(), restarted.CurrentHealth())
	}
}

func TestExtraRewardQualityValidation(t *testing.T) {
	if _, err := scale.NewScaleTable(scale.EncounterConfig{
		Tiers:         []scale.ScaleTier{{PartySize: 1, HealthPermille: 1000, DamagePermille: 1000}},
		RewardQuality: -1,
	}); !errors.Is(err, scale.ErrInvalidConfig) {
		t.Fatalf("negative reward quality: %v", err)
	}
	table, err := scale.NewScaleTable(scale.EncounterConfig{
		Tiers: []scale.ScaleTier{{PartySize: 1, HealthPermille: 1000, DamagePermille: 1000}},
	})
	if err != nil {
		t.Fatalf("minimal valid config: %v", err)
	}
	if len(table.Drops()) != 0 || table.RewardQuality() != 0 {
		t.Fatalf("empty drops/zero reward: drops=%+v quality=%d", table.Drops(), table.RewardQuality())
	}
}
