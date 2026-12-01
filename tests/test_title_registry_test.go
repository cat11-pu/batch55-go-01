package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch55-go-game-04"
)

func standardTitles() []impl.TitleDef {
	return []impl.TitleDef{
		{ID: "champion", Name: "战场冠军", Condition: impl.UnlockCondition{MinKills: 5}, Attack: 15, Defense: 4, CostHonor: 30, Reward: "冠军徽章"},
		{ID: "veteran", Name: "百战老兵", Condition: impl.UnlockCondition{MinReputation: 10}, Attack: 5, Defense: 10, CostHonor: 20, Reward: "老兵绶带"},
		{ID: "scholar", Name: "博学者", Attack: 1, Defense: 2, Reward: "书卷挂饰"},
	}
}

func newRegistry(t *testing.T) *impl.TitleRegistry {
	t.Helper()
	r, err := impl.NewTitleRegistry(impl.RegistryConfig{Season: 1, Titles: standardTitles()})
	if err != nil {
		t.Fatalf("new registry: %v", err)
	}
	return r
}

func unlockOK(t *testing.T, r *impl.TitleRegistry, id string) impl.UnlockResult {
	t.Helper()
	result, err := r.Unlock(id, impl.PlayerStats{Kills: 100, Reputation: 100})
	if err != nil {
		t.Fatalf("unlock %s: %v", id, err)
	}
	return result
}

func TestNewValidatesConfig(t *testing.T) {
	bad := []impl.RegistryConfig{
		{Season: 1, Titles: nil},
		{Season: 0, Titles: standardTitles()},
		{Season: 1, Titles: []impl.TitleDef{{ID: "", Name: "x", Reward: "r"}}},
		{Season: 1, Titles: []impl.TitleDef{{ID: "a", Name: "x", Reward: "r"}, {ID: "a", Name: "y", Reward: "r"}}},
		{Season: 1, Titles: []impl.TitleDef{{ID: "a", Name: "", Reward: "r"}}},
		{Season: 1, Titles: []impl.TitleDef{{ID: "a", Name: "x", Attack: -1, Reward: "r"}}},
		{Season: 1, Titles: []impl.TitleDef{{ID: "a", Name: "x", Defense: -1, Reward: "r"}}},
		{Season: 1, Titles: []impl.TitleDef{{ID: "a", Name: "x", CostHonor: -1, Reward: "r"}}},
		{Season: 1, Titles: []impl.TitleDef{{ID: "a", Name: "x", Reward: ""}}},
		{Season: 1, Titles: []impl.TitleDef{{ID: "a", Name: "x", Condition: impl.UnlockCondition{MinKills: -1}, Reward: "r"}}},
	}
	for _, cfg := range bad {
		if _, err := impl.NewTitleRegistry(cfg); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("cfg %+v: want ErrInvalidConfig, got %v", cfg, err)
		}
	}
	r := newRegistry(t)
	if len(r.Titles()) != 3 || r.Season() != 1 {
		t.Fatalf("titles=%d season=%d", len(r.Titles()), r.Season())
	}
	def, ok := r.Title("veteran")
	if !ok || def.Attack != 5 || def.Reward != "老兵绶带" {
		t.Fatalf("title lookup: %+v %v", def, ok)
	}
	if _, ok := r.Title("missing"); ok {
		t.Fatal("unknown title must be false")
	}
	titles := r.Titles()
	titles[0].Attack = 99
	if r.Titles()[0].Attack != 15 {
		t.Fatal("Titles must return a copy")
	}
}

func TestInitialState(t *testing.T) {
	r := newRegistry(t)
	if r.Honor() != 0 || r.UnlockedCount() != 0 {
		t.Fatalf("fresh honor=%d unlocked=%d", r.Honor(), r.UnlockedCount())
	}
	if _, ok := r.Equipped(); ok {
		t.Fatal("fresh registry must not have an equipped title")
	}
	if r.Attack() != 0 || r.Defense() != 0 {
		t.Fatalf("fresh bonus: attack=%d defense=%d", r.Attack(), r.Defense())
	}
	if bonus := r.Bonus(); bonus.Attack != 0 || bonus.Defense != 0 {
		t.Fatalf("fresh bonus struct: %+v", bonus)
	}
	if len(r.Records()) != 0 || len(r.Rewards()) != 0 {
		t.Fatalf("fresh records=%+v rewards=%+v", r.Records(), r.Rewards())
	}
	if st := r.Stats(); st.Unlocks != 0 || st.Recycles != 0 || st.Equips != 0 || st.Rewards != 0 {
		t.Fatalf("fresh stats: %+v", st)
	}
}

