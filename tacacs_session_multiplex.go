package task

import (
	"errors"
	"sync"
)

var (
	// ErrInvalidInput 表示参数为空、取值范围不对或标志位非法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrTooManySessions 表示活动会话数已达上限。
	ErrTooManySessions = errors.New("too many sessions")
	// ErrNoSession 表示会话标识没有登记。
	ErrNoSession = errors.New("no such session")
	// ErrSessionClosed 表示会话已经关闭。
	ErrSessionClosed = errors.New("session closed")
	// ErrSeqRegression 表示本次发送的 seq 不大于该会话上一次的 seq。
	ErrSeqRegression = errors.New("sequence not increasing")
	// ErrSeqMismatch 表示响应携带的 seq 与该会话最后一次请求不一致。
	ErrSeqMismatch = errors.New("response sequence mismatch")
	// ErrBodyTooLarge 表示 body 超过连接允许的最大长度。
	ErrBodyTooLarge = errors.New("body too large")
	// ErrTooManyInteractions 表示该会话未完成交互数已达上限。
	ErrTooManyInteractions = errors.New("too many pending interactions")
	// ErrFrameLength 表示报文头声明的 body 长度非法或与实际长度不符。
	ErrFrameLength = errors.New("frame length invalid")
	// ErrConnFailed 表示整条连接已经因框架错误不可用。
	ErrConnFailed = errors.New("connection failed")
	// ErrUnexpectedStatus 表示该会话的标志位不接受 CONTINUE 响应。
	ErrUnexpectedStatus = errors.New("unexpected response status")
)

const (
	// FlagAuthen 表示认证类会话。
	FlagAuthen = 0x01
	// FlagAuthor 表示授权类会话。
	FlagAuthor = 0x02
	// FlagAcct 表示计费类会话。
	FlagAcct = 0x04

	// StatusOK 表示本次交互成功结束。
	StatusOK = 1
	// StatusContinue 表示服务端要求在同一会话里继续交互。
	StatusContinue = 2
	// StatusError 表示本次交互以错误结束。
	StatusError = 3

	defaultMaxSessions     = 16
	defaultMaxBody         = 4096
	defaultMaxInteractions = 4
	snapshotVersion        = 1
)

// SessionID 是连接内唯一的会话标识，从 1 开始递增。
type SessionID uint32

// RequestID 是所有会话共享的请求序号，单调递增。
type RequestID uint64

// MuxConfig 是复用器的容量配置。
type MuxConfig struct {
	MaxSessions     int
	MaxBody         int
	MaxInteractions int
}

// Delivery 是一条响应投递给会话后的结果。
type Delivery struct {
	SessionID SessionID
	RequestID RequestID
	Seq       uint8
	Status    int
	Body      []byte
	Final     bool
}

// MuxStats 汇总会话、包序与连接级计数。
type MuxStats struct {
	Sessions     int
	Opened       int
	Closed       int
	Sent         int
	Delivered    int
	SeqErrors    int
	FrameErrors  int
	ConnFailed   int
	Interactions int
}

// SessionRecord 是一条会话的可持久化状态。
type SessionRecord struct {
	ID           SessionID
	User         string
	Flags        int
	LastSeq      uint8
	LastRequest  RequestID
	Pending      int
	Interactions int
	Closed       bool
}

// MuxState 是复用器的可持久化快照。
type MuxState struct {
	Version     int
	ConnFailed  bool
	NextID      SessionID
	NextRequest RequestID
	Sessions    map[SessionID]SessionRecord
	Stats       MuxStats
}

// TacacsMux 在一条连接上按会话标识多路复用多个会话。
type TacacsMux struct {
	mu sync.Mutex

	cfg         MuxConfig
	connFailed  bool
	nextID      SessionID
	nextRequest RequestID
	sessions    map[SessionID]SessionRecord
	stats       MuxStats

	frameDeclared bool
	frameLength   int
}

// NewTacacsMux 按配置创建复用器。
func NewTacacsMux(cfg MuxConfig) *TacacsMux {
	if cfg.MaxSessions <= 0 {
		cfg.MaxSessions = defaultMaxSessions
	}
	if cfg.MaxBody <= 0 {
		cfg.MaxBody = defaultMaxBody
	}
	if cfg.MaxInteractions <= 0 {
		cfg.MaxInteractions = defaultMaxInteractions
	}

	return &TacacsMux{
		cfg:         cfg,
		nextID:      1,
		nextRequest: 1,
		sessions:    make(map[SessionID]SessionRecord),
	}
}

// OpenSession 分配一个新的会话标识。
func (m *TacacsMux) OpenSession(user string, flags int) (SessionID, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.connFailed {
		return 0, ErrConnFailed
	}
	if user == "" || flags == 0 || flags&^validFlags != 0 {
		return 0, ErrInvalidInput
	}
	if m.stats.Sessions >= m.cfg.MaxSessions {
		return 0, ErrTooManySessions
	}
	if m.nextID == 0 {
		return 0, ErrInvalidInput
	}

	sid := m.nextID
	m.nextID++
	m.sessions[sid] = SessionRecord{
		ID:    sid,
		User:  user,
		Flags: flags,
	}
	m.stats.Sessions++
	m.stats.Opened++
	return sid, nil
}

