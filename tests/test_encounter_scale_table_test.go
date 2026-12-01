package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch55-go-game-03"
)

func standardTiers() []impl.ScaleTier {
	return []impl.ScaleTier{
		{PartySize: 1, HealthPermille: 1000, DamagePermille: 1000},
		{PartySize: 3, HealthPermille: 1500, DamagePermille: 1200},
		{PartySize: 5, HealthPermille: 1800, DamagePermille: 1400},
		{PartySize: 8, HealthPermille: 2000, DamagePermille: 1500},
	}
}

func standardDrops() []impl.DropEntry {
	return []impl.DropEntry{
		{ItemID: "relic", Quantity: 1, Quality: 3},
		{ItemID: "core", Quantity: 1, Quality: 2},
	}
}

func newScaleTable(t *testing.T) *impl.ScaleTable {
	t.Helper()
	table, err := impl.NewScaleTable(impl.EncounterConfig{Tiers: standardTiers(), Drops: standardDrops(), RewardQuality: 3})
	if err != nil {
		t.Fatalf("new scale table: %v", err)
	}
	return table
}

func TestNewValidatesConfig(t *testing.T) {
	bad := []impl.EncounterConfig{
		{Tiers: nil, RewardQuality: 3},
		{Tiers: []impl.ScaleTier{{PartySize: 0, HealthPermille: 1000, DamagePermille: 1000}}},
		{Tiers: []impl.ScaleTier{{PartySize: 3, HealthPermille: 1000, DamagePermille: 1000}, {PartySize: 1, HealthPermille: 1000, DamagePermille: 1000}}},
		{Tiers: []impl.ScaleTier{{PartySize: 3, HealthPermille: 1000, DamagePermille: 1000}, {PartySize: 3, HealthPermille: 1200, DamagePermille: 1200}}},
		{Tiers: []impl.ScaleTier{{PartySize: 1, HealthPermille: 0, DamagePermille: 1000}}},
		{Tiers: []impl.ScaleTier{{PartySize: 1, HealthPermille: 1000, DamagePermille: 0}}},
		{Tiers: standardTiers(), Drops: []impl.DropEntry{{ItemID: "", Quantity: 1, Quality: 1}}},
		{Tiers: standardTiers(), Drops: []impl.DropEntry{{ItemID: "relic", Quantity: 0, Quality: 1}}},
		{Tiers: standardTiers(), Drops: []impl.DropEntry{{ItemID: "relic", Quantity: 1, Quality: -1}}},
	}
	for _, cfg := range bad {
		if _, err := impl.NewScaleTable(cfg); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("cfg %+v: want ErrInvalidConfig, got %v", cfg, err)
		}
	}
	table := newScaleTable(t)
	if len(table.Tiers()) != 4 || table.RewardQuality() != 3 {
		t.Fatalf("tiers=%+v quality=%d", table.Tiers(), table.RewardQuality())
	}
	tiers := table.Tiers()
	tiers[0].PartySize = 99
	if table.Tiers()[0].PartySize != 1 {
		t.Fatal("Tiers must return a copy")
	}
}

func TestTierFor(t *testing.T) {
	table := newScaleTable(t)
	cases := []struct {
		party int
		want  int
	}{
		{1, 1}, {2, 1}, {3, 3}, {4, 3}, {5, 5}, {7, 5}, {8, 8}, {12, 8},
	}
	for _, c := range cases {
		tier, err := table.TierFor(c.party)
		if err != nil {
			t.Fatalf("party %d: %v", c.party, err)
		}
		if tier.PartySize != c.want {
			t.Fatalf("party %d: want tier %d, got %d", c.party, c.want, tier.PartySize)
		}
	}
	for _, party := range []int{0, -2} {
		if _, err := table.TierFor(party); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("party %d: want ErrInvalidInput, got %v", party, err)
		}
	}
}

