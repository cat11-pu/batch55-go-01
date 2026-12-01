package task

import (
	"errors"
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

// NewMixMinusFeeder 按配置创建房间。
func NewMixMinusFeeder(cfg RoomConfig) *MixMinusFeeder {
	return &MixMinusFeeder{cfg: cfg}
}

// Register 登记一位参会者。
func (m *MixMinusFeeder) Register(id string) error {
	return errNotImplemented
}

// Leave 让参会者下线，贡献账本保留。
func (m *MixMinusFeeder) Leave(id string) error {
	return errNotImplemented
}

// Reconnect 让参会者带版本上线，返回需要补放的账本条目。
func (m *MixMinusFeeder) Reconnect(id string, carried ContributionState) ([]LedgerEntry, error) {
	return nil, errNotImplemented
}

// SetGain 设置某路的贡献增益，单位 dB。
func (m *MixMinusFeeder) SetGain(id string, gainDB float64) error {
	return errNotImplemented
}

// SetMute 设置某路的贡献静音状态。
func (m *MixMinusFeeder) SetMute(id string, muted bool) error {
	return errNotImplemented
}

// Submit 提交某路本块的样本。
func (m *MixMinusFeeder) Submit(id string, block []float64) error {
	return errNotImplemented
}

// Render 返回某位听者的 N-1 混音块。
func (m *MixMinusFeeder) Render(listener string) ([]float64, error) {
	return nil, errNotImplemented
}

// Participant 查询一位参会者的贡献状态。
func (m *MixMinusFeeder) Participant(id string) (Participant, bool) {
	return Participant{}, false
}

// Ledger 返回某路在指定版本之后的账本条目。
func (m *MixMinusFeeder) Ledger(id string, sinceVersion int) ([]LedgerEntry, error) {
	return nil, errNotImplemented
}

// Version 返回某路当前的贡献版本。
func (m *MixMinusFeeder) Version(id string) int {
	return 0
}

// Room 返回已登记人数与容量。
func (m *MixMinusFeeder) Room() (used, capacity int) {
	return 0, 0
}

// Snapshot 导出房间状态。
func (m *MixMinusFeeder) Snapshot() RoomSnapshot {
	return RoomSnapshot{}
}

// Restore 从快照恢复房间状态。
func (m *MixMinusFeeder) Restore(snap RoomSnapshot) error {
	return errNotImplemented
}

// Stats 返回房间操作计数。
func (m *MixMinusFeeder) Stats() MixStats {
	return MixStats{}
}
