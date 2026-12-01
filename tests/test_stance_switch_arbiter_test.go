package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-game-11"
)

func newBattleArbiter(t *testing.T) *impl.StanceArbiter {
	t.Helper()
	a, err := impl.NewStanceArbiter(impl.StanceConfig{GCDSeconds: 3, DefaultStance: "battle"})
	if err != nil {
		t.Fatalf("new arbiter: %v", err)
	}
	for _, name := range []string{"defensive", "berserker"} {
		if err := a.RegisterStance(name); err != nil {
			t.Fatalf("register stance %s: %v", name, err)
		}
	}
	return a
}

func TestNewValidatesConfig(t *testing.T) {
	if _, err := impl.NewStanceArbiter(impl.StanceConfig{GCDSeconds: 0, DefaultStance: "battle"}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("zero gcd: want ErrInvalidInput, got %v", err)
	}
	if _, err := impl.NewStanceArbiter(impl.StanceConfig{GCDSeconds: 3, DefaultStance: ""}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty default: want ErrInvalidInput, got %v", err)
	}
	a, err := impl.NewStanceArbiter(impl.StanceConfig{GCDSeconds: 3, DefaultStance: "battle"})
	if err != nil {
		t.Fatalf("valid config: %v", err)
	}
	if a.Current() != "battle" {
		t.Fatalf("current: want battle, got %s", a.Current())
	}
	if a.Cooldown() != 0 {
		t.Fatalf("cooldown: want 0, got %d", a.Cooldown())
	}
	if a.Dead() {
		t.Fatal("fresh arbiter must not be dead")
	}
}

func TestRegisterStanceDuplicate(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.RegisterStance(""); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty name: want ErrInvalidInput, got %v", err)
	}
	if err := a.RegisterStance("battle"); !errors.Is(err, impl.ErrDuplicateStance) {
		t.Fatalf("default stance: want ErrDuplicateStance, got %v", err)
	}
	if err := a.RegisterStance("defensive"); !errors.Is(err, impl.ErrDuplicateStance) {
		t.Fatalf("repeat stance: want ErrDuplicateStance, got %v", err)
	}
}

func TestRegisterSkillValidation(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.RegisterSkill("", "battle"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty skill: want ErrInvalidInput, got %v", err)
	}
	if err := a.RegisterSkill("charge", ""); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty stance: want ErrInvalidInput, got %v", err)
	}
	if err := a.RegisterSkill("charge", "prot"); !errors.Is(err, impl.ErrUnknownStance) {
		t.Fatalf("unknown stance: want ErrUnknownStance, got %v", err)
	}
}

func TestRegisterSkillDuplicate(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.RegisterSkill("shield_wall", "defensive"); err != nil {
		t.Fatalf("register skill: %v", err)
	}
	if err := a.RegisterSkill("shield_wall", "battle"); !errors.Is(err, impl.ErrDuplicateSkill) {
		t.Fatalf("duplicate skill: want ErrDuplicateSkill, got %v", err)
	}
}

func TestSwitchSuccess(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.Switch("defensive"); err != nil {
		t.Fatalf("switch: %v", err)
	}
	if a.Current() != "defensive" {
		t.Fatalf("current: want defensive, got %s", a.Current())
	}
	if a.Cooldown() != 3 {
		t.Fatalf("cooldown: want 3, got %d", a.Cooldown())
	}
}

func TestSwitchToCurrentIsIdempotent(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.Switch("battle"); err != nil {
		t.Fatalf("same stance: %v", err)
	}
	if a.Cooldown() != 0 {
		t.Fatalf("same stance must not start cooldown, got %d", a.Cooldown())
	}
}

func TestSwitchUnknownStance(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.Switch("prot"); !errors.Is(err, impl.ErrUnknownStance) {
		t.Fatalf("want ErrUnknownStance, got %v", err)
	}
}

func TestSwitchBlockedDuringCooldown(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.Switch("defensive"); err != nil {
		t.Fatalf("first switch: %v", err)
	}
	if err := a.Switch("berserker"); !errors.Is(err, impl.ErrStanceCooldown) {
		t.Fatalf("want ErrStanceCooldown, got %v", err)
	}
}

