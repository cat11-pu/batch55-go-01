package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidConfig 表示标称采样率、窗口长度或滑点上限不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidObservation 表示观测的设备计数或主机时间不合法。
	ErrInvalidObservation = errors.New("invalid observation")
	// ErrObservationOrder 表示主机时间没有严格递增。
	ErrObservationOrder = errors.New("observation order")
	// ErrInsufficientObservations 表示窗口内不足以求差。
	ErrInsufficientObservations = errors.New("insufficient observations")
	// ErrSlipLimit 表示单窗口滑点数超过配置上限。
	ErrSlipLimit = errors.New("slip limit")
	// ErrSnapshotMismatch 表示快照版本或配置与当前实例不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

// SlipKind 是滑点方向。
type SlipKind int

const (
	// SlipNone 表示本窗口不需要滑点。
	SlipNone SlipKind = iota
	// SlipDrop 表示本窗口需要抽点。
	SlipDrop
	// SlipInsert 表示本窗口需要插点。
	SlipInsert
)

// SlipConfig 是滑点规划器的静态配置。
type SlipConfig struct {
	// NominalRate 是设备标称采样率。
	NominalRate int
	// WindowSamples 是每个规划窗口的采样数。
	WindowSamples int
	// MaxSlipsPerWindow 是单窗口滑点数上限。
	MaxSlipsPerWindow int
}

// Observation 是一对设备采样计数与主机单调纳秒。
type Observation struct {
	DeviceSamples int64
	HostNanos     int64
}

// SlipPlan 是一个窗口的滑点计划。
type SlipPlan struct {
	Window         int
	PPM            int
	Kind           SlipKind
	Count          int
	Positions      []int
	RemainderMicro int64
}

// SlipStats 汇总观测、窗口与滑点计数。
type SlipStats struct {
	Observations  int
	Windows       int
	SlipsDropped  int
	SlipsInserted int
	Swaps         int
	Rejects       int
}

// SlipSnapshot 是估计与窗口状态的可持久化快照。
type SlipSnapshot struct {
	Version        int
	Config         SlipConfig
	Anchor         Observation
	HasAnchor      bool
	Pending        []Observation
	WindowIndex    int
	RemainderMicro int64
	Stats          SlipStats
}

// SlipPlanner 估计设备时钟相对主机时钟的频差并排出滑点计划。
type SlipPlanner struct {
	mu sync.Mutex

	cfg SlipConfig
}

// NewSlipPlanner 按配置创建滑点规划器。
func NewSlipPlanner(cfg SlipConfig) (*SlipPlanner, error) {
	return &SlipPlanner{cfg: cfg}, nil
}

// Observe 登记一对设备采样计数与主机时间。
func (p *SlipPlanner) Observe(deviceSamples, hostNanos int64) error {
	return errNotImplemented
}

// EstimatePPM 用当前窗口两端的观测差分估计整数 ppm。
func (p *SlipPlanner) EstimatePPM() (int, error) {
	return 0, errNotImplemented
}

// PlanWindow 结算当前窗口并返回滑点计划。
func (p *SlipPlanner) PlanWindow() (SlipPlan, error) {
	return SlipPlan{}, errNotImplemented
}

// HotSwap 丢弃切换前的观测，从新设备重新估率。
func (p *SlipPlanner) HotSwap() error {
	return errNotImplemented
}

// WindowIndex 返回已经结算的窗口数。
func (p *SlipPlanner) WindowIndex() int {
	return 0
}

// PendingObservations 返回当前窗口尚未参与结算的观测数。
func (p *SlipPlanner) PendingObservations() int {
	return 0
}

// RemainderMicro 返回跨窗口结转的余数账户。
func (p *SlipPlanner) RemainderMicro() int64 {
	return 0
}

// Snapshot 导出观测、窗口与余数状态。
func (p *SlipPlanner) Snapshot() SlipSnapshot {
	return SlipSnapshot{}
}

// Restore 从快照恢复观测、窗口与余数状态。
func (p *SlipPlanner) Restore(snap SlipSnapshot) error {
	return errNotImplemented
}

// Stats 返回观测、窗口与滑点计数。
func (p *SlipPlanner) Stats() SlipStats {
	return SlipStats{}
}

// Reset 清空观测、窗口与余数账户。
func (p *SlipPlanner) Reset() error {
	return errNotImplemented
}
