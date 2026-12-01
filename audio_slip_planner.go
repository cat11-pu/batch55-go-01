package task

import (
	"errors"
	"math/big"
	"sync"
)

var (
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

	cfg       SlipConfig
	anchor    Observation
	hasAnchor bool
	pending   []Observation

	// windowIndex 是已经结算的窗口数，也是下一窗口的序号。
	windowIndex int
	// remainderMicro 是结转的余数账户，单位为百万分之一采样。
	remainderMicro int64

	stats SlipStats
}

// NewSlipPlanner 按配置创建滑点规划器。
func NewSlipPlanner(cfg SlipConfig) (*SlipPlanner, error) {
	if cfg.NominalRate <= 0 || cfg.WindowSamples <= 0 || cfg.MaxSlipsPerWindow <= 0 {
		return nil, ErrInvalidConfig
	}
	return &SlipPlanner{cfg: cfg}, nil
}

// Observe 登记一对设备采样计数与主机时间。
func (p *SlipPlanner) Observe(deviceSamples, hostNanos int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if deviceSamples < 0 || hostNanos < 0 {
		p.stats.Rejects++
		return ErrInvalidObservation
	}
	if len(p.pending) > 0 && hostNanos <= p.pending[len(p.pending)-1].HostNanos {
		p.stats.Rejects++
		return ErrObservationOrder
	}

	p.pending = append(p.pending, Observation{
		DeviceSamples: deviceSamples,
		HostNanos:     hostNanos,
	})
	p.stats.Observations++
	return nil
}

// endpoints 返回当前窗口差分使用的起点与终点。
// 起点优先取上一窗口遗留的锚点，否则取本窗第一条观测；终点是本窗最后一条。
func (p *SlipPlanner) endpoints() (Observation, Observation, bool) {
	if len(p.pending) == 0 {
		return Observation{}, Observation{}, false
	}
	last := p.pending[len(p.pending)-1]
	if p.hasAnchor {
		return p.anchor, last, true
	}
	if len(p.pending) < 2 {
		return Observation{}, Observation{}, false
	}
	return p.pending[0], last, true
}

// estimatePPMLocked 用窗口两端的观测差分求四舍五入后的整数 ppm，保留符号。
func (p *SlipPlanner) estimatePPMLocked() (int, error) {
	first, last, ok := p.endpoints()
	if !ok {
		return 0, ErrInsufficientObservations
	}
	deviceDelta := last.DeviceSamples - first.DeviceSamples
	hostDelta := last.HostNanos - first.HostNanos
	if hostDelta <= 0 || deviceDelta < 0 {
		return 0, ErrInsufficientObservations
	}

	// 设备在主机 1 秒内的理论采样数。
	expected := big.NewRat(int64(p.cfg.NominalRate)*hostDelta, int64(timeNanosPerSecond))
	actual := big.NewRat(deviceDelta, 1)
	ppmRat := new(big.Rat).Quo(new(big.Rat).Sub(actual, expected), expected)
	ppmRat.Mul(ppmRat, big.NewRat(ppmScale, 1))

	return int(roundRatAwayFromZero(ppmRat).Int64()), nil
}

// EstimatePPM 用当前窗口两端的观测差分估计整数 ppm。
func (p *SlipPlanner) EstimatePPM() (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.estimatePPMLocked()
}

// PlanWindow 结算当前窗口并返回滑点计划。
func (p *SlipPlanner) PlanWindow() (SlipPlan, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	ppm, err := p.estimatePPMLocked()
	if err != nil {
		return SlipPlan{}, err
	}

	plan := SlipPlan{
		Window: p.windowIndex,
		PPM:    ppm,
		Kind:   SlipNone,
	}
	if ppm == 0 {
		plan.RemainderMicro = p.remainderMicro
		p.settleLocked(plan)
		return plan, nil
	}

	// 余数账户累加本窗贡献（ppm 乘窗口采样数，单位百万分之一采样）。
	totalMicro := p.remainderMicro + int64(ppm)*int64(p.cfg.WindowSamples)
	cumulativeSigned := roundMicroAwayFromZero(totalMicro)
	count := int(absInt64(cumulativeSigned))

	// 超限整窗拒绝：不消费观测、不推进窗口、不动余数与计数。
	if count > p.cfg.MaxSlipsPerWindow {
		p.stats.Rejects++
		return SlipPlan{}, ErrSlipLimit
	}

	if ppm > 0 {
		plan.Kind = SlipDrop
	} else {
		plan.Kind = SlipInsert
	}
	plan.Count = count
	plan.Positions = slipPositions(p.cfg.WindowSamples, count)

	// 取整后剩下的余数结转下一窗口。
	p.remainderMicro = totalMicro - cumulativeSigned*ppmScale
	plan.RemainderMicro = p.remainderMicro

	if plan.Kind == SlipDrop {
		p.stats.SlipsDropped += count
	} else {
		p.stats.SlipsInserted += count
	}

	p.settleLocked(plan)
	return plan, nil
}

