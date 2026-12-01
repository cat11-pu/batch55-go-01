package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数缺失或不合约定。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownConnection 表示连接号没有登记。
	ErrUnknownConnection = errors.New("unknown connection")
	// ErrTooManyConnections 表示连接数已经到上限。
	ErrTooManyConnections = errors.New("too many connections")
	// ErrPipelineFull 表示在途查询达到上限且等待窗口已经用完。
	ErrPipelineFull = errors.New("pipeline full")
	// ErrQueued 表示查询已进入等待队列，尚未占用在途名额。
	ErrQueued = errors.New("query queued")
	// ErrNoFrame 表示连接的发送队列为空。
	ErrNoFrame = errors.New("no queued frame")
	// ErrBadFrame 表示长度前缀或报文结构不成立。
	ErrBadFrame = errors.New("bad frame")
	// ErrQuestionMismatch 表示应答的问题区与查询不一致。
	ErrQuestionMismatch = errors.New("question mismatch")
	// ErrUnknownQuery 表示查询号没有登记。
	ErrUnknownQuery = errors.New("unknown query")
)

// ConnID 是连接号。
type ConnID uint32

// QueryID 是查询号。
type QueryID uint32

// PipelineConfig 是管道配置。
type PipelineConfig struct {
	MaxInflight int
	QueueWait   time.Duration
	IdleTimeout time.Duration
	MaxConns    int
}

// Question 是问题区的一条记录。
type Question struct {
	Name  string
	QType uint16
}

// Query 是一条待发送查询。
type Query struct {
	ID    uint16
	Name  string
	QType uint16
}

// Response 是一条已解析的应答。
type Response struct {
	ID       uint16
	Question Question
	Data     []byte
}

// PipelineStats 汇总管道计数。
type PipelineStats struct {
	Acquired  int
	Sent      int
	Queued    int
	Delivered int
	Cancelled int
	Mismatch  int
	Full      int
	Closed    int
}

// QueryState 是一条查询的可持久化状态。
type QueryState struct {
	QueryID  QueryID
	ID       uint16
	Name     string
	QType    uint16
	SentAt   time.Time
	Deadline time.Time
}

// ConnState 是一条连接的可持久化状态。
type ConnState struct {
	ID           ConnID
	Server       string
	LastActivity time.Time
	Inflight     []QueryState
	Waiting      []QueryState
	Queue        [][]byte
}

// PipelineState 是管道的可持久化状态。
type PipelineState struct {
	Version   int
	Config    PipelineConfig
	Conns     []ConnState
	NextConn  ConnID
	NextQuery QueryID
	Stats     PipelineStats
}

// TcpPipeline 为每个上游连接维护发送队列与未完成查询表。
type TcpPipeline struct {
	cfg PipelineConfig
}

// NewTcpPipeline 按配置创建管道。
func NewTcpPipeline(cfg PipelineConfig) *TcpPipeline {
	return &TcpPipeline{cfg: cfg}
}

// Acquire 取得某个上游服务器对应的连接号。
func (p *TcpPipeline) Acquire(server string) (ConnID, error) {
	return 0, errNotImplemented
}

// Release 关闭并摘除一条连接。
func (p *TcpPipeline) Release(conn ConnID) error {
	return errNotImplemented
}

// Send 登记一条查询并把报文压入发送队列。
func (p *TcpPipeline) Send(conn ConnID, q Query, now time.Time) (QueryID, error) {
	return 0, errNotImplemented
}

// NextFrame 取出发送队列里最前面的一帧。
func (p *TcpPipeline) NextFrame(conn ConnID) ([]byte, error) {
	return nil, errNotImplemented
}

// OnFrame 解析一帧应答并按查询号交付。
func (p *TcpPipeline) OnFrame(conn ConnID, raw []byte, now time.Time) (Response, error) {
	return Response{}, errNotImplemented
}

// Cancel 撤销一条在途或等待中的查询。
func (p *TcpPipeline) Cancel(conn ConnID, id QueryID) error {
	return errNotImplemented
}

// Reap 关闭空闲且没有在途查询的连接。
func (p *TcpPipeline) Reap(now time.Time) int {
	return 0
}

// Inflight 返回连接上的在途查询数。
func (p *TcpPipeline) Inflight(conn ConnID) int {
	return 0
}

// Stats 返回累计计数。
func (p *TcpPipeline) Stats() PipelineStats {
	return PipelineStats{}
}

// Snapshot 导出管道状态。
func (p *TcpPipeline) Snapshot() (PipelineState, error) {
	return PipelineState{}, errNotImplemented
}

// Restore 从快照恢复管道状态。
func (p *TcpPipeline) Restore(s PipelineState) error {
	return errNotImplemented
}
