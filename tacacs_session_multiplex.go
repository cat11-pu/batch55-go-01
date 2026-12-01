package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
	cfg MuxConfig
}

// NewTacacsMux 按配置创建复用器。
func NewTacacsMux(cfg MuxConfig) *TacacsMux {
	return &TacacsMux{cfg: cfg}
}

// OpenSession 分配一个新的会话标识。
func (m *TacacsMux) OpenSession(user string, flags int) (SessionID, error) {
	return 0, errNotImplemented
}

// Send 在指定会话上登记一个请求并返回请求序号。
func (m *TacacsMux) Send(sid SessionID, seq uint8, body []byte) (RequestID, error) {
	return 0, errNotImplemented
}

// FrameHeader 校验报文头声明的 body 长度。
func (m *TacacsMux) FrameHeader(declared int) error {
	return errNotImplemented
}

// OnResponse 把一条响应投递到指定会话。
func (m *TacacsMux) OnResponse(sid SessionID, seq uint8, status int, body []byte) (Delivery, error) {
	return Delivery{}, errNotImplemented
}

// CloseSession 关闭一条会话。
func (m *TacacsMux) CloseSession(sid SessionID) error {
	return errNotImplemented
}

// Active 返回当前活动会话数。
func (m *TacacsMux) Active() int {
	return 0
}

// Stats 返回会话、包序与连接级计数。
func (m *TacacsMux) Stats() MuxStats {
	return MuxStats{}
}

// Snapshot 导出复用器当前状态。
func (m *TacacsMux) Snapshot() (MuxState, error) {
	return MuxState{}, errNotImplemented
}

// Restore 从快照恢复复用器状态。
func (m *TacacsMux) Restore(s MuxState) error {
	return errNotImplemented
}
