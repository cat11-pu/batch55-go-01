package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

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
	mu  sync.Mutex
	cfg CardConfig
}

// NewCardLedger 校验配置并建立权益卡台账。
func NewCardLedger(cfg CardConfig) (*CardLedger, error) {
	return nil, errNotImplemented
}

// Purchase 购买并叠加 count 张权益卡。
func (l *CardLedger) Purchase(now int64, count int) (PurchaseResult, error) {
	return PurchaseResult{}, errNotImplemented
}

// Claim 领取 day 这个日切点的每日权益。
func (l *CardLedger) Claim(day int64) (ClaimResult, error) {
	return ClaimResult{}, errNotImplemented
}

// Claimed 报告 day 这个日切点是否已经领取。
func (l *CardLedger) Claimed(day int64) bool {
	return false
}

// AdvanceDay 把服务器日切点推进到 day。
func (l *CardLedger) AdvanceDay(day int64) error {
	return errNotImplemented
}

// CurrentDay 返回台账当前日切点。
func (l *CardLedger) CurrentDay() int64 {
	return 0
}

// RemainingDays 返回当前日切点起还剩多少个有效日切点。
func (l *CardLedger) RemainingDays() int {
	return 0
}

// Active 报告当前日切点是否仍在有效期内。
func (l *CardLedger) Active() bool {
	return false
}

// Backfill 在过期后补领最近若干日切点的权益。
func (l *CardLedger) Backfill(now int64) (BackfillResult, error) {
	return BackfillResult{}, errNotImplemented
}

// Cards 返回当前叠加的卡数。
func (l *CardLedger) Cards() int {
	return 0
}

// RewardTotal 返回累计已发放的奖励数量。
func (l *CardLedger) RewardTotal() int64 {
	return 0
}

// Snapshot 导出一份台账快照。
func (l *CardLedger) Snapshot() CardSnapshot {
	return CardSnapshot{}
}

// Restore 从快照恢复台账。
func (l *CardLedger) Restore(snap CardSnapshot) error {
	return errNotImplemented
}

// Stats 返回台账汇总指标。
func (l *CardLedger) Stats() CardStats {
	return CardStats{}
}
