package task

import (
	"container/list"
	"errors"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数为空或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidPolicy 表示策略文本为空或没有任何有效指令。
	ErrInvalidPolicy = errors.New("invalid policy")
	// ErrInvalidResource 表示待裁决的资源地址缺少协议或主机。
	ErrInvalidResource = errors.New("invalid resource")
	// ErrDirectiveMissing 表示指令自身和 default-src 都没有定义。
	ErrDirectiveMissing = errors.New("directive missing")
	// ErrStateMismatch 表示快照版本或站点源与当前实例不一致。
	ErrStateMismatch = errors.New("state mismatch")
)

const cacheCapacity = 256

// Kind 是资源类别，决定回落链从哪条指令开始。
type Kind int

const (
	// Script 对应脚本资源。
	Script Kind = iota
	// Style 对应样式资源。
	Style
	// Connect 对应连接类资源。
	Connect
	// Image 对应图片资源。
	Image
)

// String 返回资源类别的名字。
func (k Kind) String() string {
	switch k {
	case Script:
		return "script"
	case Style:
		return "style"
	case Connect:
		return "connect"
	case Image:
		return "image"
	default:
		return ""
	}
}

// Origin 是站点的协议、主机与端口三元组。
type Origin struct {
	Scheme string
	Host   string
	Port   int
}

// PolicyState 是可以跨重启保存的策略快照。
type PolicyState struct {
	Version int
	Policy  string
	Self    Origin
}

// PolicyStats 汇总裁决计数。
type PolicyStats struct {
	Evaluations int
	Hits        int
	Misses      int
	Evictions   int
	Denials     int
	Version     int
}

type cacheKey struct {
	kind     Kind
	resource string
	nonce    string
}

type cacheEntry struct {
	key     cacheKey
	allowed bool
}

// PolicyCheck 按一条 CSP 策略裁决资源是否放行。
type PolicyCheck struct {
	mu         sync.Mutex
	policy     string
	self       Origin
	directives map[string][]string
	version    int
	stats      PolicyStats
	cache      map[cacheKey]*list.Element
	order      *list.List
}

// NewPolicy 解析策略文本并绑定站点源。
func NewPolicy(policy string, self Origin) (*PolicyCheck, error) {
	directives, err := parsePolicy(policy)
	if err != nil {
		return nil, err
	}
	return &PolicyCheck{
		policy:     policy,
		self:       self,
		directives: directives,
		version:    1,
		cache:      make(map[cacheKey]*list.Element),
		order:      list.New(),
	}, nil
}

// Effective 返回本次裁决实际使用的指令名与源列表。
func (p *PolicyCheck) Effective(directive string) (string, []string, error) {
	name := normalizeDirectiveName(directive)

	p.mu.Lock()
	defer p.mu.Unlock()

	if sources, ok := p.directives[name]; ok {
		return name, copyStrings(sources), nil
	}
	if sources, ok := p.directives["default-src"]; ok {
		return "default-src", copyStrings(sources), nil
	}
	return "", nil, ErrDirectiveMissing
}

