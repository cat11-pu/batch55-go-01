package task

import (
	"errors"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数缺失或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrHandshakeOrder 表示本地 SYN 还没发出就应用了对端选项。
	ErrHandshakeOrder = errors.New("handshake order violated")
	// ErrAlreadyApplied 表示对端选项已经协商过一次。
	ErrAlreadyApplied = errors.New("peer options already applied")
	// ErrTimestampsOff 表示时间戳没有双向启用，不能做接收侧判定。
	ErrTimestampsOff = errors.New("timestamps not negotiated")
	// ErrTimestampStale 表示 TSval 被接收侧判为过期。
	ErrTimestampStale = errors.New("timestamp stale")
	// ErrSackNotOffered 表示该方向的 SACK 没有在握手中声明。
	ErrSackNotOffered = errors.New("sack not offered")
	// ErrTimestampsRequired 表示对外转发重复段之前必须先启用时间戳。
	ErrTimestampsRequired = errors.New("timestamps required")
	// ErrSnapshotVersion 表示快照版本不受支持。
	ErrSnapshotVersion = errors.New("snapshot version unsupported")
	// ErrSnapshotConfig 表示快照配置与当前协商器配置不一致。
	ErrSnapshotConfig = errors.New("snapshot config mismatch")
)

const (
	// snapshotVersion 是 OptionState 当前支持的持久化版本。
	snapshotVersion = 1
	// minEffectiveMSS 是 MSS 钳制下界（RFC 879 最小 MSS）。
	minEffectiveMSS = 536
	// maxEffectiveMSS 是 MSS 钳制上界（65535 减 40 字节 IP/TCP 头）。
	maxEffectiveMSS = 65495
	// maxWindowScale 是窗口移位的协议上限。
	maxWindowScale = 14
	// tcpHeaderOverhead 是 MSS 推算时扣除的 IP 与 TCP 固定头长度。
	tcpHeaderOverhead = 40
)

// OptionConfig 保存本地握手能力与出口链路参数。
type OptionConfig struct {
	LocalMSS        int
	OutboundMTU     int
	LocalWScale     int
	SACKRequested   bool
	TimestampWanted bool
}

// SynOptions 是 SYN 段携带的选项集合，MSS 为 0 表示缺失。
type SynOptions struct {
	MSS           int
	WScale        int
	HasWScale     bool
	HasTimestamps bool
	SACKPermitted bool
}

// Negotiated 是握手完成后实际生效的选项。
type Negotiated struct {
	MSS          int
	ScaleEnabled bool
	WScale       uint8
	Timestamps   bool
	SackOut      bool
	SackIn       bool
}

// Verdict 是一次接收侧时间戳检查的结论。
type Verdict struct {
	Accepted  bool
	Reason    string
	TSval     uint32
	LastTSval uint32
	SeenAt    time.Time
}

// OptionStats 汇总协商与接收侧判定计数。
type OptionStats struct {
	Offers      int
	Applies     int
	Accepted    int
	Rejected    int
	SackEnabled int
}

// OptionState 是可持久化的协商与门禁状态。
type OptionState struct {
	Version     int
	Config      OptionConfig
	Negotiated  Negotiated
	Applied     bool
	LastTSval   uint32
	HaveTSval   bool
	LastSeen    time.Time
	SackOut     bool
	SackIn      bool
	Offers      int
	Applies     int
	Accepted    int
	Rejected    int
	SackEnables int
}

// OptionNegotiator 负责一次握手内的选项收窄与接收侧时间戳门禁。
type OptionNegotiator struct {
	mu sync.Mutex

	cfg OptionConfig

	// offered 记录本地 SYN（Offer）是否已经发出。
	offered bool
	// applied 记录对端选项是否已经完成唯一一次协商。
	applied bool

	// offerCount 累计 Offer 调用次数。
	offerCount int
	// applyCount 累计成功完成的协商次数（同一连接至多一次）。
	applyCount int

	// negotiated 是本次握手收窄后的不可变生效结果。
	negotiated Negotiated

	// haveLastTS 表示是否已有最近有效 TSval。
	haveLastTS bool
	// lastTSval 是 PAWS 门禁记住的最近有效时间戳。
	lastTSval uint32
	// lastSeen 是最近一次接受时间戳时的本地时间。
	lastSeen time.Time
	// accepted 是接收侧接受的段数（含相等与回绕后更新）。
	accepted int
	// rejected 是接收侧判为过期（PAWS）并拦截的段数。
	rejected int

	// sackOutEnabled 表示方向 0：本端是否放行外发 SACK 区块。
	sackOutEnabled bool
	// sackInEnabled 表示方向 1：本端是否放行接收对端 SACK 区块。
	sackInEnabled bool
	// sackEnableCount 累计成功的 EnableSack 调用次数。
	sackEnableCount int
}

