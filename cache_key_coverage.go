package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
	"unicode"
)

var (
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

const (
	stateVersion      = 1
	defaultMaxSamples = 2048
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
	mu        sync.RWMutex
	cfg       CacheConfig
	keyFields []string
	exchanges []Exchange
}

// NewCacheCoverage 创建覆盖审计器。
func NewCacheCoverage(cfg CacheConfig) *CacheCoverage {
	return &CacheCoverage{
		cfg: CacheConfig{
			AllowedMethods:     append([]string(nil), cfg.AllowedMethods...),
			CacheableStatus:    append([]int(nil), cfg.CacheableStatus...),
			SharedAllowed:      cfg.SharedAllowed,
			AttackerControlled: append([]string(nil), cfg.AttackerControlled...),
			MaxSamples:         cfg.MaxSamples,
		},
		keyFields: []string{},
	}
}

// SetKeyFields 登记缓存键字段。
func (c *CacheCoverage) SetKeyFields(fields []string) error {
	normalized, err := normalizeFields(fields, true)
	if err != nil {
		return err
	}
	if len(fields) == 0 {
		normalized = []string{}
	}

	c.mu.Lock()
	c.keyFields = normalized
	c.mu.Unlock()
	return nil
}

// AddExchange 追加一条样本。
func (c *CacheCoverage) AddExchange(ex Exchange) error {
	if err := validateRequest(ex.Request, ex.Status, true); err != nil {
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.exchanges) >= c.maxSamples() {
		return ErrSampleLimit
	}
	c.exchanges = append(c.exchanges, cloneExchange(ex))
	return nil
}

// KeyFor 按当前键字段构造请求的缓存键。
func (c *CacheCoverage) KeyFor(req RequestMeta) (string, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return buildKey(req, c.keyFields)
}

// Assess 判定单次样本的可缓存性、键与未键控差异。
func (c *CacheCoverage) Assess(ex Exchange) (Assessment, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.assessLocked(ex)
}

// UnkeyedInputs 返回影响响应却未进键的请求字段。
func (c *CacheCoverage) UnkeyedInputs(ex Exchange) []string {
	c.mu.RLock()
	defer c.mu.RUnlock()

	a, err := c.assessLocked(ex)
	if err != nil || !a.Cacheable {
		return nil
	}
	return dedupSorted(a.Unkeyed)
}

// RiskScore 把未键控差异折算为风险分。
func (c *CacheCoverage) RiskScore(a Assessment) int {
	if !a.Cacheable {
		return 0
	}

	attackerControlled := make(map[string]struct{}, len(c.cfg.AttackerControlled))
	for _, field := range c.cfg.AttackerControlled {
		attackerControlled[strings.ToLower(strings.TrimSpace(field))] = struct{}{}
	}

	score := 0
	for _, field := range a.Unkeyed {
		name := strings.ToLower(strings.TrimSpace(field))
		if name == "" {
			continue
		}
		if _, ok := attackerControlled[name]; ok {
			score += 3
		} else {
			score++
		}
		if score >= 10 {
			return 10
		}
	}
	return score
}

// Snapshot 导出覆盖状态。
func (c *CacheCoverage) Snapshot() (CoverageState, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	state := CoverageState{
		Version:   stateVersion,
		KeyFields: append([]string(nil), c.keyFields...),
		Exchanges: make([]Exchange, len(c.exchanges)),
	}
	if state.KeyFields == nil {
		state.KeyFields = []string{}
	}
	for i, ex := range c.exchanges {
		state.Exchanges[i] = cloneExchange(ex)
	}
	return state, nil
}

// Restore 从快照恢复覆盖状态。
func (c *CacheCoverage) Restore(s CoverageState) error {
	if s.Version != stateVersion {
		return ErrStateMismatch
	}

	keyFields, err := normalizeFields(s.KeyFields, true)
	if err != nil {
		return err
	}
	if len(s.KeyFields) == 0 {
		keyFields = []string{}
	}

	exchanges := make([]Exchange, len(s.Exchanges))
	for i, ex := range s.Exchanges {
		exchanges[i] = cloneExchange(ex)
	}

	c.mu.Lock()
	c.keyFields = keyFields
	c.exchanges = exchanges
	c.mu.Unlock()
	return nil
}

// Reset 清空样本与计数，保留键字段。
func (c *CacheCoverage) Reset() {
	c.mu.Lock()
	c.exchanges = nil
	c.mu.Unlock()
}

// Stats 返回样本与风险汇总。
func (c *CacheCoverage) Stats() CoverageStats {
	c.mu.RLock()
	defer c.mu.RUnlock()

	stats := CoverageStats{Exchanges: len(c.exchanges)}
	keys := make(map[string]struct{})
	for _, ex := range c.exchanges {
		a, err := c.assessLocked(ex)
		if err != nil || !a.Cacheable {
			stats.Uncacheable++
			continue
		}
		stats.Cacheable++
		keys[a.Key] = struct{}{}
		if a.Risk > stats.MaxRisk {
			stats.MaxRisk = a.Risk
		}
		if len(a.Unkeyed) > 0 {
			stats.Unkeyed++
		}
	}
	stats.Keys = len(keys)
	return stats
}

func (c *CacheCoverage) maxSamples() int {
	if c.cfg.MaxSamples <= 0 {
		return defaultMaxSamples
	}
	return c.cfg.MaxSamples
}

func (c *CacheCoverage) assessLocked(ex Exchange) (Assessment, error) {
	if err := validateRequest(ex.Request, ex.Status, true); err != nil {
		return Assessment{}, err
	}

	fail := func(reason error) (Assessment, error) {
		return Assessment{Cacheable: false, Reason: reason}, nil
	}

	if !c.cfg.SharedAllowed {
		return fail(ErrSharedDisabled)
	}

	method := strings.ToUpper(strings.TrimSpace(ex.Request.Method))
	if !c.methodAllowed(method) {
		return fail(ErrMethodNotAllowed)
	}
	if !c.statusCacheable(ex.Status) {
		return fail(ErrStatusNotCacheable)
	}

	headers := canonicalHeaders(ex.Headers)
	if hasPrivateDirective(headers["cache-control"]) {
		return fail(ErrPrivateDirective)
	}

	vary, hasStar := parseVary(headers["vary"])
	if hasStar {
		return fail(ErrVaryStar)
	}

	if strings.TrimSpace(headers["set-cookie"]) != "" {
		return fail(ErrSetCookie)
	}

	if method == "POST" || method == "PATCH" {
		if strings.TrimSpace(headers["content-location"]) == "" {
			return fail(ErrMissingContentLocation)
		}
	}

	fields := mergeFields(c.keyFields, vary)
	key, err := buildKey(ex.Request, fields)
	if err != nil {
		return Assessment{}, err
	}

	assessment := Assessment{
		Cacheable: true,
		Key:       key,
		Unkeyed:   unkeyedFields(ex, fields),
	}
	assessment.Risk = c.RiskScore(assessment)
	return assessment, nil
}

func (c *CacheCoverage) methodAllowed(method string) bool {
	for _, allowed := range c.cfg.AllowedMethods {
		if strings.ToUpper(strings.TrimSpace(allowed)) == method {
			return true
		}
	}
	return false
}

func (c *CacheCoverage) statusCacheable(status int) bool {
	for _, candidate := range c.cfg.CacheableStatus {
		if candidate == status {
			return true
		}
	}
	return false
}

func validateRequest(req RequestMeta, status int, checkStatus bool) error {
	if strings.TrimSpace(req.Method) == "" || strings.TrimSpace(req.Path) == "" {
		return ErrInvalidRequest
	}
	if checkStatus && status <= 0 {
		return ErrInvalidRequest
	}
	return nil
}

func normalizeFields(fields []string, validate bool) ([]string, error) {
	if len(fields) == 0 {
		return []string{}, nil
	}

	seen := make(map[string]struct{}, len(fields))
	normalized := make([]string, 0, len(fields))
	for _, field := range fields {
		name := strings.ToLower(strings.TrimSpace(field))
		if validate && !validFieldName(name) {
			return nil, ErrInvalidField
		}
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		normalized = append(normalized, name)
	}
	sort.Strings(normalized)
	return normalized, nil
}

func validFieldName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if r > unicode.MaxASCII {
			return false
		}
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			continue
		}
		switch r {
		case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '~':
			continue
		default:
			return false
		}
	}
	return true
}

