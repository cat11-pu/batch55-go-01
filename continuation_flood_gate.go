package task

import (
	"errors"
	"sync"
	"time"
)

var (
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
	cfg         ContinuationConfig
	mu          sync.Mutex
	pending     map[uint32]*PendingHeaderBlock
	routable    map[uint32]struct{}
	framesUsed  int
	windowStart time.Time
	failed      bool
	stats       ContinuationStats
}

// snapshotVersion 是 Snapshot 写出的快照版本号。
const snapshotVersion = 1

// NewContinuationBudget 校验配置并创建账本。
func NewContinuationBudget(cfg ContinuationConfig) (*ContinuationBudget, error) {
	if cfg.MaxHeaderFrames <= 0 || cfg.MaxHeaderBytes <= 0 ||
		cfg.ConnectionFrames <= 0 || cfg.WindowMS <= 0 {
		return nil, ErrInvalidConfig
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &ContinuationBudget{
		cfg:         cfg,
		pending:     make(map[uint32]*PendingHeaderBlock),
		routable:    make(map[uint32]struct{}),
		windowStart: cfg.Now(),
	}, nil
}

// BeginHeaders 开启一个头块，并把首帧计入预算。
func (b *ContinuationBudget) BeginHeaders(streamID uint32, frag HeaderFragment) error {
	if streamID == 0 {
		return ErrInvalidStreamID
	}
	if err := validateFragment(frag); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.failed {
		return ErrConnectionClosed
	}
	if _, exists := b.pending[streamID]; exists {
		return ErrDuplicateHeaderBlock
	}
	block := &PendingHeaderBlock{StreamID: streamID}
	if err := b.checkLimitsLocked(block, frag); err != nil {
		return err
	}
	b.pending[streamID] = block
	b.stats.BlocksBegun++
	return b.commitLocked(block, frag)
}

// AppendContinuation 追加一帧 CONTINUATION。
func (b *ContinuationBudget) AppendContinuation(streamID uint32, frag HeaderFragment) error {
	if streamID == 0 {
		return ErrInvalidStreamID
	}
	if err := validateFragment(frag); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.failed {
		return ErrConnectionClosed
	}
	block, exists := b.pending[streamID]
	if !exists {
		return ErrNoPendingHeaderBlock
	}
	if err := b.checkLimitsLocked(block, frag); err != nil {
		return err
	}
	return b.commitLocked(block, frag)
}

// AbortStream 放弃一条流上未结束的头块。
func (b *ContinuationBudget) AbortStream(streamID uint32) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, exists := b.pending[streamID]; !exists {
		return ErrNoPendingHeaderBlock
	}
	delete(b.pending, streamID)
	return nil
}

// RoutingReady 表示该流的完整头块是否已可交给路由层。
func (b *ContinuationBudget) RoutingReady(streamID uint32) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, ok := b.routable[streamID]
	return ok
}

// PendingStreams 返回仍有未结束头块的流数。
func (b *ContinuationBudget) PendingStreams() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.pending)
}

// ConnectionFramesRemaining 返回当前时间窗剩余的连接级帧额度。
func (b *ContinuationBudget) ConnectionFramesRemaining() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rollWindowLocked(b.cfg.Now())
	return b.cfg.ConnectionFrames - b.framesUsed
}

// Stats 返回头块账本计数。
func (b *ContinuationBudget) Stats() ContinuationStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.stats
}

// Snapshot 导出未结束头块与帧额度。
func (b *ContinuationBudget) Snapshot() (ContinuationState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	state := ContinuationState{
		Version:    snapshotVersion,
		FramesUsed: b.framesUsed,
		Failed:     b.failed,
		Stats:      b.stats,
		Pending:    make([]PendingHeaderBlock, 0, len(b.pending)),
		Routable:   make([]uint32, 0, len(b.routable)),
	}
	for _, block := range b.pending {
		state.Pending = append(state.Pending, *block)
	}
	for streamID := range b.routable {
		state.Routable = append(state.Routable, streamID)
	}
	return state, nil
}