func TestInitialState(t *testing.T) {
	table := newScaleTable(t)
	if table.PartySize() != 0 || table.Locked() {
		t.Fatalf("fresh party=%d locked=%v", table.PartySize(), table.Locked())
	}
	if _, ok := table.LockedTier(); ok {
		t.Fatal("fresh table must not have a locked tier")
	}
	if table.LockedPartySize() != 0 || table.MaxHealth() != 0 || table.CurrentHealth() != 0 {
		t.Fatalf("fresh numeric state: party=%d max=%d current=%d", table.LockedPartySize(), table.MaxHealth(), table.CurrentHealth())
	}
	if st := table.Stats(); st.Locks != 0 || st.Hits != 0 || st.DamageDealt != 0 {
		t.Fatalf("fresh stats: %+v", st)
	}
	if len(table.Drops()) != 2 || table.Drops()[0].ItemID != "relic" {
		t.Fatalf("drops: %+v", table.Drops())
	}
}

func TestSetPartySize(t *testing.T) {
	table := newScaleTable(t)
	if err := table.SetPartySize(4); err != nil {
		t.Fatalf("set party: %v", err)
	}
	if table.PartySize() != 4 {
		t.Fatalf("party size: want 4, got %d", table.PartySize())
	}
	for _, party := range []int{0, -1} {
		if err := table.SetPartySize(party); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("party %d: want ErrInvalidInput, got %v", party, err)
		}
	}
	if table.PartySize() != 4 {
		t.Fatalf("rejected party size must not change state: %d", table.PartySize())
	}
}

func TestLockComputesProfile(t *testing.T) {
	table := newScaleTable(t)
	if err := table.SetPartySize(3); err != nil {
		t.Fatalf("set party: %v", err)
	}
	profile, err := table.Lock(3, 100, 50)
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	if profile.PartySize != 3 || profile.HealthPermille != 1500 || profile.DamagePermille != 1200 {
		t.Fatalf("profile tier: %+v", profile)
	}
	if profile.MaxHealth != 150 || profile.MaxDamage != 60 {
		t.Fatalf("profile stats: health=%d damage=%d", profile.MaxHealth, profile.MaxDamage)
	}
	if !table.Locked() || table.LockedPartySize() != 3 {
		t.Fatalf("lock state: locked=%v size=%d", table.Locked(), table.LockedPartySize())
	}
	tier, ok := table.LockedTier()
	if !ok || tier.PartySize != 3 {
		t.Fatalf("locked tier: %+v %v", tier, ok)
	}
	if table.MaxHealth() != 150 || table.MaxDamage() != 60 || table.CurrentHealth() != 150 {
		t.Fatalf("locked numbers: max=%d damage=%d current=%d", table.MaxHealth(), table.MaxDamage(), table.CurrentHealth())
	}
	if st := table.Stats(); st.Locks != 1 {
		t.Fatalf("lock count: %+v", st)
	}
}

func TestLockUsesFivePersonTier(t *testing.T) {
	table := newScaleTable(t)
	if err := table.SetPartySize(5); err != nil {
		t.Fatalf("set party: %v", err)
	}
	profile, err := table.Lock(5, 100, 100)
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	if profile.MaxHealth != 180 || profile.MaxDamage != 140 {
		t.Fatalf("five person profile: health=%d damage=%d", profile.MaxHealth, profile.MaxDamage)
	}
}

func TestLockRejectsInvalidAndRepeat(t *testing.T) {
	table := newScaleTable(t)
	if _, err := table.Lock(0, 100, 100); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("zero party: want ErrInvalidInput, got %v", err)
	}
	if _, err := table.Lock(3, -1, 100); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative health: want ErrInvalidInput, got %v", err)
	}
	if _, err := table.Lock(3, 100, -1); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative damage: want ErrInvalidInput, got %v", err)
	}
	if _, err := table.Lock(3, 100, 100); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if _, err := table.Lock(5, 200, 200); !errors.Is(err, impl.ErrAlreadyLocked) {
		t.Fatalf("second lock: want ErrAlreadyLocked, got %v", err)
	}
	if table.MaxHealth() != 150 {
		t.Fatalf("repeat lock must not recompute: %d", table.MaxHealth())
	}
}