func mergeFields(groups ...[]string) []string {
	seen := make(map[string]struct{})
	merged := make([]string, 0)
	for _, group := range groups {
		for _, field := range group {
			name := strings.ToLower(strings.TrimSpace(field))
			if name == "" {
				continue
			}
			if _, ok := seen[name]; ok {
				continue
			}
			seen[name] = struct{}{}
			merged = append(merged, name)
		}
	}
	sort.Strings(merged)
	return merged
}

func buildKey(req RequestMeta, fields []string) (string, error) {
	if err := validateRequest(req, 0, false); err != nil {
		return "", err
	}

	method := strings.ToUpper(strings.TrimSpace(req.Method))
	path := strings.TrimSpace(req.Path)
	var b strings.Builder
	b.WriteString(method)
	b.WriteByte(' ')
	b.WriteString(path)
	if req.Query != "" {
		b.WriteByte('?')
		b.WriteString(req.Query)
	}
	if len(fields) == 0 {
		return b.String(), nil
	}

	headers := canonicalHeaders(req.Headers)
	fields = mergeFields(fields)
	b.WriteByte('|')
	for i, field := range fields {
		if i > 0 {
			b.WriteByte(';')
		}
		b.WriteString(field)
		b.WriteByte('=')
		b.WriteString(headers[field])
	}
	return b.String(), nil
}