// Restore 用快照整体替换头块账本。
func (b *ContinuationBudget) Restore(state ContinuationState) error {
	if state.Version != snapshotVersion {
		return ErrSnapshotVersion
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	pending := make(map[uint32]*PendingHeaderBlock, len(state.Pending))
	for i := range state.Pending {
		block := state.Pending[i]
		pending[block.StreamID] = &block
	}
	routable := make(map[uint32]struct{}, len(state.Routable))
	for _, streamID := range state.Routable {
		routable[streamID] = struct{}{}
	}
	b.pending = pending
	b.routable = routable
	b.framesUsed = state.FramesUsed
	b.failed = state.Failed
	b.stats = state.Stats
	b.windowStart = b.cfg.Now()
	return nil
}

// Reset 清空账本与计数。
func (b *ContinuationBudget) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pending = make(map[uint32]*PendingHeaderBlock)
	b.routable = make(map[uint32]struct{})
	b.framesUsed = 0
	b.windowStart = b.cfg.Now()
	b.failed = false
	b.stats = ContinuationStats{}
}

// validateFragment 校验片段的字节与字段数是否非负。
func validateFragment(frag HeaderFragment) error {
	if frag.PayloadBytes < 0 || frag.PaddingBytes < 0 || frag.FieldCount < 0 {
		return ErrInvalidFragment
	}
	return nil
}

// rollWindowLocked 按固定时间窗恢复连接级帧额度，必须在持锁状态下调用。
func (b *ContinuationBudget) rollWindowLocked(now time.Time) {
	window := time.Duration(b.cfg.WindowMS) * time.Millisecond
	if now.Sub(b.windowStart) < window {
		return
	}
	refills := int(now.Sub(b.windowStart) / window)
	b.stats.RefilledWindows += refills
	b.windowStart = b.windowStart.Add(time.Duration(refills) * window)
	b.framesUsed = 0
}

// checkLimitsLocked 在同一把锁内完成窗口滚动与全部限额校验；
// 任一项不通过都不修改账本，保证并发片段不会重复或部分扣减额度。
func (b *ContinuationBudget) checkLimitsLocked(block *PendingHeaderBlock, frag HeaderFragment) error {
	b.rollWindowLocked(b.cfg.Now())
	if b.framesUsed >= b.cfg.ConnectionFrames {
		return ErrConnectionBudget
	}
	if block.Frames+1 > b.cfg.MaxHeaderFrames {
		b.terminateLocked()
		return ErrHeaderFlood
	}
	if block.Bytes+frag.PayloadBytes+frag.PaddingBytes > b.cfg.MaxHeaderBytes {
		b.terminateLocked()
		b.pending = make(map[uint32]*PendingHeaderBlock)
		return ErrHeaderBytesExceeded
	}
	return nil
}

// commitLocked 在限额全部通过后一次性提交连接额度、头块账目与累计计数。
func (b *ContinuationBudget) commitLocked(block *PendingHeaderBlock, frag HeaderFragment) error {
	b.framesUsed++
	b.stats.Fragments++
	b.stats.Bytes += frag.PayloadBytes + frag.PaddingBytes
	if frag.PaddingBytes > 0 {
		b.stats.PaddedFragments++
	}
	block.Frames++
	block.Bytes += frag.PayloadBytes + frag.PaddingBytes
	block.Fields += frag.FieldCount
	if frag.EndHeaders {
		delete(b.pending, block.StreamID)
		b.routable[block.StreamID] = struct{}{}
		b.stats.BlocksCompleted++
	}
	return nil
}

// terminateLocked 按连接级错误终止账本，后续开启与追加都将被拒绝。
func (b *ContinuationBudget) terminateLocked() {
	b.failed = true
	b.stats.ConnectionErrors++
}
