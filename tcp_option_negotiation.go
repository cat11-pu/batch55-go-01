package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数缺失或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrHandshakeOrder 表示本地 SYN 还没发出就应用了对端选项。
	ErrHandshakeOrder = errors.New("handshake order violated")
	// ErrAlreadyApplied 表示对端选项已经协商过一次。
	ErrAlreadyApplied = errors.New("peer options already applied")
	// ErrTimestampsOff 表示时间戳没有双向启用，不能做接收侧判定。
	ErrTimestampsOff = errors.New("timestamps not negotiated")
	// ErrTimestampStale 表示 TSval 被接收侧判为过期。
	ErrTimestampStale = errors.New("timestamp stale")
	// ErrSackNotOffered 表示该方向的 SACK 没有在握手中声明。
	ErrSackNotOffered = errors.New("sack not offered")
	// ErrTimestampsRequired 表示对外转发重复段之前必须先启用时间戳。
	ErrTimestampsRequired = errors.New("timestamps required")
)

// OptionConfig 保存本地握手能力与出口链路参数。
type OptionConfig struct {
	LocalMSS        int
	OutboundMTU     int
	LocalWScale     int
	SACKRequested   bool
	TimestampWanted bool
}

// SynOptions 是 SYN 段携带的选项集合，MSS 为 0 表示缺失。
type SynOptions struct {
	MSS           int
	WScale        int
	HasWScale     bool
	HasTimestamps bool
	SACKPermitted bool
}

// Negotiated 是握手完成后实际生效的选项。
type Negotiated struct {
	MSS          int
	ScaleEnabled bool
	WScale       uint8
	Timestamps   bool
	SackOut      bool
	SackIn       bool
}

// Verdict 是一次接收侧时间戳检查的结论。
type Verdict struct {
	Accepted  bool
	Reason    string
	TSval     uint32
	LastTSval uint32
	SeenAt    time.Time
}

// OptionStats 汇总协商与接收侧判定计数。
type OptionStats struct {
	Offers      int
	Applies     int
	Accepted    int
	Rejected    int
	SackEnabled int
}

// OptionState 是可持久化的协商与门禁状态。
type OptionState struct {
	Version     int
	Config      OptionConfig
	Negotiated  Negotiated
	Applied     bool
	LastTSval   uint32
	HaveTSval   bool
	LastSeen    time.Time
	SackOut     bool
	SackIn      bool
	Offers      int
	Applies     int
	Accepted    int
	Rejected    int
	SackEnables int
}

// OptionNegotiator 负责一次握手内的选项收窄与接收侧时间戳门禁。
type OptionNegotiator struct {
	cfg OptionConfig
}

// NewOptionNegotiator 按本地能力创建协商器。
func NewOptionNegotiator(cfg OptionConfig) *OptionNegotiator {
	return &OptionNegotiator{cfg: cfg}
}

// Offer 返回本地 SYN 要携带的选项。
func (n *OptionNegotiator) Offer() SynOptions {
	return SynOptions{}
}

// ApplyPeer 收窄本地与对端能力并返回生效选项。
func (n *OptionNegotiator) ApplyPeer(syn SynOptions) (Negotiated, error) {
	return Negotiated{}, errNotImplemented
}

// Current 返回当前生效的选项。
func (n *OptionNegotiator) Current() Negotiated {
	return Negotiated{}
}

// EffectiveMSS 返回生效的 MSS。
func (n *OptionNegotiator) EffectiveMSS() int {
	return 0
}

// EncodeScale 按生效移位换算通告窗口。
func (n *OptionNegotiator) EncodeScale(window uint32) uint32 {
	return 0
}

// CheckTimestamp 对到达段的 TSval 做接收侧判定。
func (n *OptionNegotiator) CheckTimestamp(tsval uint32, now time.Time) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// EnableSack 按方向启用 SACK 区块转发或接收。
func (n *OptionNegotiator) EnableSack(dir int) error {
	return errNotImplemented
}

// SackDirections 返回两个方向当前的 SACK 启用状态。
func (n *OptionNegotiator) SackDirections() (bool, bool) {
	return false, false
}

// Stats 返回累计计数。
func (n *OptionNegotiator) Stats() OptionStats {
	return OptionStats{}
}

// Snapshot 导出协商状态。
func (n *OptionNegotiator) Snapshot() (OptionState, error) {
	return OptionState{}, errNotImplemented
}

// Restore 从快照恢复协商状态。
func (n *OptionNegotiator) Restore(s OptionState) error {
	return errNotImplemented
}
