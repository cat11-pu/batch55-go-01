package task

import (
	"errors"
	"math/rand"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch55-go-game-05"
)

func mustOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// 清单一：战斗锁定前后“同一格”的装配结果必须一致——锁定前可装配，
// 锁定后对同一格的写入返回 ErrCombatLocked 且格内技能原样保留。
func TestSelfCheckChecklistOne_CombatLockSameSlot(t *testing.T) {
	l := newLoadout(t)
	mustOK(t, l.Equip(1, "fireball"))
	mustOK(t, l.AttachRune("fireball", "r1"))
	mustOK(t, l.Equip(2, "meteor"))

	// 锁定前：3 号槽（与后续被尝试写入的是同一格）正常装配 blizzard。
	mustOK(t, l.Equip(3, "blizzard"))
	before, beforeOK := l.Slot(3)
	t.Logf("清单1 锁定前: Slot(3) = %q ok=%v", before, beforeOK)
	if before != "blizzard" || !beforeOK {
		t.Fatalf("before lock slot3 = %q ok=%v", before, beforeOK)
	}

	tableBefore := l.Snapshot()
	l.EnterCombat()

	lockedErr := l.Equip(3, "fireball")
	t.Logf("清单1 战斗中: Equip(3, \"fireball\") -> %v (is ErrCombatLocked=%v)",
		lockedErr, errors.Is(lockedErr, impl.ErrCombatLocked))
	if !errors.Is(lockedErr, impl.ErrCombatLocked) {
		t.Fatalf("want ErrCombatLocked, got %v", lockedErr)
	}

	after, afterOK := l.Slot(3)
	t.Logf("清单1 锁定后: Slot(3) = %q ok=%v（仍应为 blizzard）", after, afterOK)
	if after != "blizzard" || !afterOK {
		t.Fatalf("same slot changed under combat lock: %q ok=%v", after, afterOK)
	}

	snapAfter := l.Snapshot()
	if !reflect.DeepEqual(tableBefore.Slots, snapAfter.Slots) ||
		!reflect.DeepEqual(tableBefore.Runes, snapAfter.Runes) {
		t.Fatalf("combat lock changed the table:\nbefore slots=%+v runes=%+v\nafter  slots=%+v runes=%+v",
			tableBefore.Slots, tableBefore.Runes, snapAfter.Slots, snapAfter.Runes)
	}

	lockedWrites := map[string]error{
		"Unequip(fireball)":       l.Unequip("fireball"),
		"AttachRune(fireball,r2)": l.AttachRune("fireball", "r2"),
		"DetachRune(r1)":          l.DetachRune("r1"),
		"ApplyPreset(raid)":       l.ApplyPreset("raid"),
	}
	for name, err := range lockedWrites {
		if !errors.Is(err, impl.ErrCombatLocked) {
			t.Fatalf("%s in combat: want ErrCombatLocked, got %v", name, err)
		}
	}

	l.ExitCombat()
	if l.InCombat() {
		t.Fatal("InCombat must report false after ExitCombat")
	}
	// 解锁后同一格的幂等装配恢复正常。
	mustOK(t, l.Equip(3, "blizzard"))
}

// 清单二：卸下带符文的技能后，挂在它身上的符文必须随槽位一起清空，
// 不留下孤立符文，且符文槽容量可以被后续技能复用。
func TestSelfCheckChecklistTwo_UnequipDropsRunes(t *testing.T) {
	l := newLoadout(t)
	mustOK(t, l.Equip(1, "fireball"))
	mustOK(t, l.AttachRune("fireball", "r1"))
	mustOK(t, l.AttachRune("fireball", "r2"))
	mustOK(t, l.AttachRune("fireball", "r3"))

	beforeRunes, err := l.RunesOf("fireball")
	mustOK(t, err)
	t.Logf("清单2 卸下前: RunesOf(fireball) = %v", beforeRunes)
	if len(beforeRunes) != 3 {
		t.Fatalf("want 3 runes before unequip, got %v", beforeRunes)
	}

	mustOK(t, l.Unequip("fireball"))

	if _, ok := l.Slot(1); ok {
		t.Fatal("slot 1 must be empty after Unequip")
	}
	for _, rune := range []string{"r1", "r2", "r3"} {
		owner, ok := l.RuneOwner(rune)
		t.Logf("清单2 Unequip 后: RuneOwner(%s) = %q ok=%v", rune, owner, ok)
		if ok {
			t.Fatalf("rune %s was not dropped with its skill (owner=%q)", rune, owner)
		}
	}
	if _, err := l.RunesOf("fireball"); !errors.Is(err, impl.ErrUnknownSkill) {
		t.Fatalf("RunesOf(unequipped) want ErrUnknownSkill, got %v", err)
	}
	if err := l.Validate(); err != nil {
		t.Fatalf("table must stay consistent after rune cleanup: %v", err)
	}

	// 三枚符文都已释放，可以挂到别的出战技能上。
	mustOK(t, l.Equip(2, "meteor"))
	mustOK(t, l.AttachRune("meteor", "r1"))
	if owner, ok := l.RuneOwner("r1"); !ok || owner != "meteor" {
		t.Fatalf("freed r1 should rebind to meteor, got %q ok=%v", owner, ok)
	}
}

