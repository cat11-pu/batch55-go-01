package task

import (
	"errors"
	"sort"
	"sync"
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
	mu        sync.Mutex
	cfg       TrackerConfig
	spaces    [3]spaceState
	srtt      time.Duration
	rttVar    time.Duration
	received  int
	validated bool
	stats     TrackerStats
}

const snapshotVersion = 1

type spaceState struct {
	sent             map[uint64]SentPacket
	acked            map[uint64]struct{}
	largestAcked     uint64
	hasAck           bool
	lastAckEliciting time.Time
	lastSent         time.Time
	ptoCount         int
	sentBytes        int
}

// NewPtoTracker 按配置创建跟踪器。
func NewPtoTracker(cfg TrackerConfig) *PtoTracker {
	p := &PtoTracker{
		cfg:    cfg,
		srtt:   cfg.InitialRTT,
		rttVar: cfg.InitialRTTVar,
	}
	for i := range p.spaces {
		p.spaces[i].sent = make(map[uint64]SentPacket)
		p.spaces[i].acked = make(map[uint64]struct{})
	}
	return p
}

func validSpace(space uint8) bool {
	return space <= SpaceApp
}

func (p *PtoTracker) amplificationBudgetLocked(space uint8) int {
	if !validSpace(space) {
		return 0
	}
	if p.validated {
		return -1
	}
	factor := p.cfg.AmplificationFactor
	if factor <= 0 {
		return 0
	}
	remaining := factor*p.received - p.spaces[space].sentBytes
	if remaining < 0 {
		return 0
	}
	return remaining
}

