package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示文件名或配置缺失。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidState 表示当前阶段不允许该操作。
	ErrInvalidState = errors.New("invalid state")
	// ErrOptionInvalid 表示识别到的选项值超出范围。
	ErrOptionInvalid = errors.New("option invalid")
	// ErrOptionUnexpected 表示确认帧里出现了没有提议过的选项。
	ErrOptionUnexpected = errors.New("option unexpected")
	// ErrOptionMismatch 表示确认值与提议值不一致。
	ErrOptionMismatch = errors.New("option mismatch")
	// ErrBlockOutstanding 表示上一块还没有确认。
	ErrBlockOutstanding = errors.New("block outstanding")
	// ErrUnexpectedAck 表示确认块号与待确认块不一致。
	ErrUnexpectedAck = errors.New("unexpected ack")
	// ErrRetryExhausted 表示同一块的重传次数已经用尽。
	ErrRetryExhausted = errors.New("retry exhausted")
	// ErrTransferDone 表示全部块都已确认。
	ErrTransferDone = errors.New("transfer done")
)

// TftpConfig 是会话的默认块大小、超时、重传上限与块总数。
type TftpConfig struct {
	BlockSize   int
	Timeout     time.Duration
	MaxRetries  int
	TotalBlocks int
}

// RequestPlan 是本次读请求要提议的选项与最终生效参数。
type RequestPlan struct {
	Filename  string
	Mode      string
	BlockSize int
	Timeout   time.Duration
	TSize     int64
	Options   map[string]string
	Fallback  bool
}

// Block 是一块待发送的数据描述。
type Block struct {
	Seq    uint32
	Number uint16
	Offset int64
	Size   int
	Last   bool
}

// Progress 是一次确认后的传输进度。
type Progress struct {
	Seq       uint32
	Acked     int
	Remaining int
	Done      bool
}

// Retransmit 是一次超时重传的描述。
type Retransmit struct {
	Seq      uint32
	Number   uint16
	Attempts int
	Last     bool
}

// TftpStats 汇总发送、确认与重传计数。
type TftpStats struct {
	Sent        int
	Acked       int
	Retransmits int
	Duplicates  int
}

// TftpState 是阶段、计划与计数的可持久化快照。
type TftpState struct {
	Version           int
	Config            TftpConfig
	Phase             string
	Plan              RequestPlan
	Seq               uint32
	OutstandingSeq    uint32
	OutstandingNumber uint16
	Attempts          int
	Acked             int
	Sent              int
	Retransmits       int
	Duplicates        int
}

// TftpSession 按选项协商结果逐块推进一次传输。
type TftpSession struct {
	cfg TftpConfig
}

// NewTftpSession 按会话配置创建实例。
func NewTftpSession(cfg TftpConfig) *TftpSession {
	return &TftpSession{cfg: cfg}
}

// Request 生成读请求的选项提议。
func (s *TftpSession) Request(filename string, opts map[string]string) (RequestPlan, error) {
	return RequestPlan{}, errNotImplemented
}

// ApplyOACK 应用服务端的选项确认。
func (s *TftpSession) ApplyOACK(opts map[string]string) error {
	return errNotImplemented
}

// NextBlock 返回下一块待发送的数据。
func (s *TftpSession) NextBlock() (Block, error) {
	return Block{}, errNotImplemented
}

// OnAck 处理一次块确认。
func (s *TftpSession) OnAck(block uint16, now time.Time) (Progress, error) {
	return Progress{}, errNotImplemented
}

// OnTimeout 处理一次超时重传。
func (s *TftpSession) OnTimeout(now time.Time) (Retransmit, error) {
	return Retransmit{}, errNotImplemented
}

// Plan 返回当前生效的请求计划。
func (s *TftpSession) Plan() RequestPlan {
	return RequestPlan{}
}

// Phase 返回当前阶段。
func (s *TftpSession) Phase() string {
	return ""
}

// Stats 返回发送、确认与重传计数。
func (s *TftpSession) Stats() TftpStats {
	return TftpStats{}
}

// Snapshot 导出阶段、计划与计数。
func (s *TftpSession) Snapshot() (TftpState, error) {
	return TftpState{}, errNotImplemented
}

// Restore 从快照恢复阶段、计划与计数。
func (s *TftpSession) Restore(st TftpState) error {
	return errNotImplemented
}
