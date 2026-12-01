package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidConfig 表示阈值表或转化比例不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidInput 表示经验增减数量不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// CurveConfig 是等级曲线的静态配置。
type CurveConfig struct {
	Thresholds      []int
	OverflowPercent int
}

// LevelUpEvent 是一条升级事件。
type LevelUpEvent struct {
	FromLevel int
	ToLevel   int
	Consumed  int
}

// AddResult 是一次加经验的结算结果。
type AddResult struct {
	Applied        int
	Level          int
	Remainder      int
	OverflowGained int64
	Events         []LevelUpEvent
}

// DeductResult 是一次扣经验的结算结果。
type DeductResult struct {
	Deducted  int
	Level     int
	Remainder int
}

// LevelState 是快照里的等级状态。
type LevelState struct {
	Level     int
	Remainder int
	TotalXP   int64
	Overflow  int64
	Events    []LevelUpEvent
	Pending   []LevelUpEvent
}

// LevelSnapshot 是一份等级台账快照。
type LevelSnapshot struct {
	Version int
	State   LevelState
}

// LevelCurve 维护阈值表、当前等级与级内余量。
type LevelCurve struct {
	mu sync.Mutex
}

// NewLevelCurve 校验阈值表与转化比例并建立台账。
func NewLevelCurve(cfg CurveConfig) (*LevelCurve, error) {
	return nil, errNotImplemented
}

// AddXP 按阈值逐级扣除并结算一次经验增加。
func (c *LevelCurve) AddXP(amount int) (AddResult, error) {
	return AddResult{}, errNotImplemented
}

// DeductXP 从级内余量开始扣除，必要时向下降级。
func (c *LevelCurve) DeductXP(amount int) (DeductResult, error) {
	return DeductResult{}, errNotImplemented
}

// Level 返回当前等级。
func (c *LevelCurve) Level() int { return 0 }

// Remainder 返回级内余量。
func (c *LevelCurve) Remainder() int { return 0 }

// MaxLevel 返回阈值表允许的最高等级。
func (c *LevelCurve) MaxLevel() int { return 0 }

// TotalXP 返回累计获得的经验。
func (c *LevelCurve) TotalXP() int64 { return 0 }

// Overflow 返回已经转化的溢出资源总量。
func (c *LevelCurve) Overflow() int64 { return 0 }

// OverflowPercent 返回溢出转化比例。
func (c *LevelCurve) OverflowPercent() int { return 0 }

// Thresholds 返回阈值表副本。
func (c *LevelCurve) Thresholds() []int { return nil }

// SetThresholds 调整阈值表上限。
func (c *LevelCurve) SetThresholds(thresholds []int) error { return errNotImplemented }

// Progress 返回级内余量与升到下一级所需经验。
func (c *LevelCurve) Progress() (int, int) { return 0, 0 }

// Events 返回全部升级事件副本。
func (c *LevelCurve) Events() []LevelUpEvent { return nil }

// PendingEvents 返回尚未取走的升级事件。
func (c *LevelCurve) PendingEvents() []LevelUpEvent { return nil }

// DrainEvents 取走尚未取走的升级事件。
func (c *LevelCurve) DrainEvents() []LevelUpEvent { return nil }

// Snapshot 输出一份等级台账快照。
func (c *LevelCurve) Snapshot() LevelSnapshot { return LevelSnapshot{} }

// Restore 用快照替换等级状态。
func (c *LevelCurve) Restore(snap LevelSnapshot) error { return errNotImplemented }
