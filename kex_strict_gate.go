package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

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
}

// NewStrictKexGate 校验配置并创建协商器。
func NewStrictKexGate(cfg KexConfig) (*StrictKexGate, error) {
	return &StrictKexGate{cfg: cfg}, errNotImplemented
}

// ClientInit 记录客户端的 KEXINIT。
func (g *StrictKexGate) ClientInit(init KexInit) error {
	return errNotImplemented
}

// ServerInit 记录服务端的 KEXINIT。
func (g *StrictKexGate) ServerInit(init KexInit) error {
	return errNotImplemented
}

// Negotiate 选出算法并给出 strict 裁决。
func (g *StrictKexGate) Negotiate() (NegotiatedKex, error) {
	return NegotiatedKex{}, errNotImplemented
}

// SendSequence 返回当前发送序列号。
func (g *StrictKexGate) SendSequence() uint32 {
	return 0
}

// NextSendSequence 返回当前发送序列号并自增。
func (g *StrictKexGate) NextSendSequence() uint32 {
	return 0
}

// RecvSequence 返回当前接收序列号。
func (g *StrictKexGate) RecvSequence() uint32 {
	return 0
}

// OnNewKeys 处理 NEWKEYS 并按 strict 模式重置序列号。
func (g *StrictKexGate) OnNewKeys() (uint32, error) {
	return 0, errNotImplemented
}

// AcceptPacket 处理一条握手报文。
func (g *StrictKexGate) AcceptPacket(kind PacketKind) error {
	return errNotImplemented
}

// Reexchange 开始一次新的密钥交换。
func (g *StrictKexGate) Reexchange(client KexInit) error {
	return errNotImplemented
}

// Stats 返回协商计数。
func (g *StrictKexGate) Stats() KexStats {
	return KexStats{}
}

// Snapshot 导出协商器状态。
func (g *StrictKexGate) Snapshot() (KexSnapshot, error) {
	return KexSnapshot{}, errNotImplemented
}

// Restore 用快照整体替换协商器状态。
func (g *StrictKexGate) Restore(state KexSnapshot) error {
	return errNotImplemented
}

// Reset 清空协商器状态与计数。
func (g *StrictKexGate) Reset() {
}