func TestLockedQueriesRequireLock(t *testing.T) {
	table := newScaleTable(t)
	if _, err := table.ScaleHealth(100); !errors.Is(err, impl.ErrNotLocked) {
		t.Fatalf("scale health before lock: want ErrNotLocked, got %v", err)
	}
	if _, err := table.ScaleDamage(100); !errors.Is(err, impl.ErrNotLocked) {
		t.Fatalf("scale damage before lock: want ErrNotLocked, got %v", err)
	}
	if _, err := table.Hit(10); !errors.Is(err, impl.ErrNotLocked) {
		t.Fatalf("hit before lock: want ErrNotLocked, got %v", err)
	}
}

func TestScaleUsesLockedTier(t *testing.T) {
	table := newScaleTable(t)
	if _, err := table.Lock(3, 100, 100); err != nil {
		t.Fatalf("lock: %v", err)
	}
	health, err := table.ScaleHealth(200)
	if err != nil || health != 300 {
		t.Fatalf("scale health 200: %d err=%v", health, err)
	}
	health, err = table.ScaleHealth(100)
	if err != nil || health != 150 {
		t.Fatalf("scale health 100: %d err=%v", health, err)
	}
	damage, err := table.ScaleDamage(200)
	if err != nil || damage != 240 {
		t.Fatalf("scale damage 200: %d err=%v", damage, err)
	}
	if _, err := table.ScaleHealth(-5); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative base: want ErrInvalidInput, got %v", err)
	}
}

func TestHitReducesCurrentHealth(t *testing.T) {
	table := newScaleTable(t)
	if _, err := table.Lock(1, 100, 10); err != nil {
		t.Fatalf("lock: %v", err)
	}
	left, err := table.Hit(30)
	if err != nil || left != 70 {
		t.Fatalf("hit 30: left=%d err=%v", left, err)
	}
	left, err = table.Hit(500)
	if err != nil || left != 0 {
		t.Fatalf("overkill: left=%d err=%v", left, err)
	}
	if _, err := table.Hit(-1); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative hit: want ErrInvalidInput, got %v", err)
	}
	if table.CurrentHealth() != 0 {
		t.Fatalf("current health: %d", table.CurrentHealth())
	}
	if st := table.Stats(); st.Hits != 2 || st.DamageDealt != 100 {
		t.Fatalf("stats: %+v", st)
	}
	if table.MaxHealth() != 100 {
		t.Fatalf("max health must not shrink: %d", table.MaxHealth())
	}
}

func TestUnlock(t *testing.T) {
	table := newScaleTable(t)
	if err := table.Unlock(); !errors.Is(err, impl.ErrNotLocked) {
		t.Fatalf("unlock before lock: want ErrNotLocked, got %v", err)
	}
	if _, err := table.Lock(3, 100, 100); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if err := table.Unlock(); err != nil {
		t.Fatalf("unlock: %v", err)
	}
	if table.Locked() || table.MaxHealth() != 0 || table.CurrentHealth() != 0 {
		t.Fatalf("state after unlock: locked=%v max=%d current=%d", table.Locked(), table.MaxHealth(), table.CurrentHealth())
	}
	if _, ok := table.LockedTier(); ok {
		t.Fatal("tier must be cleared after unlock")
	}
	if _, err := table.Lock(5, 100, 100); err != nil {
		t.Fatalf("lock after unlock: %v", err)
	}
}

func TestDropsAreConfigCopy(t *testing.T) {
	table := newScaleTable(t)
	drops := table.Drops()
	if len(drops) != 2 || drops[0].ItemID != "relic" || drops[0].Quality != 3 || drops[1].ItemID != "core" {
		t.Fatalf("drops: %+v", drops)
	}
	drops[0].Quantity = 99
	drops[0].ItemID = "mutated"
	if table.Drops()[0].Quantity != 1 || table.Drops()[0].ItemID != "relic" {
		t.Fatal("Drops must return a copy")
	}
	if table.RewardQuality() != 3 {
		t.Fatalf("reward quality: %d", table.RewardQuality())
	}
}

