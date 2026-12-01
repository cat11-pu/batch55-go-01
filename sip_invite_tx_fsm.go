package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidRequest 表示请求缺少方法、URI 或分支标识。
	ErrInvalidRequest = errors.New("invalid request")
	// ErrInvalidResponse 表示响应码不在 100 到 699 之间。
	ErrInvalidResponse = errors.New("invalid response code")
	// ErrInvalidT1 表示 T1 不是正数。
	ErrInvalidT1 = errors.New("invalid t1")
	// ErrAlreadySent 表示事务已经发出过请求。
	ErrAlreadySent = errors.New("request already sent")
	// ErrNotSent 表示事务还没有发出请求。
	ErrNotSent = errors.New("request not sent")
	// ErrTransactionTerminated 表示事务已经终止。
	ErrTransactionTerminated = errors.New("transaction terminated")
	// ErrTransactionActive 表示事务开始后不允许再改定时器。
	ErrTransactionActive = errors.New("transaction active")
	// ErrInvalidInput 表示快照版本或状态不可识别。
	ErrInvalidInput = errors.New("invalid input")
)

// TxStateKind 是 INVITE 客户端事务的状态。
type TxStateKind string

// 事务状态取值。
const (
	TxIdle       TxStateKind = "idle"
	TxCalling    TxStateKind = "calling"
	TxProceeding TxStateKind = "proceeding"
	TxCompleted  TxStateKind = "completed"
	TxTerminated TxStateKind = "terminated"
)

// 事务定时器名称。
const (
	TimerA = "A"
	TimerB = "B"
	TimerD = "D"
)

// 定时器事件类型。
const (
	EventRetransmit = "retransmit"
	EventTimeout    = "timeout"
	EventDrained    = "drained"
)

// TxConfig 是事务的定时器配置。
type TxConfig struct {
	T1       time.Duration
	T2       time.Duration
	Reliable bool
}

// Request 是一条待发送的 INVITE 请求。
type Request struct {
	Method string
	URI    string
	Branch string
}

// Response 是一条收到的响应。
type Response struct {
	Code   int
	Reason string
}

// Event 是定时器推进产生的一条事件。
type Event struct {
	Kind  string
	Timer string
	At    time.Time
	Code  int
}

// TxStats 汇总事务的发送与重传计数。
type TxStats struct {
	InvitesSent int
	Retransmits int
	AcksSent    int
	Responses   int
	Timeouts    int
}

// TxSnapshot 是事务状态的可持久化快照。
type TxSnapshot struct {
	Version     int
	Config      TxConfig
	Request     Request
	State       TxStateKind
	SentAt      time.Time
	CompletedAt time.Time
	AInterval   time.Duration
	ANext       time.Time
	AActive     bool
	DInterval   time.Duration
	AckSent     int
	Stats       TxStats
}

// SipInviteTx 按响应类别推进 INVITE 客户端事务。
type SipInviteTx struct {
	cfg   TxConfig
	state TxStateKind
}

// NewSipInviteTx 按定时器配置创建事务；缺省 T1 为 500 毫秒、T2 为 4 秒。
func NewSipInviteTx(cfg TxConfig) *SipInviteTx {
	return &SipInviteTx{cfg: cfg, state: TxIdle}
}

// Send 发出 INVITE，并启动定时器 A 与 B。
func (t *SipInviteTx) Send(req Request, now time.Time) error {
	return errNotImplemented
}

// Receive 按状态与响应码处理一条响应。
func (t *SipInviteTx) Receive(resp Response, now time.Time) error {
	return errNotImplemented
}

// Tick 把事务推进到 now，返回到期定时器产生的事件。
func (t *SipInviteTx) Tick(now time.Time) []Event {
	return nil
}

// State 返回当前事务状态。
func (t *SipInviteTx) State() TxStateKind {
	return ""
}

// NextTimer 返回下一个到期的定时器名称与时刻。
func (t *SipInviteTx) NextTimer(now time.Time) (string, time.Time) {
	return "", time.Time{}
}

// TimerValue 返回指定定时器的当前取值。
func (t *SipInviteTx) TimerValue(name string) time.Duration {
	return 0
}

// SetT1 在事务发出前调整 T1。
func (t *SipInviteTx) SetT1(d time.Duration) error {
	return errNotImplemented
}

// Snapshot 导出事务状态与定时器状态。
func (t *SipInviteTx) Snapshot() (TxSnapshot, error) {
	return TxSnapshot{}, errNotImplemented
}

// Restore 从快照恢复事务状态。
func (t *SipInviteTx) Restore(s TxSnapshot) error {
	return errNotImplemented
}

// Stats 返回发送、重传、ACK 与超时计数。
func (t *SipInviteTx) Stats() TxStats {
	return TxStats{}
}
