package task

import (
	"errors"
	"math"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示操作与当前状态不匹配。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidConfig 表示房间容量或块长不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrDuplicateParticipant 表示参会者已经登记过。
	ErrDuplicateParticipant = errors.New("participant exists")
	// ErrRoomFull 表示房间已到容量上限。
	ErrRoomFull = errors.New("room full")
	// ErrUnknownParticipant 表示参会者不在房间里。
	ErrUnknownParticipant = errors.New("unknown participant")
	// ErrInvalidGain 表示增益超出允许范围。
	ErrInvalidGain = errors.New("invalid gain")
	// ErrInvalidBlock 表示提交的样本块长度不对。
	ErrInvalidBlock = errors.New("invalid block")
	// ErrOffline 表示参会者当前不在线。
	ErrOffline = errors.New("participant offline")
	// ErrInvalidVersion 表示重连携带的贡献版本超前。
	ErrInvalidVersion = errors.New("invalid version")
	// ErrSnapshotMismatch 表示快照版本或配置与当前房间不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

// RoomConfig 是会议房间的静态配置。
type RoomConfig struct {
	// Capacity 是房间允许的最大参会者数。
	Capacity int
	// BlockSize 是每次渲染的样本数。
	BlockSize int
}

// Participant 描述一位参会者的贡献状态。
type Participant struct {
	ID      string
	GainDB  float64
	Muted   bool
	Online  bool
	Version int
}

// LedgerEntry 是一条贡献变更记录。
type LedgerEntry struct {
	Seq     int
	Source  string
	Version int
	Kind    string
	GainDB  float64
	Muted   bool
}

// ContributionState 是重连方携带的各路贡献版本与增益。
type ContributionState struct {
	Versions map[string]int
	Gains    map[string]float64
	Muted    map[string]bool
}

// MixStats 汇总房间操作计数。
type MixStats struct {
	Registers int
	Renders   int
	Samples   int
	Replays   int
	Rejected  int
}

// RoomSnapshot 是房间状态的可持久化快照。
type RoomSnapshot struct {
	Version      int
	Config       RoomConfig
	Participants map[string]Participant
	Blocks       map[string][]float64
	Ledger       []LedgerEntry
	Order        []string
	Seq          int
}

// MixMinusFeeder 按听者维度生成 N-1 混音。
type MixMinusFeeder struct {
	mu sync.Mutex

	cfg RoomConfig

	participants map[string]Participant
	blocks       map[string][]float64
	ledger       []LedgerEntry
	order        []string
	seq          int

	stats MixStats
}

const snapshotVersion = 1

// NewMixMinusFeeder 按配置创建房间。
func NewMixMinusFeeder(cfg RoomConfig) *MixMinusFeeder {
	return &MixMinusFeeder{
		cfg:          cfg,
		participants: make(map[string]Participant),
		blocks:       make(map[string][]float64),
	}
}

// reject 在持锁状态下累计一次被拒绝的操作。
func (m *MixMinusFeeder) reject(err error) error {
	m.stats.Rejected++
	return err
}

func (m *MixMinusFeeder) validConfig() bool {
	return m.cfg.Capacity > 0 && m.cfg.BlockSize > 0
}

// Register 登记一位参会者。
func (m *MixMinusFeeder) Register(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.validConfig() {
		return m.reject(ErrInvalidConfig)
	}
	if id == "" {
		return m.reject(ErrInvalidInput)
	}
	if _, exists := m.participants[id]; exists {
		return m.reject(ErrDuplicateParticipant)
	}
	if len(m.participants) >= m.cfg.Capacity {
		return m.reject(ErrRoomFull)
	}

	m.participants[id] = Participant{
		ID:      id,
		GainDB:  0,
		Muted:   false,
		Online:  true,
		Version: 0,
	}
	m.order = append(m.order, id)
	m.stats.Registers++
	return nil
}

// Leave 让参会者下线，贡献账本保留。
func (m *MixMinusFeeder) Leave(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	p, ok := m.participants[id]
	if !ok {
		return m.reject(ErrUnknownParticipant)
	}
	p.Online = false
	m.participants[id] = p
	return nil
}

// Reconnect 让参会者带版本上线，返回需要补放的账本条目。
func (m *MixMinusFeeder) Reconnect(id string, carried ContributionState) ([]LedgerEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	p, ok := m.participants[id]
	if !ok {
		return nil, m.reject(ErrUnknownParticipant)
	}
	if p.Online {
		return nil, m.reject(ErrInvalidInput)
	}

	for source, known := range m.participants {
		if carriedVersion, has := carried.Versions[source]; has && carriedVersion > known.Version {
			return nil, m.reject(ErrInvalidVersion)
		}
	}

	replayed := make([]LedgerEntry, 0)
	for _, entry := range m.ledger {
		since, has := carried.Versions[entry.Source]
		if !has {
			since = 0
		}
		if entry.Version > since {
			replayed = append(replayed, entry)
		}
	}

	// 房间账本是当前状态的唯一权威，携带的旧增益/静音一律不得覆盖。
	p.Online = true
	m.participants[id] = p
	m.stats.Replays += len(replayed)
	return replayed, nil
}

// SetGain 设置某路的贡献增益，单位 dB。
func (m *MixMinusFeeder) SetGain(id string, gainDB float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	p, ok := m.participants[id]
	if !ok {
		return m.reject(ErrUnknownParticipant)
	}
	if math.IsNaN(gainDB) || math.IsInf(gainDB, 0) || gainDB < -96 || gainDB > 24 {
		return m.reject(ErrInvalidGain)
	}

	p.GainDB = gainDB
	p.Version++
	m.participants[id] = p
	m.seq++
	m.ledger = append(m.ledger, LedgerEntry{
		Seq:     m.seq,
		Source:  id,
		Version: p.Version,
		Kind:    "gain",
		GainDB:  gainDB,
		Muted:   p.Muted,
	})
	return nil
}

// SetMute 设置某路的贡献静音状态。
func (m *MixMinusFeeder) SetMute(id string, muted bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	p, ok := m.participants[id]
	if !ok {
		return m.reject(ErrUnknownParticipant)
	}
	if p.Muted == muted {
		return nil
	}

	p.Muted = muted
	p.Version++
	m.participants[id] = p
	m.seq++
	m.ledger = append(m.ledger, LedgerEntry{
		Seq:     m.seq,
		Source:  id,
		Version: p.Version,
		Kind:    "mute",
		GainDB:  p.GainDB,
		Muted:   muted,
	})
	return nil
}

// Submit 提交某路本块的样本。
func (m *MixMinusFeeder) Submit(id string, block []float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	p, ok := m.participants[id]
	if !ok {
		return m.reject(ErrUnknownParticipant)
	}
	if !p.Online {
		return m.reject(ErrOffline)
	}
	if len(block) != m.cfg.BlockSize {
		return m.reject(ErrInvalidBlock)
	}

	stored := make([]float64, m.cfg.BlockSize)
	copy(stored, block)
	m.blocks[id] = stored
	return nil
}

// Render 返回某位听者的 N-1 混音块。
func (m *MixMinusFeeder) Render(listener string) ([]float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.participants[listener]; !ok {
		return nil, m.reject(ErrUnknownParticipant)
	}

	mix := make([]float64, m.cfg.BlockSize)
	// 按登记顺序在同一把锁内读取状态与块，保证渲染来自同一时刻。
	for _, id := range m.order {
		if id == listener {
			continue
		}
		p := m.participants[id]
		if !p.Online || p.Muted {
			continue
		}
		block, has := m.blocks[id]
		if !has {
			continue
		}
		scale := math.Pow(10, p.GainDB/20.0)
		for i, sample := range block {
			mix[i] += sample * scale
		}
	}

	m.stats.Renders++
	m.stats.Samples += m.cfg.BlockSize
	return mix, nil
}

// Participant 查询一位参会者的贡献状态。
func (m *MixMinusFeeder) Participant(id string) (Participant, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.participants[id]
	return p, ok
}

// Ledger 返回某路在指定版本之后的账本条目。
func (m *MixMinusFeeder) Ledger(id string, sinceVersion int) ([]LedgerEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.participants[id]; !ok {
		return nil, m.reject(ErrUnknownParticipant)
	}
	entries := make([]LedgerEntry, 0)
	for _, entry := range m.ledger {
		if entry.Source == id && entry.Version > sinceVersion {
			entries = append(entries, entry)
		}
	}
	return entries, nil
}

// Version 返回某路当前的贡献版本。
func (m *MixMinusFeeder) Version(id string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.participants[id].Version
}

// Room 返回已登记人数与容量。
func (m *MixMinusFeeder) Room() (used, capacity int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.participants), m.cfg.Capacity
}