func TestGrantHonor(t *testing.T) {
	r := newRegistry(t)
	if err := r.GrantHonor(100); err != nil {
		t.Fatalf("grant: %v", err)
	}
	if r.Honor() != 100 {
		t.Fatalf("honor: want 100, got %d", r.Honor())
	}
	for _, amount := range []int{0, -5} {
		if err := r.GrantHonor(amount); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("amount %d: want ErrInvalidInput, got %v", amount, err)
		}
	}
	if r.Honor() != 100 {
		t.Fatalf("rejected grant must not change honor: %d", r.Honor())
	}
}

func TestUnlockSuccess(t *testing.T) {
	r := newRegistry(t)
	if err := r.GrantHonor(100); err != nil {
		t.Fatalf("grant: %v", err)
	}
	result := unlockOK(t, r, "champion")
	if result.ID != "champion" || result.Reward != "冠军徽章" || !result.RewardGranted || result.HonorSpent != 30 {
		t.Fatalf("result: %+v", result)
	}
	if r.Honor() != 70 {
		t.Fatalf("honor after unlock: want 70, got %d", r.Honor())
	}
	if ok, err := r.IsUnlocked("champion"); err != nil || !ok {
		t.Fatalf("is unlocked: %v %v", ok, err)
	}
	if r.UnlockedCount() != 1 {
		t.Fatalf("unlocked count: %d", r.UnlockedCount())
	}
	records := r.Records()
	if len(records) != 1 || records[0].ID != "champion" || records[0].Season != 1 || !records[0].RewardGranted || records[0].Order != 1 {
		t.Fatalf("record: %+v", records)
	}
	rewards := r.Rewards()
	if len(rewards) != 1 || rewards[0] != "冠军徽章" {
		t.Fatalf("rewards: %+v", rewards)
	}
	if st := r.Stats(); st.Unlocks != 1 || st.Rewards != 1 {
		t.Fatalf("stats: %+v", st)
	}
}

func TestUnlockUnknownTitle(t *testing.T) {
	r := newRegistry(t)
	if err := r.GrantHonor(100); err != nil {
		t.Fatalf("grant: %v", err)
	}
	if _, err := r.Unlock("missing", impl.PlayerStats{Kills: 100, Reputation: 100}); !errors.Is(err, impl.ErrUnknownTitle) {
		t.Fatalf("unknown title: want ErrUnknownTitle, got %v", err)
	}
	if r.Honor() != 100 || r.UnlockedCount() != 0 {
		t.Fatalf("unknown unlock must not change state: honor=%d count=%d", r.Honor(), r.UnlockedCount())
	}
}

func TestEquipAppliesBonus(t *testing.T) {
	r := newRegistry(t)
	if err := r.GrantHonor(100); err != nil {
		t.Fatalf("grant: %v", err)
	}
	unlockOK(t, r, "champion")
	if err := r.Equip("champion"); err != nil {
		t.Fatalf("equip: %v", err)
	}
	if r.Attack() != 15 || r.Defense() != 4 {
		t.Fatalf("bonus: attack=%d defense=%d", r.Attack(), r.Defense())
	}
	if bonus := r.Bonus(); bonus.Attack != 15 || bonus.Defense != 4 {
		t.Fatalf("bonus struct: %+v", bonus)
	}
	id, ok := r.Equipped()
	if !ok || id != "champion" {
		t.Fatalf("equipped: %q %v", id, ok)
	}
	if st := r.Stats(); st.Equips != 1 {
		t.Fatalf("equip count: %+v", st)
	}
}

func TestEquipSwitchesBonus(t *testing.T) {
	r := newRegistry(t)
	if err := r.GrantHonor(100); err != nil {
		t.Fatalf("grant: %v", err)
	}
	unlockOK(t, r, "champion")
	unlockOK(t, r, "veteran")
	if err := r.Equip("champion"); err != nil {
		t.Fatalf("equip champion: %v", err)
	}
	if r.Attack() != 15 || r.Defense() != 4 {
		t.Fatalf("champion bonus: attack=%d defense=%d", r.Attack(), r.Defense())
	}
	if err := r.Equip("veteran"); err != nil {
		t.Fatalf("equip veteran: %v", err)
	}
	if r.Attack() != 5 || r.Defense() != 10 {
		t.Fatalf("switching must replace not stack: attack=%d defense=%d", r.Attack(), r.Defense())
	}
	id, ok := r.Equipped()
	if !ok || id != "veteran" {
		t.Fatalf("equipped after switch: %q %v", id, ok)
	}
}

func TestEquipNotUnlocked(t *testing.T) {
	r := newRegistry(t)
	if err := r.Equip("champion"); !errors.Is(err, impl.ErrNotUnlocked) {
		t.Fatalf("equip locked title: want ErrNotUnlocked, got %v", err)
	}
	if err := r.Equip("missing"); !errors.Is(err, impl.ErrUnknownTitle) {
		t.Fatalf("equip unknown title: want ErrUnknownTitle, got %v", err)
	}
	if r.Attack() != 0 {
		t.Fatalf("bonus after rejected equip: %d", r.Attack())
	}
}

