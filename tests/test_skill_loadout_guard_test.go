package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-game-05"
)

func newLoadout(t *testing.T) *impl.Loadout {
	t.Helper()
	l, err := impl.NewLoadout(impl.LoadoutConfig{
		SlotCount:       6,
		RuneSlotCount:   3,
		ExclusiveGroups: [][]string{{"fireball", "icebolt"}},
	})
	if err != nil {
		t.Fatalf("new loadout: %v", err)
	}
	return l
}

func TestNewValidatesConfig(t *testing.T) {
	bad := []impl.LoadoutConfig{
		{SlotCount: 0, RuneSlotCount: 3},
		{SlotCount: 6, RuneSlotCount: 0},
		{SlotCount: 6, RuneSlotCount: 3, ExclusiveGroups: [][]string{{"solo"}}},
		{SlotCount: 6, RuneSlotCount: 3, ExclusiveGroups: [][]string{{"a", "b"}, {"c", "a"}}},
		{SlotCount: 6, RuneSlotCount: 3, ExclusiveGroups: [][]string{{"a", ""}}},
	}
	for _, cfg := range bad {
		if _, err := impl.NewLoadout(cfg); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("cfg %+v: want ErrInvalidInput, got %v", cfg, err)
		}
	}
	if _, err := impl.NewLoadout(impl.LoadoutConfig{SlotCount: 6, RuneSlotCount: 3}); err != nil {
		t.Fatalf("valid config: %v", err)
	}
}

func TestEquipFillsSlot(t *testing.T) {
	l := newLoadout(t)
	if err := l.Equip(1, "fireball"); err != nil {
		t.Fatalf("equip: %v", err)
	}
	if skill, ok := l.Slot(1); !ok || skill != "fireball" {
		t.Fatalf("slot 1: want fireball, got %q ok=%v", skill, ok)
	}
	if skill, ok := l.Slot(2); ok || skill != "" {
		t.Fatalf("slot 2 must stay empty, got %q ok=%v", skill, ok)
	}
}

func TestEquipValidation(t *testing.T) {
	l := newLoadout(t)
	if err := l.Equip(0, "fireball"); !errors.Is(err, impl.ErrInvalidSlot) {
		t.Fatalf("slot 0: want ErrInvalidSlot, got %v", err)
	}
	if err := l.Equip(7, "fireball"); !errors.Is(err, impl.ErrInvalidSlot) {
		t.Fatalf("slot 7: want ErrInvalidSlot, got %v", err)
	}
	if err := l.Equip(1, ""); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty skill: want ErrInvalidInput, got %v", err)
	}
}

func TestEquipSlotRules(t *testing.T) {
	l := newLoadout(t)
	if err := l.Equip(1, "fireball"); err != nil {
		t.Fatalf("equip: %v", err)
	}
	if err := l.Equip(1, "fireball"); err != nil {
		t.Fatalf("same skill in same slot must be idempotent: %v", err)
	}
	if err := l.Equip(2, "fireball"); !errors.Is(err, impl.ErrSkillEquipped) {
		t.Fatalf("second slot: want ErrSkillEquipped, got %v", err)
	}
	if err := l.Equip(1, "icebolt"); !errors.Is(err, impl.ErrSlotOccupied) {
		t.Fatalf("occupied slot: want ErrSlotOccupied, got %v", err)
	}
	if skill, _ := l.Slot(1); skill != "fireball" {
		t.Fatalf("slot 1 changed after rejected equips, got %q", skill)
	}
	if _, ok := l.Slot(2); ok {
		t.Fatal("slot 2 must stay empty")
	}
}

func TestExclusionGroupBlocksSecondSkill(t *testing.T) {
	l := newLoadout(t)
	if err := l.Equip(1, "fireball"); err != nil {
		t.Fatalf("equip fireball: %v", err)
	}
	if err := l.Equip(2, "icebolt"); !errors.Is(err, impl.ErrExclusionConflict) {
		t.Fatalf("want ErrExclusionConflict, got %v", err)
	}
	if _, ok := l.Slot(2); ok {
		t.Fatal("rejected skill must not take a slot")
	}
	if skill, _ := l.Slot(1); skill != "fireball" {
		t.Fatalf("equipped skill must stay, got %q", skill)
	}
}

