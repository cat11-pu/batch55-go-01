package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidConfig 表示节拍表容量或容差窗口不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidFrame 表示帧的到达时刻或截止期不合法。
	ErrInvalidFrame = errors.New("invalid frame")
	// ErrDuplicateFrame 表示帧序号已经登记过。
	ErrDuplicateFrame = errors.New("frame exists")
	// ErrUnknownReference 表示参考帧序号没有登记。
	ErrUnknownReference = errors.New("unknown reference")
	// ErrLayerMismatch 表示参考层级与参考关系不一致。
	ErrLayerMismatch = errors.New("layer mismatch")
	// ErrSlotTableFull 表示节拍表已到容量上限。
	ErrSlotTableFull = errors.New("slot table full")
	// ErrUnknownFrame 表示帧序号没有登记。
	ErrUnknownFrame = errors.New("unknown frame")
	// ErrFramePresented 表示帧已经显示过。
	ErrFramePresented = errors.New("frame presented")
	// ErrSnapshotMismatch 表示快照版本或配置与当前实例不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

// SchedulerConfig 是帧排程器的静态配置。
type SchedulerConfig struct {
	// Slots 是节拍表允许同时挂起的帧数。
	Slots int
	// ToleranceNanos 是同参考层级帧换序的容差窗口。
	ToleranceNanos int64
}

// Frame 是一帧解码输出及其显示截止期。
type Frame struct {
	Seq           int
	ArrivalNanos  int64
	DeadlineNanos int64
	// RefSeq 是参考帧序号，-1 表示不依赖任何帧。
	RefSeq int
	// Layer 是参考层级，独立帧为 0，依赖帧为参考帧层级加一。
	Layer int
}

// ScheduledFrame 是一次出队的结果。
type ScheduledFrame struct {
	Frame
	Slot int64
}

// SlotStats 汇总登记、显示与作废计数。
type SlotStats struct {
	Registered  int
	Presented   int
	Invalidated int
	Rejected    int
}

// SlotSnapshot 是节拍表状态的可持久化快照。
type SlotSnapshot struct {
	Version     int
	Config      SchedulerConfig
	Frames      []Frame
	States      map[int]string
	Presented   []int
	Invalidated []int
	NextSlot    int64
}

// PresentSlotScheduler 按显示节拍给解码帧排程。
type PresentSlotScheduler struct {
	mu sync.Mutex

	cfg SchedulerConfig
}

// NewPresentSlotScheduler 按配置创建排程器。
func NewPresentSlotScheduler(cfg SchedulerConfig) *PresentSlotScheduler {
	return &PresentSlotScheduler{cfg: cfg}
}

// Register 登记一帧的解码输出。
func (s *PresentSlotScheduler) Register(f Frame) error {
	return errNotImplemented
}

// Next 取出当前节拍应显示的帧。
func (s *PresentSlotScheduler) Next(nowNanos int64) (ScheduledFrame, bool) {
	return ScheduledFrame{}, false
}

// MarkLate 作废一帧并返回被一起作废的帧序号。
func (s *PresentSlotScheduler) MarkLate(seq int, nowNanos int64) ([]int, error) {
	return nil, errNotImplemented
}

// Pending 返回仍挂起未出队的帧序号。
func (s *PresentSlotScheduler) Pending() []int {
	return nil
}

// Presented 返回已经显示的帧序号。
func (s *PresentSlotScheduler) Presented() []int {
	return nil
}

// Invalidated 返回已经作废的帧序号。
func (s *PresentSlotScheduler) Invalidated() []int {
	return nil
}

// Frame 查询一帧的登记信息。
func (s *PresentSlotScheduler) Frame(seq int) (Frame, bool) {
	return Frame{}, false
}

// Slots 返回节拍表占用与容量。
func (s *PresentSlotScheduler) Slots() (used, capacity int) {
	return 0, 0
}

// Snapshot 导出节拍表状态。
func (s *PresentSlotScheduler) Snapshot() SlotSnapshot {
	return SlotSnapshot{}
}

// Restore 从快照恢复节拍表状态。
func (s *PresentSlotScheduler) Restore(snap SlotSnapshot) error {
	return errNotImplemented
}

// Stats 返回登记、显示与作废计数。
func (s *PresentSlotScheduler) Stats() SlotStats {
	return SlotStats{}
}

// Reset 清空节拍表。
func (s *PresentSlotScheduler) Reset() error {
	return errNotImplemented
}
