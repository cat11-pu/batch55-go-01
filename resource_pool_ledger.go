package task

import (
	"errors"
	"sort"
	"sync"
)

var (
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
	if unit == "" || !validSpec(spec) {
		return ErrInvalidInput
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.units == nil {
		p.units = make(map[string]*unitPool)
	}
	if _, ok := p.units[unit]; ok {
		return ErrDuplicateUnit
	}

	p.units[unit] = &unitPool{spec: spec}
	return nil
}

// SetMax 调整上限。
func (p *ResourcePool) SetMax(unit string, max int) error {
	if max < 0 {
		return ErrInvalidInput
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	pool, ok := p.units[unit]
	if !ok {
		return ErrUnknownUnit
	}

	pool.spec.Max = max
	if pool.value > max {
		pool.value = max
	}
	return nil
}

// SetValue 直接设置当前值。
func (p *ResourcePool) SetValue(unit string, value int) error {
	if value < 0 {
		return ErrInvalidInput
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	pool, ok := p.units[unit]
	if !ok {
		return ErrUnknownUnit
	}

	if value > pool.spec.Max {
		value = pool.spec.Max
	}
	pool.value = value
	return nil
}

// Value 返回当前资源余量。
func (p *ResourcePool) Value(unit string) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	pool, ok := p.units[unit]
	if !ok {
		return 0, ErrUnknownUnit
	}
	return pool.value, nil
}

// Spend 以整笔为单位扣除资源。
func (p *ResourcePool) Spend(unit string, cost int) error {
	if cost <= 0 {
		return ErrInvalidInput
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	pool, ok := p.units[unit]
	if !ok {
		return ErrUnknownUnit
	}
	if pool.value < cost {
		return ErrInsufficient
	}

	pool.value -= cost
	pool.spent += cost
	return nil
}

// Tick 结算一个战斗 tick 的恢复。
func (p *ResourcePool) Tick(units []string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, unit := range units {
		if _, ok := p.units[unit]; !ok {
			return ErrUnknownUnit
		}
	}

	for _, unit := range units {
		pool := p.units[unit]
		regen := pool.spec.RegenPerTick
		if room := pool.spec.Max - pool.value; regen > room {
			regen = room
		}
		pool.value += regen
		pool.regen += regen
	}
	return nil
}

// LeaveCombat 结算一次脱战衰减。
func (p *ResourcePool) LeaveCombat(units []string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, unit := range units {
		if _, ok := p.units[unit]; !ok {
			return ErrUnknownUnit
		}
	}

	for _, unit := range units {
		pool := p.units[unit]
		if pool.value <= pool.spec.DecayFloor {
			continue
		}

		decay := pool.spec.DecayPerTick
		if available := pool.value - pool.spec.DecayFloor; decay > available {
			decay = available
		}
		pool.value -= decay
		pool.decay += decay
	}
	return nil
}

// Stats 返回一个单位的资源池统计。
func (p *ResourcePool) Stats(unit string) (PoolStats, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	pool, ok := p.units[unit]
	if !ok {
		return PoolStats{}, ErrUnknownUnit
	}
	return PoolStats{
		Unit:       unit,
		Value:      pool.value,
		Max:        pool.spec.Max,
		SpentTotal: pool.spent,
		RegenTotal: pool.regen,
		DecayTotal: pool.decay,
	}, nil
}

// Snapshot 输出一份按单位名升序排列的快照。
func (p *ResourcePool) Snapshot() PoolSnapshot {
	p.mu.Lock()
	defer p.mu.Unlock()

	units := make([]PoolState, 0, len(p.units))
	for unit, pool := range p.units {
		units = append(units, PoolState{
			Unit:       unit,
			Value:      pool.value,
			Spec:       pool.spec,
			SpentTotal: pool.spent,
			RegenTotal: pool.regen,
			DecayTotal: pool.decay,
		})
	}
	sort.Slice(units, func(i, j int) bool {
		return units[i].Unit < units[j].Unit
	})

	return PoolSnapshot{Version: 1, Units: units}
}

// Restore 用快照替换整份台账。
func (p *ResourcePool) Restore(snap PoolSnapshot) error {
	if snap.Version != 1 {
		return ErrInvalidSnapshot
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	restored := make(map[string]*unitPool, len(snap.Units))
	for _, state := range snap.Units {
		if state.Unit == "" ||
			!validSpec(state.Spec) ||
			state.Value < 0 ||
			state.Value > state.Spec.Max ||
			state.SpentTotal < 0 ||
			state.RegenTotal < 0 ||
			state.DecayTotal < 0 {
			return ErrInvalidSnapshot
		}
		if _, exists := restored[state.Unit]; exists {
			return ErrInvalidSnapshot
		}
		restored[state.Unit] = &unitPool{
			spec:  state.Spec,
			value: state.Value,
			spent: state.SpentTotal,
			regen: state.RegenTotal,
			decay: state.DecayTotal,
		}
	}

	p.units = restored
	return nil
}

func validSpec(spec PoolSpec) bool {
	return spec.Max >= 0 &&
		spec.RegenPerTick >= 0 &&
		spec.DecayPerTick >= 0 &&
		spec.DecayFloor >= 0 &&
		spec.DecayFloor <= spec.Max
}
