package task

import (
	"errors"
	"sync"
)

var (
	// ErrInvalidConfig 表示服务端允许的密钥交换算法列表为空。
	ErrInvalidConfig = errors.New("invalid kex config")
	// ErrDuplicateKexInit 表示同一侧重复提交 KEXINIT。
	ErrDuplicateKexInit = errors.New("duplicate kex init")
	// ErrIncompleteKexInit 表示协商前缺少一侧的 KEXINIT。
	ErrIncompleteKexInit = errors.New("incomplete kex init")
	// ErrNoCommonKex 表示双方没有共同的密钥交换算法。
	ErrNoCommonKex = errors.New("no common kex algorithm")
	// ErrNotNegotiated 表示尚未完成算法协商。
	ErrNotNegotiated = errors.New("kex not negotiated")
	// ErrUnexpectedNewKeys 表示没有新的交换却再次收到 NEWKEYS。
	ErrUnexpectedNewKeys = errors.New("unexpected newkeys")
	// ErrUnexpectedGuessPacket 表示未声明猜测却收到猜测包。
	ErrUnexpectedGuessPacket = errors.New("unexpected guessed packet")
	// ErrExtensionTampered 表示已声明的 strict 扩展在重交换中消失。
	ErrExtensionTampered = errors.New("strict extension tampered")
	// ErrExtInfoMisplaced 表示 KEX_EXT_INFO 的位置或次数不合规。
	ErrExtInfoMisplaced = errors.New("kex ext info misplaced")
	// ErrSnapshotVersion 表示快照版本号不可识别。
	ErrSnapshotVersion = errors.New("unsupported snapshot version")

	errUnknownPacketKind = errors.New("unknown packet kind")
)

const (
	snapshotVersion = 1

	clientStrictExtension = "kex-strict-c-v00@openssh.com"
	serverStrictExtension = "kex-strict-s-v00@openssh.com"
)

// KexConfig 是服务端的静态算法策略。
type KexConfig struct {
	AllowedKex []string
}

// KexInit 是一侧 KEXINIT 的可观察内容。
type KexInit struct {
	Extensions            []string
	KexAlgorithms         []string
	FirstKexPacketFollows bool
	GuessedKex            string
}

// StrictReason 说明 strict 模式为什么启用或回退。
type StrictReason string

const (
	// ReasonStrictEnabled 表示双方都声明了 strict 扩展。
	ReasonStrictEnabled StrictReason = "strict-enabled"
	// ReasonPeerUnsupported 表示至少一侧没有声明 strict 扩展。
	ReasonPeerUnsupported StrictReason = "peer-unsupported"
)

// NegotiatedKex 是一次算法协商的结果。
type NegotiatedKex struct {
	Algorithm string
	Strict    bool
	Reason    StrictReason
}

// PacketKind 是握手报文的类别。
type PacketKind string

const (
	PacketGuess   PacketKind = "guess"
	PacketKex     PacketKind = "kex"
	PacketExtInfo PacketKind = "ext-info"
	PacketOther   PacketKind = "other"
)

// KexStats 是协商器的计数。
type KexStats struct {
	ClientInits      int
	ServerInits      int
	Negotiations     int
	StrictEnabled    int
	StrictFallbacks  int
	TamperDetected   int
	GuessesDiscarded int
	NewKeys          int
	Reexchanges      int
}

// KexSnapshot 是协商器的可持久化状态。
type KexSnapshot struct {
	Version        int
	Client         *KexInit
	Server         *KexInit
	Negotiated     string
	Strict         bool
	SendSeq        uint32
	RecvSeq        uint32
	NewKeysDone    bool
	ExtInfoSeen    bool
	PacketsAfterNK int
	Stats          KexStats
}

// StrictKexGate 负责 strict-kex 协商与前缀截断判定。
type StrictKexGate struct {
	cfg KexConfig
	mu  sync.Mutex

	client *KexInit
	server *KexInit

	negotiated        bool
	negotiatedKex     NegotiatedKex
	reexchangePending bool

	sendSeq uint32
	recvSeq uint32

	newKeysDone    bool
	extInfoSeen    bool
	packetsAfterNK int

	stats KexStats
}