// 清单三：同一枚符文被第二个技能抢占时返回 ErrRuneBound，
// 原绑定与抢占方的符文列表都保持不变；卸下后符文可转移。
func TestSelfCheckChecklistThree_RuneContention(t *testing.T) {
	l := newLoadout(t)
	mustOK(t, l.Equip(1, "fireball"))
	mustOK(t, l.Equip(2, "meteor"))
	mustOK(t, l.AttachRune("fireball", "r1"))

	contendErr := l.AttachRune("meteor", "r1")
	t.Logf("清单3 第二个技能 AttachRune(meteor, r1) -> %v (is ErrRuneBound=%v)",
		contendErr, errors.Is(contendErr, impl.ErrRuneBound))
	if !errors.Is(contendErr, impl.ErrRuneBound) {
		t.Fatalf("want ErrRuneBound, got %v", contendErr)
	}

	owner, ok := l.RuneOwner("r1")
	t.Logf("清单3 原绑定: RuneOwner(r1) = %q ok=%v（应仍为 fireball）", owner, ok)
	if !ok || owner != "fireball" {
		t.Fatalf("original rune binding changed: owner=%q ok=%v", owner, ok)
	}

	meteorRunes, err := l.RunesOf("meteor")
	mustOK(t, err)
	t.Logf("清单3 抢占方 RunesOf(meteor) = %v（应为空）", meteorRunes)
	if len(meteorRunes) != 0 {
		t.Fatalf("contending skill must keep no rune, got %v", meteorRunes)
	}
	fireballRunes, err := l.RunesOf("fireball")
	mustOK(t, err)
	if !reflect.DeepEqual(fireballRunes, []string{"r1"}) {
		t.Fatalf("fireball runes changed: %v", fireballRunes)
	}

	// 原符文卸下后即可被第二个技能挂载。
	mustOK(t, l.DetachRune("r1"))
	if err := l.DetachRune("r1"); !errors.Is(err, impl.ErrUnknownRune) {
		t.Fatalf("second DetachRune want ErrUnknownRune, got %v", err)
	}
	mustOK(t, l.AttachRune("meteor", "r1"))
	if owner, ok := l.RuneOwner("r1"); !ok || owner != "meteor" {
		t.Fatalf("r1 should transfer to meteor after detach, got %q ok=%v", owner, ok)
	}
}

