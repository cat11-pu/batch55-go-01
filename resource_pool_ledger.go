package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示单位标识或资源参数不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownUnit 表示单位没有登记过资源池。
	ErrUnknownUnit = errors.New("unknown unit")
	// ErrDuplicateUnit 表示单位已经登记过资源池。
	ErrDuplicateUnit = errors.New("unit exists")
	// ErrInsufficient 表示当前资源不足以支付整笔消耗。
	ErrInsufficient = errors.New("insufficient resource")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// PoolSpec 描述一个单位资源池的静态参数。
type PoolSpec struct {
	// Max 是当前资源上限。
	Max int
	// RegenPerTick 是战斗内每个 tick 的恢复量。
	RegenPerTick int
	// DecayFloor 是脱战衰减的下限，衰减不会把资源压到该值以下。
	DecayFloor int
	// DecayPerTick 是脱战时每次衰减的扣除量。
	DecayPerTick int
}

// PoolStats 是一个单位资源池的只读统计。
type PoolStats struct {
	Unit       string
	Value      int
	Max        int
	SpentTotal int
	RegenTotal int
	DecayTotal int
}

// PoolState 是快照里单个单位的状态。
type PoolState struct {
	Unit       string
	Value      int
	Spec       PoolSpec
	SpentTotal int
	RegenTotal int
	DecayTotal int
}

// PoolSnapshot 是一份资源池快照。
type PoolSnapshot struct {
	Version int
	Units   []PoolState
}

type unitPool struct {
	spec  PoolSpec
	value int
	spent int
	regen int
	decay int
}

// ResourcePool 是一组单位资源池的台账。
type ResourcePool struct {
	mu    sync.Mutex
	units map[string]*unitPool
}

// NewResourcePool 建立一份空台账。
func NewResourcePool() *ResourcePool {
	return &ResourcePool{units: make(map[string]*unitPool)}
}

// Register 登记一个单位的资源池。
func (p *ResourcePool) Register(unit string, spec PoolSpec) error {
	return errNotImplemented
}

// SetMax 调整上限。
func (p *ResourcePool) SetMax(unit string, max int) error {
	return errNotImplemented
}

// SetValue 直接设置当前值。
func (p *ResourcePool) SetValue(unit string, value int) error {
	return errNotImplemented
}

// Value 返回当前资源余量。
func (p *ResourcePool) Value(unit string) (int, error) {
	return 0, errNotImplemented
}

// Spend 以整笔为单位扣除资源。
func (p *ResourcePool) Spend(unit string, cost int) error {
	return errNotImplemented
}

// Tick 结算一个战斗 tick 的恢复。
func (p *ResourcePool) Tick(units []string) error {
	return errNotImplemented
}

// LeaveCombat 结算一次脱战衰减。
func (p *ResourcePool) LeaveCombat(units []string) error {
	return errNotImplemented
}

// Stats 返回一个单位的资源池统计。
func (p *ResourcePool) Stats(unit string) (PoolStats, error) {
	return PoolStats{}, errNotImplemented
}

// Snapshot 输出一份按单位名升序排列的快照。
func (p *ResourcePool) Snapshot() PoolSnapshot {
	return PoolSnapshot{}
}

// Restore 用快照替换整份台账。
func (p *ResourcePool) Restore(snap PoolSnapshot) error {
	return errNotImplemented
}
