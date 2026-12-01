package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数缺失或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownUser 表示账户还没有配置口令。
	ErrUnknownUser = errors.New("unknown user")
	// ErrClientFirstInvalid 表示 client-first 消息格式不符合约定。
	ErrClientFirstInvalid = errors.New("client first invalid")
	// ErrUnknownSession 表示会话标识不存在。
	ErrUnknownSession = errors.New("unknown session")
	// ErrSessionClosed 表示会话已经终结，不能再提交消息。
	ErrSessionClosed = errors.New("session closed")
	// ErrSessionExpired 表示会话超过存活时间。
	ErrSessionExpired = errors.New("session expired")
	// ErrClientFinalInvalid 表示 client-final 消息格式不符合约定。
	ErrClientFinalInvalid = errors.New("client final invalid")
	// ErrNonceMismatch 表示 client-final 里的 nonce 不是服务端 nonce 的延伸。
	ErrNonceMismatch = errors.New("nonce mismatch")
	// ErrChannelBindingMismatch 表示 client-final 的通道绑定声明与会话协商不符。
	ErrChannelBindingMismatch = errors.New("channel binding mismatch")
	// ErrProofInvalid 表示 client proof 校验没有通过。
	ErrProofInvalid = errors.New("proof invalid")
)

// ScramConfig 保存握手实例的迭代数、会话存活时间与时钟。
type ScramConfig struct {
	Iterations     int
	SessionTTL     time.Duration
	ChannelBinding string
	Now            func() time.Time
}

// ScramOffer 是 Start 返回给客户端的服务端首包。
type ScramOffer struct {
	SessionID   string
	User        string
	ServerNonce string
	Salt        string
	Iterations  int
}

// ScramFinish 是 Continue 校验通过后返回的服务端签名。
type ScramFinish struct {
	SessionID       string
	User            string
	ServerSignature string
}

// SessionInfo 描述一条握手会话的当前状态。
type SessionInfo struct {
	ID          string
	User        string
	ClientNonce string
	ServerNonce string
	State       string
	CreatedAt   time.Time
	ExpiresAt   time.Time
}

// ScramStats 汇总会话计数。
type ScramStats struct {
	Created  int
	Finished int
	Aborted  int
	Rejected int
	Active   int
}

// UserRecord 是账户口令派生出的可持久化材料。
type UserRecord struct {
	Salt       string
	Iterations int
	StoredKey  string
	ServerKey  string
}

// SessionRecord 是一条可持久化的会话记录。
type SessionRecord struct {
	ID          string
	User        string
	ClientNonce string
	ServerNonce string
	ClientFirst string
	State       string
	CreatedAt   time.Time
	ExpiresAt   time.Time
}

// ScramSnapshot 是账户材料与会话表的可持久化快照。
type ScramSnapshot struct {
	Version  int
	Users    map[string]UserRecord
	Sessions map[string]SessionRecord
}

// ScramHandshake 承载 SCRAM-SHA-256 的服务端会话表。
type ScramHandshake struct {
	cfg ScramConfig
}

// NewScramHandshake 按实例配置创建握手服务。
func NewScramHandshake(cfg ScramConfig) *ScramHandshake {
	return &ScramHandshake{cfg: cfg}
}

// SetPassword 为账户登记口令派生的材料。
func (h *ScramHandshake) SetPassword(user, password string) error {
	return errNotImplemented
}

// SetChannelBinding 设置会话协商的通道绑定模式。
func (h *ScramHandshake) SetChannelBinding(mode string) error {
	return errNotImplemented
}

// Start 处理 client-first 并返回服务端首包。
func (h *ScramHandshake) Start(user, clientFirst string) (ScramOffer, error) {
	return ScramOffer{}, errNotImplemented
}

// Continue 处理 client-final 并返回服务端签名。
func (h *ScramHandshake) Continue(sessionID, clientFinal string) (ScramFinish, error) {
	return ScramFinish{}, errNotImplemented
}

// Abort 主动终止一条尚未完成的会话。
func (h *ScramHandshake) Abort(sessionID string) error {
	return errNotImplemented
}

// SessionState 查询一条会话的当前状态。
func (h *ScramHandshake) SessionState(sessionID string) (SessionInfo, bool) {
	return SessionInfo{}, false
}

// SessionCount 返回仍处于 started 状态的会话数量。
func (h *ScramHandshake) SessionCount() int {
	return 0
}

// Sweep 清理超过存活时间的会话并返回清理数量。
func (h *ScramHandshake) Sweep() int {
	return 0
}

// Stats 返回会话计数。
func (h *ScramHandshake) Stats() ScramStats {
	return ScramStats{}
}

// Snapshot 导出账户材料与会话表。
func (h *ScramHandshake) Snapshot() ScramSnapshot {
	return ScramSnapshot{}
}

// Restore 从快照恢复账户材料与会话表。
func (h *ScramHandshake) Restore(snap ScramSnapshot) error {
	return errNotImplemented
}