// TestSelfCheckSnapshotOrderingRoundTrip 校验快照排序、跨实例/同实例逐格还原，
// 以及任意坏快照失败后旧表完全不变。
func TestSelfCheckSnapshotOrderingRoundTrip(t *testing.T) {
	l := newLoadout(t)
	mustOK(t, l.Equip(1, "fireball"))
	mustOK(t, l.AttachRune("fireball", "r3"))
	mustOK(t, l.AttachRune("fireball", "r1"))
	mustOK(t, l.Equip(3, "meteor"))
	mustOK(t, l.AttachRune("meteor", "r2"))
	mustOK(t, l.Equip(6, "thunder"))

	snap := l.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("Version want 1, got %d", snap.Version)
	}
	wantSlots := []impl.SlotSpec{
		{Slot: 1, Skill: "fireball"},
		{Slot: 3, Skill: "meteor"},
		{Slot: 6, Skill: "thunder"},
	}
	if !reflect.DeepEqual(snap.Slots, wantSlots) {
		t.Fatalf("slots not ascending: %+v", snap.Slots)
	}
	wantRunes := []impl.RuneBinding{
		{Rune: "r1", Skill: "fireball"},
		{Rune: "r2", Skill: "meteor"},
		{Rune: "r3", Skill: "fireball"},
	}
	if !reflect.DeepEqual(snap.Runes, wantRunes) {
		t.Fatalf("runes not name-sorted: %+v", snap.Runes)
	}

	other := newLoadout(t)
	mustOK(t, other.Restore(snap))
	if got := other.Snapshot(); !reflect.DeepEqual(got, snap) {
		t.Fatalf("cross-loadout restore mismatch:\ngot  %+v\nwant %+v", got, snap)
	}

	// 改动当前表后再恢复，必须和导出时刻逐格一致（含空格与符文绑定）。
	mustOK(t, l.Unequip("thunder"))
	mustOK(t, l.DetachRune("r2"))
	mustOK(t, l.Restore(snap))
	if got := l.Snapshot(); !reflect.DeepEqual(got, snap) {
		t.Fatalf("same-loadout restore mismatch:\ngot  %+v\nwant %+v", got, snap)
	}

	good := l.Snapshot()
	badSnapshots := []impl.LoadoutSnapshot{
		{Version: 2},
		{Version: 1, Slots: []impl.SlotSpec{{Slot: 1, Skill: "fireball"}, {Slot: 1, Skill: "meteor"}}},
		{Version: 1, Slots: []impl.SlotSpec{{Slot: 1, Skill: "fireball"}, {Slot: 2, Skill: "fireball"}}},
		{Version: 1, Slots: []impl.SlotSpec{{Slot: 1, Skill: "fireball"}, {Slot: 2, Skill: "icebolt"}}},
		{Version: 1, Slots: []impl.SlotSpec{{Slot: 9, Skill: "meteor"}}},
		{Version: 1, Runes: []impl.RuneBinding{{Rune: "r1", Skill: "ghost"}}},
		{Version: 1, Slots: []impl.SlotSpec{{Slot: 1, Skill: "fireball"}},
			Runes: []impl.RuneBinding{
				{Rune: "r1", Skill: "fireball"}, {Rune: "r2", Skill: "fireball"},
				{Rune: "r3", Skill: "fireball"}, {Rune: "r4", Skill: "fireball"},
			}},
		{Version: 1, Slots: []impl.SlotSpec{{Slot: 1, Skill: "fireball"}},
			Runes: []impl.RuneBinding{{Rune: "", Skill: "fireball"}}},
		{Version: 1, Slots: []impl.SlotSpec{{Slot: 1, Skill: "fireball"}},
			Runes: []impl.RuneBinding{{Rune: "r1", Skill: "fireball"}, {Rune: "r1", Skill: "meteor"}}},
	}
	for index, bad := range badSnapshots {
		if err := l.Restore(bad); !errors.Is(err, impl.ErrInvalidSnapshot) {
			t.Fatalf("bad snapshot #%d: want ErrInvalidSnapshot, got %v", index, err)
		}
	}
	if got := l.Snapshot(); !reflect.DeepEqual(got, good) {
		t.Fatalf("failed restores must roll back; table changed:\ngot  %+v\nwant %+v", got, good)
	}
}

// TestSelfCheckApplyPresetRuneHandling 验证预设整套替换后，
// 保留技能的符文随技能留下，被换下技能的符文被清理，且预设做防御性拷贝。
func TestSelfCheckApplyPresetRuneHandling(t *testing.T) {
	l := newLoadout(t)
	mustOK(t, l.Equip(1, "fireball"))
	mustOK(t, l.AttachRune("fireball", "r1"))
	mustOK(t, l.Equip(2, "meteor"))
	mustOK(t, l.AttachRune("meteor", "r2"))

	entries := []impl.SlotSpec{
		{Slot: 1, Skill: "fireball"},
		{Slot: 4, Skill: "thunder"},
	}
	mustOK(t, l.DefinePreset("swap", entries))

	// 调用方事后修改原切片不得影响已登记预设。
	entries[0].Skill = "mutated"
	if stored, ok := l.Preset("swap"); !ok || len(stored) != 2 || stored[0].Skill != "fireball" {
		t.Fatalf("preset must be a defensive copy, got %+v ok=%v", stored, ok)
	}

	mustOK(t, l.ApplyPreset("swap"))
	if owner, ok := l.RuneOwner("r1"); !ok || owner != "fireball" {
		t.Fatalf("rune of retained fireball must stay bound, got %q ok=%v", owner, ok)
	}
	if _, ok := l.RuneOwner("r2"); ok {
		t.Fatal("rune of removed meteor must be pruned with the slot replacement")
	}
	if skill, ok := l.Slot(2); ok {
		t.Fatalf("slot 2 must be cleared by preset, got %q", skill)
	}
	if skill, ok := l.Slot(4); !ok || skill != "thunder" {
		t.Fatalf("slot 4 want thunder, got %q ok=%v", skill, ok)
	}
	if err := l.Validate(); err != nil {
		t.Fatalf("table inconsistent after preset apply: %v", err)
	}

	// 坏预设整套拒绝，当前表一格不动。
	bad := []impl.SlotSpec{{Slot: 1, Skill: "fireball"}, {Slot: 2, Skill: "fireball"}}
	mustOK(t, l.DefinePreset("dup", bad))
	before := l.Snapshot()
	if err := l.ApplyPreset("dup"); !errors.Is(err, impl.ErrSkillEquipped) {
		t.Fatalf("want ErrSkillEquipped, got %v", err)
	}
	if after := l.Snapshot(); !reflect.DeepEqual(before.Slots, after.Slots) ||
		!reflect.DeepEqual(before.Runes, after.Runes) {
		t.Fatalf("failed preset apply mutated the table:\nbefore=%+v\nafter=%+v", before, after)
	}
}

