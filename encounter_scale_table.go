package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidConfig 表示人数档位表或掉落配置不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidInput 表示人数或基础属性不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrAlreadyLocked 表示副本已经锁定过人数档位。
	ErrAlreadyLocked = errors.New("already locked")
	// ErrNotLocked 表示副本还没有锁定人数档位。
	ErrNotLocked = errors.New("not locked")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// ScaleTier 是一个人数档位及其生命、伤害倍率（千分比）。
type ScaleTier struct {
	PartySize      int
	HealthPermille int
	DamagePermille int
}

// DropEntry 是一条掉落配置。
type DropEntry struct {
	ItemID   string
	Quantity int
	Quality  int
}

// EncounterConfig 是弹性副本的静态配置。
type EncounterConfig struct {
	Tiers         []ScaleTier
	Drops         []DropEntry
	RewardQuality int
}

// LockedProfile 是副本开启瞬间锁定下来的档位与属性。
type LockedProfile struct {
	PartySize      int
	HealthPermille int
	DamagePermille int
	MaxHealth      int
	MaxDamage      int
}

// ScaleStats 是累计统计。
type ScaleStats struct {
	Locks       int
	Hits        int
	DamageDealt int
}

// ScaleSnapshot 是一份缩放表快照。
type ScaleSnapshot struct {
	Version         int
	Locked          bool
	PartySize       int
	LockedPartySize int
	HealthPermille  int
	DamagePermille  int
	MaxHealth       int
	MaxDamage       int
	CurrentHealth   int
	Stats           ScaleStats
}

// ScaleTable 按人数档位缩放怪物生命与伤害。
type ScaleTable struct {
	mu sync.Mutex
}

// NewScaleTable 校验档位表与掉落配置并建立缩放表。
func NewScaleTable(cfg EncounterConfig) (*ScaleTable, error) {
	return nil, errNotImplemented
}

// TierFor 返回人数对应的档位。
func (t *ScaleTable) TierFor(partySize int) (ScaleTier, error) { return ScaleTier{}, errNotImplemented }

// Tiers 返回档位表副本。
func (t *ScaleTable) Tiers() []ScaleTier { return nil }

// SetPartySize 记录当前队伍人数。
func (t *ScaleTable) SetPartySize(partySize int) error { return errNotImplemented }

// PartySize 返回当前队伍人数。
func (t *ScaleTable) PartySize() int { return 0 }

// Lock 在副本开启瞬间锁定人数档位并换算怪物属性。
func (t *ScaleTable) Lock(partySize, baseHealth, baseDamage int) (LockedProfile, error) {
	return LockedProfile{}, errNotImplemented
}

// Unlock 解除锁定。
func (t *ScaleTable) Unlock() error { return errNotImplemented }

// Locked 返回是否已经锁定。
func (t *ScaleTable) Locked() bool { return false }

// LockedTier 返回锁定下来的档位。
func (t *ScaleTable) LockedTier() (ScaleTier, bool) { return ScaleTier{}, false }

// LockedPartySize 返回锁定时的队伍人数。
func (t *ScaleTable) LockedPartySize() int { return 0 }

// MaxHealth 返回锁定后的怪物生命上限。
func (t *ScaleTable) MaxHealth() int { return 0 }

// MaxDamage 返回锁定后的怪物伤害。
func (t *ScaleTable) MaxDamage() int { return 0 }

// CurrentHealth 返回怪物当前生命。
func (t *ScaleTable) CurrentHealth() int { return 0 }

// Hit 对怪物造成伤害并返回剩余生命。
func (t *ScaleTable) Hit(amount int) (int, error) { return 0, errNotImplemented }

// ScaleHealth 按锁定档位换算生命。
func (t *ScaleTable) ScaleHealth(base int) (int, error) { return 0, errNotImplemented }

// ScaleDamage 按锁定档位换算伤害。
func (t *ScaleTable) ScaleDamage(base int) (int, error) { return 0, errNotImplemented }

// Drops 返回掉落配置副本。
func (t *ScaleTable) Drops() []DropEntry { return nil }

// RewardQuality 返回奖励品质。
func (t *ScaleTable) RewardQuality() int { return 0 }

// Stats 返回累计统计副本。
func (t *ScaleTable) Stats() ScaleStats { return ScaleStats{} }

// Snapshot 输出一份缩放表快照。
func (t *ScaleTable) Snapshot() ScaleSnapshot { return ScaleSnapshot{} }

// Restore 用快照替换缩放表状态。
func (t *ScaleTable) Restore(snap ScaleSnapshot) error { return errNotImplemented }
