package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示军功参数或军衔表不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrNoReward 表示该军衔没有待领取的晋升奖励。
	ErrNoReward = errors.New("no reward")
	// ErrAlreadyClaimed 表示该军衔的晋升奖励已经领取过。
	ErrAlreadyClaimed = errors.New("already claimed")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// RankTier 是一级军衔的阈值与一次性奖励。
type RankTier struct {
	Name      string
	Threshold int
	Reward    string
}

// InsigniaConfig 是军衔台账的静态配置。
type InsigniaConfig struct {
	WeeklyCap int
	Ranks     []RankTier
}

// AwardResult 描述一次军功增加的结算结果。
type AwardResult struct {
	Applied    int
	Discarded  int
	Promotions []string
	Rewards    []string
}

// Promotion 是一条晋升记录。
type Promotion struct {
	Rank    string
	Reward  string
	Claimed bool
}

// InsigniaState 是快照里的军衔状态。
type InsigniaState struct {
	Honor        int
	RankIndex    int
	WeeklyGained int
	Promotions   []Promotion
}

// InsigniaSnapshot 是一份军衔台账快照。
type InsigniaSnapshot struct {
	Version int
	State   InsigniaState
}

// InsigniaLedger 维护军功总量、当前军衔、本周计数与晋升记录。
type InsigniaLedger struct {
	mu         sync.Mutex
	cfg        InsigniaConfig
	honor      int
	rankIndex  int
	weekly     int
	promotions []Promotion
}

// NewInsigniaLedger 校验军衔表并建立台账。
func NewInsigniaLedger(cfg InsigniaConfig) (*InsigniaLedger, error) {
	return nil, errNotImplemented
}

// Award 增加军功。
func (l *InsigniaLedger) Award(points int) (AwardResult, error) {
	return AwardResult{}, errNotImplemented
}

// Honor 返回军功总量。
func (l *InsigniaLedger) Honor() int {
	return 0
}

// Rank 返回当前军衔名。
func (l *InsigniaLedger) Rank() string {
	return ""
}

// WeeklyGained 返回本周已经获得的军功。
func (l *InsigniaLedger) WeeklyGained() int {
	return 0
}

// WeeklyRemaining 返回本周还能获得的军功余量。
func (l *InsigniaLedger) WeeklyRemaining() int {
	return 0
}

// ClaimReward 领取某个军衔的一次性晋升奖励。
func (l *InsigniaLedger) ClaimReward(rank string) (string, error) {
	return "", errNotImplemented
}

// PendingRewards 返回还没有领取的晋升奖励对应的军衔名。
func (l *InsigniaLedger) PendingRewards() []string {
	return nil
}

// Promotions 返回晋升记录副本。
func (l *InsigniaLedger) Promotions() []Promotion {
	return nil
}

// ResetWeek 清空本周计数。
func (l *InsigniaLedger) ResetWeek() error {
	return errNotImplemented
}

// RankTable 返回军衔表副本。
func (l *InsigniaLedger) RankTable() []RankTier {
	return nil
}

// Snapshot 输出一份军衔台账快照。
func (l *InsigniaLedger) Snapshot() InsigniaSnapshot {
	return InsigniaSnapshot{}
}

// Restore 用快照替换台账状态。
func (l *InsigniaLedger) Restore(snap InsigniaSnapshot) error {
	return errNotImplemented
}