// settleLocked 完成一次性窗口结算：终点转为锚点、清空待结算观测、推进窗口。
func (p *SlipPlanner) settleLocked(plan SlipPlan) {
	last := p.pending[len(p.pending)-1]
	p.anchor = last
	p.hasAnchor = true
	p.pending = p.pending[:0]
	p.windowIndex++
	p.stats.Windows++
}

// HotSwap 丢弃切换前的观测，从新设备重新估率。
func (p *SlipPlanner) HotSwap() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.pending = nil
	p.hasAnchor = false
	p.anchor = Observation{}
	p.stats.Swaps++
	return nil
}

// WindowIndex 返回已经结算的窗口数。
func (p *SlipPlanner) WindowIndex() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.windowIndex
}

// PendingObservations 返回当前窗口尚未参与结算的观测数。
func (p *SlipPlanner) PendingObservations() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.pending)
}

// RemainderMicro 返回跨窗口结转的余数账户。
func (p *SlipPlanner) RemainderMicro() int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.remainderMicro
}

// Snapshot 导出观测、窗口与余数状态。
func (p *SlipPlanner) Snapshot() SlipSnapshot {
	p.mu.Lock()
	defer p.mu.Unlock()

	pending := make([]Observation, len(p.pending))
	copy(pending, p.pending)

	return SlipSnapshot{
		Version:        snapshotVersion,
		Config:         p.cfg,
		Anchor:         p.anchor,
		HasAnchor:      p.hasAnchor,
		Pending:        pending,
		WindowIndex:    p.windowIndex,
		RemainderMicro: p.remainderMicro,
		Stats:          p.stats,
	}
}

// Restore 从快照恢复观测、窗口与余数状态。
func (p *SlipPlanner) Restore(snap SlipSnapshot) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if snap.Version != snapshotVersion || snap.Config != p.cfg {
		return ErrSnapshotMismatch
	}

	pending := make([]Observation, len(snap.Pending))
	copy(pending, snap.Pending)

	p.cfg = snap.Config
	p.anchor = snap.Anchor
	p.hasAnchor = snap.HasAnchor
	p.pending = pending
	p.windowIndex = snap.WindowIndex
	p.remainderMicro = snap.RemainderMicro
	p.stats = snap.Stats
	return nil
}

// Stats 返回观测、窗口与滑点计数。
func (p *SlipPlanner) Stats() SlipStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stats
}

// Reset 清空观测、窗口与余数账户。
func (p *SlipPlanner) Reset() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.pending = nil
	p.hasAnchor = false
	p.anchor = Observation{}
	p.windowIndex = 0
	p.remainderMicro = 0
	p.stats = SlipStats{}
	return nil
}

const (
	ppmScale           = int64(1_000_000)
	timeNanosPerSecond = int64(1_000_000_000)
	snapshotVersion    = 1
)

// roundRatAwayFromZero 对有理数做四舍五入，负数保留符号（half away from zero）。
func roundRatAwayFromZero(r *big.Rat) *big.Int {
	sign := r.Num().Sign()
	abs := new(big.Rat).Abs(r)
	num := abs.Num()
	den := abs.Denom()
	q, m := new(big.Int), new(big.Int)
	q.QuoRem(num, den, m)
	twice := new(big.Int).Lsh(m, 1)
	if twice.Cmp(den) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if sign < 0 {
		q.Neg(q)
	}
	return q
}

// roundMicroAwayFromZero 对百万分之一采样单位的整数做四舍五入，保留符号。
func roundMicroAwayFromZero(micro int64) int64 {
	if micro >= 0 {
		return (micro + ppmScale/2) / ppmScale
	}
	return -((-micro + ppmScale/2) / ppmScale)
}

func absInt64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// slipPositions 按窗口起点加半点偏移均匀排布滑点位置。
// 第 i 个位置为 floor((i+0.5)*windowSamples/count)，位置均在窗口内部且互不相邻。
func slipPositions(windowSamples, count int) []int {
	if count <= 0 {
		return nil
	}
	positions := make([]int, count)
	for i := 0; i < count; i++ {
		positions[i] = (2*i + 1) * windowSamples / (2 * count)
	}
	return positions
}
