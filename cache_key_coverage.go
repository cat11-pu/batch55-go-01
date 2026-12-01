package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidField 表示键字段为空或含非法字符。
	ErrInvalidField = errors.New("invalid cache key field")
	// ErrInvalidRequest 表示请求元数据缺方法、路径或状态码。
	ErrInvalidRequest = errors.New("invalid request metadata")
	// ErrSampleLimit 表示样本数已达到容量上限。
	ErrSampleLimit = errors.New("exchange sample limit reached")
	// ErrStateMismatch 表示快照版本不受支持。
	ErrStateMismatch = errors.New("state version mismatch")
	// ErrSharedDisabled 表示策略未开启共享缓存。
	ErrSharedDisabled = errors.New("shared cache disabled")
	// ErrMethodNotAllowed 表示方法不在缓存方法白名单内。
	ErrMethodNotAllowed = errors.New("method not allowed by cache policy")
	// ErrStatusNotCacheable 表示状态码不在可缓存状态集合内。
	ErrStatusNotCacheable = errors.New("status code not cacheable")
	// ErrPrivateDirective 表示响应声明了 private 或 no-store。
	ErrPrivateDirective = errors.New("private cache directive")
	// ErrSetCookie 表示响应带 Set-Cookie。
	ErrSetCookie = errors.New("set-cookie present in response")
	// ErrVaryStar 表示响应 Vary 为星号。
	ErrVaryStar = errors.New("vary star disables shared caching")
	// ErrMissingContentLocation 表示可缓存的 POST 响应缺少 Content-Location。
	ErrMissingContentLocation = errors.New("post response requires content-location")
)

// CacheConfig 是缓存策略配置。
type CacheConfig struct {
	AllowedMethods     []string
	CacheableStatus    []int
	SharedAllowed      bool
	AttackerControlled []string
	MaxSamples         int
}

// RequestMeta 是请求侧元数据。
type RequestMeta struct {
	Method  string
	Path    string
	Query   string
	Headers map[string]string
}

// Exchange 是一次请求与响应的样本。
type Exchange struct {
	Request   RequestMeta
	Status    int
	Headers   map[string]string
	DependsOn []string
}

// Assessment 是对单次样本的缓存覆盖判定。
type Assessment struct {
	Cacheable bool
	Key       string
	Reason    error
	Unkeyed   []string
	Risk      int
}

// CoverageState 是可持久化的覆盖状态。
type CoverageState struct {
	Version   int
	KeyFields []string
	Exchanges []Exchange
}

// CoverageStats 汇总样本与风险。
type CoverageStats struct {
	Exchanges   int
	Keys        int
	Cacheable   int
	Uncacheable int
	MaxRisk     int
	Unkeyed     int
}

// CacheCoverage 维护键字段并评估未键控差异。
type CacheCoverage struct {
	cfg CacheConfig
}

// NewCacheCoverage 创建覆盖审计器。
func NewCacheCoverage(cfg CacheConfig) *CacheCoverage { return &CacheCoverage{cfg: cfg} }

// SetKeyFields 登记缓存键字段。
func (c *CacheCoverage) SetKeyFields(fields []string) error { return errNotImplemented }

// AddExchange 追加一条样本。
func (c *CacheCoverage) AddExchange(ex Exchange) error { return errNotImplemented }

// KeyFor 按当前键字段构造请求的缓存键。
func (c *CacheCoverage) KeyFor(req RequestMeta) (string, error) { return "", errNotImplemented }

// Assess 判定单次样本的可缓存性、键与未键控差异。
func (c *CacheCoverage) Assess(ex Exchange) (Assessment, error) {
	return Assessment{}, errNotImplemented
}

// UnkeyedInputs 返回影响响应却未进键的请求字段。
func (c *CacheCoverage) UnkeyedInputs(ex Exchange) []string { return nil }

// RiskScore 把未键控差异折算为风险分。
func (c *CacheCoverage) RiskScore(a Assessment) int { return 0 }

// Snapshot 导出覆盖状态。
func (c *CacheCoverage) Snapshot() (CoverageState, error) { return CoverageState{}, errNotImplemented }

// Restore 从快照恢复覆盖状态。
func (c *CacheCoverage) Restore(s CoverageState) error { return errNotImplemented }

// Reset 清空样本与计数，保留键字段。
func (c *CacheCoverage) Reset() {}

// Stats 返回样本与风险汇总。
func (c *CacheCoverage) Stats() CoverageStats { return CoverageStats{} }
