package task

import (
	"errors"
	"math"
	"sync"
)

var (
	// ErrInvalidConfig 表示锚点窗口、tick 时长或跳变阈值不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrTimestampRegression 表示媒体时间戳没有前进。
	ErrTimestampRegression = errors.New("timestamp regression")
	// ErrNoAnchor 表示还没有任何观测锚点。
	ErrNoAnchor = errors.New("no anchor")
	// ErrSnapshotMismatch 表示快照版本或配置与当前实例不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

// BridgeConfig 是时钟桥的静态配置。
type BridgeConfig struct {
	// WindowSize 是锚点窗口容量。
	WindowSize int
	// TickNanos 是一个媒体 tick 对应的标称纳秒数。
	TickNanos int64
	// JumpTicks 是判定跳变的 tick 阈值。
	JumpTicks int64
}

// Anchor 是一条观测锚点。
type Anchor struct {
	Seq       int
	Raw       uint32
	Unwrapped int64
	HostNanos int64
	Segment   int
}

// ClockPoint 是一次观测的换算结果。
type ClockPoint struct {
	Seq       int
	Raw       uint32
	Unwrapped int64
	HostNanos int64
	Segment   int
	DriftRate float64
}

// BridgeStats 汇总观测与分段计数。
type BridgeStats struct {
	Observations int
	Wraps        int
	Jumps        int
	Segments     int
	Reanchors    int
}

// BridgeSnapshot 是锚点窗口与分段状态的可持久化快照。
type BridgeSnapshot struct {
	Version  int
	Config   BridgeConfig
	Anchors  []Anchor
	LastRaw  uint32
	HasLast  bool
	Epoch    int64
	Segment  int
	Seq      int
	Last     ClockPoint
	HasPoint bool
}

// MediaClockBridge 把 32 位媒体时间戳换算成主机单调时钟。
type MediaClockBridge struct {
	mu sync.Mutex

	cfg BridgeConfig

	anchors  []Anchor
	hasLast  bool
	lastRaw  uint32
	epoch    int64
	segment  int
	seq      int
	lastHost int64
	last     ClockPoint
	hasPoint bool

	stats BridgeStats
}

// NewMediaClockBridge 按配置创建时钟桥。
func NewMediaClockBridge(cfg BridgeConfig) *MediaClockBridge {
	b := &MediaClockBridge{cfg: cfg}
	if validConfig(cfg) {
		capacity := cfg.WindowSize
		if capacity > 64 {
			capacity = 64
		}
		b.anchors = make([]Anchor, 0, capacity)
	}
	return b
}

// Observe 记录一次观测并返回换算后的主机时间。
func (b *MediaClockBridge) Observe(rawTS uint32, hostNanos int64) (ClockPoint, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if !validConfig(b.cfg) {
		return ClockPoint{}, ErrInvalidConfig
	}

	if !b.hasLast {
		point := b.appendFirstLocked(rawTS, hostNanos)
		return point, nil
	}

	diff := int32(rawTS - b.lastRaw)
	if diff <= 0 {
		return ClockPoint{}, ErrTimestampRegression
	}

	if int64(diff) > b.cfg.JumpTicks {
		return b.reanchorLocked(rawTS, hostNanos, true), nil
	}

	previous := b.anchors[len(b.anchors)-1]
	unwrapped := b.nextUnwrappedLocked(rawTS, diff)
	if rawTS < b.lastRaw {
		b.stats.Wraps++
	}

	b.seq++
	b.appendAnchorLocked(Anchor{
		Seq:       b.seq,
		Raw:       rawTS,
		Unwrapped: unwrapped,
		HostNanos: hostNanos,
		Segment:   b.segment,
	})

	rate := b.driftRateLocked()
	host := projectHost(previous.HostNanos, rate, int64(diff))
	host = strictlyAfter(host, b.lastHost)
	point := ClockPoint{
		Seq:       b.seq,
		Raw:       rawTS,
		Unwrapped: unwrapped,
		HostNanos: host,
		Segment:   b.segment,
		DriftRate: rate,
	}
	b.hasLast = true
	b.lastRaw = rawTS
	b.lastHost = host
	b.last = point
	b.hasPoint = true
	b.stats.Observations++
	b.stats.Segments = b.segment

	return point, nil
}

// Translate 只做换算，不新增锚点。
func (b *MediaClockBridge) Translate(rawTS uint32) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if !validConfig(b.cfg) {
		return 0, ErrInvalidConfig
	}
	if !b.hasLast || len(b.anchors) == 0 {
		return 0, ErrNoAnchor
	}

	diff := int32(rawTS - b.lastRaw)
	if diff <= 0 {
		return 0, ErrTimestampRegression
	}

	last := b.anchors[len(b.anchors)-1]
	host := projectHost(last.HostNanos, b.driftRateLocked(), int64(diff))
	return strictlyAfter(host, b.lastHost), nil
}