// NewStrictKexGate 校验配置并创建协商器。
func NewStrictKexGate(cfg KexConfig) (*StrictKexGate, error) {
	if len(cfg.AllowedKex) == 0 {
		return nil, ErrInvalidConfig
	}
	return &StrictKexGate{cfg: KexConfig{AllowedKex: cloneStrings(cfg.AllowedKex)}}, nil
}

// ClientInit 记录客户端的 KEXINIT。
func (g *StrictKexGate) ClientInit(init KexInit) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.client != nil {
		return ErrDuplicateKexInit
	}
	g.client = cloneKexInit(&init)
	g.stats.ClientInits++
	return nil
}

// ServerInit 记录服务端的 KEXINIT。
func (g *StrictKexGate) ServerInit(init KexInit) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.server != nil {
		return ErrDuplicateKexInit
	}
	g.server = cloneKexInit(&init)
	g.stats.ServerInits++
	return nil
}

// Negotiate 选出算法并给出 strict 裁决。
func (g *StrictKexGate) Negotiate() (NegotiatedKex, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.client == nil || g.server == nil {
		return NegotiatedKex{}, ErrIncompleteKexInit
	}

	if g.negotiated && !g.reexchangePending {
		return g.negotiatedKex, nil
	}

	algorithm := g.selectAlgorithmLocked()
	if algorithm == "" {
		return NegotiatedKex{}, ErrNoCommonKex
	}

	strict := declaresStrict(g.client.Extensions, clientStrictExtension) &&
		declaresStrict(g.server.Extensions, serverStrictExtension)
	reason := ReasonPeerUnsupported
	if strict {
		reason = ReasonStrictEnabled
	}

	result := NegotiatedKex{
		Algorithm: algorithm,
		Strict:    strict,
		Reason:    reason,
	}

	g.negotiated = true
	g.negotiatedKex = result
	g.reexchangePending = false
	g.newKeysDone = false
	g.extInfoSeen = false
	g.packetsAfterNK = 0
	g.stats.Negotiations++
	if strict {
		g.stats.StrictEnabled++
	} else {
		g.stats.StrictFallbacks++
	}

	return result, nil
}

// SendSequence 返回当前发送序列号。
func (g *StrictKexGate) SendSequence() uint32 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.sendSeq
}

// NextSendSequence 返回当前发送序列号并自增。
func (g *StrictKexGate) NextSendSequence() uint32 {
	g.mu.Lock()
	defer g.mu.Unlock()

	seq := g.sendSeq
	g.sendSeq++
	return seq
}

// RecvSequence 返回当前接收序列号。
func (g *StrictKexGate) RecvSequence() uint32 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.recvSeq
}

// OnNewKeys 处理 NEWKEYS 并按 strict 模式重置序列号。
func (g *StrictKexGate) OnNewKeys() (uint32, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !g.negotiated {
		return g.sendSeq, ErrNotNegotiated
	}
	if g.newKeysDone {
		return g.sendSeq, ErrUnexpectedNewKeys
	}

	g.newKeysDone = true
	g.reexchangePending = false
	g.extInfoSeen = false
	g.packetsAfterNK = 0
	g.stats.NewKeys++

	if g.negotiatedKex.Strict {
		g.sendSeq = 0
		g.recvSeq = 0
	}
	return g.sendSeq, nil
}

// AcceptPacket 处理一条握手报文。
func (g *StrictKexGate) AcceptPacket(kind PacketKind) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !g.negotiated {
		return ErrNotNegotiated
	}

	switch kind {
	case PacketGuess:
		if g.client == nil || !g.client.FirstKexPacketFollows {
			return ErrUnexpectedGuessPacket
		}
		if g.client.GuessedKex != g.negotiatedKex.Algorithm {
			g.stats.GuessesDiscarded++
			return nil
		}
	case PacketKex, PacketOther:
	case PacketExtInfo:
		if g.negotiatedKex.Strict {
			if !g.newKeysDone || g.packetsAfterNK != 0 || g.extInfoSeen {
				return ErrExtInfoMisplaced
			}
		}
		g.extInfoSeen = true
	default:
		return errUnknownPacketKind
	}

	g.sendSeq++
	if g.newKeysDone {
		g.packetsAfterNK++
	}
	return nil
}