func TestAdvanceCooldown(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.Switch("defensive"); err != nil {
		t.Fatalf("switch: %v", err)
	}
	if err := a.Advance(2); err != nil {
		t.Fatalf("advance: %v", err)
	}
	if a.Cooldown() != 1 {
		t.Fatalf("cooldown after 2s: want 1, got %d", a.Cooldown())
	}
	if err := a.Advance(-1); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative advance: want ErrInvalidInput, got %v", err)
	}
	if err := a.Advance(5); err != nil {
		t.Fatalf("advance past zero: %v", err)
	}
	if a.Cooldown() != 0 {
		t.Fatalf("cooldown must clamp to 0, got %d", a.Cooldown())
	}
}

func TestSwitchAfterCooldownExpires(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.Switch("defensive"); err != nil {
		t.Fatalf("switch defensive: %v", err)
	}
	if err := a.Advance(3); err != nil {
		t.Fatalf("advance: %v", err)
	}
	if err := a.Switch("berserker"); err != nil {
		t.Fatalf("switch after cooldown: %v", err)
	}
	if a.Current() != "berserker" {
		t.Fatalf("current: want berserker, got %s", a.Current())
	}
}

func TestSkillStanceLookup(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.RegisterSkill("shield_wall", "defensive"); err != nil {
		t.Fatalf("register skill: %v", err)
	}
	stance, err := a.SkillStance("shield_wall")
	if err != nil || stance != "defensive" {
		t.Fatalf("want defensive, got %s err=%v", stance, err)
	}
	if _, err := a.SkillStance("nope"); !errors.Is(err, impl.ErrUnknownSkill) {
		t.Fatalf("want ErrUnknownSkill, got %v", err)
	}
}

func TestUseSkillInMatchingStance(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.RegisterSkill("shield_wall", "defensive"); err != nil {
		t.Fatalf("register skill: %v", err)
	}
	if err := a.Switch("defensive"); err != nil {
		t.Fatalf("switch: %v", err)
	}
	if err := a.UseSkill("shield_wall"); err != nil {
		t.Fatalf("use skill: %v", err)
	}
}

func TestUseSkillWrongStance(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.RegisterSkill("recklessness", "berserker"); err != nil {
		t.Fatalf("register skill: %v", err)
	}
	if err := a.UseSkill("recklessness"); !errors.Is(err, impl.ErrWrongStance) {
		t.Fatalf("want ErrWrongStance, got %v", err)
	}
}

func TestDeathRespawnLifecycle(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.Respawn(); !errors.Is(err, impl.ErrNotDead) {
		t.Fatalf("respawn while alive: want ErrNotDead, got %v", err)
	}
	if err := a.Die(); err != nil {
		t.Fatalf("die: %v", err)
	}
	if !a.Dead() {
		t.Fatal("want dead after Die")
	}
	if err := a.Respawn(); err != nil {
		t.Fatalf("respawn: %v", err)
	}
	if a.Dead() {
		t.Fatal("want alive after Respawn")
	}
}

func TestSnapshotRestore(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.RegisterSkill("shield_wall", "defensive"); err != nil {
		t.Fatalf("register skill: %v", err)
	}
	if err := a.Switch("defensive"); err != nil {
		t.Fatalf("switch: %v", err)
	}
	snap := a.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("version: want 1, got %d", snap.Version)
	}
	b, err := impl.NewStanceArbiter(impl.StanceConfig{GCDSeconds: 3, DefaultStance: "battle"})
	if err != nil {
		t.Fatalf("new arbiter: %v", err)
	}
	if err := b.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if b.Current() != "defensive" || b.Cooldown() != 3 {
		t.Fatalf("restored current=%s cooldown=%d", b.Current(), b.Cooldown())
	}
	if stance, err := b.SkillStance("shield_wall"); err != nil || stance != "defensive" {
		t.Fatalf("restored skill: %s err=%v", stance, err)
	}
	if err := b.Restore(impl.StanceSnapshot{Version: 2}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("bad version: want ErrInvalidSnapshot, got %v", err)
	}
	dup := impl.StanceSnapshot{
		Version: 1,
		Current: "battle",
		Stances: []string{"battle"},
		Skills:  []impl.SkillBinding{{Skill: "a", Stance: "battle"}, {Skill: "a", Stance: "battle"}},
	}
	if err := b.Restore(dup); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("duplicate skill: want ErrInvalidSnapshot, got %v", err)
	}
}
