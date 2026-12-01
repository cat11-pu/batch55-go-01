package task

import (
	"bytes"
	"errors"
	"sync"
	"time"
)

var (
	// ErrInvalidConfig 表示重协商上限或最小间隔不可用。
	ErrInvalidConfig = errors.New("invalid renegotiation config")
	// ErrAlreadyInitialized 表示初始握手已经登记或完成。
	ErrAlreadyInitialized = errors.New("handshake already initialized")
	// ErrNotInitialized 表示初始握手尚未完成。
	ErrNotInitialized = errors.New("handshake not initialized")
	// ErrRenegUnsupported 表示首握手缺少安全重协商标识。
	ErrRenegUnsupported = errors.New("renegotiation not supported")
	// ErrRenegMissingExtension 表示重协商缺少 renegotiation_info。
	ErrRenegMissingExtension = errors.New("renegotiation info missing")
	// ErrRenegMismatch 表示 verify_data 长度或内容与本地保存不一致。
	ErrRenegMismatch = errors.New("renegotiation verify data mismatch")
	// ErrRenegLimit 表示单连接重协商次数超限。
	ErrRenegLimit = errors.New("renegotiation limit exceeded")
	// ErrRenegTooFrequent 表示两次重协商间隔低于下限。
	ErrRenegTooFrequent = errors.New("renegotiation too frequent")
	// ErrNoRenegInProgress 表示没有进行中的重协商。
	ErrNoRenegInProgress = errors.New("no renegotiation in progress")
	// ErrRenegInProgress 表示上一次重协商尚未收尾。
	ErrRenegInProgress = errors.New("renegotiation already in progress")
	// ErrInvalidFinished 表示 Finished 的 verify_data 为空。
	ErrInvalidFinished = errors.New("invalid finished verify data")
	// ErrSnapshotVersion 表示快照版本号不可识别。
	ErrSnapshotVersion = errors.New("unsupported snapshot version")
)

// RenegConfig 是网关的重协商策略。
type RenegConfig struct {
	MaxRenegotiations int
	MinIntervalMS     int
	Now               func() time.Time
}

// HelloInfo 是 ClientHello 里与重协商相关的字段。
type HelloInfo struct {
	HasRenegotiationInfo bool
	HasSCSV              bool
	RenegotiationInfo    []byte
}

// FinishedInfo 是 Finished 报文携带的 verify_data。
type FinishedInfo struct {
	VerifyData []byte
}

// RenegStats 是重协商计数。
type RenegStats struct {
	InitialHandshakes int
	Renegotiations    int
	Aborted           int
	LimitExceeded     int
	TooFrequent       int
}

// RenegSnapshot 是网关的可持久化状态。
type RenegSnapshot struct {
	Version         int
	InitialStarted  bool
	Initialized     bool
	ClientVerify    []byte
	ServerVerify    []byte
	Count           int
	LastRenegMS     int64
	RenegInProgress bool
	Stats           RenegStats
}

// RenegPrefixGate 校验 RFC 5746 绑定并限制重协商次数。
type RenegPrefixGate struct {
	cfg RenegConfig
	mu  sync.Mutex

	initialStarted bool
	initialized    bool

	clientVerify []byte
	serverVerify []byte

	renegPending bool
	lastRenegMS  int64

	stats RenegStats
}

const snapshotVersion = 1

// NewRenegPrefixGate 校验配置并创建网关。
func NewRenegPrefixGate(cfg RenegConfig) (*RenegPrefixGate, error) {
	if cfg.MaxRenegotiations <= 0 || cfg.MinIntervalMS < 0 {
		return nil, ErrInvalidConfig
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &RenegPrefixGate{cfg: cfg}, nil
}

func (g *RenegPrefixGate) nowMillisLocked() int64 {
	return g.cfg.Now().UnixMilli()
}

func cloneBytes(in []byte) []byte {
	if in == nil {
		return nil
	}
	return append([]byte(nil), in...)
}

// BeginInitial 登记首握手的 ClientHello。
func (g *RenegPrefixGate) BeginInitial(hello HelloInfo) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.initialStarted {
		return ErrAlreadyInitialized
	}

	hasMarker := hello.HasRenegotiationInfo || hello.HasSCSV || len(hello.RenegotiationInfo) > 0
	if !hasMarker {
		return ErrRenegUnsupported
	}
	if len(hello.RenegotiationInfo) > 0 {
		return ErrRenegMismatch
	}

	g.initialStarted = true
	return nil
}

