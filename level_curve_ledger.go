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
	mu              sync.Mutex
	thresholds      []int
	overflowPercent int
	level           int
	remainder       int
	totalXP         int64
	overflow        int64
	events          []LevelUpEvent
	pending         []LevelUpEvent
}

// NewLevelCurve 校验阈值表与转化比例并建立台账。
func NewLevelCurve(cfg CurveConfig) (*LevelCurve, error) {
	if len(cfg.Thresholds) == 0 {
		return nil, ErrInvalidConfig
	}
	for _, threshold := range cfg.Thresholds {
		if threshold <= 0 {
			return nil, ErrInvalidConfig
		}
	}
	if cfg.OverflowPercent < 0 || cfg.OverflowPercent > 100 {
		return nil, ErrInvalidConfig
	}
	thresholds := make([]int, len(cfg.Thresholds))
	copy(thresholds, cfg.Thresholds)
	return &LevelCurve{
		thresholds:      thresholds,
		overflowPercent: cfg.OverflowPercent,
		level:           1,
	}, nil
}

// AddXP 按阈值逐级扣除并结算一次经验增加。
func (c *LevelCurve) AddXP(amount int) (AddResult, error) {
	if amount <= 0 {
		return AddResult{}, ErrInvalidInput
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	result := AddResult{Applied: amount}
	remaining := amount
	for remaining > 0 && c.level < c.maxLevel() {
		need := c.thresholds[c.level-1] - c.remainder
		if remaining < need {
			c.remainder += remaining
			remaining = 0
			break
		}
		event := LevelUpEvent{
			FromLevel: c.level,
			ToLevel:   c.level + 1,
			Consumed:  need,
		}
		c.events = append(c.events, event)
		c.pending = append(c.pending, event)
		result.Events = append(result.Events, event)
		c.level++
		c.remainder = 0
		remaining -= need
	}
	if remaining > 0 {
		gained := int64(remaining) * int64(c.overflowPercent) / 100
		c.overflow += gained
		result.OverflowGained = gained
	}
	c.totalXP += int64(amount)
	result.Level = c.level
	result.Remainder = c.remainder
	return result, nil
}

// DeductXP 从级内余量开始扣除，必要时向下降级。
func (c *LevelCurve) DeductXP(amount int) (DeductResult, error) {
	if amount <= 0 {
		return DeductResult{}, ErrInvalidInput
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	remaining := amount
	deducted := 0
	for remaining > 0 {
		if c.remainder > 0 {
			take := c.remainder
			if take > remaining {
				take = remaining
			}
			c.remainder -= take
			remaining -= take
			deducted += take
			continue
		}
		if c.level == 1 {
			break
		}
		c.level--
		c.remainder = c.thresholds[c.level-1]
	}
	return DeductResult{
		Deducted:  deducted,
		Level:     c.level,
		Remainder: c.remainder,
	}, nil
}

// Level 返回当前等级。
func (c *LevelCurve) Level() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.level
}

// Remainder 返回级内余量。
func (c *LevelCurve) Remainder() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.remainder
}

// MaxLevel 返回阈值表允许的最高等级。
func (c *LevelCurve) MaxLevel() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.maxLevel()
}

func (c *LevelCurve) maxLevel() int { return len(c.thresholds) + 1 }

// TotalXP 返回累计获得的经验。
func (c *LevelCurve) TotalXP() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.totalXP
}

// Overflow 返回已经转化的溢出资源总量。
func (c *LevelCurve) Overflow() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.overflow
}

// OverflowPercent 返回溢出转化比例。
func (c *LevelCurve) OverflowPercent() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.overflowPercent
}

// Thresholds 返回阈值表副本。
func (c *LevelCurve) Thresholds() []int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return cloneEvents(c.thresholds)
}

// SetThresholds 调整阈值表上限。
func (c *LevelCurve) SetThresholds(thresholds []int) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(thresholds) == 0 {
		return ErrInvalidConfig
	}
	for _, threshold := range thresholds {
		if threshold <= 0 {
			return ErrInvalidConfig
		}
	}
	if len(thresholds)+1 < c.level {
		return ErrInvalidConfig
	}
	if c.level <= len(thresholds) && thresholds[c.level-1] <= c.remainder {
		return ErrInvalidConfig
	}
	c.thresholds = cloneEvents(thresholds)
	return nil
}

// Progress 返回级内余量与升到下一级所需经验。
func (c *LevelCurve) Progress() (int, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.level >= c.maxLevel() {
		return 0, 0
	}
	return c.remainder, c.thresholds[c.level-1]
}

// Events 返回全部升级事件副本。
func (c *LevelCurve) Events() []LevelUpEvent {
	c.mu.Lock()
	defer c.mu.Unlock()
	return cloneEvents(c.events)
}

// PendingEvents 返回尚未取走的升级事件。
func (c *LevelCurve) PendingEvents() []LevelUpEvent {
	c.mu.Lock()
	defer c.mu.Unlock()
	return cloneEvents(c.pending)
}

// DrainEvents 取走尚未取走的升级事件。
func (c *LevelCurve) DrainEvents() []LevelUpEvent {
	c.mu.Lock()
	defer c.mu.Unlock()
	drained := cloneEvents(c.pending)
	c.pending = nil
	return drained
}

// Snapshot 输出一份等级台账快照。
func (c *LevelCurve) Snapshot() LevelSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return LevelSnapshot{
		Version: 1,
		State: LevelState{
			Level:     c.level,
			Remainder: c.remainder,
			TotalXP:   c.totalXP,
			Overflow:  c.overflow,
			Events:    cloneEvents(c.events),
			Pending:   cloneEvents(c.pending),
		},
	}
}

// Restore 用快照替换等级状态。
func (c *LevelCurve) Restore(snap LevelSnapshot) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	state := snap.State
	if snap.Version != 1 {
		return ErrInvalidSnapshot
	}
	if state.Level < 1 || state.Level > c.maxLevel() {
		return ErrInvalidSnapshot
	}
	if state.Remainder < 0 {
		return ErrInvalidSnapshot
	}
	if state.Level < c.maxLevel() {
		if state.Remainder >= c.thresholds[state.Level-1] {
			return ErrInvalidSnapshot
		}
	} else if state.Remainder != 0 {
		return ErrInvalidSnapshot
	}
	for i, event := range state.Events {
		if event.FromLevel < 1 || event.ToLevel != event.FromLevel+1 || event.Consumed <= 0 {
			return ErrInvalidSnapshot
		}
		if i > 0 && event.FromLevel != state.Events[i-1].ToLevel {
			return ErrInvalidSnapshot
		}
	}
	if len(state.Events) > 0 && state.Events[len(state.Events)-1].ToLevel > state.Level {
		return ErrInvalidSnapshot
	}
	if len(state.Pending) > len(state.Events) {
		return ErrInvalidSnapshot
	}
	tail := state.Events[len(state.Events)-len(state.Pending):]
	for i, event := range state.Pending {
		if event != tail[i] {
			return ErrInvalidSnapshot
		}
	}

	c.level = state.Level
	c.remainder = state.Remainder
	c.totalXP = state.TotalXP
	c.overflow = state.Overflow
	c.events = cloneEvents(state.Events)
	c.pending = cloneEvents(state.Pending)
	return nil
}

func cloneEvents[T any](src []T) []T {
	if len(src) == 0 {
		return nil
	}
	dst := make([]T, len(src))
	copy(dst, src)
	return dst
}
