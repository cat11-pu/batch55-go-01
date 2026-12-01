package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数或配置不满足账本约定。
	ErrInvalidInput = errors.New("invalid input")
	// ErrNoSession 表示还没有登记任何连接。
	ErrNoSession = errors.New("no session opened")
	// ErrAlreadyOpen 表示当前账本已经登记过连接。
	ErrAlreadyOpen = errors.New("connection already opened")
	// ErrStateVersion 表示快照版本不受支持。
	ErrStateVersion = errors.New("unsupported state version")
)

// 版本协商裁决的分类。
const (
	VerdictAccepted  = "accepted"
	VerdictMalformed = "malformed"
	VerdictWrongCID  = "wrong_cid"
	VerdictWrongPeer = "wrong_peer"
	VerdictNoCommon  = "no_common"
	VerdictReplay    = "replay"
	VerdictLate      = "late"
)

// VNConfig 是连接建立前固定的版本策略。
type VNConfig struct {
	CurrentVersion    uint32
	VersionLowerBound uint32
	LocalPriority     []uint32
	DisabledVersions  []uint32
}

// VNReport 是一次版本协商报文的裁决结果。
type VNReport struct {
	Verdict        string
	Selected       uint32
	CurrentVersion uint32
	Candidates     int
}

// VNStats 汇总账本累计的裁决计数。
type VNStats struct {
	Adjudications int
	Malformed     int
	WrongCID      int
	WrongPeer     int
	NoCommon      int
	Replay        int
	Late          int
	Switches      int
}

// VNState 是可导出的协商账本状态。
type VNState struct {
	Version        int
	Peer           string
	TargetCID      string
	Proposed       []uint32
	CurrentVersion uint32
	LowerBound     uint32
	Priority       []uint32
	Disabled       []uint32
	Authenticated  bool
	Switched       bool
	Stats          VNStats
}

// VersionNegotiationGuard 负责连接建立期的版本协商准入。
type VersionNegotiationGuard struct {
	cfg VNConfig
}

// NewVersionNegotiationGuard 按版本策略创建账本。
func NewVersionNegotiationGuard(cfg VNConfig) *VersionNegotiationGuard {
	return &VersionNegotiationGuard{cfg: cfg}
}

// OpenConnection 在发出 Initial 时登记来源、目标 CID 与提议版本集合。
func (g *VersionNegotiationGuard) OpenConnection(peer, targetCID string, proposed []uint32) error {
	return errNotImplemented
}

// OnVersionNegotiation 对到达的版本协商报文做准入裁决。
func (g *VersionNegotiationGuard) OnVersionNegotiation(peer string, packet []byte) (VNReport, error) {
	return VNReport{}, errNotImplemented
}

// MarkAuthenticated 在首个认证包通过后封死版本切换。
func (g *VersionNegotiationGuard) MarkAuthenticated() error {
	return errNotImplemented
}

// CurrentVersion 返回当前生效版本。
func (g *VersionNegotiationGuard) CurrentVersion() uint32 {
	return 0
}

// TargetCID 返回当前 Initial 的目标连接 ID。
func (g *VersionNegotiationGuard) TargetCID() string {
	return ""
}

// Proposed 返回客户端提议过的版本集合。
func (g *VersionNegotiationGuard) Proposed() []uint32 {
	return nil
}

// Authenticated 返回认证标记。
func (g *VersionNegotiationGuard) Authenticated() bool {
	return false
}

// Switched 返回是否已经发生过版本切换。
func (g *VersionNegotiationGuard) Switched() bool {
	return false
}

// AllowedVersions 返回提议集合中不低于下限且未被禁用的版本。
func (g *VersionNegotiationGuard) AllowedVersions() []uint32 {
	return nil
}

// Stats 返回累计计数。
func (g *VersionNegotiationGuard) Stats() VNStats {
	return VNStats{}
}

// Snapshot 导出协商账本。
func (g *VersionNegotiationGuard) Snapshot() (VNState, error) {
	return VNState{}, errNotImplemented
}

// Restore 从快照恢复协商账本。
func (g *VersionNegotiationGuard) Restore(st VNState) error {
	return errNotImplemented
}
