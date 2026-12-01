package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数缺失或配置不可用。
	ErrInvalidInput = errors.New("invalid input")
	// ErrTicketUnknown 表示该来源没有待兑换票据。
	ErrTicketUnknown = errors.New("ticket unknown")
	// ErrTicketUsed 表示票据已经兑换过。
	ErrTicketUsed = errors.New("ticket already redeemed")
	// ErrTicketExpired 表示票据已过有效期。
	ErrTicketExpired = errors.New("ticket expired")
	// ErrTicketMismatch 表示票据与登记的票据不一致。
	ErrTicketMismatch = errors.New("ticket mismatch")
	// ErrPortMismatch 表示兑换端口与票据绑定端口不一致。
	ErrPortMismatch = errors.New("port mismatch")
)

// KnockConfig 是一组敲门规则。
type KnockConfig struct {
	Sequence    []int
	StepWindow  time.Duration
	TotalWindow time.Duration
	MaxFailures int
	BanDuration time.Duration
	TicketTTL   time.Duration
}

// KnockResult 是一次敲门的结果。
type KnockResult struct {
	Accepted bool
	Complete bool
	Reset    bool
	Banned   bool
	Ignored  bool
	Progress int
	Ticket   string
}

// KnockStats 汇总敲门计数。
type KnockStats struct {
	Knocks   int
	Failures int
	Bans     int
	Tickets  int
	Redeemed int
	Rejected int
}

// KnockEntry 是单个来源的可持久化状态。
type KnockEntry struct {
	Src          string
	Cursor       int
	FirstSeen    time.Time
	LastSeen     time.Time
	Failures     int
	BannedUntil  time.Time
	Ticket       string
	TicketPort   int
	TicketExpiry time.Time
	Redeemed     bool
	Issued       bool
}

// KnockState 是门禁的可持久化状态。
type KnockState struct {
	Version  int
	Config   KnockConfig
	Entries  []KnockEntry
	Knocks   int
	Failures int
	Bans     int
	Tickets  int
	Redeemed int
	Rejected int
}

// KnockGate 按来源维护敲门进度与票据。
type KnockGate struct {
	cfg KnockConfig
}

// NewKnockGate 按规则创建敲门门禁。
func NewKnockGate(cfg KnockConfig) *KnockGate {
	return &KnockGate{cfg: cfg}
}

// Configure 替换敲门序列。
func (g *KnockGate) Configure(sequence []int) error {
	return errNotImplemented
}

// Knock 记录一次敲门并返回进度。
func (g *KnockGate) Knock(src string, port int, now time.Time) (KnockResult, error) {
	return KnockResult{}, errNotImplemented
}

// Progress 返回某个来源当前的进度游标。
func (g *KnockGate) Progress(src string) int {
	return 0
}

// Ticket 返回某个来源当前可用的票据。
func (g *KnockGate) Ticket(src string) (string, bool) {
	return "", false
}

// Redeem 兑换一张票据。
func (g *KnockGate) Redeem(src string, ticket string, port int, now time.Time) error {
	return errNotImplemented
}

// Ban 立即封禁某个来源。
func (g *KnockGate) Ban(src string, now time.Time) error {
	return errNotImplemented
}

// Expire 清理已经失效的来源状态。
func (g *KnockGate) Expire(now time.Time) int {
	return 0
}

// Stats 返回累计计数。
func (g *KnockGate) Stats() KnockStats {
	return KnockStats{}
}

// Snapshot 导出门禁状态。
func (g *KnockGate) Snapshot() (KnockState, error) {
	return KnockState{}, errNotImplemented
}

// Restore 从快照恢复门禁状态。
func (g *KnockGate) Restore(s KnockState) error {
	return errNotImplemented
}
