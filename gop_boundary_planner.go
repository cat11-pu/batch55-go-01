package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidConfig 表示段长、段数或关键帧间隔配置不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidInput 表示输入里出现负帧号等无法裁决的内容。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// PlannerConfig 是切片任务侧的静态配置。
type PlannerConfig struct {
	SegmentFrames int
	Segments      int
	MinGop        int
	MaxGop        int
}

// PlanResult 是一次关键帧裁决的结果。
type PlanResult struct {
	Keyframes []int
	Deferred  []int
	Inserted  int
	Ignored   int
}

// PlannerState 是快照里的计划状态。
type PlannerState struct {
	Planned   bool
	Keyframes []int
	Deferred  []int
	Inserted  int
	Ignored   int
}

// PlannerStats 是累计统计。
type PlannerStats struct {
	Plans    int
	Cuts     int
	Inserted int
	Deferred int
	Ignored  int
}

// PlannerSnapshot 是一份关键帧计划快照。
type PlannerSnapshot struct {
	Version int
	State   PlannerState
	Stats   PlannerStats
}

// GopBoundaryPlanner 负责把场景切换帧号裁成满足约束的关键帧表。
type GopBoundaryPlanner struct {
	mu    sync.Mutex
	cfg   PlannerConfig
	state PlannerState
	stats PlannerStats
}

// NewGopBoundaryPlanner 校验配置并建立计划器。
func NewGopBoundaryPlanner(cfg PlannerConfig) (*GopBoundaryPlanner, error) {
	return nil, errNotImplemented
}

// Config 返回配置副本。
func (p *GopBoundaryPlanner) Config() PlannerConfig { return PlannerConfig{} }

// TotalFrames 返回总帧数。
func (p *GopBoundaryPlanner) TotalFrames() int { return 0 }

// Plan 用一批场景切换帧号重算关键帧表。
func (p *GopBoundaryPlanner) Plan(cuts []int) (PlanResult, error) {
	return PlanResult{}, errNotImplemented
}

// Keyframes 返回关键帧表副本。
func (p *GopBoundaryPlanner) Keyframes() []int { return nil }

// KeyframeCount 返回关键帧数量。
func (p *GopBoundaryPlanner) KeyframeCount() int { return 0 }

// IsKeyframe 判断某帧是否落在关键帧上。
func (p *GopBoundaryPlanner) IsKeyframe(frame int) bool { return false }

// PreviousKeyframe 返回不大于该帧的最近关键帧。
func (p *GopBoundaryPlanner) PreviousKeyframe(frame int) (int, bool) { return 0, false }

// NextKeyframe 返回不小于该帧的最近关键帧。
func (p *GopBoundaryPlanner) NextKeyframe(frame int) (int, bool) { return 0, false }

// DeferredCuts 返回被顺延的原始场景切换帧号。
func (p *GopBoundaryPlanner) DeferredCuts() []int { return nil }

// InsertedCount 返回段内补帧数量。
func (p *GopBoundaryPlanner) InsertedCount() int { return 0 }

// SegmentOf 返回帧号所属段下标。
func (p *GopBoundaryPlanner) SegmentOf(frame int) int { return 0 }

// Stats 返回累计统计副本。
func (p *GopBoundaryPlanner) Stats() PlannerStats { return PlannerStats{} }

// Snapshot 输出一份计划快照。
func (p *GopBoundaryPlanner) Snapshot() PlannerSnapshot { return PlannerSnapshot{} }

// Restore 用快照替换计划结果与统计。
func (p *GopBoundaryPlanner) Restore(snap PlannerSnapshot) error { return errNotImplemented }

// Reset 清空计划结果与累计统计。
func (p *GopBoundaryPlanner) Reset() error { return errNotImplemented }