// Reexchange 开始一次新的密钥交换。
func (g *StrictKexGate) Reexchange(client KexInit) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !g.negotiated {
		return ErrNotNegotiated
	}
	if g.negotiatedKex.Strict && !declaresStrict(client.Extensions, clientStrictExtension) {
		g.stats.TamperDetected++
		return ErrExtensionTampered
	}

	g.client = cloneKexInit(&client)
	g.reexchangePending = true
	g.newKeysDone = false
	g.extInfoSeen = false
	g.packetsAfterNK = 0
	g.stats.Reexchanges++
	return nil
}

// Stats 返回协商计数。
func (g *StrictKexGate) Stats() KexStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stats
}

// Snapshot 导出协商器状态。
func (g *StrictKexGate) Snapshot() (KexSnapshot, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	return KexSnapshot{
		Version:        snapshotVersion,
		Client:         cloneKexInit(g.client),
		Server:         cloneKexInit(g.server),
		Negotiated:     g.negotiatedKex.Algorithm,
		Strict:         g.negotiatedKex.Strict,
		SendSeq:        g.sendSeq,
		RecvSeq:        g.recvSeq,
		NewKeysDone:    g.newKeysDone,
		ExtInfoSeen:    g.extInfoSeen,
		PacketsAfterNK: g.packetsAfterNK,
		Stats:          g.stats,
	}, nil
}

// Restore 用快照整体替换协商器状态。
func (g *StrictKexGate) Restore(state KexSnapshot) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if state.Version != snapshotVersion {
		return ErrSnapshotVersion
	}

	g.client = cloneKexInit(state.Client)
	g.server = cloneKexInit(state.Server)
	g.sendSeq = state.SendSeq
	g.recvSeq = state.RecvSeq
	g.newKeysDone = state.NewKeysDone
	g.extInfoSeen = state.ExtInfoSeen
	g.packetsAfterNK = state.PacketsAfterNK
	g.stats = state.Stats

	if state.Negotiated != "" {
		reason := ReasonPeerUnsupported
		if state.Strict {
			reason = ReasonStrictEnabled
		}
		g.negotiated = true
		g.negotiatedKex = NegotiatedKex{
			Algorithm: state.Negotiated,
			Strict:    state.Strict,
			Reason:    reason,
		}
	} else {
		g.negotiated = false
		g.negotiatedKex = NegotiatedKex{}
	}

	g.reexchangePending = g.negotiated &&
		!state.NewKeysDone &&
		state.Stats.Reexchanges > 0 &&
		state.Stats.Reexchanges >= state.Stats.NewKeys
	return nil
}

// Reset 清空协商器状态与计数。
func (g *StrictKexGate) Reset() {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.client = nil
	g.server = nil
	g.negotiated = false
	g.negotiatedKex = NegotiatedKex{}
	g.reexchangePending = false
	g.sendSeq = 0
	g.recvSeq = 0
	g.newKeysDone = false
	g.extInfoSeen = false
	g.packetsAfterNK = 0
	g.stats = KexStats{}
}

func (g *StrictKexGate) selectAlgorithmLocked() string {
	allowed := make(map[string]struct{}, len(g.cfg.AllowedKex))
	for _, name := range g.cfg.AllowedKex {
		allowed[name] = struct{}{}
	}
	offered := make(map[string]struct{}, len(g.server.KexAlgorithms))
	for _, name := range g.server.KexAlgorithms {
		offered[name] = struct{}{}
	}

	for _, name := range g.client.KexAlgorithms {
		if name == "" {
			continue
		}
		if _, ok := allowed[name]; !ok {
			continue
		}
		if _, ok := offered[name]; !ok {
			continue
		}
		return name
	}
	return ""
}

func declaresStrict(extensions []string, name string) bool {
	for _, extension := range extensions {
		if extension == name {
			return true
		}
	}
	return false
}

func cloneKexInit(init *KexInit) *KexInit {
	if init == nil {
		return nil
	}
	copied := *init
	if init.Extensions != nil {
		copied.Extensions = cloneStrings(init.Extensions)
	}
	if init.KexAlgorithms != nil {
		copied.KexAlgorithms = cloneStrings(init.KexAlgorithms)
	}
	return &copied
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	return append([]string(nil), values...)
}
