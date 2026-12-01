package task

import (
	"errors"
	"sync"
)

var (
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
//
// 所有可变读数都由 mu 保护：锁定时档位、倍率与换算结果在同一临界区内
// 一次写成，外部不会读到档位已换而上限未换的中间态。
type ScaleTable struct {
	mu sync.Mutex

	tiers         []ScaleTier
	drops         []DropEntry
	rewardQuality int

	partySize int

	locked        bool
	lockedTier    ScaleTier
	lockedParty   int
	maxHealth     int
	maxDamage     int
	currentHealth int

	stats ScaleStats
}

// NewScaleTable 校验档位表与掉落配置并建立缩放表。
func NewScaleTable(cfg EncounterConfig) (*ScaleTable, error) {
	tiers, err := validateTiers(cfg.Tiers)
	if err != nil {
		return nil, err
	}
	drops, err := validateDrops(cfg.Drops)
	if err != nil {
		return nil, err
	}
	if cfg.RewardQuality < 0 {
		return nil, ErrInvalidConfig
	}
	return &ScaleTable{
		tiers:         tiers,
		drops:         drops,
		rewardQuality: cfg.RewardQuality,
	}, nil
}

func validateTiers(in []ScaleTier) ([]ScaleTier, error) {
	if len(in) == 0 {
		return nil, ErrInvalidConfig
	}
	tiers := make([]ScaleTier, len(in))
	copy(tiers, in)
	for i, tier := range tiers {
		if tier.PartySize < 1 {
			return nil, ErrInvalidConfig
		}
		if i > 0 && tier.PartySize <= tiers[i-1].PartySize {
			return nil, ErrInvalidConfig
		}
		if tier.HealthPermille <= 0 || tier.DamagePermille <= 0 {
			return nil, ErrInvalidConfig
		}
	}
	return tiers, nil
}

func validateDrops(in []DropEntry) ([]DropEntry, error) {
	drops := make([]DropEntry, len(in))
	copy(drops, in)
	for _, drop := range drops {
		if drop.ItemID == "" {
			return nil, ErrInvalidConfig
		}
		if drop.Quantity <= 0 {
			return nil, ErrInvalidConfig
		}
		if drop.Quality < 0 {
			return nil, ErrInvalidConfig
		}
	}
	return drops, nil
}

// scaleByPermille 先做千分比整数乘法再向下取整，结果至少为 1。
func scaleByPermille(base, permille int) int {
	scaled := int(int64(base) * int64(permille) / 1000)
	if scaled < 1 {
		return 1
	}
	return scaled
}

// tierForLocked 解析人数对应的档位：取不超过 partySize 的最大档位；
// 人数小于最小档位时落到最小档。调用方必须持有 mu。
func tierForLocked(tiers []ScaleTier, partySize int) ScaleTier {
	tier := tiers[0]
	for _, candidate := range tiers {
		if candidate.PartySize <= partySize {
			tier = candidate
			continue
		}
		break
	}
	return tier
}

// TierFor 返回人数对应的档位。
func (t *ScaleTable) TierFor(partySize int) (ScaleTier, error) {
	if partySize < 1 {
		return ScaleTier{}, ErrInvalidInput
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return tierForLocked(t.tiers, partySize), nil
}

// Tiers 返回档位表副本。
func (t *ScaleTable) Tiers() []ScaleTier {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]ScaleTier, len(t.tiers))
	copy(out, t.tiers)
	return out
}

// SetPartySize 记录当前队伍人数；传入 0 或负数时返回错误且已记录人数不变。
func (t *ScaleTable) SetPartySize(partySize int) error {
	if partySize <= 0 {
		return ErrInvalidInput
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.partySize = partySize
	return nil
}

// PartySize 返回当前队伍人数。
func (t *ScaleTable) PartySize() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.partySize
}

// Lock 在副本开启的瞬间锁定档位并换算怪物属性。重复锁定一律拒绝，
// 且不会改动任何已有读数。
func (t *ScaleTable) Lock(partySize, baseHealth, baseDamage int) (LockedProfile, error) {
	if partySize < 1 || baseHealth < 1 || baseDamage < 1 {
		return LockedProfile{}, ErrInvalidInput
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	if t.locked {
		return LockedProfile{}, ErrAlreadyLocked
	}

	tier := tierForLocked(t.tiers, partySize)
	maxHealth := scaleByPermille(baseHealth, tier.HealthPermille)
	maxDamage := scaleByPermille(baseDamage, tier.DamagePermille)

	t.locked = true
	t.lockedTier = tier
	t.lockedParty = partySize
	t.maxHealth = maxHealth
	t.maxDamage = maxDamage
	t.currentHealth = maxHealth
	t.stats.Locks++

	return LockedProfile{
		PartySize:      partySize,
		HealthPermille: tier.HealthPermille,
		DamagePermille: tier.DamagePermille,
		MaxHealth:      maxHealth,
		MaxDamage:      maxDamage,
	}, nil
}

// Unlock 清除锁定状态与锁定读数；累计统计保留。
func (t *ScaleTable) Unlock() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.locked {
		return ErrNotLocked
	}
	t.locked = false
	t.lockedTier = ScaleTier{}
	t.lockedParty = 0
	t.maxHealth = 0
	t.maxDamage = 0
	t.currentHealth = 0
	return nil
}