func TestUnequipClearsSlot(t *testing.T) {
	l := newLoadout(t)
	if err := l.Equip(3, "fireball"); err != nil {
		t.Fatalf("equip: %v", err)
	}
	if err := l.Unequip("fireball"); err != nil {
		t.Fatalf("unequip: %v", err)
	}
	if _, ok := l.Slot(3); ok {
		t.Fatal("slot must be empty after unequip")
	}
	if err := l.Unequip("fireball"); !errors.Is(err, impl.ErrUnknownSkill) {
		t.Fatalf("second unequip: want ErrUnknownSkill, got %v", err)
	}
}

func TestAttachRuneBinds(t *testing.T) {
	l := newLoadout(t)
	if err := l.Equip(1, "fireball"); err != nil {
		t.Fatalf("equip: %v", err)
	}
	if err := l.AttachRune("fireball", "r1"); err != nil {
		t.Fatalf("attach: %v", err)
	}
	runes, err := l.RunesOf("fireball")
	if err != nil {
		t.Fatalf("runes: %v", err)
	}
	if len(runes) != 1 || runes[0] != "r1" {
		t.Fatalf("want [r1], got %v", runes)
	}
	if owner, ok := l.RuneOwner("r1"); !ok || owner != "fireball" {
		t.Fatalf("owner: want fireball, got %q ok=%v", owner, ok)
	}
}

func TestAttachRuneUnknownSkill(t *testing.T) {
	l := newLoadout(t)
	if err := l.AttachRune("ghost", "r1"); !errors.Is(err, impl.ErrUnknownSkill) {
		t.Fatalf("unknown skill: want ErrUnknownSkill, got %v", err)
	}
	if err := l.Equip(1, "fireball"); err != nil {
		t.Fatalf("equip: %v", err)
	}
	if err := l.AttachRune("fireball", ""); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty rune: want ErrInvalidInput, got %v", err)
	}
	if _, ok := l.RuneOwner("r1"); ok {
		t.Fatal("rejected rune must not be bound")
	}
}

func TestRuneLimit(t *testing.T) {
	l := newLoadout(t)
	if err := l.Equip(1, "fireball"); err != nil {
		t.Fatalf("equip: %v", err)
	}
	for _, rune := range []string{"r1", "r2", "r3"} {
		if err := l.AttachRune("fireball", rune); err != nil {
			t.Fatalf("attach %s: %v", rune, err)
		}
	}
	if err := l.AttachRune("fireball", "r4"); !errors.Is(err, impl.ErrRuneLimit) {
		t.Fatalf("fourth rune: want ErrRuneLimit, got %v", err)
	}
	runes, err := l.RunesOf("fireball")
	if err != nil || len(runes) != 3 {
		t.Fatalf("want 3 runes, got %v err=%v", runes, err)
	}
	if _, ok := l.RuneOwner("r4"); ok {
		t.Fatal("rejected rune must not be bound")
	}
}

func TestDetachRune(t *testing.T) {
	l := newLoadout(t)
	if err := l.Equip(2, "fireball"); err != nil {
		t.Fatalf("equip: %v", err)
	}
	if err := l.AttachRune("fireball", "r1"); err != nil {
		t.Fatalf("attach: %v", err)
	}
	if err := l.DetachRune("r1"); err != nil {
		t.Fatalf("detach: %v", err)
	}
	runes, err := l.RunesOf("fireball")
	if err != nil || len(runes) != 0 {
		t.Fatalf("want no runes, got %v err=%v", runes, err)
	}
	if err := l.DetachRune("r1"); !errors.Is(err, impl.ErrUnknownRune) {
		t.Fatalf("second detach: want ErrUnknownRune, got %v", err)
	}
}

