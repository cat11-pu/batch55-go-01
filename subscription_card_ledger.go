package task

import (
	"errors"
	"math"
	"sort"
	"sync"
)

var (
	// ErrInvalidConfig 表示权益卡配置不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidInput 表示调用参数为空或为负。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDayRollback 表示日切点被回拨。
	ErrDayRollback = errors.New("day rollback")
	// ErrNotActive 表示当前日切点不在权益卡有效期内。
	ErrNotActive = errors.New("card not active")
	// ErrWrongDay 表示领取日与台账当前日切点不一致。
	ErrWrongDay = errors.New("wrong day")
	// ErrNotExpired 表示权益卡尚未过期，不能补领。
	ErrNotExpired = errors.New("card not expired")
	// ErrCardLimit 表示叠加后的卡数超过上限。
	ErrCardLimit = errors.New("card limit reached")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// CardConfig 是权益卡台账的静态配置。
type CardConfig struct {
	CardDays     int
	DailyReward  int64
	BackfillDays int
	MaxCards     int
}

// PurchaseResult 描述一次购买叠加的结果。
type PurchaseResult struct {
	ExpiresAt    int64
	Cards        int
	ExtendedDays int
}

// ClaimResult 描述一次每日权益领取的结果。
type ClaimResult struct {
	Day         int64
	Amount      int64
	Duplicate   bool
	RewardTotal int64
}

// BackfillResult 描述一次过期补领的结果。
type BackfillResult struct {
	Days      []int64
	Amount    int64
	Forfeited int
}

// CardState 是快照里的权益卡状态。
type CardState struct {
	StartDay    int64
	ExpiresAt   int64
	CurrentDay  int64
	Cards       int
	Purchased   int
	RewardTotal int64
	ClaimedDays []int64
}

// CardSnapshot 是一份权益卡台账快照。
type CardSnapshot struct {
	Version int
	State   CardState
}

// CardStats 是台账的汇总指标。
type CardStats struct {
	Cards         int
	ClaimedDays   int
	RewardTotal   int64
	RemainingDays int
	Expired       bool
}

// CardLedger 维护权益卡的到期日、每日领取记录与补领窗口。
type CardLedger struct {
	mu sync.Mutex

	cfg         CardConfig
	startDay    int64
	expiresAt   int64
	currentDay  int64
	cards       int
	purchased   int
	rewardTotal int64
	claimed     map[int64]struct{}
}

// NewCardLedger 校验配置并建立权益卡台账。
func NewCardLedger(cfg CardConfig) (*CardLedger, error) {
	if cfg.CardDays <= 0 || cfg.DailyReward <= 0 || cfg.BackfillDays <= 0 || cfg.MaxCards <= 0 {
		return nil, ErrInvalidConfig
	}
	return &CardLedger{
		cfg:     cfg,
		claimed: make(map[int64]struct{}),
	}, nil
}

// Purchase 购买并叠加 count 张权益卡。
func (l *CardLedger) Purchase(now int64, count int) (PurchaseResult, error) {
	if now < 0 || count <= 0 {
		return PurchaseResult{}, ErrInvalidInput
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	extended, ok := multiplyCardDays(l.cfg.CardDays, count)
	if !ok {
		return PurchaseResult{}, ErrInvalidInput
	}

	purchased, ok := addInt64(int64(l.purchased), int64(count))
	if !ok {
		return PurchaseResult{}, ErrInvalidInput
	}

	if l.cards > 0 && now <= l.expiresAt {
		if l.cards > l.cfg.MaxCards || count > l.cfg.MaxCards-l.cards {
			return PurchaseResult{}, ErrCardLimit
		}
		expiresAt, ok := addInt64(l.expiresAt, extended)
		if !ok {
			return PurchaseResult{}, ErrInvalidInput
		}

		l.expiresAt = expiresAt
		l.cards += count
		l.purchased = int(purchased)
		return PurchaseResult{
			ExpiresAt:    l.expiresAt,
			Cards:        l.cards,
			ExtendedDays: int(extended),
		}, nil
	}

	if count > l.cfg.MaxCards {
		return PurchaseResult{}, ErrCardLimit
	}
	expiresAt, ok := addInt64(now, extended)
	if !ok {
		return PurchaseResult{}, ErrInvalidInput
	}

	if l.purchased == 0 {
		l.startDay = now
	}
	l.cards = count
	l.purchased = int(purchased)
	l.expiresAt = expiresAt
	if now > l.currentDay {
		l.currentDay = now
	}

	return PurchaseResult{
		ExpiresAt:    l.expiresAt,
		Cards:        l.cards,
		ExtendedDays: int(extended),
	}, nil
}

// Claim 领取 day 这个日切点的每日权益。
func (l *CardLedger) Claim(day int64) (ClaimResult, error) {
	if day < 0 {
		return ClaimResult{}, ErrInvalidInput
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if day != l.currentDay {
		return ClaimResult{}, ErrWrongDay
	}
	if !l.activeLocked() {
		return ClaimResult{}, ErrNotActive
	}
	if _, exists := l.claimed[day]; exists {
		return ClaimResult{
			Day:         day,
			Duplicate:   true,
			RewardTotal: l.rewardTotal,
		}, nil
	}

	rewardTotal, ok := addInt64(l.rewardTotal, l.cfg.DailyReward)
	if !ok {
		return ClaimResult{}, ErrInvalidInput
	}
	l.claimed[day] = struct{}{}
	l.rewardTotal = rewardTotal

	return ClaimResult{
		Day:         day,
		Amount:      l.cfg.DailyReward,
		RewardTotal: l.rewardTotal,
	}, nil
}

// Claimed 报告 day 这个日切点是否已经领取。
func (l *CardLedger) Claimed(day int64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, exists := l.claimed[day]
	return exists
}

// AdvanceDay 把服务器日切点推进到 day。
func (l *CardLedger) AdvanceDay(day int64) error {
	if day < 0 {
		return ErrInvalidInput
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if day < l.currentDay {
		return ErrDayRollback
	}
	l.currentDay = day
	return nil
}

// CurrentDay 返回台账当前日切点。
func (l *CardLedger) CurrentDay() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.currentDay
}

// RemainingDays 返回当前日切点起还剩多少个有效日切点。
func (l *CardLedger) RemainingDays() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.remainingDaysLocked()
}

// Active 报告当前日切点是否仍在有效期内。
func (l *CardLedger) Active() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.activeLocked()
}

// Backfill 在过期后补领最近若干日切点的权益。
func (l *CardLedger) Backfill(now int64) (BackfillResult, error) {
	if now < 0 {
		return BackfillResult{}, ErrInvalidInput
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if l.cards == 0 || now <= l.expiresAt {
		return BackfillResult{}, ErrNotExpired
	}

	windowStart := l.expiresAt - int64(l.cfg.BackfillDays) + 1
	if windowStart < l.startDay {
		windowStart = l.startDay
	}

	forfeited := 0
	for day := l.startDay; day < windowStart; day++ {
		if _, claimed := l.claimed[day]; !claimed {
			forfeited++
		}
	}

	days := make([]int64, 0, l.cfg.BackfillDays)
	for day := windowStart; day <= l.expiresAt; day++ {
		if _, claimed := l.claimed[day]; !claimed {
			days = append(days, day)
		}
	}

	newClaims, ok := multiplyInt64(int64(len(days)), l.cfg.DailyReward)
	if !ok {
		return BackfillResult{}, ErrInvalidInput
	}
	rewardTotal, ok := addInt64(l.rewardTotal, newClaims)
	if !ok {
		return BackfillResult{}, ErrInvalidInput
	}

	for _, day := range days {
		l.claimed[day] = struct{}{}
	}
	l.rewardTotal = rewardTotal

	return BackfillResult{
		Days:      days,
		Amount:    newClaims,
		Forfeited: forfeited,
	}, nil
}

// Cards 返回当前叠加的卡数。
func (l *CardLedger) Cards() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cards
}

// RewardTotal 返回累计已发放的奖励数量。
func (l *CardLedger) RewardTotal() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.rewardTotal
}

