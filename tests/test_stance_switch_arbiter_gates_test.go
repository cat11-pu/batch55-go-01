package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-game-11"
)

// 门禁记录一：冷却期内被拒的切换，结论必须是 ErrStanceCooldown，
// 且拒绝前后快照完全一致——当前姿态不变、剩余冷却 2 秒原样保留；
// 之后按原剩余时间推进，合法切换仍可成功。
func TestGateCooldownRejectedSwitchPreservesRemainingCooldown(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.Switch("defensive"); err != nil {
		t.Fatalf("switch to defensive: %v", err)
	}
	if err := a.Advance(1); err != nil {
		t.Fatalf("advance: %v", err)
	}

	before := a.Snapshot()
	err := a.Switch("berserker")
	if !errors.Is(err, impl.ErrStanceCooldown) {
		t.Fatalf("switch during cooldown: want ErrStanceCooldown, got %v", err)
	}
	after := a.Snapshot()
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("rejected switch changed state: before=%+v after=%+v", before, after)
	}
	if after.Current != "defensive" || after.Cooldown != 2 {
		t.Fatalf("record: rejected switch current=%q cooldown=%d, want current=defensive cooldown=2",
			after.Current, after.Cooldown)
	}

	if err := a.Advance(2); err != nil {
		t.Fatalf("advance remaining cooldown: %v", err)
	}
	if err := a.Switch("berserker"); err != nil {
		t.Fatalf("switch after original remaining cooldown: %v", err)
	}
}

// 门禁记录二：错误姿态下使用技能必须被 ErrWrongStance 拒绝，
// 仲裁器不得为放行技能而私自切换姿态，拒绝前后快照完全一致。
func TestGateWrongStanceSkillRejectedWithoutSwitching(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.RegisterSkill("recklessness", "berserker"); err != nil {
		t.Fatalf("register recklessness: %v", err)
	}

	before := a.Snapshot()
	err := a.UseSkill("recklessness")
	if !errors.Is(err, impl.ErrWrongStance) {
		t.Fatalf("use skill in battle stance: want ErrWrongStance, got %v", err)
	}
	after := a.Snapshot()
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("wrong-stance skill changed state: before=%+v after=%+v", before, after)
	}
	if after.Current != "battle" || after.Cooldown != 0 {
		t.Fatalf("record: wrong-stance skill current=%q cooldown=%d, want current=battle cooldown=0",
			after.Current, after.Cooldown)
	}
}

// 门禁记录三：死亡复活后必须回到默认姿态、公共冷却清零，
// 姿态集合与技能绑定保持不变。
func TestGateRespawnRestoresDefaultStanceAndClearsCooldown(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.RegisterSkill("recklessness", "berserker"); err != nil {
		t.Fatalf("register recklessness: %v", err)
	}
	if err := a.Switch("berserker"); err != nil {
		t.Fatalf("switch to berserker: %v", err)
	}
	if err := a.Die(); err != nil {
		t.Fatalf("die: %v", err)
	}
	if err := a.Die(); err != nil {
		t.Fatalf("repeat die: %v", err)
	}

	before := a.Snapshot()
	if !before.Dead || before.Current != "berserker" || before.Cooldown != 3 {
		t.Fatalf("record before respawn: dead=%t current=%q cooldown=%d",
			before.Dead, before.Current, before.Cooldown)
	}
	if err := a.Respawn(); err != nil {
		t.Fatalf("respawn: %v", err)
	}
	after := a.Snapshot()
	if after.Dead || after.Current != "battle" || after.Cooldown != 0 {
		t.Fatalf("record after respawn: dead=%t current=%q cooldown=%d, want dead=false current=battle cooldown=0",
			after.Dead, after.Current, after.Cooldown)
	}
	if !reflect.DeepEqual(before.Stances, after.Stances) || !reflect.DeepEqual(before.Skills, after.Skills) {
		t.Fatalf("respawn changed registrations: before=%+v after=%+v", before, after)
	}
}
