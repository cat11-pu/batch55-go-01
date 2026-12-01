package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidConfig 表示称号表或赛季配置不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidInput 表示荣誉点数量不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownTitle 表示称号不在配置表里。
	ErrUnknownTitle = errors.New("unknown title")
	// ErrAlreadyUnlocked 表示该称号已经解锁过。
	ErrAlreadyUnlocked = errors.New("already unlocked")
	// ErrConditionNotMet 表示解锁条件没有达成。
	ErrConditionNotMet = errors.New("condition not met")
	// ErrNotUnlocked 表示称号还没有解锁。
	ErrNotUnlocked = errors.New("not unlocked")
	// ErrAlreadyEquipped 表示该称号已经在佩戴中。
	ErrAlreadyEquipped = errors.New("already equipped")
	// ErrNotEquipped 表示当前没有佩戴称号。
	ErrNotEquipped = errors.New("not equipped")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// UnlockCondition 是称号的解锁条件。
type UnlockCondition struct {
	MinKills      int
	MinReputation int
}

// TitleDef 是一个称号的配置。
type TitleDef struct {
	ID        string
	Name      string
	Condition UnlockCondition
	Attack    int
	Defense   int
	CostHonor int
	Reward    string
}

// RegistryConfig 是称号台账的静态配置。
type RegistryConfig struct {
	Season int
	Titles []TitleDef
}

// PlayerStats 是玩家当前的战绩。
type PlayerStats struct {
	Kills      int
	Reputation int
}

// UnlockResult 是一次解锁的结算结果。
type UnlockResult struct {
	ID            string
	Reward        string
	RewardGranted bool
	HonorSpent    int
}

// UnlockRecord 是一条解锁记录。
type UnlockRecord struct {
	ID            string
	Season        int
	RewardGranted bool
	Order         int
}

// TitleBonus 是当前佩戴称号提供的属性加成。
type TitleBonus struct {
	Attack  int
	Defense int
}

// RegistryStats 是累计统计。
type RegistryStats struct {
	Unlocks  int
	Recycles int
	Equips   int
	Rewards  int
}

// TitleState 是快照里的称号状态。
type TitleState struct {
	Season   int
	Honor    int
	Unlocked []UnlockRecord
	Equipped string
	Attack   int
	Defense  int
	Rewards  []string
}

// TitleSnapshot 是一份称号台账快照。
type TitleSnapshot struct {
	Version int
	State   TitleState
	Stats   RegistryStats
}

// TitleRegistry 记录称号解锁、佩戴与赛季回收。
type TitleRegistry struct {
	mu sync.Mutex
}

// NewTitleRegistry 校验称号表并建立台账。
func NewTitleRegistry(cfg RegistryConfig) (*TitleRegistry, error) {
	return nil, errNotImplemented
}

// Titles 返回称号配置副本。
func (r *TitleRegistry) Titles() []TitleDef { return nil }

// Title 查询单个称号配置。
func (r *TitleRegistry) Title(id string) (TitleDef, bool) { return TitleDef{}, false }

// Season 返回当前赛季号。
func (r *TitleRegistry) Season() int { return 0 }

// GrantHonor 增加可支配荣誉点。
func (r *TitleRegistry) GrantHonor(amount int) error { return errNotImplemented }

// Honor 返回可支配荣誉点。
func (r *TitleRegistry) Honor() int { return 0 }

// Unlock 按条件解锁称号并发放奖励。
func (r *TitleRegistry) Unlock(id string, stats PlayerStats) (UnlockResult, error) {
	return UnlockResult{}, errNotImplemented
}

// IsUnlocked 判断称号是否已经解锁。
func (r *TitleRegistry) IsUnlocked(id string) (bool, error) { return false, errNotImplemented }

// UnlockedCount 返回已解锁称号数量。
func (r *TitleRegistry) UnlockedCount() int { return 0 }

// Records 返回解锁记录副本。
func (r *TitleRegistry) Records() []UnlockRecord { return nil }

// Rewards 返回已经发放的奖励文本。
func (r *TitleRegistry) Rewards() []string { return nil }

// Equip 佩戴称号。
func (r *TitleRegistry) Equip(id string) error { return errNotImplemented }

// Unequip 卸下当前称号。
func (r *TitleRegistry) Unequip() error { return errNotImplemented }

// Equipped 返回当前佩戴的称号。
func (r *TitleRegistry) Equipped() (string, bool) { return "", false }

// Attack 返回当前攻击加成。
func (r *TitleRegistry) Attack() int { return 0 }

// Defense 返回当前防御加成。
func (r *TitleRegistry) Defense() int { return 0 }

// Bonus 返回当前属性加成。
func (r *TitleRegistry) Bonus() TitleBonus { return TitleBonus{} }

// Recycle 回收单个称号。
func (r *TitleRegistry) Recycle(id string) (bool, error) { return false, errNotImplemented }

// RecycleSeason 回收本赛季全部已解锁称号。
func (r *TitleRegistry) RecycleSeason() ([]string, error) { return nil, errNotImplemented }

// Stats 返回累计统计副本。
func (r *TitleRegistry) Stats() RegistryStats { return RegistryStats{} }

// Snapshot 输出一份称号台账快照。
func (r *TitleRegistry) Snapshot() TitleSnapshot { return TitleSnapshot{} }

// Restore 用快照替换称号台账状态。
func (r *TitleRegistry) Restore(snap TitleSnapshot) error { return errNotImplemented }
