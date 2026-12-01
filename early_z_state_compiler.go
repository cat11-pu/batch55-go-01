package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示绘制描述或配置不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDuplicateDraw 表示绘制 ID 已经提交过。
	ErrDuplicateDraw = errors.New("duplicate draw")
	// ErrCapacityExceeded 表示提交条数超过容量上限。
	ErrCapacityExceeded = errors.New("capacity exceeded")
	// ErrUnknownDraw 表示查询的绘制 ID 不存在。
	ErrUnknownDraw = errors.New("unknown draw")
	// ErrInvalidState 表示快照版本或内容不合法。
	ErrInvalidState = errors.New("invalid state")
)

// DrawState 是一个绘制提交时的深度状态描述。
type DrawState struct {
	ID         string
	Depth      float64
	DepthTest  bool
	DepthWrite bool
	DepthFunc  string
	AlphaTest  bool
	Discard    bool
	Blend      bool
}

// SegmentConfig 是编译器容量与深度缓冲初值配置。
type SegmentConfig struct {
	MaxDraws   int
	ClearDepth float64
}

// SegmentKey 是早段分段的键。
type SegmentKey struct {
	DepthFunc  string
	DepthWrite bool
}

// Segment 是一段按深度排序后的绘制集合。
type Segment struct {
	Key      SegmentKey
	Draws    []string
	MinDepth float64
}

// CompiledPlan 是编译后的段计划。
type CompiledPlan struct {
	Segments []Segment
	Tail     []string
	Total    int
}

// DrawExplanation 说明单个绘制的归类结果。
type DrawExplanation struct {
	ID       string
	Early    bool
	Segment  int
	Reason   string
	Position int
}

// SegmentStats 是提交与编译的计数视图。
type SegmentStats struct {
	Submitted int
	Qualified int
	Tail      int
	Segments  int
}

// SegmentState 是编译器快照。
type SegmentState struct {
	Version int
	Draws   []DrawState
}

// EarlyZSegment 把绘制状态编译成分段提交计划。
type EarlyZSegment struct {
	cfg SegmentConfig
}

// NewEarlyZSegment 用给定配置建立编译器。
func NewEarlyZSegment(cfg SegmentConfig) *EarlyZSegment {
	return &EarlyZSegment{cfg: cfg}
}

// Submit 提交一条绘制状态。
func (e *EarlyZSegment) Submit(draw DrawState) error {
	return errNotImplemented
}

// Count 返回已提交的绘制条数。
func (e *EarlyZSegment) Count() int {
	return 0
}

// Compile 把已提交的绘制编译成段计划。
func (e *EarlyZSegment) Compile() (CompiledPlan, error) {
	return CompiledPlan{}, errNotImplemented
}

// Plan 返回当前计划，必要时重新编译。
func (e *EarlyZSegment) Plan() CompiledPlan {
	return CompiledPlan{}
}

// Tail 返回尾部绘制的 ID 序列。
func (e *EarlyZSegment) Tail() []string {
	return nil
}

// Explain 说明单个绘制的归类与位置。
func (e *EarlyZSegment) Explain(id string) (DrawExplanation, error) {
	return DrawExplanation{}, errNotImplemented
}

// Simulate 在单个像素上按计划执行深度测试与写入。
func (e *EarlyZSegment) Simulate() (float64, error) {
	return 0, errNotImplemented
}

// Reset 清空已提交的绘制与计划。
func (e *EarlyZSegment) Reset() {}

// Stats 返回提交、合格与分段计数。
func (e *EarlyZSegment) Stats() SegmentStats {
	return SegmentStats{}
}

// Snapshot 输出可恢复的提交序列快照。
func (e *EarlyZSegment) Snapshot() (SegmentState, error) {
	return SegmentState{}, errNotImplemented
}

// Restore 从快照恢复提交序列。
func (e *EarlyZSegment) Restore(st SegmentState) error {
	return errNotImplemented
}
