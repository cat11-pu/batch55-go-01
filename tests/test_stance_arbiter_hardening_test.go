package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch55-go-game-11"
)

// TestHardeningSameStanceSwitchDuringCooldownDoesNotReset 覆盖口径 4：
// 冷却中对当前姿态重复 Switch 也必须幂等成功，且不重置剩余冷却。
func TestHardeningSameStanceSwitchDuringCooldownDoesNotReset(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.Switch("defensive"); err != nil {
		t.Fatalf("switch defensive: %v", err)
	}
	if err := a.Advance(1); err != nil {
		t.Fatalf("advance: %v", err)
	}
	if err := a.Switch("defensive"); err != nil {
		t.Fatalf("same-stance switch during cooldown: %v", err)
	}
	if got := a.Cooldown(); got != 2 {
		t.Fatalf("same-stance switch reset cooldown: want 2, got %d", got)
	}
	if got := a.Current(); got != "defensive" {
		t.Fatalf("current: want defensive, got %s", got)
	}
}

// TestHardeningUseSkillIdempotentAndNeverTouchesCooldown 确认重复使用
// 匹配姿态的技能保持幂等，且 UseSkill 不消耗/启动公共冷却。
func TestHardeningUseSkillIdempotentAndNeverTouchesCooldown(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.RegisterSkill("shield_wall", "defensive"); err != nil {
		t.Fatalf("register skill: %v", err)
	}
	if err := a.Switch("defensive"); err != nil {
		t.Fatalf("switch: %v", err)
	}
	for i := 0; i < 5; i++ {
		if err := a.UseSkill("shield_wall"); err != nil {
			t.Fatalf("use skill #%d: %v", i+1, err)
		}
	}
	if got := a.Cooldown(); got != 3 {
		t.Fatalf("repeated skill use consumed cooldown: want 3, got %d", got)
	}
	if err := a.UseSkill("missing"); !errors.Is(err, impl.ErrUnknownSkill) {
		t.Fatalf("unknown skill: want ErrUnknownSkill, got %v", err)
	}
}

// TestHardeningRestoreFailuresLeaveOldStateUntouched 验证快照恢复的
// 四类拒绝（版本不符、负冷却、未知姿态、重复技能）全部零副作用。
func TestHardeningRestoreFailuresLeaveOldStateUntouched(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.RegisterSkill("shield_wall", "defensive"); err != nil {
		t.Fatalf("register skill: %v", err)
	}
	if err := a.Switch("defensive"); err != nil {
		t.Fatalf("switch: %v", err)
	}
	good := a.Snapshot()

	badSnapshots := map[string]impl.StanceSnapshot{
		"version": {Version: 2, Current: "defensive", Cooldown: 3, Stances: good.Stances, Skills: good.Skills},
		"negative_cooldown": {
			Version: 1, Current: "defensive", Cooldown: -1,
			Stances: good.Stances, Skills: good.Skills,
		},
		"unknown_current": {
			Version: 1, Current: "phantom", Cooldown: 0,
			Stances: []string{"battle", "defensive"}, Skills: good.Skills,
		},
		"skill_unknown_stance": {
			Version: 1, Current: "battle", Cooldown: 0,
			Stances: []string{"battle"},
			Skills:  []impl.SkillBinding{{Skill: "x", Stance: "ghost"}},
		},
		"duplicate_skill": {
			Version: 1, Current: "battle", Cooldown: 0,
			Stances: []string{"battle"},
			Skills: []impl.SkillBinding{
				{Skill: "a", Stance: "battle"},
				{Skill: "a", Stance: "battle"},
			},
		},
	}
	for name, snap := range badSnapshots {
		before := a.Snapshot()
		if err := a.Restore(snap); !errors.Is(err, impl.ErrInvalidSnapshot) {
			t.Fatalf("%s: want ErrInvalidSnapshot, got %v", name, err)
		}
		after := a.Snapshot()
		if !reflect.DeepEqual(before, after) {
			t.Fatalf("%s: restore failure mutated state: before=%+v after=%+v", name, before, after)
		}
	}

	// 合法快照可以替换为全新的姿态/技能集合，且新集合自洽。
	replacement := impl.StanceSnapshot{
		Version:  1,
		Current:  "berserker",
		Cooldown: 1,
		Dead:     true,
		Stances:  []string{"battle", "berserker"},
		Skills:   []impl.SkillBinding{{Skill: "recklessness", Stance: "berserker"}},
	}
	if err := a.Restore(replacement); err != nil {
		t.Fatalf("valid restore: %v", err)
	}
	if a.Current() != "berserker" || a.Cooldown() != 1 || !a.Dead() {
		t.Fatalf("restored state mismatch: current=%s cd=%d dead=%v", a.Current(), a.Cooldown(), a.Dead())
	}
	if _, err := a.SkillStance("shield_wall"); !errors.Is(err, impl.ErrUnknownSkill) {
		t.Fatalf("old skill binding should be replaced, got %v", err)
	}
	if stance, err := a.SkillStance("recklessness"); err != nil || stance != "berserker" {
		t.Fatalf("new skill binding missing: stance=%s err=%v", stance, err)
	}
}

// TestHardeningConcurrentAccess 在 -race 下并发敲打全部互斥方法，
// 确保姿态与冷却始终在同一把锁内更新、无数据竞争。
func TestHardeningConcurrentAccess(t *testing.T) {
	a := newBattleArbiter(t)
	if err := a.RegisterSkill("shield_wall", "defensive"); err != nil {
		t.Fatalf("register skill: %v", err)
	}
	if err := a.RegisterSkill("recklessness", "berserker"); err != nil {
		t.Fatalf("register skill: %v", err)
	}

	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				switch i % 5 {
				case 0:
					_ = a.Switch([]string{"battle", "defensive", "berserker"}[(i+worker)%3])
				case 1:
					_ = a.Advance(1)
				case 2:
					_ = a.UseSkill(map[int]string{0: "shield_wall", 1: "recklessness"}[i%2])
				case 3:
					_ = a.Current()
					_ = a.Cooldown()
					_ = a.Dead()
					_, _ = a.SkillStance("shield_wall")
				case 4:
					snap := a.Snapshot()
					_ = a.Restore(snap)
				}
			}
		}(worker)
	}
	wg.Wait()
}
