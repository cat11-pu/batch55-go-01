package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidConfig 表示采样率、声速、通道上限或延迟上限不合法。
	ErrInvalidConfig = errors.New("invalid aligner config")
	// ErrInvalidPosition 表示阵元坐标不是有限数或落在参考线左侧。
	ErrInvalidPosition = errors.New("invalid mic position")
	// ErrChannelLimit 表示阵元数量超过上限。
	ErrChannelLimit = errors.New("channel limit reached")
	// ErrDelayOutOfRange 表示该阵元在可达方位上的延迟超过上限。
	ErrDelayOutOfRange = errors.New("delay out of range")
	// ErrInvalidSteer 表示指向方位不是有限数或超出正负九十度。
	ErrInvalidSteer = errors.New("invalid steer angle")
	// ErrNotSteered 表示还没有设置指向方位。
	ErrNotSteered = errors.New("steer not set")
	// ErrInvalidChannel 表示通道下标越界。
	ErrInvalidChannel = errors.New("invalid channel")
	// ErrChannelMismatch 表示输入块与阵元数量或块长不一致。
	ErrChannelMismatch = errors.New("channel mismatch")
	// ErrInvalidWeights 表示求和权重长度不符或取值不合法。
	ErrInvalidWeights = errors.New("invalid weights")
	// ErrInvalidSample 表示输入样本不是有限数。
	ErrInvalidSample = errors.New("invalid sample")
	// ErrSnapshotMismatch 表示快照版本或配置与当前实例不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

// MicPosition 是阵元在米制平面上的坐标。
type MicPosition struct {
	X, Y float64
}

// AlignerConfig 是阵列与采样参数。
type AlignerConfig struct {
	SampleRate      int
	SoundSpeed      float64
	MaxChannels     int
	MaxDelaySamples int
}

// DelayInfo 是一个通道的延迟分解。
type DelayInfo struct {
	Channel  int
	Integer  int
	Fraction float64
	Total    float64
}

// AlignerStats 汇总对齐与拒绝计数。
type AlignerStats struct {
	Blocks   int
	Samples  int
	Rejected int
}

// AlignerSnapshot 是阵元、指向、权重、延迟线与计数的快照。
type AlignerSnapshot struct {
	Version    int
	Config     AlignerConfig
	Mics       []MicPosition
	HasSteer   bool
	AzimuthDeg float64
	Weights    []float64
	History    [][]float64
	Stats      AlignerStats
}

// MicDelayAligner 负责按声源方位对齐各通道并求和。
type MicDelayAligner struct {
	mu sync.Mutex

	cfg  AlignerConfig
	mics []MicPosition

	hasSteer   bool
	azimuthDeg float64
	weights    []float64
	history    [][]float64

	stats AlignerStats
}

// NewMicDelayAligner 按配置创建对齐器。
func NewMicDelayAligner(cfg AlignerConfig) *MicDelayAligner {
	return &MicDelayAligner{cfg: cfg}
}

// Config 返回当前配置。
func (a *MicDelayAligner) Config() AlignerConfig {
	return a.cfg
}

// AddMic 登记一个阵元并返回通道下标。
func (a *MicDelayAligner) AddMic(pos MicPosition) (int, error) {
	return 0, errNotImplemented
}

// Mics 返回阵元坐标副本。
func (a *MicDelayAligner) Mics() []MicPosition {
	return nil
}

// SetSteer 设置声源方位角，单位为度。
func (a *MicDelayAligner) SetSteer(azimuthDeg float64) error {
	return errNotImplemented
}

// SteerDeg 返回当前方位角以及是否已设置。
func (a *MicDelayAligner) SteerDeg() (float64, bool) {
	return 0, false
}

// SetWeights 设置各通道求和权重。
func (a *MicDelayAligner) SetWeights(weights []float64) error {
	return errNotImplemented
}

// Weights 返回实际生效的求和权重。
func (a *MicDelayAligner) Weights() []float64 {
	return nil
}

// DelayFor 返回一个通道的整数与小数延迟。
func (a *MicDelayAligner) DelayFor(channel int) (DelayInfo, error) {
	return DelayInfo{}, errNotImplemented
}

// AlignBlock 按当前方位对齐一个块并求和。
func (a *MicDelayAligner) AlignBlock(block [][]float64) ([]float64, error) {
	return nil, errNotImplemented
}

// HistoryLen 返回延迟线当前保留的尾部样本数。
func (a *MicDelayAligner) HistoryLen() int {
	return 0
}

// Reset 清空指向、权重、延迟线与计数，保留阵元。
func (a *MicDelayAligner) Reset() error {
	return errNotImplemented
}

// Snapshot 导出阵元、指向、权重、延迟线与计数。
func (a *MicDelayAligner) Snapshot() AlignerSnapshot {
	return AlignerSnapshot{}
}

// Restore 从快照恢复阵元、指向、权重与延迟线。
func (a *MicDelayAligner) Restore(snap AlignerSnapshot) error {
	return errNotImplemented
}

// Stats 返回对齐与拒绝计数。
func (a *MicDelayAligner) Stats() AlignerStats {
	return AlignerStats{}
}
