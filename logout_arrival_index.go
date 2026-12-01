package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数缺失或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDuplicateIssuer 表示发行方已经登记过。
	ErrDuplicateIssuer = errors.New("issuer exists")
	// ErrUnknownIssuer 表示发行方没有登记。
	ErrUnknownIssuer = errors.New("unknown issuer")
	// ErrSessionExists 表示会话标识已经存在。
	ErrSessionExists = errors.New("session exists")
	// ErrSessionLoggedOut 表示会话在建的时候就命中了墓碑，直接进入撤销态。
	ErrSessionLoggedOut = errors.New("session logged out")
)

// IssuerInfo 描述一个后通道登出发行方。
type IssuerInfo struct {
	Issuer       string
	RegisteredAt time.Time
}

// LogoutToken 是一条后通道登出令牌里与索引相关的字段。
type LogoutToken struct {
	Issuer   string
	JTI      string
	SID      string
	Sub      string
	IssuedAt time.Time
}

// ApplyResult 是一次登出落地的结论。
type ApplyResult struct {
	Applied         bool
	Replayed        bool
	RevokedSessions int
	Tombstones      []string
}

// SessionStatus 描述一个会话的当前状态。
type SessionStatus struct {
	SessionID string
	Issuer    string
	SID       string
	Subject   string
	State     string
	CreatedAt time.Time
	RevokedAt time.Time
}

// TombstoneInfo 描述一条墓碑。
type TombstoneInfo struct {
	Key        string
	JTI        string
	Issuer     string
	RecordedAt time.Time
	Hits       int
}

// AuditEntry 是一条落地的审计记录。
type AuditEntry struct {
	JTI             string
	Issuer          string
	SID             string
	Sub             string
	RecordedAt      time.Time
	Tombstones      []string
	RevokedSessions int
}

// ArrivalStats 汇总发行方、会话、墓碑与落地计数。
type ArrivalStats struct {
	Issuers    int
	Sessions   int
	Active     int
	Revoked    int
	Tombstones int
	Applied    int
	Replayed   int
}

// SessionRecord 是可持久化的会话记录。
type SessionRecord struct {
	SessionID string
	Issuer    string
	SID       string
	Subject   string
	Revoked   bool
	CreatedAt time.Time
	RevokedAt time.Time
}

// TombstoneRecord 是可持久化的墓碑记录。
type TombstoneRecord struct {
	Key        string
	JTI        string
	Issuer     string
	RecordedAt time.Time
	Hits       int
}

// ArrivalSnapshot 是发行方、会话、墓碑与审计的可持久化快照。
type ArrivalSnapshot struct {
	Version    int
	Retention  time.Duration
	Issuers    []IssuerInfo
	Sessions   map[string]SessionRecord
	Tombstones map[string]TombstoneRecord
	SeenJTI    []string
	Audit      []AuditEntry
	Applied    int
	Replayed   int
}

// LogoutArrival 用墓碑索引接住先于会话到达的登出请求。
type LogoutArrival struct {
	retention time.Duration
}

// NewLogoutArrival 按墓碑保留窗口创建索引。
func NewLogoutArrival(retention time.Duration) *LogoutArrival {
	return &LogoutArrival{retention: retention}
}

// RegisterIssuer 登记一个登出发行方。
func (l *LogoutArrival) RegisterIssuer(issuer string, now time.Time) error {
	return errNotImplemented
}

// Issuer 查询发行方的登记信息。
func (l *LogoutArrival) Issuer(issuer string) (IssuerInfo, bool) {
	return IssuerInfo{}, false
}

// Apply 落地一条登出令牌。
func (l *LogoutArrival) Apply(token LogoutToken, now time.Time) (ApplyResult, error) {
	return ApplyResult{}, errNotImplemented
}

// StartSession 建会话，并在建之前检查墓碑。
func (l *LogoutArrival) StartSession(sessionID, issuer, sid, subject string, now time.Time) error {
	return errNotImplemented
}

// SessionState 查询会话状态。
func (l *LogoutArrival) SessionState(sessionID string) (SessionStatus, bool) {
	return SessionStatus{}, false
}

// Tombstone 按墓碑键查询记录。
func (l *LogoutArrival) Tombstone(key string) (TombstoneInfo, bool) {
	return TombstoneInfo{}, false
}

// Prune 按保留窗口清理墓碑，返回清理数量。
func (l *LogoutArrival) Prune(now time.Time) int {
	return 0
}

// Audit 返回审计记录。
func (l *LogoutArrival) Audit() []AuditEntry {
	return nil
}

// Stats 返回发行方、会话、墓碑与落地计数。
func (l *LogoutArrival) Stats() ArrivalStats {
	return ArrivalStats{}
}

// Snapshot 导出索引状态。
func (l *LogoutArrival) Snapshot() ArrivalSnapshot {
	return ArrivalSnapshot{}
}

// Restore 从快照恢复索引状态。
func (l *LogoutArrival) Restore(snap ArrivalSnapshot) error {
	return errNotImplemented
}

// Sessions 返回当前会话数量。
func (l *LogoutArrival) Sessions() int {
	return 0
}