// Send 在指定会话上登记一个请求并返回请求序号。
func (m *TacacsMux) Send(sid SessionID, seq uint8, body []byte) (RequestID, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.connFailed {
		return 0, ErrConnFailed
	}

	rec, ok := m.sessions[sid]
	if !ok {
		return 0, ErrNoSession
	}
	if rec.Closed {
		return 0, ErrSessionClosed
	}
	if len(body) > m.cfg.MaxBody {
		return 0, ErrBodyTooLarge
	}
	if seq <= rec.LastSeq {
		return 0, ErrSeqRegression
	}
	if rec.Pending >= m.cfg.MaxInteractions {
		return 0, ErrTooManyInteractions
	}
	if m.nextRequest == 0 {
		return 0, ErrInvalidInput
	}

	requestID := m.nextRequest
	m.nextRequest++
	rec.LastSeq = seq
	rec.LastRequest = requestID
	rec.Pending++
	rec.Interactions++
	m.sessions[sid] = rec
	m.stats.Sent++
	m.stats.Interactions++
	return requestID, nil
}

// FrameHeader 校验报文头声明的 body 长度。
func (m *TacacsMux) FrameHeader(declared int) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.connFailed {
		return ErrConnFailed
	}
	if declared < 1 || declared > m.cfg.MaxBody {
		m.failConnectionLocked()
		return ErrFrameLength
	}

	m.frameDeclared = true
	m.frameLength = declared
	return nil
}

// OnResponse 把一条响应投递到指定会话。
func (m *TacacsMux) OnResponse(sid SessionID, seq uint8, status int, body []byte) (Delivery, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.connFailed {
		return Delivery{}, ErrConnFailed
	}

	hasFrame, declared := m.frameDeclared, m.frameLength
	m.frameDeclared = false
	m.frameLength = 0
	if hasFrame && len(body) != declared {
		m.failConnectionLocked()
		return Delivery{}, ErrFrameLength
	}

	rec, ok := m.sessions[sid]
	if !ok {
		return Delivery{}, ErrNoSession
	}
	if rec.Closed {
		return Delivery{}, ErrSessionClosed
	}
	if !validStatus(status) {
		return Delivery{}, ErrInvalidInput
	}
	if rec.Pending == 0 || seq != rec.LastSeq {
		m.stats.SeqErrors++
		m.closeRecordLocked(sid, rec)
		return Delivery{}, ErrSeqMismatch
	}
	if status == StatusContinue && rec.Flags&(FlagAuthor|FlagAcct) == 0 {
		m.closeRecordLocked(sid, rec)
		return Delivery{}, ErrUnexpectedStatus
	}

	rec.Pending--
	m.sessions[sid] = rec
	m.stats.Delivered++

	return Delivery{
		SessionID: sid,
		RequestID: rec.LastRequest,
		Seq:       seq,
		Status:    status,
		Body:      cloneBytes(body),
		Final:     status != StatusContinue,
	}, nil
}

// CloseSession 关闭一条会话。
func (m *TacacsMux) CloseSession(sid SessionID) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, ok := m.sessions[sid]
	if !ok {
		return ErrNoSession
	}
	if rec.Closed {
		return ErrSessionClosed
	}

	m.closeRecordLocked(sid, rec)
	return nil
}

// Active 返回当前活动会话数。
func (m *TacacsMux) Active() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stats.Sessions
}

// Stats 返回会话、包序与连接级计数。
func (m *TacacsMux) Stats() MuxStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stats
}

// Snapshot 导出复用器当前状态。
func (m *TacacsMux) Snapshot() (MuxState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	sessions := make(map[SessionID]SessionRecord, len(m.sessions))
	for sid, rec := range m.sessions {
		sessions[sid] = rec
	}

	return MuxState{
		Version:     snapshotVersion,
		ConnFailed:  m.connFailed,
		NextID:      m.nextID,
		NextRequest: m.nextRequest,
		Sessions:    sessions,
		Stats:       m.stats,
	}, nil
}

// Restore 从快照恢复复用器状态。
func (m *TacacsMux) Restore(s MuxState) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if s.Version != snapshotVersion {
		return ErrInvalidInput
	}

	sessions := make(map[SessionID]SessionRecord, len(s.Sessions))
	var maxID SessionID
	var maxRequest RequestID
	for sid, rec := range s.Sessions {
		sessions[sid] = rec
		if sid > maxID {
			maxID = sid
		}
		if rec.LastRequest > maxRequest {
			maxRequest = rec.LastRequest
		}
	}

	nextID := s.NextID
	if nextID == 0 || nextID <= maxID {
		nextID = maxID + 1
		if nextID == 0 {
			return ErrInvalidInput
		}
	}

	nextRequest := s.NextRequest
	if nextRequest == 0 || nextRequest <= maxRequest {
		nextRequest = maxRequest + 1
		if nextRequest == 0 {
			return ErrInvalidInput
		}
	}

	m.connFailed = s.ConnFailed
	m.nextID = nextID
	m.nextRequest = nextRequest
	m.sessions = sessions
	m.stats = s.Stats
	m.frameDeclared = false
	m.frameLength = 0
	return nil
}

const validFlags = FlagAuthen | FlagAuthor | FlagAcct

func validStatus(status int) bool {
	return status == StatusOK || status == StatusContinue || status == StatusError
}

func cloneBytes(body []byte) []byte {
	if body == nil {
		return nil
	}
	cloned := make([]byte, len(body))
	copy(cloned, body)
	return cloned
}

func (m *TacacsMux) closeRecordLocked(sid SessionID, rec SessionRecord) {
	rec.Closed = true
	rec.Pending = 0
	m.sessions[sid] = rec
	if m.stats.Sessions > 0 {
		m.stats.Sessions--
	}
	m.stats.Closed++
}

func (m *TacacsMux) failConnectionLocked() {
	m.stats.FrameErrors++
	m.connFailed = true
	m.stats.ConnFailed++
	for sid, rec := range m.sessions {
		if !rec.Closed {
			rec.Closed = true
			rec.Pending = 0
			m.sessions[sid] = rec
			m.stats.Closed++
		}
	}
	m.stats.Sessions = 0
	m.frameDeclared = false
	m.frameLength = 0
}