// Sent 登记一条已发送报文。
func (p *PtoTracker) Sent(space uint8, pn uint64, now time.Time, size int) error {
	if !validSpace(space) {
		return ErrInvalidSpace
	}
	if size <= 0 {
		return ErrInvalidPacket
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	ss := &p.spaces[space]
	if _, ok := ss.sent[pn]; ok {
		return ErrPacketExists
	}
	if _, ok := ss.acked[pn]; ok {
		return ErrPacketExists
	}

	ss.sent[pn] = SentPacket{PN: pn, SentAt: now, Size: size}
	ss.sentBytes += size
	if ss.lastSent.IsZero() || now.After(ss.lastSent) {
		ss.lastSent = now
	}
	if ss.lastAckEliciting.IsZero() || now.After(ss.lastAckEliciting) {
		ss.lastAckEliciting = now
	}
	p.stats.Sent++
	return nil
}

// Acked 登记一条已确认报文并更新 RTT。
func (p *PtoTracker) Acked(space uint8, pn uint64, now time.Time) error {
	if !validSpace(space) {
		return ErrInvalidSpace
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	ss := &p.spaces[space]
	sp, ok := ss.sent[pn]
	if !ok {
		return ErrUnknownPacket
	}
	delete(ss.sent, pn)
	ss.acked[pn] = struct{}{}
	if !ss.hasAck || pn > ss.largestAcked {
		ss.largestAcked = pn
	}
	ss.hasAck = true

	if sample := now.Sub(sp.SentAt); sample >= 0 {
		delta := p.srtt - sample
		if delta < 0 {
			delta = -delta
		}
		p.rttVar = (3*p.rttVar + delta) / 4
		p.srtt = (7*p.srtt + sample) / 8
	}

	ss.ptoCount = 0
	if len(ss.sent) > 0 {
		ss.lastAckEliciting = now
	}
	if space == SpaceHandshake {
		p.validated = true
	}
	p.stats.Acked++
	return nil
}

// Received 累加对端已收字节，用于抗放大额度。
func (p *PtoTracker) Received(n int) error {
	if n < 0 {
		return ErrInvalidPacket
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.received += n
	return nil
}

// MarkValidated 把地址标记为已验证。
func (p *PtoTracker) MarkValidated() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.validated = true
}

func (p *PtoTracker) ptoBaseLocked() time.Duration {
	return p.srtt + 4*p.rttVar
}

func (p *PtoTracker) timeThresholdLocked() time.Duration {
	num := p.cfg.TimeThresholdNum
	den := p.cfg.TimeThresholdDen
	if den <= 0 {
		return 0
	}
	return p.ptoBaseLocked() * time.Duration(num) / time.Duration(den)
}

func (p *PtoTracker) ptoDelayLocked(backoff int) time.Duration {
	base := p.ptoBaseLocked()
	if base < 0 {
		base = 0
	}
	max := p.cfg.MaxPTO
	if max <= 0 {
		max = 60 * time.Second
	}
	delay := base
	for i := 0; i < backoff; i++ {
		if delay == 0 {
			return 0
		}
		if delay >= max || delay > max/2 {
			return max
		}
		delay *= 2
	}
	if delay > max {
		return max
	}
	return delay
}

func (p *PtoTracker) deadlineLocked(space uint8, now time.Time) time.Time {
	ss := &p.spaces[space]
	anchor := ss.lastAckEliciting
	if anchor.IsZero() {
		anchor = ss.lastSent
	}
	if anchor.IsZero() {
		anchor = now
	}
	return anchor.Add(p.ptoDelayLocked(ss.ptoCount))
}

// Detect 按包阈值与时间阈值判定某个空间的丢失报文。
func (p *PtoTracker) Detect(space uint8, now time.Time) (LossReport, error) {
	if !validSpace(space) {
		return LossReport{}, ErrInvalidSpace
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	ss := &p.spaces[space]
	report := LossReport{Space: space, HasAck: ss.hasAck, LargestAcked: ss.largestAcked}
	if !ss.hasAck {
		return report, nil
	}

	packetThreshold := p.cfg.PacketThreshold
	timeThreshold := p.timeThresholdLocked()
	var lost []uint64

	for pn, sp := range ss.sent {
		isLost := false
		if packetThreshold > 0 && pn <= ss.largestAcked &&
			ss.largestAcked-pn >= uint64(packetThreshold) {
			isLost = true
		}
		if !isLost && now.Sub(sp.SentAt) > timeThreshold {
			isLost = true
		}
		if isLost {
			lost = append(lost, pn)
		}
	}

	sort.Slice(lost, func(i, j int) bool { return lost[i] < lost[j] })
	for _, pn := range lost {
		delete(ss.sent, pn)
	}
	p.stats.Lost += len(lost)
	report.Lost = lost
	return report, nil
}

// NextDeadline 返回下一次 PTO 的绝对截止时刻。
func (p *PtoTracker) NextDeadline(now time.Time) time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()

	var earliest time.Time
	for space := range p.spaces {
		ss := &p.spaces[space]
		if len(ss.sent) == 0 {
			continue
		}
		deadline := p.deadlineLocked(uint8(space), now)
		if earliest.IsZero() || deadline.Before(earliest) {
			earliest = deadline
		}
	}
	return earliest
}

// OnTimeout 处理一次 PTO 到期并给出探测动作。
func (p *PtoTracker) OnTimeout(now time.Time) (PtoAction, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	chosen := -1
	var chosenDeadline time.Time
	for space := range p.spaces {
		ss := &p.spaces[space]
		if len(ss.sent) == 0 {
			continue
		}
		deadline := p.deadlineLocked(uint8(space), now)
		if chosen < 0 || deadline.Before(chosenDeadline) {
			chosen = space
			chosenDeadline = deadline
		}
	}
	if chosen < 0 {
		return PtoAction{}, ErrNoInFlight
	}

	space := uint8(chosen)
	ss := &p.spaces[space]
	budget := p.amplificationBudgetLocked(space)
	if !p.validated && budget <= 0 {
		return PtoAction{Space: space, AmplificationRemaining: budget}, ErrAmplificationLimited
	}

	ss.ptoCount++
	ss.lastAckEliciting = now
	deadline := now.Add(p.ptoDelayLocked(ss.ptoCount))

	const probeCount = 2
	p.stats.PTO++
	p.stats.Probes += probeCount
	return PtoAction{
		Space:                  space,
		ProbeCount:             probeCount,
		Backoff:                ss.ptoCount,
		Deadline:               deadline,
		AmplificationRemaining: budget,
	}, nil
}

// AmplificationBudget 返回某空间剩余可发字节，已验证地址返回 -1。
func (p *PtoTracker) AmplificationBudget(space uint8) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.amplificationBudgetLocked(space)
}

// AckRange 返回某空间已确认报文号的最小值与最大值。
func (p *PtoTracker) AckRange(space uint8) (uint64, uint64) {
	if !validSpace(space) {
		return 0, 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	ss := &p.spaces[space]
	if len(ss.acked) == 0 {
		return 0, 0
	}
	var lo, hi uint64
	first := true
	for pn := range ss.acked {
		if first {
			lo, hi = pn, pn
			first = false
			continue
		}
		if pn < lo {
			lo = pn
		}
		if pn > hi {
			hi = pn
		}
	}
	return lo, hi
}

// Snapshot 导出三个空间、RTT、额度与计数。
func (p *PtoTracker) Snapshot() (TrackerState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	state := TrackerState{
		Version:   snapshotVersion,
		SRTT:      p.srtt,
		RTTVar:    p.rttVar,
		Received:  p.received,
		Validated: p.validated,
		Stats:     p.stats,
		Spaces:    make([]SpaceState, 0, len(p.spaces)),
	}

	for space := range p.spaces {
		ss := &p.spaces[space]
		sent := make([]SentPacket, 0, len(ss.sent))
		for _, sp := range ss.sent {
			sent = append(sent, sp)
		}
		sort.Slice(sent, func(i, j int) bool { return sent[i].PN < sent[j].PN })

		acked := make([]uint64, 0, len(ss.acked))
		for pn := range ss.acked {
			acked = append(acked, pn)
		}
		sort.Slice(acked, func(i, j int) bool { return acked[i] < acked[j] })

		state.Spaces = append(state.Spaces, SpaceState{
			Space:            uint8(space),
			Sent:             sent,
			Acked:            acked,
			LargestAcked:     ss.largestAcked,
			HasAck:           ss.hasAck,
			LastAckEliciting: ss.lastAckEliciting,
			LastSent:         ss.lastSent,
			PTOCount:         ss.ptoCount,
			SentBytes:        ss.sentBytes,
		})
	}
	return state, nil
}

// Restore 原子恢复三个空间、RTT、额度与计数。
func (p *PtoTracker) Restore(s TrackerState) error {
	if s.Version != snapshotVersion {
		return ErrSnapshotVersion
	}

	var spaces [3]spaceState
	for i := range spaces {
		spaces[i].sent = make(map[uint64]SentPacket)
		spaces[i].acked = make(map[uint64]struct{})
	}
	seen := make(map[uint8]bool)

	for _, raw := range s.Spaces {
		if !validSpace(raw.Space) {
			return ErrInvalidSpace
		}
		if seen[raw.Space] {
			return ErrPacketExists
		}
		seen[raw.Space] = true
		ss := &spaces[raw.Space]
		ss.ptoCount = raw.PTOCount
		if ss.ptoCount < 0 {
			ss.ptoCount = 0
		}
		ss.sentBytes = raw.SentBytes
		if ss.sentBytes < 0 {
			ss.sentBytes = 0
		}

		for _, sp := range raw.Sent {
			if sp.Size <= 0 {
				return ErrInvalidPacket
			}
			if _, ok := ss.sent[sp.PN]; ok {
				return ErrPacketExists
			}
			ss.sent[sp.PN] = sp
			if !sp.SentAt.IsZero() && (ss.lastSent.IsZero() || sp.SentAt.After(ss.lastSent)) {
				ss.lastSent = sp.SentAt
			}
		}
		for _, pn := range raw.Acked {
			if _, ok := ss.acked[pn]; ok {
				return ErrPacketExists
			}
			ss.acked[pn] = struct{}{}
		}
		for pn := range ss.sent {
			if _, ok := ss.acked[pn]; ok {
				return ErrPacketExists
			}
		}

		if len(ss.acked) > 0 {
			ss.hasAck = true
			for pn := range ss.acked {
				if pn > ss.largestAcked {
					ss.largestAcked = pn
				}
			}
		} else {
			ss.hasAck = false
			ss.largestAcked = 0
		}

		ss.lastAckEliciting = raw.LastAckEliciting
		ss.lastSent = raw.LastSent
		if ss.lastSent.IsZero() {
			for _, sp := range ss.sent {
				if !sp.SentAt.IsZero() && (ss.lastSent.IsZero() || sp.SentAt.After(ss.lastSent)) {
					ss.lastSent = sp.SentAt
				}
			}
		}
		if ss.lastAckEliciting.IsZero() {
			ss.lastAckEliciting = ss.lastSent
		}
	}

	if s.Received < 0 {
		return ErrInvalidPacket
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.spaces = spaces
	p.srtt = s.SRTT
	p.rttVar = s.RTTVar
	p.received = s.Received
	p.validated = s.Validated
	p.stats = s.Stats
	return nil
}

// Stats 返回累计计数。
func (p *PtoTracker) Stats() TrackerStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stats
}
