package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidSpace 表示报文号空间不在三个已知取值内。
	ErrInvalidSpace = errors.New("invalid packet number space")
	// ErrInvalidPacket 表示报文号或字节数非法。
	ErrInvalidPacket = errors.New("invalid packet")
	// ErrPacketExists 表示同一报文号已经登记或已经确认。
	ErrPacketExists = errors.New("packet already tracked")
	// ErrUnknownPacket 表示报文号没有在发送表里登记。
	ErrUnknownPacket = errors.New("unknown packet")
	// ErrNoInFlight 表示没有在途报文可以触发探测。
	ErrNoInFlight = errors.New("no in-flight packet")
	// ErrAmplificationLimited 表示可发额度已经耗尽。
	ErrAmplificationLimited = errors.New("amplification limited")
	// ErrSnapshotVersion 表示快照版本号不可识别。
	ErrSnapshotVersion = errors.New("unsupported snapshot version")
)

// 三个独立的报文号空间。
const (
	SpaceInitial uint8 = iota
	SpaceHandshake
	SpaceApp
)

// TrackerConfig 是丢失检测与 PTO 的静态配置。
type TrackerConfig struct {
	InitialRTT          time.Duration
	InitialRTTVar       time.Duration
	PacketThreshold     int
	TimeThresholdNum    int
	TimeThresholdDen    int
	MaxPTO              time.Duration
	AmplificationFactor int
}

// SentPacket 是一条已发送报文。
type SentPacket struct {
	PN     uint64
	SentAt time.Time
	Size   int
}

// LossReport 是一次丢失判定的结果。
type LossReport struct {
	Space        uint8
	Lost         []uint64
	LargestAcked uint64
	HasAck       bool
}

// PtoAction 是一次 PTO 到期后的探测动作。
type PtoAction struct {
	Space                  uint8
	ProbeCount             int
	Backoff                int
	Deadline               time.Time
	AmplificationRemaining int
}

// SpaceState 是单个报文号空间的可持久化状态。
type SpaceState struct {
	Space            uint8
	Sent             []SentPacket
	Acked            []uint64
	LargestAcked     uint64
	HasAck           bool
	LastAckEliciting time.Time
	LastSent         time.Time
	PTOCount         int
	SentBytes        int
}

// TrackerStats 是累计计数。
type TrackerStats struct {
	Sent   int
	Acked  int
	Lost   int
	PTO    int
	Probes int
}

// TrackerState 是全部空间的快照。
type TrackerState struct {
	Version   int
	Spaces    []SpaceState
	SRTT      time.Duration
	RTTVar    time.Duration
	Received  int
	Validated bool
	Stats     TrackerStats
}

// PtoTracker 维护三个报文号空间的发送、确认与探测状态。
type PtoTracker struct {
	cfg TrackerConfig
}

// NewPtoTracker 按配置创建跟踪器。
func NewPtoTracker(cfg TrackerConfig) *PtoTracker {
	return &PtoTracker{cfg: cfg}
}

// Sent 登记一条已发送报文。
func (p *PtoTracker) Sent(space uint8, pn uint64, now time.Time, size int) error {
	return errNotImplemented
}

// Acked 登记一条已确认报文并更新 RTT。
func (p *PtoTracker) Acked(space uint8, pn uint64, now time.Time) error {
	return errNotImplemented
}

// Received 累加对端已收字节，用于抗放大额度。
func (p *PtoTracker) Received(n int) error {
	return errNotImplemented
}

// MarkValidated 把地址标记为已验证。
func (p *PtoTracker) MarkValidated() {
}

// Detect 按包阈值与时间阈值判定某个空间的丢失报文。
func (p *PtoTracker) Detect(space uint8, now time.Time) (LossReport, error) {
	return LossReport{}, errNotImplemented
}

// NextDeadline 返回下一次 PTO 的绝对截止时刻。
func (p *PtoTracker) NextDeadline(now time.Time) time.Time {
	return time.Time{}
}

// OnTimeout 处理一次 PTO 到期并给出探测动作。
func (p *PtoTracker) OnTimeout(now time.Time) (PtoAction, error) {
	return PtoAction{}, errNotImplemented
}

// AmplificationBudget 返回某空间剩余可发字节，已验证地址返回 -1。
func (p *PtoTracker) AmplificationBudget(space uint8) int {
	return 0
}

// AckRange 返回某空间已确认报文号的最小值与最大值。
func (p *PtoTracker) AckRange(space uint8) (uint64, uint64) {
	return 0, 0
}

// Snapshot 导出三个空间、RTT、额度与计数。
func (p *PtoTracker) Snapshot() (TrackerState, error) {
	return TrackerState{}, errNotImplemented
}

// Restore 原子恢复三个空间、RTT、额度与计数。
func (p *PtoTracker) Restore(s TrackerState) error {
	return errNotImplemented
}

// Stats 返回累计计数。
func (p *PtoTracker) Stats() TrackerStats {
	return TrackerStats{}
}
