package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidConfig 表示容量、目标码率或档位配置不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidInput 表示帧产出、预测序列或目标码率不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrSnapshotMismatch 表示快照版本或配置与当前实例不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

// VbvConfig 是缓冲预算控制器的静态配置。
type VbvConfig struct {
	// Capacity 是缓冲容量的上限。
	Capacity int
	// TargetPerFrame 是每帧目标产出。
	TargetPerFrame int
	// Lookahead 是前瞻窗口长度。
	Lookahead int
	// BaseQ 是无风险时的基准量化档。
	BaseQ int
	// MaxQ 是抬档后的上限。
	MaxQ int
	// LowerBound 是缓冲满度的下限。
	LowerBound int
	// InitialFullness 是启动时的缓冲满度。
	InitialFullness int
}

// FrameRecord 是一帧推进后的账目。
type FrameRecord struct {
	Frame    int
	Produced int
	Fullness int
}

// VbvStats 汇总推进、越界与排空计数。
type VbvStats struct {
	Pushes     int
	Underflows int
	Overflows  int
	Drains     int
	EndFrames  int
}

// VbvSnapshot 是缓冲满度、预测与计数的可持久化快照。
type VbvSnapshot struct {
	Version  int
	Config   VbvConfig
	Fullness int
	Forecast []int
	Frame    int
	Draining bool
	Stats    VbvStats
}

// VbvBudgetController 在缓冲容量约束下给出每帧量化档。
type VbvBudgetController struct {
	mu sync.Mutex

	cfg VbvConfig
}

// NewVbvBudgetController 按配置创建预算控制器。
func NewVbvBudgetController(cfg VbvConfig) (*VbvBudgetController, error) {
	return &VbvBudgetController{cfg: cfg}, nil
}

// Push 记录当前帧的实际产出并推进到下一帧。
func (c *VbvBudgetController) Push(produced int) error {
	return errNotImplemented
}

// SetForecast 登记接下来若干帧的预测产出。
func (c *VbvBudgetController) SetForecast(predicted []int) error {
	return errNotImplemented
}

// NextQ 返回下一帧建议的量化档。
func (c *VbvBudgetController) NextQ() int {
	return 0
}

// Project 按当前预测投影缓冲满度序列。
func (c *VbvBudgetController) Project() ([]int, error) {
	return nil, errNotImplemented
}

// Fullness 返回当前缓冲满度。
func (c *VbvBudgetController) Fullness() int {
	return 0
}

// FrameIndex 返回已经推进的帧数。
func (c *VbvBudgetController) FrameIndex() int {
	return 0
}

// SetTarget 修改每帧目标产出。
func (c *VbvBudgetController) SetTarget(target int) error {
	return errNotImplemented
}

// MarkEnd 标记片尾进入排空模式。
func (c *VbvBudgetController) MarkEnd() error {
	return errNotImplemented
}

// Draining 返回是否已进入排空模式。
func (c *VbvBudgetController) Draining() bool {
	return false
}

// Snapshot 导出满度、预测与计数。
func (c *VbvBudgetController) Snapshot() VbvSnapshot {
	return VbvSnapshot{}
}

// Restore 从快照恢复满度、预测与计数。
func (c *VbvBudgetController) Restore(snap VbvSnapshot) error {
	return errNotImplemented
}

// Stats 返回推进、越界与排空计数。
func (c *VbvBudgetController) Stats() VbvStats {
	return VbvStats{}
}

// Reset 回到初始满度并清空预测与计数。
func (c *VbvBudgetController) Reset() error {
	return errNotImplemented
}
