package task

import (
	"errors"
	"sync"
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
	mu sync.Mutex

	cfg   TxConfig
	state TxStateKind
	req   Request

	sent        bool
	sentAt      time.Time
	aInterval   time.Duration
	aNext       time.Time
	aActive     bool
	completedAt time.Time
	dDeadline   time.Time
	stats       TxStats
}

const snapshotVersion = 1

const (
	defaultT1 = 500 * time.Millisecond
	defaultT2 = 4 * time.Second
	// timerDInterval 是不可靠传输下定时器 D 的停留窗口。
	timerDInterval = 32 * time.Second
)

// NewSipInviteTx 按定时器配置创建事务；缺省 T1 为 500 毫秒、T2 为 4 秒。
func NewSipInviteTx(cfg TxConfig) *SipInviteTx {
	if cfg.T1 <= 0 {
		cfg.T1 = defaultT1
	}
	if cfg.T2 <= 0 {
		cfg.T2 = defaultT2
	}
	return &SipInviteTx{cfg: cfg, state: TxIdle, aInterval: cfg.T1}
}

// Send 发出 INVITE，并启动定时器 A 与 B。
func (t *SipInviteTx) Send(req Request, now time.Time) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.sent {
		return ErrAlreadySent
	}
	if req.Method != "INVITE" || req.URI == "" || req.Branch == "" {
		return ErrInvalidRequest
	}
	t.req = req
	t.sent = true
	t.sentAt = now
	t.state = TxCalling
	t.aInterval = t.cfg.T1
	t.aNext = now.Add(t.cfg.T1)
	t.aActive = true
	t.stats.InvitesSent++
	return nil
}

// Receive 按状态与响应码处理一条响应。
func (t *SipInviteTx) Receive(resp Response, now time.Time) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.sent {
		return ErrNotSent
	}
	if t.state == TxTerminated {
		return ErrTransactionTerminated
	}
	if resp.Code < 100 || resp.Code > 699 {
		return ErrInvalidResponse
	}
	t.stats.Responses++
	switch {
	case resp.Code < 200:
		// 1xx 进入 Proceeding 并停定时器 A，B 继续计时；
		// 后续 1xx 只刷新响应计数，不重启 A。
		if t.state == TxCalling {
			t.state = TxProceeding
			t.aActive = false
		}
	case resp.Code < 300:
		// 2xx 直接 Terminated，事务层不发 ACK。
		t.state = TxTerminated
		t.aActive = false
	default:
		switch t.state {
		case TxCalling, TxProceeding:
			t.stats.AcksSent++
			t.completedAt = now
			t.aActive = false
			if d := t.dInterval(); d > 0 {
				t.state = TxCompleted
				t.dDeadline = now.Add(d)
			} else {
				// 可靠传输下 D 为 0，不设停留窗口，直接终止。
				t.state = TxTerminated
			}
		case TxCompleted:
			// 重传的最终响应只重发 ACK，不重置 D、不改写完成时刻。
			t.stats.AcksSent++
		}
	}
	return nil
}

// Tick 把事务推进到 now，返回到期定时器产生的事件。
func (t *SipInviteTx) Tick(now time.Time) []Event {
	t.mu.Lock()
	defer t.mu.Unlock()
	var events []Event
	switch t.state {
	case TxCalling, TxProceeding:
		bDeadline := t.bDeadline()
		if !now.Before(bDeadline) {
			t.state = TxTerminated
			t.aActive = false
			t.stats.Timeouts++
			return []Event{{Kind: EventTimeout, Timer: TimerB, At: bDeadline}}
		}
		for t.aActive && !now.Before(t.aNext) {
			events = append(events, Event{Kind: EventRetransmit, Timer: TimerA, At: t.aNext})
			t.stats.Retransmits++
			t.aInterval *= 2
			if t.aInterval > t.cfg.T2 {
				t.aInterval = t.cfg.T2
			}
			t.aNext = t.aNext.Add(t.aInterval)
		}
	case TxCompleted:
		if !now.Before(t.dDeadline) {
			t.state = TxTerminated
			events = append(events, Event{Kind: EventDrained, Timer: TimerD, At: t.dDeadline})
		}
	}
	return events
}

// State 返回当前事务状态。
func (t *SipInviteTx) State() TxStateKind {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.state
}

// NextTimer 返回下一个到期的定时器名称与时刻。
func (t *SipInviteTx) NextTimer(now time.Time) (string, time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch t.state {
	case TxCalling:
		bAt := t.bDeadline()
		if t.aActive && t.aNext.Before(bAt) {
			return TimerA, t.aNext
		}
		return TimerB, bAt
	case TxProceeding:
		return TimerB, t.bDeadline()
	case TxCompleted:
		return TimerD, t.dDeadline
	}
	return "", time.Time{}
}

// TimerValue 返回指定定时器的当前取值。
func (t *SipInviteTx) TimerValue(name string) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch name {
	case TimerA:
		return t.aInterval
	case TimerB:
		return 64 * t.cfg.T1
	case TimerD:
		return t.dInterval()
	}
	return 0
}

// SetT1 在事务发出前调整 T1。
func (t *SipInviteTx) SetT1(d time.Duration) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.sent {
		return ErrTransactionActive
	}
	if d <= 0 {
		return ErrInvalidT1
	}
	t.cfg.T1 = d
	t.aInterval = d
	return nil
}

// Snapshot 导出事务状态与定时器状态。
func (t *SipInviteTx) Snapshot() (TxSnapshot, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return TxSnapshot{
		Version:     snapshotVersion,
		Config:      t.cfg,
		Request:     t.req,
		State:       t.state,
		SentAt:      t.sentAt,
		CompletedAt: t.completedAt,
		AInterval:   t.aInterval,
		ANext:       t.aNext,
		AActive:     t.aActive,
		DInterval:   t.dInterval(),
		AckSent:     t.stats.AcksSent,
		Stats:       t.stats,
	}, nil
}

// Restore 从快照恢复事务状态。
func (t *SipInviteTx) Restore(s TxSnapshot) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if s.Version != snapshotVersion {
		return ErrInvalidInput
	}
	switch s.State {
	case TxIdle, TxCalling, TxProceeding, TxCompleted, TxTerminated:
	default:
		return ErrInvalidInput
	}
	cfg := s.Config
	if cfg.T1 <= 0 {
		cfg.T1 = defaultT1
	}
	if cfg.T2 <= 0 {
		cfg.T2 = defaultT2
	}
	t.cfg = cfg
	t.req = s.Request
	t.state = s.State
	t.sent = s.State != TxIdle
	t.sentAt = s.SentAt
	t.completedAt = s.CompletedAt
	t.aInterval = s.AInterval
	t.aNext = s.ANext
	t.aActive = s.AActive
	t.dDeadline = s.CompletedAt.Add(s.DInterval)
	t.stats = s.Stats
	return nil
}

// Stats 返回发送、重传、ACK 与超时计数。
func (t *SipInviteTx) Stats() TxStats {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.stats
}

// bDeadline 返回定时器 B 的截止时刻。
func (t *SipInviteTx) bDeadline() time.Time {
	return t.sentAt.Add(64 * t.cfg.T1)
}

// dInterval 返回定时器 D 的取值；可靠传输下为 0。
func (t *SipInviteTx) dInterval() time.Duration {
	if t.cfg.Reliable {
		return 0
	}
	return timerDInterval
}