// Snapshot 导出一份台账快照。
func (l *CardLedger) Snapshot() CardSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()

	claimedDays := make([]int64, 0, len(l.claimed))
	for day := range l.claimed {
		claimedDays = append(claimedDays, day)
	}
	sort.Slice(claimedDays, func(i, j int) bool {
		return claimedDays[i] < claimedDays[j]
	})

	return CardSnapshot{
		Version: 1,
		State: CardState{
			StartDay:    l.startDay,
			ExpiresAt:   l.expiresAt,
			CurrentDay:  l.currentDay,
			Cards:       l.cards,
			Purchased:   l.purchased,
			RewardTotal: l.rewardTotal,
			ClaimedDays: claimedDays,
		},
	}
}

// Restore 从快照恢复台账。
func (l *CardLedger) Restore(snap CardSnapshot) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if snap.Version != 1 {
		return ErrInvalidSnapshot
	}
	state := snap.State
	if state.Cards <= 0 || state.Cards > l.cfg.MaxCards ||
		state.Purchased < state.Cards || state.Purchased <= 0 ||
		state.StartDay < 0 || state.ExpiresAt < state.StartDay ||
		state.CurrentDay < state.StartDay || state.RewardTotal < 0 {
		return ErrInvalidSnapshot
	}

	claimed := make(map[int64]struct{}, len(state.ClaimedDays))
	for _, day := range state.ClaimedDays {
		if day < state.StartDay || day > state.ExpiresAt {
			return ErrInvalidSnapshot
		}
		if _, duplicate := claimed[day]; duplicate {
			return ErrInvalidSnapshot
		}
		claimed[day] = struct{}{}
	}

	expectedReward, ok := multiplyInt64(int64(len(claimed)), l.cfg.DailyReward)
	if !ok || expectedReward != state.RewardTotal {
		return ErrInvalidSnapshot
	}

	l.startDay = state.StartDay
	l.expiresAt = state.ExpiresAt
	l.currentDay = state.CurrentDay
	l.cards = state.Cards
	l.purchased = state.Purchased
	l.rewardTotal = state.RewardTotal
	l.claimed = claimed
	return nil
}