func canonicalHeaders(headers map[string]string) map[string]string {
	if len(headers) == 0 {
		return map[string]string{}
	}

	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	canonical := make(map[string]string, len(headers))
	for _, key := range keys {
		name := strings.ToLower(strings.TrimSpace(key))
		if name == "" {
			continue
		}
		canonical[name] = headers[key]
	}
	return canonical
}

func hasPrivateDirective(cacheControl string) bool {
	for _, directive := range strings.Split(cacheControl, ",") {
		d := strings.TrimSpace(strings.ToLower(directive))
		if d == "" {
			continue
		}
		if i := strings.IndexByte(d, '='); i >= 0 {
			d = strings.TrimSpace(d[:i])
		}
		if d == "private" || d == "no-store" {
			return true
		}
	}
	return false
}

func parseVary(value string) ([]string, bool) {
	if strings.TrimSpace(value) == "" {
		return nil, false
	}

	fields := make([]string, 0)
	for _, part := range strings.Split(value, ",") {
		name := strings.ToLower(strings.TrimSpace(part))
		if name == "" {
			continue
		}
		if name == "*" {
			return nil, true
		}
		fields = append(fields, name)
	}
	return mergeFields(fields), false
}

func unkeyedFields(ex Exchange, keyFields []string) []string {
	inKey := make(map[string]struct{}, len(keyFields)+3)
	for _, field := range keyFields {
		inKey[field] = struct{}{}
	}
	inKey["method"] = struct{}{}
	inKey["path"] = struct{}{}
	inKey["query"] = struct{}{}

	unkeyed := make([]string, 0)
	for _, field := range ex.DependsOn {
		name := strings.ToLower(strings.TrimSpace(field))
		if name == "" {
			continue
		}
		if _, ok := inKey[name]; ok {
			continue
		}
		unkeyed = append(unkeyed, name)
	}
	return dedupSorted(unkeyed)
}

func dedupSorted(fields []string) []string {
	if len(fields) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(fields))
	result := make([]string, 0, len(fields))
	for _, field := range fields {
		name := strings.ToLower(strings.TrimSpace(field))
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		result = append(result, name)
	}
	sort.Strings(result)
	return result
}

func cloneExchange(ex Exchange) Exchange {
	req := ex.Request
	req.Headers = cloneStringMap(ex.Request.Headers)
	return Exchange{
		Request:   req,
		Status:    ex.Status,
		Headers:   cloneStringMap(ex.Headers),
		DependsOn: append([]string(nil), ex.DependsOn...),
	}
}

func cloneStringMap(src map[string]string) map[string]string {
	if src == nil {
		return nil
	}
	dst := make(map[string]string, len(src))
	for key, value := range src {
		dst[key] = value
	}
	return dst
}