func TestStatsAccumulate(t *testing.T) {
	table := newScaleTable(t)
	if _, err := table.Lock(1, 100, 10); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if _, err := table.Hit(10); err != nil {
		t.Fatalf("hit: %v", err)
	}
	if err := table.Unlock(); err != nil {
		t.Fatalf("unlock: %v", err)
	}
	if _, err := table.Lock(3, 100, 100); err != nil {
		t.Fatalf("lock again: %v", err)
	}
	if _, err := table.Hit(20); err != nil {
		t.Fatalf("hit again: %v", err)
	}
	if st := table.Stats(); st.Locks != 2 || st.Hits != 2 || st.DamageDealt != 30 {
		t.Fatalf("stats: %+v", st)
	}
	if table.CurrentHealth() != 130 {
		t.Fatalf("current health: want 130, got %d", table.CurrentHealth())
	}
}

func TestSnapshotRestore(t *testing.T) {
	table := newScaleTable(t)
	if _, err := table.Lock(3, 100, 100); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if _, err := table.Hit(40); err != nil {
		t.Fatalf("hit: %v", err)
	}
	snap := table.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("version: want 1, got %d", snap.Version)
	}
	r := newScaleTable(t)
	if err := r.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !r.Locked() || r.LockedPartySize() != 3 || r.MaxHealth() != 150 || r.CurrentHealth() != 110 {
		t.Fatalf("restored state: locked=%v size=%d max=%d current=%d", r.Locked(), r.LockedPartySize(), r.MaxHealth(), r.CurrentHealth())
	}
	health, err := r.ScaleHealth(100)
	if err != nil || health != 150 {
		t.Fatalf("restored scaling: %d err=%v", health, err)
	}
	if st := r.Stats(); st.Locks != 1 || st.Hits != 1 || st.DamageDealt != 40 {
		t.Fatalf("restored stats: %+v", st)
	}
	if err := r.Restore(impl.ScaleSnapshot{Version: 2}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("bad version: want ErrInvalidSnapshot, got %v", err)
	}
	over := impl.ScaleSnapshot{Version: 1, Locked: true, PartySize: 3, LockedPartySize: 3, HealthPermille: 1500, DamagePermille: 1200, MaxHealth: 150, MaxDamage: 120, CurrentHealth: 400}
	if err := r.Restore(over); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("current above max: want ErrInvalidSnapshot, got %v", err)
	}
	unknown := impl.ScaleSnapshot{Version: 1, Locked: true, PartySize: 4, LockedPartySize: 4, HealthPermille: 1600, DamagePermille: 1300, MaxHealth: 160, MaxDamage: 130, CurrentHealth: 100}
	if err := r.Restore(unknown); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("unknown tier: want ErrInvalidSnapshot, got %v", err)
	}
	if r.MaxHealth() != 150 || r.CurrentHealth() != 110 || r.LockedPartySize() != 3 {
		t.Fatalf("failed restore must keep state: max=%d current=%d size=%d", r.MaxHealth(), r.CurrentHealth(), r.LockedPartySize())
	}
}

func TestConcurrentHits(t *testing.T) {
	table := newScaleTable(t)
	if _, err := table.Lock(1, 1000, 10); err != nil {
		t.Fatalf("lock: %v", err)
	}
	const workers, perWorker = 8, 10
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				if _, err := table.Hit(5); err != nil {
					t.Errorf("hit: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
	if table.CurrentHealth() != 600 {
		t.Fatalf("current health: want 600, got %d", table.CurrentHealth())
	}
	if st := table.Stats(); st.Hits != workers*perWorker || st.DamageDealt != 400 {
		t.Fatalf("stats: %+v", st)
	}
}