// Locked 返回是否已经锁定。
func (t *ScaleTable) Locked() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.locked
}

// LockedTier 返回锁定下来的档位。
func (t *ScaleTable) LockedTier() (ScaleTier, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.locked {
		return ScaleTier{}, false
	}
	return t.lockedTier, true
}

// LockedPartySize 返回锁定时的队伍人数。
func (t *ScaleTable) LockedPartySize() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lockedParty
}

// MaxHealth 返回锁定后的怪物生命上限。
func (t *ScaleTable) MaxHealth() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.maxHealth
}

// MaxDamage 返回锁定后的怪物伤害。
func (t *ScaleTable) MaxDamage() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.maxDamage
}

// CurrentHealth 返回怪物当前生命。
func (t *ScaleTable) CurrentHealth() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.currentHealth
}

// Hit 扣减当前生命，伤害超过剩余生命时只扣到 0 并返回剩余生命。
func (t *ScaleTable) Hit(amount int) (int, error) {
	if amount <= 0 {
		return 0, ErrInvalidInput
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.locked {
		return 0, ErrNotLocked
	}

	applied := amount
	if applied > t.currentHealth {
		applied = t.currentHealth
	}
	t.currentHealth -= applied
	t.stats.Hits++
	t.stats.DamageDealt += applied
	return t.currentHealth, nil
}

// ScaleHealth 用锁定档位换算任意基础生命。
func (t *ScaleTable) ScaleHealth(base int) (int, error) {
	if base < 1 {
		return 0, ErrInvalidInput
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.locked {
		return 0, ErrNotLocked
	}
	return scaleByPermille(base, t.lockedTier.HealthPermille), nil
}

// ScaleDamage 用锁定档位换算任意基础伤害。
func (t *ScaleTable) ScaleDamage(base int) (int, error) {
	if base < 1 {
		return 0, ErrInvalidInput
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.locked {
		return 0, ErrNotLocked
	}
	return scaleByPermille(base, t.lockedTier.DamagePermille), nil
}

// Drops 返回掉落配置副本；掉落条目、数量与品质均按配置原样返回。
func (t *ScaleTable) Drops() []DropEntry {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]DropEntry, len(t.drops))
	copy(out, t.drops)
	return out
}

// RewardQuality 返回配置中的奖励品质，不随人数档位变化。
func (t *ScaleTable) RewardQuality() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.rewardQuality
}

// Stats 返回累计统计副本。
func (t *ScaleTable) Stats() ScaleStats {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.stats
}

// Snapshot 输出 Version 固定为 1 的缩放表快照。
func (t *ScaleTable) Snapshot() ScaleSnapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	return ScaleSnapshot{
		Version:         1,
		Locked:          t.locked,
		PartySize:       t.partySize,
		LockedPartySize: t.lockedParty,
		HealthPermille:  t.lockedTier.HealthPermille,
		DamagePermille:  t.lockedTier.DamagePermille,
		MaxHealth:       t.maxHealth,
		MaxDamage:       t.maxDamage,
		CurrentHealth:   t.currentHealth,
		Stats:           t.stats,
	}
}

// Restore 校验快照并用其替换状态；任何一项不合法都返回 ErrInvalidSnapshot
// 且不改动当前状态。
func (t *ScaleTable) Restore(snap ScaleSnapshot) error {
	if snap.Version != 1 {
		return ErrInvalidSnapshot
	}
	if snap.PartySize < 0 || snap.LockedPartySize < 0 ||
		snap.HealthPermille < 0 || snap.DamagePermille < 0 ||
		snap.MaxHealth < 0 || snap.MaxDamage < 0 || snap.CurrentHealth < 0 ||
		snap.Stats.Locks < 0 || snap.Stats.Hits < 0 || snap.Stats.DamageDealt < 0 {
		return ErrInvalidSnapshot
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	var restoredTier ScaleTier
	if snap.Locked {
		tier := tierForLocked(t.tiers, snap.LockedPartySize)
		if tier.HealthPermille != snap.HealthPermille || tier.DamagePermille != snap.DamagePermille {
			return ErrInvalidSnapshot
		}
		if snap.MaxHealth < 1 || snap.MaxDamage < 1 || snap.CurrentHealth > snap.MaxHealth {
			return ErrInvalidSnapshot
		}
		restoredTier = tier
	} else if snap.LockedPartySize != 0 || snap.HealthPermille != 0 || snap.DamagePermille != 0 ||
		snap.MaxHealth != 0 || snap.MaxDamage != 0 || snap.CurrentHealth != 0 {
		return ErrInvalidSnapshot
	}

	t.partySize = snap.PartySize
	t.locked = snap.Locked
	t.lockedTier = restoredTier
	t.lockedParty = snap.LockedPartySize
	t.maxHealth = snap.MaxHealth
	t.maxDamage = snap.MaxDamage
	t.currentHealth = snap.CurrentHealth
	t.stats = snap.Stats
	return nil
}