// Allow 裁决一条资源是否放行。
func (p *PolicyCheck) Allow(kind Kind, resource, nonce string) (bool, error) {
	directive, ok := kindDirective(kind)
	if !ok {
		return false, ErrInvalidInput
	}

	parsed, err := parseResource(resource)
	if err != nil {
		return false, ErrInvalidResource
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	key := cacheKey{kind: kind, resource: resource, nonce: nonce}
	if elem, ok := p.cache[key]; ok {
		entry := elem.Value.(*cacheEntry)
		p.stats.Evaluations++
		p.stats.Hits++
		if !entry.allowed {
			p.stats.Denials++
		}
		return entry.allowed, nil
	}

	p.stats.Evaluations++
	p.stats.Misses++

	sources, effectiveOK := p.effectiveSourcesLocked(directive)
	allowed := effectiveOK && p.matchesSourcesLocked(sources, parsed, nonce)
	if !allowed {
		p.stats.Denials++
	}

	p.storeVerdictLocked(key, allowed)
	return allowed, nil
}

// Directive 返回指令自身的源列表原文。
func (p *PolicyCheck) Directive(name string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()

	sources, ok := p.directives[normalizeDirectiveName(name)]
	if !ok {
		return nil
	}
	return copyStrings(sources)
}

// Directives 返回已定义的指令名，按字典序。
func (p *PolicyCheck) Directives() []string {
	p.mu.Lock()
	defer p.mu.Unlock()

	names := make([]string, 0, len(p.directives))
	for name := range p.directives {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Missing 返回既没有自身指令也没有 default-src 的类别指令名。
func (p *PolicyCheck) Missing() []string {
	p.mu.Lock()
	defer p.mu.Unlock()

	if _, ok := p.directives["default-src"]; ok {
		return []string{}
	}

	missing := make([]string, 0, 4)
	for _, name := range []string{"connect-src", "img-src", "script-src", "style-src"} {
		if _, ok := p.directives[name]; !ok {
			missing = append(missing, name)
		}
	}
	return missing
}

// Update 整体替换策略并清空裁决缓存。
func (p *PolicyCheck) Update(policy string) error {
	directives, err := parsePolicy(policy)
	if err != nil {
		return err
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	p.policy = policy
	p.directives = directives
	p.version++
	p.clearCacheLocked()
	return nil
}

// Snapshot 返回可持久化的策略快照。
func (p *PolicyCheck) Snapshot() (PolicyState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	return PolicyState{
		Version: 1,
		Policy:  p.policy,
		Self:    p.self,
	}, nil
}

// Restore 从快照恢复策略。
func (p *PolicyCheck) Restore(state PolicyState) error {
	if state.Version != 1 || !sameOrigin(state.Self, p.self) {
		return ErrStateMismatch
	}

	directives, err := parsePolicy(state.Policy)
	if err != nil {
		return err
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	p.policy = state.Policy
	p.directives = directives
	p.clearCacheLocked()
	return nil
}

// Stats 返回累计裁决计数。
func (p *PolicyCheck) Stats() PolicyStats {
	p.mu.Lock()
	defer p.mu.Unlock()

	stats := p.stats
	stats.Version = p.version
	return stats
}

func parsePolicy(policy string) (map[string][]string, error) {
	if strings.TrimSpace(policy) == "" {
		return nil, ErrInvalidPolicy
	}

	directives := make(map[string][]string)
	for _, part := range strings.Split(policy, ";") {
		fields := strings.Fields(part)
		if len(fields) == 0 {
			continue
		}

		name := strings.ToLower(fields[0])
		if _, exists := directives[name]; exists {
			continue
		}
		directives[name] = append([]string{}, fields[1:]...)
	}

	if len(directives) == 0 {
		return nil, ErrInvalidPolicy
	}
	return directives, nil
}

func normalizeDirectiveName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func kindDirective(kind Kind) (string, bool) {
	switch kind {
	case Script:
		return "script-src", true
	case Style:
		return "style-src", true
	case Connect:
		return "connect-src", true
	case Image:
		return "img-src", true
	default:
		return "", false
	}
}

func copyStrings(values []string) []string {
	result := make([]string, len(values))
	copy(result, values)
	return result
}

func (p *PolicyCheck) effectiveSourcesLocked(directive string) ([]string, bool) {
	if sources, ok := p.directives[directive]; ok {
		return sources, true
	}
	if sources, ok := p.directives["default-src"]; ok {
		return sources, true
	}
	return nil, false
}

func (p *PolicyCheck) matchesSourcesLocked(sources []string, resource *parsedResource, nonce string) bool {
	for _, source := range sources {
		if strings.EqualFold(source, "'none'") {
			return false
		}
	}

	for _, source := range sources {
		if strings.EqualFold(source, "'self'") {
			if matchSelf(p.self, resource) {
				return true
			}
			continue
		}
		if nonceValue, ok := nonceSource(source); ok {
			if nonce != "" && nonceValue == nonce {
				return true
			}
			continue
		}
		if matchSource(source, resource) {
			return true
		}
	}
	return false
}

func (p *PolicyCheck) storeVerdictLocked(key cacheKey, allowed bool) {
	entry := &cacheEntry{key: key, allowed: allowed}
	elem := p.order.PushBack(entry)
	p.cache[key] = elem

	if p.order.Len() > cacheCapacity {
		oldest := p.order.Front()
		if oldest != nil {
			p.order.Remove(oldest)
			delete(p.cache, oldest.Value.(*cacheEntry).key)
			p.stats.Evictions++
		}
	}
}

func (p *PolicyCheck) clearCacheLocked() {
	p.cache = make(map[cacheKey]*list.Element)
	p.order = list.New()
}

func sameOrigin(a, b Origin) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(a.Host, b.Host) &&
		a.Port == b.Port
}

type parsedResource struct {
	scheme string
	host   string
	port   int
	path   string
}

func parseResource(resource string) (*parsedResource, error) {
	u, err := url.Parse(resource)
	if err != nil || u.Scheme == "" || u.Host == "" || u.Hostname() == "" {
		return nil, ErrInvalidResource
	}

	port := defaultPort(u.Scheme)
	if u.Port() != "" {
		port, err = strconv.Atoi(u.Port())
		if err != nil {
			return nil, ErrInvalidResource
		}
	}

	return &parsedResource{
		scheme: strings.ToLower(u.Scheme),
		host:   strings.ToLower(u.Hostname()),
		port:   port,
		path:   u.Path,
	}, nil
}

func matchSelf(self Origin, resource *parsedResource) bool {
	if !strings.EqualFold(self.Scheme, resource.scheme) {
		return false
	}
	if !strings.EqualFold(self.Host, resource.host) {
		return false
	}

	selfPort := self.Port
	if selfPort == 0 {
		selfPort = defaultPort(self.Scheme)
	}
	return selfPort == resource.port
}

func matchSource(source string, resource *parsedResource) bool {
	expr, ok := parseSourceExpression(source)
	if !ok {
		return false
	}
	if expr.host == "" {
		return expr.hasScheme && strings.EqualFold(expr.scheme, resource.scheme)
	}

	if expr.hasScheme && !strings.EqualFold(expr.scheme, resource.scheme) {
		return false
	}
	if !matchHost(expr.host, resource.host) {
		return false
	}
	if !matchPort(expr, resource) {
		return false
	}
	return matchPath(expr.path, resource.path)
}

type sourceExpression struct {
	scheme    string
	hasScheme bool
	host      string
	port      int
	hasPort   bool
	portAny   bool
	path      string
}

func parseSourceExpression(source string) (sourceExpression, bool) {
	var expr sourceExpression
	token := strings.TrimSpace(source)
	if token == "" {
		return expr, false
	}

	if strings.HasSuffix(token, ":") && !strings.Contains(token, "/") {
		expr.scheme = strings.ToLower(strings.TrimSuffix(token, ":"))
		expr.hasScheme = true
		return expr, true
	}

	rest := token
	if index := strings.Index(token, "://"); index >= 0 {
		expr.scheme = strings.ToLower(token[:index])
		expr.hasScheme = true
		rest = token[index+3:]
	} else if strings.HasPrefix(token, "//") {
		rest = token[2:]
	}

	if at := strings.LastIndex(rest, "@"); at >= 0 {
		rest = rest[at+1:]
	}

	authorityEnd := len(rest)
	for i, r := range rest {
		if r == '/' || r == '?' || r == '#' {
			authorityEnd = i
			break
		}
	}
	authority := rest[:authorityEnd]
	tail := rest[authorityEnd:]

	if slash := strings.Index(tail, "/"); slash >= 0 {
		path := tail[slash:]
		if end := strings.IndexAny(path, "?#"); end >= 0 {
			path = path[:end]
		}
		expr.path = path
	}

	host, port, hasPort, portAny := splitAuthority(authority)
	expr.host = strings.ToLower(host)
	expr.port = port
	expr.hasPort = hasPort
	expr.portAny = portAny
	return expr, expr.host != "" || expr.hasScheme
}

func splitAuthority(authority string) (host string, port int, hasPort, portAny bool) {
	authority = strings.TrimSpace(authority)
	if authority == "" {
		return "", 0, false, false
	}

	if strings.HasSuffix(authority, ":*") {
		return strings.TrimSuffix(authority, ":*"), 0, false, true
	}

	colon := strings.LastIndex(authority, ":")
	if colon < 0 {
		return authority, 0, false, false
	}
	if strings.HasPrefix(authority, "[") && strings.HasSuffix(authority, "]") {
		return authority, 0, false, false
	}

	portText := authority[colon+1:]
	value, err := strconv.Atoi(portText)
	if err != nil {
		return authority, 0, false, false
	}
	return authority[:colon], value, true, false
}

func matchHost(pattern, host string) bool {
	pattern = strings.ToLower(pattern)
	host = strings.ToLower(host)

	if strings.HasPrefix(pattern, "*.") {
		base := strings.TrimPrefix(pattern, "*.")
		return host == base || strings.HasSuffix(host, "."+base)
	}
	return pattern == host
}

func matchPort(expr sourceExpression, resource *parsedResource) bool {
	if expr.portAny {
		return true
	}
	if expr.hasPort {
		return expr.port == resource.port
	}

	scheme := resource.scheme
	if expr.hasScheme {
		scheme = expr.scheme
	}
	return defaultPort(scheme) == resource.port
}

func matchPath(sourcePath, resourcePath string) bool {
	if sourcePath == "" {
		return true
	}
	if strings.HasSuffix(sourcePath, "/") {
		return strings.HasPrefix(resourcePath, sourcePath)
	}
	return sourcePath == resourcePath
}

func defaultPort(scheme string) int {
	switch strings.ToLower(scheme) {
	case "http", "ws":
		return 80
	case "https", "wss":
		return 443
	default:
		return 0
	}
}

func nonceSource(source string) (string, bool) {
	const prefix = "'nonce-"
	if len(source) <= len(prefix) || !strings.HasSuffix(source, "'") {
		return "", false
	}
	if !strings.EqualFold(source[:len(prefix)], prefix) {
		return "", false
	}
	return source[len(prefix) : len(source)-1], true
}