// NewOptionNegotiator 按本地能力创建协商器。
func NewOptionNegotiator(cfg OptionConfig) *OptionNegotiator {
	return &OptionNegotiator{cfg: cfg}
}

// resolveEffectiveMSS 按“对端 MSS 与出口 MTU-40 取小，再钳制”的规则
// 计算本端发送分片上限。对端缺失 MSS 时直接取最小 MSS，不用 MTU 推算顶替。
func resolveEffectiveMSS(cfg OptionConfig, peer SynOptions) int {
	if peer.MSS == 0 {
		return minEffectiveMSS
	}

	mss := peer.MSS
	if cfg.OutboundMTU > 0 {
		if fromMTU := cfg.OutboundMTU - tcpHeaderOverhead; fromMTU < mss {
			mss = fromMTU
		}
	}
	if mss < minEffectiveMSS {
		mss = minEffectiveMSS
	}
	if mss > maxEffectiveMSS {
		mss = maxEffectiveMSS
	}
	return mss
}

// resolveWindowScale 在双方都提供窗口缩放时取较小移位并封顶 14。
func resolveWindowScale(localScale int, peer SynOptions) uint8 {
	shift := localScale
	if peer.WScale < shift {
		shift = peer.WScale
	}
	if shift > maxWindowScale {
		shift = maxWindowScale
	}
	if shift < 0 {
		shift = 0
	}
	return uint8(shift)
}

// timestampOlder 按 RFC 7323 的有符号差值比较 TSval 新旧，
// 因此 uint32 回绕附近仍能正确识别更新的值。
func timestampOlder(candidate, last uint32) bool {
	return int32(candidate-last) < 0
}

// Offer 返回本地 SYN 要携带的选项。
func (n *OptionNegotiator) Offer() SynOptions {
	n.mu.Lock()
	defer n.mu.Unlock()

	n.offerCount++
	n.offered = true
	return SynOptions{
		MSS:           n.cfg.LocalMSS,
		WScale:        n.cfg.LocalWScale,
		HasWScale:     true,
		HasTimestamps: n.cfg.TimestampWanted,
		SACKPermitted: n.cfg.SACKRequested,
	}
}

// ApplyPeer 收窄本地与对端能力并返回生效选项。
func (n *OptionNegotiator) ApplyPeer(syn SynOptions) (Negotiated, error) {
	n.mu.Lock()
	defer n.mu.Unlock()

	if n.applied {
		return n.negotiated, ErrAlreadyApplied
	}
	if !n.offered {
		return Negotiated{}, ErrHandshakeOrder
	}

	scaleEnabled := syn.HasWScale
	neg := Negotiated{
		MSS:          resolveEffectiveMSS(n.cfg, syn),
		ScaleEnabled: scaleEnabled,
		WScale:       0,
		Timestamps:   n.cfg.TimestampWanted && syn.HasTimestamps,
		SackOut:      syn.SACKPermitted,
		SackIn:       n.cfg.SACKRequested,
	}
	if scaleEnabled {
		neg.WScale = resolveWindowScale(n.cfg.LocalWScale, syn)
	}

	// 一次性落盘：先构造完整结果再替换，保证读侧永远看不到半更新状态。
	n.negotiated = neg
	n.applied = true
	n.applyCount++
	return neg, nil
}

// Current 返回当前生效的选项。
func (n *OptionNegotiator) Current() Negotiated {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.negotiated
}

// EffectiveMSS 返回生效的 MSS。
func (n *OptionNegotiator) EffectiveMSS() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.negotiated.MSS
}