// TestSelfCheckConcurrentMixedAssembly 并发装配/拆卸/符文/预设/快照混合压测，
// 配合 `go test -race` 验证无数据竞争且任何时刻表都满足 Validate 不变量。
func TestSelfCheckConcurrentMixedAssembly(t *testing.T) {
	cfg := impl.LoadoutConfig{
		SlotCount:     6,
		RuneSlotCount: 4,
		ExclusiveGroups: [][]string{
			{"fireball", "icebolt"},
			{"meteor", "blizzard"},
		},
	}
	l, err := impl.NewLoadout(cfg)
	if err != nil {
		t.Fatalf("NewLoadout: %v", err)
	}
	mustOK(t, l.DefinePreset("steady", []impl.SlotSpec{
		{Slot: 1, Skill: "fireball"},
		{Slot: 3, Skill: "meteor"},
		{Slot: 5, Skill: "thunder"},
	}))

	skills := []string{"fireball", "icebolt", "meteor", "blizzard", "thunder", "frost"}
	runes := []string{"r1", "r2", "r3", "r4"}
	const workers = 12
	const iterations = 200

	var wg sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(seed int) {
			defer wg.Done()
			rng := rand.New(rand.NewSource(int64(seed)*1000003 + 17))
			for i := 0; i < iterations; i++ {
				switch rng.Intn(7) {
				case 0:
					_ = l.Equip(1+rng.Intn(6), skills[rng.Intn(len(skills))])
				case 1:
					_ = l.Unequip(skills[rng.Intn(len(skills))])
				case 2:
					_ = l.AttachRune(skills[rng.Intn(len(skills))], runes[rng.Intn(len(runes))])
				case 3:
					_ = l.DetachRune(runes[rng.Intn(len(runes))])
				case 4:
					_ = l.ApplyPreset("steady")
				case 5:
					_ = l.Snapshot()
					_, _ = l.RunesOf(skills[rng.Intn(len(skills))])
					_, _ = l.RuneOwner(runes[rng.Intn(len(runes))])
					_, _ = l.Slot(1 + rng.Intn(6))
				case 6:
					_ = l.Validate()
				}
			}
		}(worker)
	}
	for reader := 0; reader < 4; reader++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				_ = l.Snapshot()
				_ = l.InCombat()
				_ = l.Validate()
			}
		}()
	}
	wg.Wait()

	if err := l.Validate(); err != nil {
		t.Fatalf("loadout invariant broken after concurrent assembly: %v; snapshot=%+v",
			err, l.Snapshot())
	}
}

// TestSelfCheckConcurrentCombatToggle 在战斗锁反复切换的同时并发写表，
// 验证锁与临界区在竞争下仍保证整表自洽。
func TestSelfCheckConcurrentCombatToggle(t *testing.T) {
	l := newLoadout(t)
	skills := []string{"fireball", "meteor", "blizzard"}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 500; i++ {
			l.EnterCombat()
			l.ExitCombat()
		}
	}()
	for worker := 0; worker < 6; worker++ {
		wg.Add(1)
		go func(seed int) {
			defer wg.Done()
			rng := rand.New(rand.NewSource(int64(seed)*7919 + 3))
			for i := 0; i < 150; i++ {
				_ = l.Equip(1+rng.Intn(6), skills[rng.Intn(len(skills))])
				_ = l.AttachRune("fireball", "r1")
				_ = l.Unequip("meteor")
				_ = l.DetachRune("r1")
			}
		}(worker)
	}
	for reader := 0; reader < 3; reader++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 150; i++ {
				_ = l.Snapshot()
				_ = l.InCombat()
			}
		}()
	}
	wg.Wait()

	l.ExitCombat()
	if err := l.Validate(); err != nil {
		t.Fatalf("invariant broken under combat-toggle contention: %v; snapshot=%+v",
			err, l.Snapshot())
	}
}