// CompleteInitial 保存首握手的 Finished verify_data。
func (g *RenegPrefixGate) CompleteInitial(clientFin, serverFin FinishedInfo) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.initialized {
		return ErrAlreadyInitialized
	}
	if !g.initialStarted {
		return ErrNotInitialized
	}
	if len(clientFin.VerifyData) == 0 || len(serverFin.VerifyData) == 0 {
		return ErrInvalidFinished
	}

	g.clientVerify = cloneBytes(clientFin.VerifyData)
	g.serverVerify = cloneBytes(serverFin.VerifyData)
	g.initialized = true
	g.stats.InitialHandshakes++
	g.lastRenegMS = g.nowMillisLocked()
	return nil
}

// BeginReneg 校验重协商 ClientHello 的绑定值。
func (g *RenegPrefixGate) BeginReneg(hello HelloInfo) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !g.initialized {
		return ErrNotInitialized
	}
	if g.renegPending {
		return ErrRenegInProgress
	}

	if !hello.HasRenegotiationInfo {
		g.stats.Aborted++
		return ErrRenegMissingExtension
	}

	if !bytes.Equal(hello.RenegotiationInfo, g.clientVerify) {
		g.stats.Aborted++
		return ErrRenegMismatch
	}

	if g.stats.Renegotiations >= g.cfg.MaxRenegotiations {
		g.stats.LimitExceeded++
		g.stats.Aborted++
		return ErrRenegLimit
	}

	nowMS := g.nowMillisLocked()
	if g.cfg.MinIntervalMS > 0 && nowMS-g.lastRenegMS < int64(g.cfg.MinIntervalMS) {
		g.stats.TooFrequent++
		g.stats.Aborted++
		return ErrRenegTooFrequent
	}

	g.renegPending = true
	return nil
}

// CompleteReneg 收尾重协商并返回服务端要回带的绑定值。
func (g *RenegPrefixGate) CompleteReneg(clientFin, serverFin FinishedInfo) ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !g.renegPending {
		return nil, ErrNoRenegInProgress
	}
	if len(clientFin.VerifyData) == 0 || len(serverFin.VerifyData) == 0 {
		return nil, ErrInvalidFinished
	}

	echo := make([]byte, 0, len(g.clientVerify)+len(g.serverVerify))
	echo = append(echo, g.clientVerify...)
	echo = append(echo, g.serverVerify...)

	g.clientVerify = cloneBytes(clientFin.VerifyData)
	g.serverVerify = cloneBytes(serverFin.VerifyData)
	g.renegPending = false
	g.stats.Renegotiations++
	g.lastRenegMS = g.nowMillisLocked()

	return echo, nil
}

// RenegCount 返回已经完成的重协商次数。
func (g *RenegPrefixGate) RenegCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stats.Renegotiations
}

// Stats 返回重协商计数。
func (g *RenegPrefixGate) Stats() RenegStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stats
}

// Snapshot 导出网关状态。
func (g *RenegPrefixGate) Snapshot() (RenegSnapshot, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	return RenegSnapshot{
		Version:         snapshotVersion,
		InitialStarted:  g.initialStarted,
		Initialized:     g.initialized,
		ClientVerify:    cloneBytes(g.clientVerify),
		ServerVerify:    cloneBytes(g.serverVerify),
		Count:           g.stats.Renegotiations,
		LastRenegMS:     g.lastRenegMS,
		RenegInProgress: g.renegPending,
		Stats:           g.stats,
	}, nil
}

// Restore 用快照整体替换网关状态。
func (g *RenegPrefixGate) Restore(state RenegSnapshot) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if state.Version != snapshotVersion {
		return ErrSnapshotVersion
	}

	g.initialStarted = state.InitialStarted
	g.initialized = state.Initialized
	g.clientVerify = cloneBytes(state.ClientVerify)
	g.serverVerify = cloneBytes(state.ServerVerify)
	g.renegPending = state.RenegInProgress
	g.lastRenegMS = state.LastRenegMS
	g.stats = state.Stats
	g.stats.Renegotiations = state.Count
	return nil
}

// Reset 清空网关状态与计数。
func (g *RenegPrefixGate) Reset() {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.initialStarted = false
	g.initialized = false
	g.clientVerify = nil
	g.serverVerify = nil
	g.renegPending = false
	g.lastRenegMS = 0
	g.stats = RenegStats{}
}