func TestEquipSameTwice(t *testing.T) {
	r := newRegistry(t)
	if err := r.GrantHonor(100); err != nil {
		t.Fatalf("grant: %v", err)
	}
	unlockOK(t, r, "champion")
	if err := r.Equip("champion"); err != nil {
		t.Fatalf("equip: %v", err)
	}
	if err := r.Equip("champion"); !errors.Is(err, impl.ErrAlreadyEquipped) {
		t.Fatalf("second equip: want ErrAlreadyEquipped, got %v", err)
	}
	if r.Attack() != 15 || r.Defense() != 4 {
		t.Fatalf("repeated equip must not stack: attack=%d defense=%d", r.Attack(), r.Defense())
	}
}

func TestUnequip(t *testing.T) {
	r := newRegistry(t)
	if err := r.GrantHonor(100); err != nil {
		t.Fatalf("grant: %v", err)
	}
	unlockOK(t, r, "champion")
	if err := r.Equip("champion"); err != nil {
		t.Fatalf("equip: %v", err)
	}
	if err := r.Unequip(); err != nil {
		t.Fatalf("unequip: %v", err)
	}
	if r.Attack() != 0 || r.Defense() != 0 {
		t.Fatalf("bonus after unequip: attack=%d defense=%d", r.Attack(), r.Defense())
	}
	if _, ok := r.Equipped(); ok {
		t.Fatal("no title must be equipped after unequip")
	}
	if err := r.Unequip(); !errors.Is(err, impl.ErrNotEquipped) {
		t.Fatalf("second unequip: want ErrNotEquipped, got %v", err)
	}
	if r.UnlockedCount() != 1 {
		t.Fatalf("unequip must not remove unlock: %d", r.UnlockedCount())
	}
}

func TestRecycleNonEquipped(t *testing.T) {
	r := newRegistry(t)
	if err := r.GrantHonor(100); err != nil {
		t.Fatalf("grant: %v", err)
	}
	unlockOK(t, r, "champion")
	unlockOK(t, r, "veteran")
	if err := r.Equip("champion"); err != nil {
		t.Fatalf("equip: %v", err)
	}
	removed, err := r.Recycle("veteran")
	if err != nil {
		t.Fatalf("recycle: %v", err)
	}
	if !removed {
		t.Fatal("recycle must report removal")
	}
	if r.UnlockedCount() != 1 {
		t.Fatalf("unlocked count after recycle: %d", r.UnlockedCount())
	}
	if ok, err := r.IsUnlocked("veteran"); err != nil || ok {
		t.Fatalf("recycled title must be locked: %v %v", ok, err)
	}
	if r.Attack() != 15 || r.Defense() != 4 {
		t.Fatalf("equipped bonus must survive recycling another title: attack=%d defense=%d", r.Attack(), r.Defense())
	}
	if len(r.Rewards()) != 2 {
		t.Fatalf("granted rewards must stay: %+v", r.Rewards())
	}
	if st := r.Stats(); st.Recycles != 1 {
		t.Fatalf("recycle count: %+v", st)
	}
	if _, err := r.Recycle("veteran"); !errors.Is(err, impl.ErrNotUnlocked) {
		t.Fatalf("recycle again: want ErrNotUnlocked, got %v", err)
	}
	if _, err := r.Recycle("missing"); !errors.Is(err, impl.ErrUnknownTitle) {
		t.Fatalf("recycle unknown: want ErrUnknownTitle, got %v", err)
	}
}

func TestRecycleSeason(t *testing.T) {
	r := newRegistry(t)
	if err := r.GrantHonor(100); err != nil {
		t.Fatalf("grant: %v", err)
	}
	unlockOK(t, r, "champion")
	unlockOK(t, r, "veteran")
	if err := r.Equip("champion"); err != nil {
		t.Fatalf("equip: %v", err)
	}
	if err := r.Unequip(); err != nil {
		t.Fatalf("unequip: %v", err)
	}
	recycled, err := r.RecycleSeason()
	if err != nil {
		t.Fatalf("recycle season: %v", err)
	}
	if len(recycled) != 2 || recycled[0] != "champion" || recycled[1] != "veteran" {
		t.Fatalf("recycled ids: %+v", recycled)
	}
	if r.UnlockedCount() != 0 || len(r.Records()) != 0 {
		t.Fatalf("season recycle must clear unlocks: count=%d records=%+v", r.UnlockedCount(), r.Records())
	}
	if r.Attack() != 0 || r.Defense() != 0 {
		t.Fatalf("bonus after season recycle: attack=%d defense=%d", r.Attack(), r.Defense())
	}
	if len(r.Rewards()) != 2 {
		t.Fatalf("rewards must survive season recycle: %+v", r.Rewards())
	}
	if st := r.Stats(); st.Recycles != 2 {
		t.Fatalf("recycle count: %+v", st)
	}
}