func TestApplyPresetReplacesAllSlots(t *testing.T) {
	l := newLoadout(t)
	if err := l.Equip(1, "blizzard"); err != nil {
		t.Fatalf("equip: %v", err)
	}
	entries := []impl.SlotSpec{{Slot: 2, Skill: "meteor"}, {Slot: 3, Skill: "blizzard"}}
	if err := l.DefinePreset("raid", entries); err != nil {
		t.Fatalf("define: %v", err)
	}
	if err := l.DefinePreset("raid", entries); !errors.Is(err, impl.ErrDuplicatePreset) {
		t.Fatalf("duplicate preset: want ErrDuplicatePreset, got %v", err)
	}
	if err := l.ApplyPreset("raid"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if _, ok := l.Slot(1); ok {
		t.Fatal("slot 1 must be cleared by the preset")
	}
	if skill, ok := l.Slot(2); !ok || skill != "meteor" {
		t.Fatalf("slot 2: want meteor, got %q ok=%v", skill, ok)
	}
	if skill, ok := l.Slot(3); !ok || skill != "blizzard" {
		t.Fatalf("slot 3: want blizzard, got %q ok=%v", skill, ok)
	}
}

func TestApplyPresetAtomicReject(t *testing.T) {
	l := newLoadout(t)
	if err := l.Equip(1, "blizzard"); err != nil {
		t.Fatalf("equip: %v", err)
	}
	if err := l.DefinePreset("", []impl.SlotSpec{{Slot: 2, Skill: "meteor"}}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty name: want ErrInvalidInput, got %v", err)
	}
	if err := l.DefinePreset("empty", nil); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty entries: want ErrInvalidInput, got %v", err)
	}
	bad := []impl.SlotSpec{{Slot: 2, Skill: "meteor"}, {Slot: 3, Skill: "meteor"}}
	if err := l.DefinePreset("bad", bad); err != nil {
		t.Fatalf("define bad preset: %v", err)
	}
	if err := l.ApplyPreset("bad"); !errors.Is(err, impl.ErrSkillEquipped) {
		t.Fatalf("want ErrSkillEquipped, got %v", err)
	}
	if skill, ok := l.Slot(1); !ok || skill != "blizzard" {
		t.Fatalf("failed apply must keep slot 1, got %q ok=%v", skill, ok)
	}
	if _, ok := l.Slot(2); ok {
		t.Fatal("failed apply must not write slot 2")
	}
	if err := l.ApplyPreset("ghost"); !errors.Is(err, impl.ErrUnknownPreset) {
		t.Fatalf("unknown preset: want ErrUnknownPreset, got %v", err)
	}
}

func TestSnapshotRestore(t *testing.T) {
	l := newLoadout(t)
	if err := l.Equip(1, "fireball"); err != nil {
		t.Fatalf("equip: %v", err)
	}
	if err := l.AttachRune("fireball", "r1"); err != nil {
		t.Fatalf("attach: %v", err)
	}
	snap := l.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("version: want 1, got %d", snap.Version)
	}
	if len(snap.Slots) != 1 || snap.Slots[0].Slot != 1 || snap.Slots[0].Skill != "fireball" {
		t.Fatalf("snapshot slots: %+v", snap.Slots)
	}
	if len(snap.Runes) != 1 || snap.Runes[0].Rune != "r1" || snap.Runes[0].Skill != "fireball" {
		t.Fatalf("snapshot runes: %+v", snap.Runes)
	}
	m := newLoadout(t)
	if err := m.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if skill, ok := m.Slot(1); !ok || skill != "fireball" {
		t.Fatalf("restored slot: %q ok=%v", skill, ok)
	}
	if owner, ok := m.RuneOwner("r1"); !ok || owner != "fireball" {
		t.Fatalf("restored rune owner: %q ok=%v", owner, ok)
	}
}

func TestRestoreRejectsBadState(t *testing.T) {
	l := newLoadout(t)
	if err := l.Equip(1, "fireball"); err != nil {
		t.Fatalf("equip: %v", err)
	}
	if err := l.Restore(impl.LoadoutSnapshot{Version: 2}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("bad version: want ErrInvalidSnapshot, got %v", err)
	}
	orphan := impl.LoadoutSnapshot{
		Version: 1,
		Runes:   []impl.RuneBinding{{Rune: "r1", Skill: "ghost"}},
	}
	if err := l.Restore(orphan); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("orphan rune: want ErrInvalidSnapshot, got %v", err)
	}
	outOfRange := impl.LoadoutSnapshot{
		Version: 1,
		Slots:   []impl.SlotSpec{{Slot: 9, Skill: "meteor"}},
	}
	if err := l.Restore(outOfRange); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("slot range: want ErrInvalidSnapshot, got %v", err)
	}
	if skill, ok := l.Slot(1); !ok || skill != "fireball" {
		t.Fatalf("failed restore must keep the old table, got %q ok=%v", skill, ok)
	}
}

func TestCombatFlag(t *testing.T) {
	l := newLoadout(t)
	if l.InCombat() {
		t.Fatal("must start outside combat")
	}
	l.EnterCombat()
	if !l.InCombat() {
		t.Fatal("want combat flag after EnterCombat")
	}
	l.ExitCombat()
	if l.InCombat() {
		t.Fatal("want combat flag cleared after ExitCombat")
	}
}
