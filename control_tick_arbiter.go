package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidConfig 表示递减链参数不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidEvent 表示控制事件字段不合法。
	ErrInvalidEvent = errors.New("invalid event")
	// ErrInvalidSnapshot 表示快照内容无法还原。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// ControlCategory 是受控状态的类别。
type ControlCategory int

// 控制类别枚举，三类各有一条独立的递减链。
const (
	ControlStun ControlCategory = iota
	ControlRoot
	ControlFear
)

// String 返回类别的英文短名。
func (c ControlCategory) String() string { return "" }

// AttemptOutcome 是一次控制尝试的结算结果。
type AttemptOutcome int

// 尝试结果枚举。
const (
	AttemptApplied AttemptOutcome = iota
	AttemptResisted
	AttemptImmune
)

// ControlConfig 是递减链的基础时长与续窗长度。
type ControlConfig struct {
	StunBase    int
	RootBase    int
	FearBase    int
	WindowTicks int
}

// ControlEvent 是一条按 tick 结算的控制事件。
type ControlEvent struct {
	Tick     int
	Seq      int
	Target   string
	Category ControlCategory
	Outcome  AttemptOutcome
}

// ControlResult 是一条事件的结算明细。
type ControlResult struct {
	Tick       int
	Seq        int
	Target     string
	Category   ControlCategory
	Tier       int
	Duration   int
	ExpireTick int
	Ignored    bool
}

// ControlStatus 是某个目标某一类控制在查询刻的状态。
type ControlStatus struct {
	Target          string
	Category        ControlCategory
	Tier            int
	ExpireTick      int
	Remaining       int
	LastAttemptTick int
	WindowEndTick   int
}

// ControlStats 是累计计数。
type ControlStats struct {
	Attempts int
	Applied  int
	Resisted int
	Immune   int
	Ignored  int
}

// ControlArbiter 按 tick 结算控制事件的档位、剩余时长与续窗刻度。
type ControlArbiter struct {
	cfg ControlConfig
}

// NewControlArbiter 校验参数并创建结算器。
func NewControlArbiter(cfg ControlConfig) (*ControlArbiter, error) {
	return nil, errNotImplemented
}

// Submit 按 tick 与序号排序后逐条结算一批事件。
func (a *ControlArbiter) Submit(events []ControlEvent) ([]ControlResult, error) {
	return nil, errNotImplemented
}

// ApplyOne 结算单条事件，不做排序。
func (a *ControlArbiter) ApplyOne(ev ControlEvent) (ControlResult, error) {
	return ControlResult{}, errNotImplemented
}

// Status 返回目标某一类控制在查询刻的状态。
func (a *ControlArbiter) Status(target string, cat ControlCategory, tick int) (ControlStatus, bool) {
	return ControlStatus{}, false
}

// Active 返回查询刻仍然生效的控制，按类别顺序排列。
func (a *ControlArbiter) Active(target string, tick int) []ControlStatus {
	return nil
}

// BaseDuration 返回某一档的基础时长。
func (a *ControlArbiter) BaseDuration(cat ControlCategory, tier int) int {
	return 0
}

// Snapshot 导出一份可还原的状态快照。
func (a *ControlArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore 从快照还原档位、续窗刻度与到期 tick。
func (a *ControlArbiter) Restore(data []byte) error {
	return errNotImplemented
}

// Digest 返回当前状态摘要。
func (a *ControlArbiter) Digest() string {
	return ""
}

// Stats 返回累计计数。
func (a *ControlArbiter) Stats() ControlStats {
	return ControlStats{}
}

// Reset 清空所有目标状态与计数。
func (a *ControlArbiter) Reset() {}
