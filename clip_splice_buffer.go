package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidConfig 表示缓冲配置不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidClip 表示追加的片段为空。
	ErrInvalidClip = errors.New("invalid clip")
	// ErrInvalidRequest 表示取值长度或预卷深度不合法。
	ErrInvalidRequest = errors.New("invalid request")
	// ErrInvalidCurve 表示淡化曲线取值不合法。
	ErrInvalidCurve = errors.New("invalid curve")
	// ErrCapacityExceeded 表示追加后会超出缓冲上限。
	ErrCapacityExceeded = errors.New("capacity exceeded")
	// ErrUnderrun 表示尚可输出的样本不足本次请求。
	ErrUnderrun = errors.New("underrun")
	// ErrSnapshotMismatch 表示快照版本或配置与当前实例不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

// FadeCurve 是交叠区的淡化曲线。
type FadeCurve int

const (
	// CurveEqualPower 是平方和恒为一的等功率曲线。
	CurveEqualPower FadeCurve = iota
	// CurveSqrtRamp 是开方斜坡曲线，同样保持功率互补。
	CurveSqrtRamp
)

// SpliceConfig 是拼接缓冲的静态配置。
type SpliceConfig struct {
	// Capacity 是未输出样本数的上限。
	Capacity int
	// PreRoll 是拼接点之前的预卷深度。
	PreRoll int
	// Curve 是交叠区的淡化曲线。
	Curve FadeCurve
}

// ClipState 是一个片段在快照里的状态。
type ClipState struct {
	// Samples 是片段的原始样本。
	Samples []float64
	// Overlap 是该片段与后一片段的交叠长度。
	Overlap int
}

// SpliceStats 汇总追加、取值与交叠计数。
type SpliceStats struct {
	AppendedClips   int
	AppendedSamples int
	PulledSamples   int
	ConsumedClips   int
	OverlapSamples  int
	Underruns       int
	CapacityRejects int
	Rejects         int
}

// SpliceSnapshot 是拼接缓冲的可持久化快照。
type SpliceSnapshot struct {
	Version  int
	Config   SpliceConfig
	Curve    FadeCurve
	Queue    []ClipState
	Position int
	Consumed int
	Stats    SpliceStats
}

// ClipSpliceBuffer 缓冲片段序列并连续输出样本。
type ClipSpliceBuffer struct {
	mu sync.Mutex

	cfg SpliceConfig
}

// NewClipSpliceBuffer 按配置创建拼接缓冲。
func NewClipSpliceBuffer(cfg SpliceConfig) (*ClipSpliceBuffer, error) {
	return &ClipSpliceBuffer{cfg: cfg}, nil
}

// Append 把一个新片段接到缓冲队列尾部。
func (b *ClipSpliceBuffer) Append(samples []float64) error {
	return errNotImplemented
}

// Pull 取走接下来的 n 个输出样本。
func (b *ClipSpliceBuffer) Pull(n int) ([]float64, error) {
	return nil, errNotImplemented
}

// Available 返回当前还可输出的样本数。
func (b *ClipSpliceBuffer) Available() int {
	return 0
}

// SetPreRoll 设置后续拼接点的预卷深度。
func (b *ClipSpliceBuffer) SetPreRoll(n int) error {
	return errNotImplemented
}

// SetCurve 设置交叠区的淡化曲线。
func (b *ClipSpliceBuffer) SetCurve(curve FadeCurve) error {
	return errNotImplemented
}

// PendingClips 返回尚未消费完的片段数。
func (b *ClipSpliceBuffer) PendingClips() int {
	return 0
}

// ConsumedClips 返回已经完全输出的片段数。
func (b *ClipSpliceBuffer) ConsumedClips() int {
	return 0
}

// Snapshot 导出队列、位置与计数。
func (b *ClipSpliceBuffer) Snapshot() SpliceSnapshot {
	return SpliceSnapshot{}
}

// Restore 从快照恢复队列与位置。
func (b *ClipSpliceBuffer) Restore(snap SpliceSnapshot) error {
	return errNotImplemented
}

// Stats 返回追加、取值与交叠计数。
func (b *ClipSpliceBuffer) Stats() SpliceStats {
	return SpliceStats{}
}

// Reset 清空队列、位置与计数。
func (b *ClipSpliceBuffer) Reset() error {
	return errNotImplemented
}