func TestRecordsAndRewardsAreCopies(t *testing.T) {
	r := newRegistry(t)
	if err := r.GrantHonor(100); err != nil {
		t.Fatalf("grant: %v", err)
	}
	unlockOK(t, r, "champion")
	records := r.Records()
	records[0].ID = "mutated"
	rewards := r.Rewards()
	rewards[0] = "mutated"
	if r.Records()[0].ID != "champion" || r.Rewards()[0] != "冠军徽章" {
		t.Fatal("Records and Rewards must return copies")
	}
	if r.UnlockedCount() != 1 {
		t.Fatalf("copy mutation must not touch state: %d", r.UnlockedCount())
	}
}

func TestSnapshotRestore(t *testing.T) {
	r := newRegistry(t)
	if err := r.GrantHonor(100); err != nil {
		t.Fatalf("grant: %v", err)
	}
	unlockOK(t, r, "champion")
	unlockOK(t, r, "veteran")
	if err := r.Equip("veteran"); err != nil {
		t.Fatalf("equip: %v", err)
	}
	snap := r.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("version: want 1, got %d", snap.Version)
	}
	q := newRegistry(t)
	if err := q.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if q.Honor() != 50 || q.UnlockedCount() != 2 {
		t.Fatalf("restored honor=%d count=%d", q.Honor(), q.UnlockedCount())
	}
	id, ok := q.Equipped()
	if !ok || id != "veteran" {
		t.Fatalf("restored equipped: %q %v", id, ok)
	}
	if q.Attack() != 5 || q.Defense() != 10 {
		t.Fatalf("restored bonus: attack=%d defense=%d", q.Attack(), q.Defense())
	}
	if len(q.Records()) != 2 || q.Records()[0].ID != "champion" || q.Records()[1].ID != "veteran" {
		t.Fatalf("restored records: %+v", q.Records())
	}
	if len(q.Rewards()) != 2 {
		t.Fatalf("restored rewards: %+v", q.Rewards())
	}
	if err := q.Restore(impl.TitleSnapshot{Version: 2}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("bad version: want ErrInvalidSnapshot, got %v", err)
	}
	notUnlocked := impl.TitleSnapshot{Version: 1, State: impl.TitleState{
		Season:   1,
		Unlocked: []impl.UnlockRecord{{ID: "veteran", Season: 1, RewardGranted: true, Order: 1}},
		Equipped: "champion",
		Attack:   15,
		Defense:  4,
	}}
	if err := q.Restore(notUnlocked); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("equipped not unlocked: want ErrInvalidSnapshot, got %v", err)
	}
	badBonus := impl.TitleSnapshot{Version: 1, State: impl.TitleState{
		Season:   1,
		Unlocked: []impl.UnlockRecord{{ID: "veteran", Season: 1, RewardGranted: true, Order: 1}},
		Equipped: "veteran",
		Attack:   99,
		Defense:  10,
	}}
	if err := q.Restore(badBonus); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("bonus mismatch: want ErrInvalidSnapshot, got %v", err)
	}
	if q.Honor() != 50 || q.Attack() != 5 || q.UnlockedCount() != 2 {
		t.Fatalf("failed restore must keep state: honor=%d attack=%d count=%d", q.Honor(), q.Attack(), q.UnlockedCount())
	}
}

func TestConcurrentUnlocks(t *testing.T) {
	titles := make([]impl.TitleDef, 8)
	for i := range titles {
		titles[i] = impl.TitleDef{
			ID:     "t" + string(rune('a'+i)),
			Name:   "称号" + string(rune('a'+i)),
			Attack: 1,
			Reward: "奖励" + string(rune('a'+i)),
		}
	}
	r, err := impl.NewTitleRegistry(impl.RegistryConfig{Season: 2, Titles: titles})
	if err != nil {
		t.Fatalf("new registry: %v", err)
	}
	var wg sync.WaitGroup
	for _, def := range titles {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			if _, err := r.Unlock(id, impl.PlayerStats{}); err != nil {
				t.Errorf("unlock %s: %v", id, err)
			}
		}(def.ID)
	}
	wg.Wait()
	if r.UnlockedCount() != len(titles) {
		t.Fatalf("unlocked: want %d, got %d", len(titles), r.UnlockedCount())
	}
	if len(r.Rewards()) != len(titles) {
		t.Fatalf("rewards: want %d, got %d", len(titles), len(r.Rewards()))
	}
	if st := r.Stats(); st.Unlocks != len(titles) || st.Rewards != len(titles) {
		t.Fatalf("stats: %+v", st)
	}
}