// Anchors 返回当前窗口内的锚点副本。
func (b *MediaClockBridge) Anchors() []Anchor {
	b.mu.Lock()
	defer b.mu.Unlock()

	out := make([]Anchor, len(b.anchors))
	copy(out, b.anchors)
	return out
}

// DriftRate 返回当前漂移率，单位纳秒每 tick。
func (b *MediaClockBridge) DriftRate() float64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.driftRateLocked()
}

// Segment 返回当前分段序号。
func (b *MediaClockBridge) Segment() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.segment
}

// LastPoint 返回最近一次观测的换算结果。
func (b *MediaClockBridge) LastPoint() (ClockPoint, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.last, b.hasPoint
}

// Reanchor 强制开始新分段并写入一条锚点。
func (b *MediaClockBridge) Reanchor(rawTS uint32, hostNanos int64) (ClockPoint, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if !validConfig(b.cfg) {
		return ClockPoint{}, ErrInvalidConfig
	}

	point := b.reanchorLocked(rawTS, hostNanos, false)
	b.stats.Reanchors++
	return point, nil
}

// Reset 清空锚点与分段状态。
func (b *MediaClockBridge) Reset() error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if cap(b.anchors) > 0 {
		b.anchors = b.anchors[:0]
	} else {
		b.anchors = nil
	}
	b.hasLast = false
	b.lastRaw = 0
	b.epoch = 0
	b.segment = 0
	b.seq = 0
	b.lastHost = 0
	b.last = ClockPoint{}
	b.hasPoint = false
	b.stats = BridgeStats{}
	return nil
}

// Snapshot 导出锚点窗口与分段状态。
func (b *MediaClockBridge) Snapshot() BridgeSnapshot {
	b.mu.Lock()
	defer b.mu.Unlock()

	anchors := make([]Anchor, len(b.anchors))
	copy(anchors, b.anchors)
	return BridgeSnapshot{
		Version:  1,
		Config:   b.cfg,
		Anchors:  anchors,
		LastRaw:  b.lastRaw,
		HasLast:  b.hasLast,
		Epoch:    b.epoch,
		Segment:  b.segment,
		Seq:      b.seq,
		Last:     b.last,
		HasPoint: b.hasPoint,
	}
}

// Restore 从快照恢复锚点窗口与分段状态。
func (b *MediaClockBridge) Restore(snap BridgeSnapshot) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if snap.Version != 1 || snap.Config != b.cfg {
		return ErrSnapshotMismatch
	}
	if len(snap.Anchors) > b.cfg.WindowSize {
		return ErrSnapshotMismatch
	}
	if snap.HasLast != (len(snap.Anchors) > 0) {
		return ErrSnapshotMismatch
	}
	if snap.HasPoint && !snap.HasLast {
		return ErrSnapshotMismatch
	}
	if snap.HasLast {
		last := snap.Anchors[len(snap.Anchors)-1]
		if last.Raw != snap.LastRaw || last.Segment != snap.Segment {
			return ErrSnapshotMismatch
		}
	}

	b.anchors = make([]Anchor, len(snap.Anchors))
	copy(b.anchors, snap.Anchors)
	b.hasLast = snap.HasLast
	b.lastRaw = snap.LastRaw
	b.epoch = snap.Epoch
	b.segment = snap.Segment
	b.seq = snap.Seq
	b.last = snap.Last
	b.hasPoint = snap.HasPoint
	if snap.HasPoint {
		b.lastHost = snap.Last.HostNanos
	} else if len(b.anchors) > 0 {
		b.lastHost = b.anchors[len(b.anchors)-1].HostNanos
	} else {
		b.lastHost = 0
	}

	b.stats = BridgeStats{Segments: snap.Segment}
	return nil
}

// Stats 返回观测与分段计数。
func (b *MediaClockBridge) Stats() BridgeStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.stats
}

func validConfig(cfg BridgeConfig) bool {
	return cfg.WindowSize >= 2 && cfg.TickNanos > 0 && cfg.JumpTicks > 0
}

