package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidConfig 表示策略配置缺少必要字段。
	ErrInvalidConfig = errors.New("invalid policy config")
	// ErrInvalidVersion 表示版本号超出可登记范围。
	ErrInvalidVersion = errors.New("invalid version")
	// ErrNoCommonVersion 表示双方没有共同支持的版本。
	ErrNoCommonVersion = errors.New("no common version")
	// ErrNoCommonCipher 表示选定版本下没有共同套件。
	ErrNoCommonCipher = errors.New("no common cipher suite")
	// ErrUnknownVersion 表示版本尚未进入允许列表。
	ErrUnknownVersion = errors.New("unknown version")
	// ErrDuplicateALPN 表示 ALPN 列表里出现重复协议。
	ErrDuplicateALPN = errors.New("duplicate alpn protocol")
	// ErrInvalidALPN 表示 ALPN 协议名为空。
	ErrInvalidALPN = errors.New("invalid alpn protocol")
	// ErrALPNNotNegotiated 表示没有 ALPN 交集且策略不允许回落。
	ErrALPNNotNegotiated = errors.New("alpn not negotiated")
	// ErrDowngradeSentinel 表示按低版本放行却缺少降级哨兵。
	ErrDowngradeSentinel = errors.New("downgrade sentinel missing")
	// ErrInvalidSelection 表示传入的选择结果没有版本号。
	ErrInvalidSelection = errors.New("invalid selection")
	// ErrSnapshotVersion 表示快照版本号不可识别。
	ErrSnapshotVersion = errors.New("unsupported snapshot version")
)

// PolicyConfig 是协商策略的静态配置。
type PolicyConfig struct {
	Versions        []uint16
	RequireSentinel bool
	FallbackNoALPN  bool
}

// ClientHello 是客户端报价的摘要。
type ClientHello struct {
	Versions   []uint16
	Suites     []uint16
	ALPN       []string
	RandomTail []byte
}

// Selection 是一次协商的结果。
type Selection struct {
	Version uint16
	Cipher  uint16
	ALPN    string
}

// RejectReason 描述客户端报价里被拒的一项。
type RejectReason struct {
	Kind   string
	Value  string
	Detail string
}

// NegotiationStats 是协商计数。
type NegotiationStats struct {
	Negotiated        int
	Failed            int
	DowngradeRejected int
	ALPNFallback      int
}

// PolicyState 是可持久化的策略表快照。
type PolicyState struct {
	Version         int
	Versions        []uint16
	Ciphers         map[uint16][]uint16
	ALPN            []string
	RequireSentinel bool
	FallbackNoALPN  bool
	Stats           NegotiationStats
}

// NegotiationPolicy 按服务端策略表裁决版本、套件与 ALPN。
type NegotiationPolicy struct {
	cfg PolicyConfig
}

// NewNegotiationPolicy 按配置创建协商策略。
func NewNegotiationPolicy(cfg PolicyConfig) *NegotiationPolicy {
	return &NegotiationPolicy{cfg: cfg}
}

// AllowVersion 把一个版本加入允许列表；重复登记保持幂等。
func (p *NegotiationPolicy) AllowVersion(v uint16) error {
	return errNotImplemented
}

// SetCipherOrder 写入某个版本的套件优先表。
func (p *NegotiationPolicy) SetCipherOrder(v uint16, suites []uint16) error {
	return errNotImplemented
}

// SetALPN 设定服务端 ALPN 优先表。
func (p *NegotiationPolicy) SetALPN(protocols []string) error {
	return errNotImplemented
}

// Negotiate 从客户端报价中选出唯一的版本、套件与 ALPN。
func (p *NegotiationPolicy) Negotiate(hello ClientHello) (Selection, error) {
	return Selection{}, errNotImplemented
}

// CheckDowngrade 校验低版本协商是否带有降级哨兵。
func (p *NegotiationPolicy) CheckDowngrade(hello ClientHello, sel Selection) error {
	return errNotImplemented
}

// Explain 列出客户端报价里被策略拒绝的版本、套件与协议。
func (p *NegotiationPolicy) Explain(hello ClientHello) []RejectReason {
	return nil
}

// Snapshot 导出策略表与计数。
func (p *NegotiationPolicy) Snapshot() (PolicyState, error) {
	return PolicyState{}, errNotImplemented
}

// Restore 原子恢复策略表与计数。
func (p *NegotiationPolicy) Restore(s PolicyState) error {
	return errNotImplemented
}

// Stats 返回协商计数。
func (p *NegotiationPolicy) Stats() NegotiationStats {
	return NegotiationStats{}
}

// Reset 只清空计数，保留策略表。
func (p *NegotiationPolicy) Reset() {
}
