package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示地址、身份或来源不符合约定。
	ErrInvalidInput = errors.New("invalid input")
	// ErrNoSession 表示会话不存在或已经关闭。
	ErrNoSession = errors.New("no session")
	// ErrBadSequence 表示命令顺序与会话状态不匹配。
	ErrBadSequence = errors.New("bad sequence")
	// ErrInvalidAddress 表示地址带源路由或格式非法。
	ErrInvalidAddress = errors.New("invalid address")
	// ErrSenderNotOwned 表示认证身份不拥有该发件域。
	ErrSenderNotOwned = errors.New("sender domain not owned")
	// ErrRelayDenied 表示外部域收件人不满足中继条件。
	ErrRelayDenied = errors.New("relay denied")
	// ErrSourceQuarantined 表示来源仍在隔离期，不能建立新会话。
	ErrSourceQuarantined = errors.New("source quarantined")
	// ErrTooManyRecipients 表示本事务收件人数量超过上限。
	ErrTooManyRecipients = errors.New("too many recipients")
	// ErrStateVersion 表示快照版本不受支持。
	ErrStateVersion = errors.New("unsupported state version")
)

// 会话所处阶段。
const (
	StateGreeted       = "greeted"
	StateAuthenticated = "authenticated"
	StateMailFrom      = "mail_from"
)

// RelayConfig 是网关的本地域、白名单与探测参数。
type RelayConfig struct {
	LocalDomains   []string
	RelayWhitelist []string
	Delegations    map[string][]string
	MaxRecipients  int
	ProbeWindow    time.Duration
	ProbeLimit     int
	QuarantineFor  time.Duration
}

// SessionInfo 对外展示一个会话的当前阶段。
type SessionInfo struct {
	ID           string
	Source       string
	Helo         string
	State        string
	AuthIdentity string
	Sender       string
	Recipients   []string
	CreatedAt    time.Time
}

// SourceState 是一个来源的探测与隔离状态。
type SourceState struct {
	Source           string
	ProbeCount       int
	QuarantinedUntil time.Time
}

// RelayStats 汇总网关累计计数。
type RelayStats struct {
	Sessions         int
	Hellos           int
	Auths            int
	Mails            int
	LocalDeliveries  int
	RelayAccepted    int
	RelayDenied      int
	SenderRejected   int
	RecipientLimited int
	QuarantineHits   int
}

// RCPTResult 是一次收件人裁决的结论。
type RCPTResult struct {
	Accepted bool
	Local    bool
	Relayed  bool
}

// SessionState 是可导出的单个会话状态。
type SessionState struct {
	ID           string
	Source       string
	Helo         string
	State        string
	AuthIdentity string
	Sender       string
	Recipients   []string
	CreatedAt    time.Time
}

// SourceProbe 是可导出的来源探测记录。
type SourceProbe struct {
	Source           string
	Events           []time.Time
	QuarantinedUntil time.Time
}

// RelayState 是可导出的网关状态。
type RelayState struct {
	Version     int
	Sessions    []SessionState
	Sources     []SourceProbe
	NextSession int
	Stats       RelayStats
}

// SmtpRelayGuard 负责会话内中继授权与探测来源隔离。
type SmtpRelayGuard struct {
	cfg RelayConfig
}

// NewSmtpRelayGuard 按网关策略创建防护器。
func NewSmtpRelayGuard(cfg RelayConfig) *SmtpRelayGuard {
	return &SmtpRelayGuard{cfg: cfg}
}

// Greet 建立会话并记录 EHLO 名称。
func (g *SmtpRelayGuard) Greet(source, helo string, now time.Time) (string, error) {
	return "", errNotImplemented
}

// Hello 处理会话内重复 EHLO。
func (g *SmtpRelayGuard) Hello(session, helo string) error {
	return errNotImplemented
}

// Auth 登记认证身份。
func (g *SmtpRelayGuard) Auth(session, identity string) error {
	return errNotImplemented
}

// MailFrom 设置反向路径并开启新事务。
func (g *SmtpRelayGuard) MailFrom(session, sender string) error {
	return errNotImplemented
}

// RcptTo 裁决一个收件人。
func (g *SmtpRelayGuard) RcptTo(session, recipient string, now time.Time) (RCPTResult, error) {
	return RCPTResult{}, errNotImplemented
}

// Reset 清空当前事务并保留认证身份。
func (g *SmtpRelayGuard) Reset(session string) error {
	return errNotImplemented
}

// Close 关闭会话。
func (g *SmtpRelayGuard) Close(session string) error {
	return errNotImplemented
}

// SessionInfo 返回会话当前阶段。
func (g *SmtpRelayGuard) SessionInfo(session string) (SessionInfo, bool) {
	return SessionInfo{}, false
}

// SourceState 返回来源的探测次数与隔离截止时间。
func (g *SmtpRelayGuard) SourceState(source string, now time.Time) SourceState {
	return SourceState{}
}

// IsLocalDomain 判断域名是否属于本地投递域。
func (g *SmtpRelayGuard) IsLocalDomain(domain string) bool {
	return false
}

// AllowedRelay 判断认证身份是否拥有某个发件域。
func (g *SmtpRelayGuard) AllowedRelay(identity, domain string) bool {
	return false
}

// Stats 返回累计计数。
func (g *SmtpRelayGuard) Stats() RelayStats {
	return RelayStats{}
}

// Snapshot 导出会话、来源与计数。
func (g *SmtpRelayGuard) Snapshot() (RelayState, error) {
	return RelayState{}, errNotImplemented
}

// Restore 从快照恢复网关状态。
func (g *SmtpRelayGuard) Restore(st RelayState) error {
	return errNotImplemented
}
