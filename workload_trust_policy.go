package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数缺失或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrPolicyExists 表示策略标识已经被占用。
	ErrPolicyExists = errors.New("policy exists")
	// ErrPolicyUnknown 表示策略标识没有登记。
	ErrPolicyUnknown = errors.New("policy unknown")
	// ErrPatternInvalid 表示 subject 模式不符合整段通配的约定。
	ErrPatternInvalid = errors.New("pattern invalid")
	// ErrNoPolicy 表示没有任何策略同时命中本次请求。
	ErrNoPolicy = errors.New("no policy matched")
	// ErrTTLExceeded 表示请求寿命超过实例允许的绝对上限。
	ErrTTLExceeded = errors.New("ttl exceeded")
)

// TrustConfig 保存实例的绝对寿命上限与时钟。
type TrustConfig struct {
	MaxLifetime time.Duration
	Clock       func() time.Time
}

// PolicySpec 是一条待登记的信任策略。
type PolicySpec struct {
	ID             string
	Issuer         string
	Audience       string
	SubjectPattern string
	MaxLifetime    time.Duration
	Conditions     map[string]string
}

// PolicyInfo 是一条已登记策略的只读视图。
type PolicyInfo struct {
	ID             string
	Issuer         string
	Audience       string
	SubjectPattern string
	MaxLifetime    time.Duration
	Conditions     map[string]string
	Disabled       bool
}

// IdentityRequest 是一次工作负载身份求值请求。
type IdentityRequest struct {
	Issuer            string
	Audience          string
	Subject           string
	Conditions        map[string]string
	RequestedLifetime time.Duration
}

// Decision 是求值通过后签发的短时凭证。
type Decision struct {
	PolicyID  string
	Subject   string
	Audience  string
	Lifetime  time.Duration
	IssuedAt  time.Time
	ExpiresAt time.Time
	Token     string
}

// TrustStats 汇总求值与签发计数。
type TrustStats struct {
	Evaluations int
	Issued      int
	Denied      int
}

// TrustSnapshot 是策略集合的可持久化快照。
type TrustSnapshot struct {
	Version  int
	Policies map[string]PolicyInfo
	Seq      int
}

// TrustPolicy 按 issuer 索引并求值工作负载身份策略。
type TrustPolicy struct {
	cfg TrustConfig
}

// NewTrustPolicy 按实例配置创建策略集合。
func NewTrustPolicy(cfg TrustConfig) *TrustPolicy {
	return &TrustPolicy{cfg: cfg}
}

// Define 登记一条策略并返回策略标识。
func (t *TrustPolicy) Define(spec PolicySpec) (string, error) {
	return "", errNotImplemented
}

// Disable 停用一条策略。
func (t *TrustPolicy) Disable(id string) error {
	return errNotImplemented
}

// Enable 重新启用一条策略。
func (t *TrustPolicy) Enable(id string) error {
	return errNotImplemented
}

// Policy 查询一条策略的只读视图。
func (t *TrustPolicy) Policy(id string) (PolicyInfo, bool) {
	return PolicyInfo{}, false
}

// PoliciesFor 返回某个 issuer 下已启用的策略，按标识升序。
func (t *TrustPolicy) PoliciesFor(issuer string) []PolicyInfo {
	return nil
}

// Evaluate 求值一次身份请求并签发凭证。
func (t *TrustPolicy) Evaluate(req IdentityRequest) (Decision, error) {
	return Decision{}, errNotImplemented
}

// Count 返回已登记的策略数量。
func (t *TrustPolicy) Count() int {
	return 0
}

// Stats 返回求值与签发计数。
func (t *TrustPolicy) Stats() TrustStats {
	return TrustStats{}
}

// Snapshot 导出策略集合。
func (t *TrustPolicy) Snapshot() TrustSnapshot {
	return TrustSnapshot{}
}

// Restore 从快照恢复策略集合。
func (t *TrustPolicy) Restore(snap TrustSnapshot) error {
	return errNotImplemented
}
