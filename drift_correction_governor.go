package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidConfig 表示死区、单步上限或锁定参数不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidFrame 表示帧号非法或同一帧重复上报。
	ErrInvalidFrame = errors.New("invalid frame")
	// ErrDuplicateFrame 表示同一帧已经被裁决过。
	ErrDuplicateFrame = errors.New("duplicate frame")
	// ErrSnapshotMismatch 表示快照版本或配置与当前实例不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

// DriftAction 是本帧建议的纠正动作。
type DriftAction int

const (
	// ActionNone 表示不动作。
	ActionNone DriftAction = iota
	// ActionDropFrame 表示丢一帧。
	ActionDropFrame
	// ActionRepeatFrame 表示重复一帧。
	ActionRepeatFrame
	// ActionAudioAdjust 表示对音频做微调。
	ActionAudioAdjust
)

// DriftConfig 是偏差纠正裁决器的静态配置。
type DriftConfig struct {
	// DeadbandMicros 是死区宽度。
	DeadbandMicros int
	// MaxStepMicros 是单步纠正量上限。
	MaxStepMicros int
	// AudioLimitMicros 是走音频微调的偏差上限。
	AudioLimitMicros int
	// LockAfter 是连续同向纠正后进入锁定的次数。
	LockAfter int
	// LockFrames 是锁定的持续帧数。
	LockFrames int
}

// Decision 是一帧的裁决结果。
type Decision struct {
	Frame           int
	DriftMicros     int
	Action          DriftAction
	AmountMicros    int
	RemainingMicros int
	Locked          bool
}

// DriftStats 汇总上报、动作与锁定计数。
type DriftStats struct {
	Reports      int
	NoAction     int
	Drops        int
	Repeats      int
	AudioAdjusts int
	DeadbandHits int
	Duplicates   int
	LockEngages  int
}

// DriftSnapshot 是裁决状态的可持久化快照。
type DriftSnapshot struct {
	Version   int
	Config    DriftConfig
	Current   int
	Remaining int
	LastAbs   int
	Direction int
	SameDir   int
	LockLeft  int
	Decided   []int
	History   []Decision
	Stats     DriftStats
}

// DriftCorrectionGovernor 按死区与单步上限裁决音视频偏差纠正动作。
type DriftCorrectionGovernor struct {
	mu sync.Mutex

	cfg DriftConfig
}

// NewDriftCorrectionGovernor 按配置创建裁决器。
func NewDriftCorrectionGovernor(cfg DriftConfig) (*DriftCorrectionGovernor, error) {
	return &DriftCorrectionGovernor{cfg: cfg}, nil
}

// Report 上报一帧的偏差并返回本帧裁决。
func (g *DriftCorrectionGovernor) Report(frame, driftMicros int) (Decision, error) {
	return Decision{}, errNotImplemented
}

// CurrentDrift 返回最近一次上报的偏差。
func (g *DriftCorrectionGovernor) CurrentDrift() int {
	return 0
}

// RemainingMicros 返回当前纠正 episode 尚未执行的量。
func (g *DriftCorrectionGovernor) RemainingMicros() int {
	return 0
}

// Locked 返回当前是否处于锁定。
func (g *DriftCorrectionGovernor) Locked() bool {
	return false
}

// SetDeadband 修改死区宽度。
func (g *DriftCorrectionGovernor) SetDeadband(micros int) error {
	return errNotImplemented
}

// History 返回已经产生的裁决序列。
func (g *DriftCorrectionGovernor) History() []Decision {
	return nil
}

// LastDecision 返回最近一条裁决。
func (g *DriftCorrectionGovernor) LastDecision() Decision {
	return Decision{}
}

// Snapshot 导出偏差、锁定与计数状态。
func (g *DriftCorrectionGovernor) Snapshot() DriftSnapshot {
	return DriftSnapshot{}
}

// Restore 从快照恢复偏差、锁定与计数状态。
func (g *DriftCorrectionGovernor) Restore(snap DriftSnapshot) error {
	return errNotImplemented
}

// Stats 返回上报、动作与锁定计数。
func (g *DriftCorrectionGovernor) Stats() DriftStats {
	return DriftStats{}
}

// Reset 清空偏差、裁决历史与计数。
func (g *DriftCorrectionGovernor) Reset() error {
	return errNotImplemented
}
