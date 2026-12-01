package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidKey 表示 kid、密钥或算法集合为空。
	ErrInvalidKey = errors.New("invalid key material")
	// ErrKeyExists 表示 kid 已经登记。
	ErrKeyExists = errors.New("key already registered")
	// ErrUnknownKey 表示 kid 从未登记。
	ErrUnknownKey = errors.New("unknown key")
	// ErrKeyRetired 表示 kid 已经退场。
	ErrKeyRetired = errors.New("key retired")
	// ErrKeyExpired 表示没有处于生效窗口内的密钥代。
	ErrKeyExpired = errors.New("key expired")
	// ErrInvalidWindow 表示生效窗口起点晚于终点。
	ErrInvalidWindow = errors.New("invalid key window")
	// ErrAlgNotAllowed 表示信封算法不在该代允许集合内。
	ErrAlgNotAllowed = errors.New("algorithm not allowed")
	// ErrMissingHeader 表示签名覆盖的头在信封里缺失。
	ErrMissingHeader = errors.New("missing signed header")
	// ErrSignatureMismatch 表示签名与规范化字节不匹配。
	ErrSignatureMismatch = errors.New("signature mismatch")
	// ErrEmptyBatch 表示批量校验没有输入。
	ErrEmptyBatch = errors.New("empty batch")
	// ErrStateMismatch 表示快照版本不受支持。
	ErrStateMismatch = errors.New("state version mismatch")
)

// KeyMaterial 是一代密钥及其生效窗口与允许算法。
type KeyMaterial struct {
	Secret     string
	Algorithms []string
	NotBefore  time.Time
	NotAfter   time.Time
}

// PolicyConfig 提供可替换的时钟。
type PolicyConfig struct {
	Now func() time.Time
}

// Envelope 是待校验的分离签名信封。
type Envelope struct {
	Kid           string
	Alg           string
	Signature     string
	Headers       map[string]string
	SignedHeaders []string
}

// Verdict 是一次验签结论。
type Verdict struct {
	Kid        string
	Valid      bool
	Generation int
	Alg        string
	Reason     string
}

// KeyEvent 是一条密钥审计事件。
type KeyEvent struct {
	Op         string
	Kid        string
	Generation int
	At         time.Time
}

// KeyRecord 是快照里的一个 kid 记录。
type KeyRecord struct {
	Kid         string
	Generations []KeyMaterial
	Retired     bool
	Active      int
}

// PolicyState 是可持久化的策略快照。
type PolicyState struct {
	Version int
	Keys    []KeyRecord
}

// PolicyStats 汇总密钥与事件规模。
type PolicyStats struct {
	Keys        int
	Generations int
	Retired     int
	Events      int
}

// SignaturePolicy 管理多代公钥与分离签名校验。
type SignaturePolicy struct{}

// NewSignaturePolicy 创建验签策略。
func NewSignaturePolicy(cfg PolicyConfig) *SignaturePolicy { return &SignaturePolicy{} }

// RegisterKey 登记一个 kid 的首代密钥。
func (p *SignaturePolicy) RegisterKey(kid string, k KeyMaterial) error { return errNotImplemented }

// Rotate 给已登记的 kid 追加新一代密钥。
func (p *SignaturePolicy) Rotate(kid string, next KeyMaterial) error { return errNotImplemented }

// Canonicalize 按固定规则重算头与负载的规范化字节。
func (p *SignaturePolicy) Canonicalize(headers map[string]string, body []byte) ([]byte, error) {
	return nil, errNotImplemented
}

// Sign 用当前活跃代为一个信封生成签名。
func (p *SignaturePolicy) Sign(kid string, headers map[string]string, signed []string, body []byte) (Envelope, error) {
	return Envelope{}, errNotImplemented
}

// Verify 校验一个信封。
func (p *SignaturePolicy) Verify(env Envelope, body []byte) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// VerifyBatch 逐条校验一批信封。
func (p *SignaturePolicy) VerifyBatch(envs []Envelope, body []byte) ([]Verdict, error) {
	return nil, errNotImplemented
}

// Retire 让一个 kid 退场。
func (p *SignaturePolicy) Retire(kid string) error { return errNotImplemented }

// Audit 返回密钥事件列表。
func (p *SignaturePolicy) Audit() []KeyEvent { return nil }

// Snapshot 导出策略快照。
func (p *SignaturePolicy) Snapshot() (PolicyState, error) { return PolicyState{}, errNotImplemented }

// Restore 从快照恢复策略。
func (p *SignaturePolicy) Restore(s PolicyState) error { return errNotImplemented }

// Keys 按 kid 升序返回已登记密钥。
func (p *SignaturePolicy) Keys() []string { return nil }

// Stats 返回密钥与事件统计。
func (p *SignaturePolicy) Stats() PolicyStats { return PolicyStats{} }