func (b *MediaClockBridge) appendFirstLocked(rawTS uint32, hostNanos int64) ClockPoint {
	b.anchors = append(b.anchors, Anchor{
		Seq:       1,
		Raw:       rawTS,
		Unwrapped: int64(rawTS),
		HostNanos: hostNanos,
		Segment:   1,
	})
	b.hasLast = true
	b.lastRaw = rawTS
	b.epoch = 0
	b.segment = 1
	b.seq = 1
	b.lastHost = hostNanos

	point := ClockPoint{
		Seq:       1,
		Raw:       rawTS,
		Unwrapped: int64(rawTS),
		HostNanos: hostNanos,
		Segment:   1,
		DriftRate: float64(b.cfg.TickNanos),
	}
	b.last = point
	b.hasPoint = true
	b.stats.Observations = 1
	b.stats.Segments = 1
	return point
}

func (b *MediaClockBridge) reanchorLocked(rawTS uint32, hostNanos int64, jump bool) ClockPoint {
	var unwrapped int64
	if b.hasLast {
		diff := int32(rawTS - b.lastRaw)
		if diff > 0 {
			unwrapped = b.nextUnwrappedLocked(rawTS, diff)
			if rawTS < b.lastRaw {
				b.stats.Wraps++
			}
		} else {
			b.epoch = 0
			unwrapped = int64(rawTS)
		}
		b.segment++
	} else {
		b.epoch = 0
		b.segment = 1
		unwrapped = int64(rawTS)
	}

	b.anchors = b.anchors[:0]
	b.seq++
	b.appendAnchorLocked(Anchor{
		Seq:       b.seq,
		Raw:       rawTS,
		Unwrapped: unwrapped,
		HostNanos: hostNanos,
		Segment:   b.segment,
	})
	b.hasLast = true
	b.lastRaw = rawTS
	b.lastHost = hostNanos

	point := ClockPoint{
		Seq:       b.seq,
		Raw:       rawTS,
		Unwrapped: unwrapped,
		HostNanos: hostNanos,
		Segment:   b.segment,
		DriftRate: float64(b.cfg.TickNanos),
	}
	b.last = point
	b.hasPoint = true
	b.stats.Segments = b.segment
	if jump {
		b.stats.Jumps++
		b.stats.Observations++
	}
	return point
}

func (b *MediaClockBridge) nextUnwrappedLocked(rawTS uint32, diff int32) int64 {
	if rawTS < b.lastRaw {
		b.epoch++
	}
	return b.epoch*(int64(1)<<32) + int64(rawTS)
}

func (b *MediaClockBridge) appendAnchorLocked(anchor Anchor) {
	if len(b.anchors) < b.cfg.WindowSize {
		b.anchors = append(b.anchors, anchor)
		return
	}
	copy(b.anchors, b.anchors[1:])
	b.anchors[len(b.anchors)-1] = anchor
}

func (b *MediaClockBridge) driftRateLocked() float64 {
	switch len(b.anchors) {
	case 0:
		return 0
	case 1:
		return float64(b.cfg.TickNanos)
	}

	originX := b.anchors[0].Unwrapped
	originY := b.anchors[0].HostNanos
	n := float64(len(b.anchors))

	var sumX, sumY float64
	for _, anchor := range b.anchors {
		sumX += float64(anchor.Unwrapped - originX)
		sumY += float64(anchor.HostNanos - originY)
	}
	meanX := sumX / n
	meanY := sumY / n

	var covariance, variance float64
	for _, anchor := range b.anchors {
		x := float64(anchor.Unwrapped-originX) - meanX
		y := float64(anchor.HostNanos-originY) - meanY
		covariance += x * y
		variance += x * x
	}
	if variance == 0 {
		return float64(b.cfg.TickNanos)
	}

	rate := covariance / variance
	if math.IsNaN(rate) || math.IsInf(rate, 0) {
		return float64(b.cfg.TickNanos)
	}
	return rate
}

func projectHost(host int64, rate float64, diff int64) int64 {
	delta := rate * float64(diff)
	if math.IsNaN(delta) || delta <= 0 {
		return host
	}
	if delta >= float64(math.MaxInt64) {
		return math.MaxInt64
	}
	return host + int64(delta)
}

func strictlyAfter(candidate, previous int64) int64 {
	if candidate > previous {
		return candidate
	}
	if previous < math.MaxInt64 {
		return previous + 1
	}
	return previous
}