// EncodeScale 按生效移位换算通告窗口。
func (n *OptionNegotiator) EncodeScale(window uint32) uint32 {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.negotiated.ScaleEnabled {
		return window
	}
	return window >> n.negotiated.WScale
}

// CheckTimestamp 对到达段的 TSval 做接收侧判定。
func (n *OptionNegotiator) CheckTimestamp(tsval uint32, now time.Time) (Verdict, error) {
	n.mu.Lock()
	defer n.mu.Unlock()

	if !n.negotiated.Timestamps {
		return Verdict{}, ErrTimestampsOff
	}

	if n.haveLastTS && timestampOlder(tsval, n.lastTSval) {
		n.rejected++
		return Verdict{
			Accepted:  false,
			Reason:    "paws",
			TSval:     tsval,
			LastTSval: n.lastTSval,
			SeenAt:    now,
		}, ErrTimestampStale
	}

	n.haveLastTS = true
	n.lastTSval = tsval
	n.lastSeen = now
	n.accepted++
	return Verdict{
		Accepted:  true,
		Reason:    "",
		TSval:     tsval,
		LastTSval: tsval,
		SeenAt:    now,
	}, nil
}

// EnableSack 按方向启用 SACK 区块转发或接收。
func (n *OptionNegotiator) EnableSack(dir int) error {
	n.mu.Lock()
	defer n.mu.Unlock()

	switch dir {
	case 0:
		// 方向 0：本端外发 SACK 区块，需要对端声明 SACK 且时间戳双向启用。
		if !n.negotiated.SackOut {
			return ErrSackNotOffered
		}
		if !n.negotiated.Timestamps {
			return ErrTimestampsRequired
		}
		n.sackOutEnabled = true
		n.sackEnableCount++
		return nil
	case 1:
		// 方向 1：本端接收对端 SACK 区块，只要求本地在握手中声明过 SACK。
		if !n.negotiated.SackIn {
			return ErrSackNotOffered
		}
		n.sackInEnabled = true
		n.sackEnableCount++
		return nil
	default:
		return ErrInvalidInput
	}
}

// SackDirections 返回两个方向当前的 SACK 启用状态。
func (n *OptionNegotiator) SackDirections() (bool, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.sackOutEnabled, n.sackInEnabled
}

// Stats 返回累计计数。
func (n *OptionNegotiator) Stats() OptionStats {
	n.mu.Lock()
	defer n.mu.Unlock()
	return OptionStats{
		Offers:      n.offerCount,
		Applies:     n.applyCount,
		Accepted:    n.accepted,
		Rejected:    n.rejected,
		SackEnabled: n.sackEnableCount,
	}
}

// Snapshot 导出协商状态。
func (n *OptionNegotiator) Snapshot() (OptionState, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return OptionState{
		Version:     snapshotVersion,
		Config:      n.cfg,
		Negotiated:  n.negotiated,
		Applied:     n.applied,
		LastTSval:   n.lastTSval,
		HaveTSval:   n.haveLastTS,
		LastSeen:    n.lastSeen,
		SackOut:     n.sackOutEnabled,
		SackIn:      n.sackInEnabled,
		Offers:      n.offerCount,
		Applies:     n.applyCount,
		Accepted:    n.accepted,
		Rejected:    n.rejected,
		SackEnables: n.sackEnableCount,
	}, nil
}

// Restore 从快照恢复协商状态。
func (n *OptionNegotiator) Restore(s OptionState) error {
	n.mu.Lock()
	defer n.mu.Unlock()

	// 校验全部通过后才替换状态，保证恢复失败时实例不出现半更新。
	if s.Version != snapshotVersion {
		return ErrSnapshotVersion
	}
	if s.Config != n.cfg {
		return ErrSnapshotConfig
	}

	n.cfg = s.Config
	n.offered = s.Offers > 0 || s.Applied
	n.applied = s.Applied
	n.negotiated = s.Negotiated
	n.haveLastTS = s.HaveTSval
	n.lastTSval = s.LastTSval
	n.lastSeen = s.LastSeen
	n.sackOutEnabled = s.SackOut
	n.sackInEnabled = s.SackIn
	n.offerCount = s.Offers
	n.applyCount = s.Applies
	n.accepted = s.Accepted
	n.rejected = s.Rejected
	n.sackEnableCount = s.SackEnables
	return nil
}
