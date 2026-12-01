package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示入参为空或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidAmount 表示发放数量不是正数。
	ErrInvalidAmount = errors.New("invalid amount")
	// ErrDuplicateFaction 表示阵营已经登记过。
	ErrDuplicateFaction = errors.New("duplicate faction")
	// ErrUnknownFaction 表示阵营没有登记。
	ErrUnknownFaction = errors.New("unknown faction")
	// ErrUnknownCharacter 表示角色没有任何声望记录。
	ErrUnknownCharacter = errors.New("unknown character")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

const (
	// TierNeutral 是中立档。
	TierNeutral = 0
	// TierFriendly 是友好档。
	TierFriendly = 1
	// TierHonored 是尊敬档。
	TierHonored = 2
	// TierRevered 是崇敬档。
	TierRevered = 3

	// FriendlyAt 是友好档的累计门槛。
	FriendlyAt int64 = 2000
	// HonoredAt 是尊敬档的累计门槛。
	HonoredAt int64 = 6000
	// ReveredAt 是崇敬档的累计门槛。
	ReveredAt int64 = 12000
)

// RepConfig 保存声望结算的静态配置。
type RepConfig struct{}

// Allocation 是一个阵营本次实际入账的声望。
type Allocation struct {
	Faction string
	Amount  int64
}

// AwardResult 是一次声望结算的结果。
type AwardResult struct {
	Character   string
	Faction     string
	MainGain    int64
	Overflow    int64
	Allocations []Allocation
	Promotions  []string
	TotalGain   int64
}

// RepStats 是累计统计。
type RepStats struct {
	Characters int
	Awards     int64
	Promotions int64
}

// RepState 是单个角色的可持久化声望状态。
type RepState struct {
	Version   int
	Standings map[string]int64
	Weekly    map[string]int64
	Tiers     map[string]int
}

// ReputationTrack 维护每个角色对各阵营的声望、周额度与档位。
type ReputationTrack struct {
	mu sync.Mutex
}

// NewReputationTrack 创建一张空的声望账本。
func NewReputationTrack(cfg RepConfig) *ReputationTrack {
	return &ReputationTrack{}
}

// RegisterFaction 登记一个阵营及其每周额度。
func (t *ReputationTrack) RegisterFaction(id string, weeklyCap int64) error {
	return errNotImplemented
}

// SetAllies 设置主阵营的盟友权重。
func (t *ReputationTrack) SetAllies(faction string, weights map[string]int) error {
	return errNotImplemented
}

// Award 给角色结算一笔主阵营声望，溢出按盟友权重分摊。
func (t *ReputationTrack) Award(charID, faction string, amount int64) (AwardResult, error) {
	return AwardResult{}, errNotImplemented
}

// Standing 返回角色在阵营的累计声望。
func (t *ReputationTrack) Standing(charID, faction string) int64 {
	return 0
}

// Tier 返回角色在阵营的档位。
func (t *ReputationTrack) Tier(charID, faction string) int {
	return TierNeutral
}

// WeeklyLeft 返回角色在阵营本周剩余的额度。
func (t *ReputationTrack) WeeklyLeft(charID, faction string) int64 {
	return 0
}

// ResetWeek 清空所有角色的本周已得，返回涉及的角色数。
func (t *ReputationTrack) ResetWeek() int {
	return 0
}

// Snapshot 导出单个角色的声望状态。
func (t *ReputationTrack) Snapshot(charID string) (RepState, error) {
	return RepState{}, errNotImplemented
}

// Restore 用快照替换单个角色的声望状态。
func (t *ReputationTrack) Restore(charID string, st RepState) error {
	return errNotImplemented
}

// Stats 返回角色、结算与晋升计数。
func (t *ReputationTrack) Stats() RepStats {
	return RepStats{}
}