// Stats 返回台账汇总指标。
func (l *CardLedger) Stats() CardStats {
	l.mu.Lock()
	defer l.mu.Unlock()
	return CardStats{
		Cards:         l.cards,
		ClaimedDays:   len(l.claimed),
		RewardTotal:   l.rewardTotal,
		RemainingDays: l.remainingDaysLocked(),
		Expired:       l.cards > 0 && l.currentDay > l.expiresAt,
	}
}

func (l *CardLedger) activeLocked() bool {
	return l.cards > 0 &&
		l.currentDay >= l.startDay &&
		l.currentDay <= l.expiresAt
}

func (l *CardLedger) remainingDaysLocked() int {
	if !l.activeLocked() {
		return 0
	}
	remaining := l.expiresAt - l.currentDay + 1
	if remaining > int64(math.MaxInt) {
		return math.MaxInt
	}
	return int(remaining)
}

func multiplyCardDays(days, count int) (int64, bool) {
	return multiplyInt64(int64(days), int64(count))
}

func multiplyInt64(a, b int64) (int64, bool) {
	if a < 0 || b < 0 {
		return 0, false
	}
	if a == 0 || b == 0 {
		return 0, true
	}
	if a > math.MaxInt64/b {
		return 0, false
	}
	return a * b, true
}

func addInt64(a, b int64) (int64, bool) {
	if b > 0 && a > math.MaxInt64-b {
		return 0, false
	}
	if b < 0 && a < math.MinInt64-b {
		return 0, false
	}
	return a + b, true
}
