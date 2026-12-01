package task

import (
	"errors"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidConfig 表示头块预算配置不可用。
	ErrInvalidConfig = errors.New("invalid continuation config")
	// ErrInvalidStreamID 表示流号为零。
	ErrInvalidStreamID = errors.New("invalid stream id")
	// ErrInvalidFragment 表示片段字节数或字段数为负。
	ErrInvalidFragment = errors.New("invalid header fragment")
	// ErrDuplicateHeaderBlock 表示同一流已有未结束头块。
	ErrDuplicateHeaderBlock = errors.New("duplicate header block")
	// ErrNoPendingHeaderBlock 表示该流没有未结束头块。
	ErrNoPendingHeaderBlock = errors.New("no pending header block")
	// ErrHeaderFlood 表示单个头块的帧数超限。
	ErrHeaderFlood = errors.New("header block frame limit exceeded")
	// ErrHeaderBytesExceeded 表示单个头块的解压前字节超限。
	ErrHeaderBytesExceeded = errors.New("header block byte limit exceeded")
	// ErrConnectionBudget 表示连接级帧额度耗尽。
	ErrConnectionBudget = errors.New("connection frame budget exhausted")
	// ErrConnectionClosed 表示连接已因超限被终止。
	ErrConnectionClosed = errors.New("connection closed after header flood")
	// ErrSnapshotVersion 表示快照版本号不可识别。
	ErrSnapshotVersion = errors.New("unsupported snapshot version")
)

// HeaderFragment 是一帧头块数据在解压前的体积描述。
type HeaderFragment struct {
	EndHeaders   bool
	PayloadBytes int
	PaddingBytes int
	FieldCount   int
}

// ContinuationConfig 是头块账本的静态配置。
type ContinuationConfig struct {
	MaxHeaderFrames  int
	MaxHeaderBytes   int
	ConnectionFrames int
	WindowMS         int
	Now              func() time.Time
}

// ContinuationStats 是头块账本的计数。
type ContinuationStats struct {
	BlocksBegun      int
	BlocksCompleted  int
	Fragments        int
	Bytes            int
	PaddedFragments  int
	ConnectionErrors int
	RefilledWindows  int
}

// PendingHeaderBlock 是尚未收到 END_HEADERS 的头块账目。
type PendingHeaderBlock struct {
	StreamID uint32
	Frames   int
	Bytes    int
	Fields   int
}

// ContinuationState 是头块账本的可持久化快照。
type ContinuationState struct {
	Version    int
	Pending    []PendingHeaderBlock
	FramesUsed int
	Routable   []uint32
	Failed     bool
	Stats      ContinuationStats
}

// ContinuationBudget 按连接维护头块帧数、字节与帧额度。
type ContinuationBudget struct {
	cfg ContinuationConfig
	mu  sync.Mutex
}

// NewContinuationBudget 校验配置并创建账本。
func NewContinuationBudget(cfg ContinuationConfig) (*ContinuationBudget, error) {
	return &ContinuationBudget{cfg: cfg}, errNotImplemented
}

// BeginHeaders 开启一个头块，并把首帧计入预算。
func (b *ContinuationBudget) BeginHeaders(streamID uint32, frag HeaderFragment) error {
	return errNotImplemented
}

// AppendContinuation 追加一帧 CONTINUATION。
func (b *ContinuationBudget) AppendContinuation(streamID uint32, frag HeaderFragment) error {
	return errNotImplemented
}

// AbortStream 放弃一条流上未结束的头块。
func (b *ContinuationBudget) AbortStream(streamID uint32) error {
	return errNotImplemented
}

// RoutingReady 表示该流的完整头块是否已可交给路由层。
func (b *ContinuationBudget) RoutingReady(streamID uint32) bool {
	return false
}

// PendingStreams 返回仍有未结束头块的流数。
func (b *ContinuationBudget) PendingStreams() int {
	return 0
}

// ConnectionFramesRemaining 返回当前时间窗剩余的连接级帧额度。
func (b *ContinuationBudget) ConnectionFramesRemaining() int {
	return 0
}

// Stats 返回头块账本计数。
func (b *ContinuationBudget) Stats() ContinuationStats {
	return ContinuationStats{}
}

// Snapshot 导出未结束头块与帧额度。
func (b *ContinuationBudget) Snapshot() (ContinuationState, error) {
	return ContinuationState{}, errNotImplemented
}

// Restore 用快照整体替换头块账本。
func (b *ContinuationBudget) Restore(state ContinuationState) error {
	return errNotImplemented
}

// Reset 清空账本与计数。
func (b *ContinuationBudget) Reset() {
}