// Snapshot 导出房间状态。
func (m *MixMinusFeeder) Snapshot() RoomSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()

	snap := RoomSnapshot{
		Version:      snapshotVersion,
		Config:       m.cfg,
		Participants: make(map[string]Participant, len(m.participants)),
		Blocks:       make(map[string][]float64, len(m.blocks)),
		Ledger:       make([]LedgerEntry, len(m.ledger)),
		Order:        append([]string(nil), m.order...),
		Seq:          m.seq,
	}
	for id, p := range m.participants {
		snap.Participants[id] = p
	}
	for id, block := range m.blocks {
		snap.Blocks[id] = append([]float64(nil), block...)
	}
	copy(snap.Ledger, m.ledger)
	return snap
}

// Restore 从快照恢复房间状态。
func (m *MixMinusFeeder) Restore(snap RoomSnapshot) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if snap.Version != snapshotVersion || snap.Config.Capacity != m.cfg.Capacity || snap.Config.BlockSize != m.cfg.BlockSize {
		return m.reject(ErrSnapshotMismatch)
	}

	m.participants = make(map[string]Participant, len(snap.Participants))
	for id, p := range snap.Participants {
		m.participants[id] = p
	}
	m.blocks = make(map[string][]float64, len(snap.Blocks))
	for id, block := range snap.Blocks {
		m.blocks[id] = append([]float64(nil), block...)
	}
	m.ledger = make([]LedgerEntry, len(snap.Ledger))
	copy(m.ledger, snap.Ledger)
	m.order = append([]string(nil), snap.Order...)
	m.seq = snap.Seq
	return nil
}

// Stats 返回房间操作计数。
func (m *MixMinusFeeder) Stats() MixStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stats
}
