package task

import (
	"errors"
	"sync"
)

var (
	// ErrInvalidInput 表示军功参数或军衔表不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrNoReward 表示该军衔没有待领取的晋升奖励。
	ErrNoReward = errors.New("no reward")
	// ErrAlreadyClaimed 表示该军衔的晋升奖励已经领取过。
	ErrAlreadyClaimed = errors.New("already claimed")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// snapshotVersion 是快照格式的固定版本号。
const snapshotVersion = 1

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
	if cfg.WeeklyCap <= 0 {
		return nil, ErrInvalidInput
	}
	if len(cfg.Ranks) == 0 {
		return nil, ErrInvalidInput
	}
	if cfg.Ranks[0].Threshold != 0 {
		return nil, ErrInvalidInput
	}
	seenNames := make(map[string]struct{}, len(cfg.Ranks))
	seenRewards := make(map[string]struct{}, len(cfg.Ranks))
	for i, tier := range cfg.Ranks {
		if tier.Name == "" || tier.Reward == "" {
			return nil, ErrInvalidInput
		}
		if _, ok := seenNames[tier.Name]; ok {
			return nil, ErrInvalidInput
		}
		seenNames[tier.Name] = struct{}{}
		if _, ok := seenRewards[tier.Reward]; ok {
			return nil, ErrInvalidInput
		}
		seenRewards[tier.Reward] = struct{}{}
		if i > 0 && tier.Threshold <= cfg.Ranks[i-1].Threshold {
			return nil, ErrInvalidInput
		}
	}
	ranks := make([]RankTier, len(cfg.Ranks))
	copy(ranks, cfg.Ranks)
	return &InsigniaLedger{
		cfg: InsigniaConfig{WeeklyCap: cfg.WeeklyCap, Ranks: ranks},
	}, nil
}

// Award 增加军功。计入、丢弃、晋升与发奖在同一次加锁内完成。
func (l *InsigniaLedger) Award(points int) (AwardResult, error) {
	if points <= 0 {
		return AwardResult{}, ErrInvalidInput
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	remaining := l.cfg.WeeklyCap - l.weekly
	applied := points
	if applied > remaining {
		applied = remaining
	}
	result := AwardResult{
		Applied:   applied,
		Discarded: points - applied,
	}
	if applied == 0 {
		return result, nil
	}

	l.honor += applied
	l.weekly += applied

	for l.rankIndex+1 < len(l.cfg.Ranks) && l.honor >= l.cfg.Ranks[l.rankIndex+1].Threshold {
		l.rankIndex++
		tier := l.cfg.Ranks[l.rankIndex]
		l.promotions = append(l.promotions, Promotion{Rank: tier.Name, Reward: tier.Reward})
		result.Promotions = append(result.Promotions, tier.Name)
		result.Rewards = append(result.Rewards, tier.Reward)
	}
	return result, nil
}

// Honor 返回军功总量。
func (l *InsigniaLedger) Honor() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.honor
}

// Rank 返回当前军衔名。
func (l *InsigniaLedger) Rank() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cfg.Ranks[l.rankIndex].Name
}

// WeeklyGained 返回本周已经获得的军功。
func (l *InsigniaLedger) WeeklyGained() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.weekly
}

// WeeklyRemaining 返回本周还能获得的军功余量。
func (l *InsigniaLedger) WeeklyRemaining() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	remaining := l.cfg.WeeklyCap - l.weekly
	if remaining < 0 {
		return 0
	}
	return remaining
}

// ClaimReward 领取某个军衔的一次性晋升奖励。
func (l *InsigniaLedger) ClaimReward(rank string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := range l.promotions {
		if l.promotions[i].Rank == rank {
			if l.promotions[i].Claimed {
				return "", ErrAlreadyClaimed
			}
			l.promotions[i].Claimed = true
			return l.promotions[i].Reward, nil
		}
	}
	return "", ErrNoReward
}

// PendingRewards 返回还没有领取的晋升奖励对应的军衔名。
func (l *InsigniaLedger) PendingRewards() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var pending []string
	for _, p := range l.promotions {
		if !p.Claimed {
			pending = append(pending, p.Rank)
		}
	}
	return pending
}

// Promotions 返回晋升记录副本。
func (l *InsigniaLedger) Promotions() []Promotion {
	l.mu.Lock()
	defer l.mu.Unlock()
	promotions := make([]Promotion, len(l.promotions))
	copy(promotions, l.promotions)
	return promotions
}

// ResetWeek 清空本周计数，军功总量、军衔与晋升记录保持不变。
func (l *InsigniaLedger) ResetWeek() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.weekly = 0
	return nil
}

// RankTable 返回军衔表副本。
func (l *InsigniaLedger) RankTable() []RankTier {
	l.mu.Lock()
	defer l.mu.Unlock()
	ranks := make([]RankTier, len(l.cfg.Ranks))
	copy(ranks, l.cfg.Ranks)
	return ranks
}

// Snapshot 输出一份军衔台账快照。
func (l *InsigniaLedger) Snapshot() InsigniaSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()
	promotions := make([]Promotion, len(l.promotions))
	copy(promotions, l.promotions)
	return InsigniaSnapshot{
		Version: snapshotVersion,
		State: InsigniaState{
			Honor:        l.honor,
			RankIndex:    l.rankIndex,
			WeeklyGained: l.weekly,
			Promotions:   promotions,
		},
	}
}

// Restore 用快照替换台账状态，校验失败时旧状态保持不变。
func (l *InsigniaLedger) Restore(snap InsigniaSnapshot) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if snap.Version != snapshotVersion {
		return ErrInvalidSnapshot
	}
	state := snap.State
	if state.Honor < 0 {
		return ErrInvalidSnapshot
	}
	if state.RankIndex < 0 || state.RankIndex >= len(l.cfg.Ranks) {
		return ErrInvalidSnapshot
	}
	if state.WeeklyGained < 0 || state.WeeklyGained > l.cfg.WeeklyCap {
		return ErrInvalidSnapshot
	}
	if state.Honor < l.cfg.Ranks[state.RankIndex].Threshold {
		return ErrInvalidSnapshot
	}
	if state.RankIndex+1 < len(l.cfg.Ranks) && state.Honor >= l.cfg.Ranks[state.RankIndex+1].Threshold {
		return ErrInvalidSnapshot
	}
	seenRanks := make(map[string]struct{}, len(state.Promotions))
	for _, p := range state.Promotions {
		if _, ok := seenRanks[p.Rank]; ok {
			return ErrInvalidSnapshot
		}
		seenRanks[p.Rank] = struct{}{}
	}

	promotions := make([]Promotion, len(state.Promotions))
	copy(promotions, state.Promotions)
	l.honor = state.Honor
	l.rankIndex = state.RankIndex
	l.weekly = state.WeeklyGained
	l.promotions = promotions
	return nil
}
