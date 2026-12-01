package task

import (
	"errors"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	// ErrInvalidInput 表示来源、主机或证明参数不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrBadHeader 表示整条候选通告没有一条可用。
	ErrBadHeader = errors.New("bad alt-svc header")
	// ErrUntrustedContext 表示响应上下文不可信，整条通告必须丢弃。
	ErrUntrustedContext = errors.New("untrusted response context")
	// ErrUnknownCandidate 表示没有找到对应的候选。
	ErrUnknownCandidate = errors.New("unknown candidate")
	// ErrProofRejected 表示证书覆盖或解析地址不满足转正条件。
	ErrProofRejected = errors.New("proof rejected")
	// ErrStateVersion 表示快照版本不受支持。
	ErrStateVersion = errors.New("unsupported state version")
)

// ResponseContext 是接收候选通告时的响应上下文。
type ResponseContext struct {
	Origin        string
	Secure        bool
	Authenticated bool
	Via           bool
}

// Alternative 是一个可用的候选服务地址。
type Alternative struct {
	Protocol string
	Host     string
	Port     int
}

// Proof 是候选主机与解析地址的证明材料。
type Proof struct {
	CandidateHost string
	SANs          []string
	ResolvedIP    string
}

// Candidate 是候选池中的一条记录。
type Candidate struct {
	Origin      string
	Protocol    string
	Host        string
	Port        int
	Persist     bool
	Quarantined bool
	Failures    int
	ExpiresAt   time.Time
}

// ApplyReport 是一次候选通告的处理结果。
type ApplyReport struct {
	Accepted    int
	Quarantined int
	Ignored     int
	Cleared     bool
}

// AltSvcStats 汇总候选准入计数。
type AltSvcStats struct {
	Adverts           int
	Accepted          int
	QuarantinedAdded  int
	Promoted          int
	Cleared           int
	RejectedUntrusted int
	RejectedSyntax    int
	Failures          int
	Selects           int
}

// AltSvcState 是可导出的候选池状态。
type AltSvcState struct {
	Version    int
	Candidates []Candidate
	Stats      AltSvcStats
}

// AltSvcAdmission 负责 Alt-Svc 候选的准入、隔离与选择。
type AltSvcAdmission struct {
	mu         sync.RWMutex
	candidates map[string]map[candidateKey]Candidate
	origins    map[string]struct{}
	stats      AltSvcStats
}

type candidateKey struct {
	Protocol string
	Host     string
	Port     int
}

type originInfo struct {
	Name string
	Host string
	Port int
}

type parsedAlternative struct {
	Protocol string
	Host     string
	Port     int
	MaxAge   int64
	Persist  bool
}

type parsedHeader struct {
	entries []parsedAlternative
	ignored int
	clear   bool
}

// NewAltSvcAdmission 创建候选准入池。
func NewAltSvcAdmission() *AltSvcAdmission {
	return &AltSvcAdmission{
		candidates: make(map[string]map[candidateKey]Candidate),
		origins:    make(map[string]struct{}),
	}
}

// Apply 处理一条候选通告。
func (a *AltSvcAdmission) Apply(ctx ResponseContext, header string, now time.Time) (ApplyReport, error) {
	oi, err := parseOrigin(ctx.Origin)
	if err != nil {
		return ApplyReport{}, ErrInvalidInput
	}

	if !ctx.Secure || !ctx.Authenticated || ctx.Via {
		a.mu.Lock()
		a.stats.Adverts++
		a.stats.RejectedUntrusted++
		a.mu.Unlock()
		return ApplyReport{}, ErrUntrustedContext
	}

	parsed := parseAltSvcHeader(header)

	a.mu.Lock()
	defer a.mu.Unlock()

	a.stats.Adverts++
	a.stats.RejectedSyntax += parsed.ignored
	a.cleanupExpiredLocked(now)

	if parsed.clear {
		if a.candidates == nil {
			a.candidates = make(map[string]map[candidateKey]Candidate)
		}
		if a.origins == nil {
			a.origins = make(map[string]struct{})
		}
		a.origins[oi.Name] = struct{}{}
		delete(a.candidates, oi.Name)
		a.stats.Cleared++
		return ApplyReport{Ignored: parsed.ignored, Cleared: true}, nil
	}

	if len(parsed.entries) == 0 {
		return ApplyReport{Ignored: parsed.ignored}, ErrBadHeader
	}

	if a.candidates == nil {
		a.candidates = make(map[string]map[candidateKey]Candidate)
	}
	if a.origins == nil {
		a.origins = make(map[string]struct{})
	}
	a.origins[oi.Name] = struct{}{}
	pool := a.candidates[oi.Name]
	if pool == nil {
		pool = make(map[candidateKey]Candidate)
		a.candidates[oi.Name] = pool
	}

	report := ApplyReport{Ignored: parsed.ignored}
	for _, entry := range parsed.entries {
		key := candidateKey{
			Protocol: entry.Protocol,
			Host:     entry.Host,
			Port:     entry.Port,
		}
		quarantined := entry.Host != oi.Host
		pool[key] = Candidate{
			Origin:      oi.Name,
			Protocol:    entry.Protocol,
			Host:        entry.Host,
			Port:        entry.Port,
			Persist:     entry.Persist,
			Quarantined: quarantined,
			ExpiresAt:   now.Add(time.Duration(entry.MaxAge) * time.Second),
		}

		if quarantined {
			report.Quarantined++
			a.stats.QuarantinedAdded++
		} else {
			report.Accepted++
			a.stats.Accepted++
		}
	}

	return report, nil
}

// SubmitProof 提交证书覆盖与解析地址证明，尝试把隔离候选转正。
func (a *AltSvcAdmission) SubmitProof(origin, host string, proof Proof, now time.Time) (bool, error) {
	oi, err := parseOrigin(origin)
	if err != nil {
		return false, ErrInvalidInput
	}
	candidateHost, ok := canonicalHost(host)
	if !ok {
		return false, ErrInvalidInput
	}
	proofHost, ok := canonicalHost(proof.CandidateHost)
	if !ok {
		return false, ErrInvalidInput
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.cleanupExpiredLocked(now)
	pool := a.candidates[oi.Name]
	matches := 0
	quarantined := 0
	for key, candidate := range pool {
		if key.Host != candidateHost {
			continue
		}
		matches++
		if candidate.Quarantined {
			quarantined++
		}
	}
	if matches == 0 {
		return false, ErrUnknownCandidate
	}
	if proofHost != candidateHost {
		return false, ErrInvalidInput
	}
	if quarantined == 0 {
		return false, nil
	}
	if !validProof(oi.Host, candidateHost, proof) {
		for key, candidate := range pool {
			if key.Host != candidateHost || !candidate.Quarantined {
				continue
			}
			candidate.Failures++
			pool[key] = candidate
		}
		a.stats.Failures++
		return false, ErrProofRejected
	}

	promoted := 0
	for key, candidate := range pool {
		if key.Host != candidateHost || !candidate.Quarantined {
			continue
		}
		candidate.Quarantined = false
		candidate.Failures = 0
		pool[key] = candidate
		promoted++
	}
	a.stats.Promoted += promoted
	return true, nil
}

// Select 返回当前可选的候选，没有可用候选时回退到原点。
func (a *AltSvcAdmission) Select(origin string, now time.Time) (Alternative, bool) {
	oi, err := parseOrigin(origin)
	if err != nil {
		return Alternative{}, false
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.stats.Selects++
	a.cleanupExpiredLocked(now)

	if candidate, ok := selectCandidate(a.candidates[oi.Name]); ok {
		return Alternative{
			Protocol: candidate.Protocol,
			Host:     candidate.Host,
			Port:     candidate.Port,
		}, true
	}
	return fallbackAlternative(oi), false
}

// Candidates 返回某个 origin 的候选列表。
func (a *AltSvcAdmission) Candidates(origin string, now time.Time) []Candidate {
	oi, err := parseOrigin(origin)
	if err != nil {
		return nil
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.cleanupExpiredLocked(now)
	var result []Candidate
	for _, candidate := range a.candidates[oi.Name] {
		result = append(result, candidate)
	}
	sortCandidates(result)
	return result
}

// Quarantined 返回某个 origin 的隔离候选。
func (a *AltSvcAdmission) Quarantined(origin string, now time.Time) []Candidate {
	oi, err := parseOrigin(origin)
	if err != nil {
		return nil
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.cleanupExpiredLocked(now)
	var result []Candidate
	for _, candidate := range a.candidates[oi.Name] {
		if candidate.Quarantined {
			result = append(result, candidate)
		}
	}
	sortCandidates(result)
	return result
}

// OnFailure 处理一次连接失败，按 persist 标记决定是否保留候选。
func (a *AltSvcAdmission) OnFailure(origin string, now time.Time) (Alternative, bool) {
	oi, err := parseOrigin(origin)
	if err != nil {
		return Alternative{}, false
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.cleanupExpiredLocked(now)
	pool := a.candidates[oi.Name]
	key, candidate, ok := selectCandidateKey(pool)
	if !ok {
		return fallbackAlternative(oi), false
	}

	a.stats.Failures++
	if !candidate.Persist || candidate.Failures >= 1 {
		delete(pool, key)
	} else {
		candidate.Failures++
		pool[key] = candidate
		return Alternative{
			Protocol: candidate.Protocol,
			Host:     candidate.Host,
			Port:     candidate.Port,
		}, true
	}

	if next, ok := selectCandidate(pool); ok {
		return Alternative{
			Protocol: next.Protocol,
			Host:     next.Host,
			Port:     next.Port,
		}, true
	}
	return fallbackAlternative(oi), false
}

// Origins 返回候选池中出现过的 origin。
func (a *AltSvcAdmission) Origins() []string {
	a.mu.RLock()
	defer a.mu.RUnlock()

	var result []string
	for origin := range a.origins {
		result = append(result, origin)
	}
	sort.Strings(result)
	return result
}

// Stats 返回累计计数。
func (a *AltSvcAdmission) Stats() AltSvcStats {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.stats
}

// Snapshot 导出候选池。
func (a *AltSvcAdmission) Snapshot() (AltSvcState, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	state := AltSvcState{
		Version: 1,
		Stats:   a.stats,
	}
	for _, pool := range a.candidates {
		for _, candidate := range pool {
			state.Candidates = append(state.Candidates, candidate)
		}
	}
	sort.Slice(state.Candidates, func(i, j int) bool {
		left := state.Candidates[i]
		right := state.Candidates[j]
		if left.Origin != right.Origin {
			return left.Origin < right.Origin
		}
		if left.Protocol != right.Protocol {
			return left.Protocol < right.Protocol
		}
		if left.Host != right.Host {
			return left.Host < right.Host
		}
		return left.Port < right.Port
	})
	return state, nil
}

// Restore 从快照恢复候选池。
func (a *AltSvcAdmission) Restore(st AltSvcState) error {
	if st.Version != 1 {
		return ErrStateVersion
	}

	candidates := make(map[string]map[candidateKey]Candidate)
	origins := make(map[string]struct{})
	for _, candidate := range st.Candidates {
		oi, err := parseOrigin(candidate.Origin)
		if err != nil {
			return ErrInvalidInput
		}
		if candidate.Protocol != "h3" && candidate.Protocol != "h2" {
			return ErrInvalidInput
		}
		host, ok := canonicalHost(candidate.Host)
		if !ok {
			return ErrInvalidInput
		}
		if candidate.Port < 1 || candidate.Port > 65535 {
			return ErrInvalidInput
		}

		pool := candidates[oi.Name]
		if pool == nil {
			pool = make(map[candidateKey]Candidate)
			candidates[oi.Name] = pool
		}
		key := candidateKey{
			Protocol: candidate.Protocol,
			Host:     host,
			Port:     candidate.Port,
		}
		candidate.Origin = oi.Name
		candidate.Host = host
		pool[key] = candidate
		origins[oi.Name] = struct{}{}
	}

	a.mu.Lock()
	a.candidates = candidates
	a.origins = origins
	a.stats = st.Stats
	a.mu.Unlock()
	return nil
}

func parseOrigin(raw string) (originInfo, error) {
	if raw == "" || strings.TrimSpace(raw) != raw {
		return originInfo{}, ErrInvalidInput
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" || u.Opaque != "" {
		return originInfo{}, ErrInvalidInput
	}
	if u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return originInfo{}, ErrInvalidInput
	}

	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https":
	default:
		return originInfo{}, ErrInvalidInput
	}

	host, ok := canonicalHost(u.Hostname())
	if !ok {
		return originInfo{}, ErrInvalidInput
	}

	port := 0
	if u.Port() != "" {
		port, err = parsePort(u.Port())
		if err != nil {
			return originInfo{}, ErrInvalidInput
		}
	} else if scheme == "https" {
		port = 443
	} else {
		port = 80
	}

	hostPart := host
	if ip := net.ParseIP(host); ip != nil && strings.Contains(host, ":") {
		hostPart = "[" + host + "]"
	}
	if u.Port() != "" {
		hostPart = net.JoinHostPort(host, strconv.Itoa(port))
	}
	name := scheme + "://" + hostPart

	return originInfo{Name: name, Host: host, Port: port}, nil
}

func parseAltSvcHeader(header string) parsedHeader {
	parts := splitOutsideQuotes(header, ',')
	result := parsedHeader{}
	for _, part := range parts {
		alternative, ok := parseAlternative(part)
		if !ok {
			result.ignored++
			continue
		}
		result.entries = append(result.entries, alternative)
		if alternative.MaxAge == 0 {
			result.clear = true
		}
	}
	return result
}

func parseAlternative(raw string) (parsedAlternative, bool) {
	segments := splitOutsideQuotes(raw, ';')
	if len(segments) == 0 {
		return parsedAlternative{}, false
	}

	first := strings.TrimSpace(segments[0])
	equal := strings.IndexByte(first, '=')
	if equal < 0 {
		return parsedAlternative{}, false
	}
	protocol := strings.TrimSpace(first[:equal])
	if protocol != "h3" && protocol != "h2" {
		return parsedAlternative{}, false
	}

	value := strings.TrimSpace(first[equal+1:])
	hostPort, ok := unquoteAltSvcValue(value)
	if !ok {
		return parsedAlternative{}, false
	}
	host, port, ok := parseHostPort(hostPort)
	if !ok {
		return parsedAlternative{}, false
	}

	alternative := parsedAlternative{
		Protocol: protocol,
		Host:     host,
		Port:     port,
		MaxAge:   86400,
	}
	for _, segment := range segments[1:] {
		parameter := strings.TrimSpace(segment)
		name, value, ok := strings.Cut(parameter, "=")
		if !ok {
			return parsedAlternative{}, false
		}
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			return parsedAlternative{}, false
		}
		value = strings.TrimSpace(value)
		switch name {
		case "ma":
			maxAge, ok := parseMaxAge(value)
			if !ok {
				return parsedAlternative{}, false
			}
			alternative.MaxAge = maxAge
		case "persist":
			switch value {
			case "0":
				alternative.Persist = false
			case "1":
				alternative.Persist = true
			default:
				return parsedAlternative{}, false
			}
		}
	}
	return alternative, true
}

func splitOutsideQuotes(value string, separator byte) []string {
	parts := make([]string, 0, 1)
	start := 0
	quoted := false
	escaped := false
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if escaped {
			escaped = false
			continue
		}
		if quoted && ch == '\\' {
			escaped = true
			continue
		}
		if ch == '"' {
			quoted = !quoted
			continue
		}
		if ch == separator && !quoted {
			parts = append(parts, value[start:i])
			start = i + 1
		}
	}
	parts = append(parts, value[start:])
	return parts
}

func unquoteAltSvcValue(value string) (string, bool) {
	if len(value) < 2 || value[0] != '"' || value[len(value)-1] != '"' {
		return "", false
	}

	inner := value[1 : len(value)-1]
	var builder strings.Builder
	builder.Grow(len(inner))
	escaped := false
	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		if escaped {
			builder.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == '"' {
			return "", false
		}
		builder.WriteByte(ch)
	}
	if escaped {
		return "", false
	}
	return builder.String(), true
}

func parseHostPort(value string) (string, int, bool) {
	rawHost, rawPort, err := net.SplitHostPort(value)
	if err != nil || rawHost == "" || rawPort == "" {
		return "", 0, false
	}
	host, ok := canonicalHost(rawHost)
	if !ok {
		return "", 0, false
	}
	port, err := parsePort(rawPort)
	if err != nil {
		return "", 0, false
	}
	return host, port, true
}

func canonicalHost(raw string) (string, bool) {
	if raw == "" || strings.TrimSpace(raw) != raw {
		return "", false
	}
	if ip := net.ParseIP(raw); ip != nil {
		return ip.String(), true
	}
	if strings.Contains(raw, ".") {
		allNumeric := true
		for i := 0; i < len(raw); i++ {
			if (raw[i] < '0' || raw[i] > '9') && raw[i] != '.' {
				allNumeric = false
				break
			}
		}
		if allNumeric {
			return "", false
		}
	}

	host := strings.ToLower(raw)
	if len(host) > 253 {
		return "", false
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return "", false
		}
		if !isAlphaNumeric(label[0]) || !isAlphaNumeric(label[len(label)-1]) {
			return "", false
		}
		for i := 1; i < len(label)-1; i++ {
			ch := label[i]
			if !isAlphaNumeric(ch) && ch != '-' && ch != '_' {
				return "", false
			}
		}
	}
	return host, true
}

func isAlphaNumeric(ch byte) bool {
	return ch >= 'a' && ch <= 'z' ||
		ch >= 'A' && ch <= 'Z' ||
		ch >= '0' && ch <= '9'
}

func parsePort(raw string) (int, error) {
	if raw == "" {
		return 0, ErrInvalidInput
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, ErrInvalidInput
		}
	}
	port, err := strconv.Atoi(raw)
	if err != nil || port < 1 || port > 65535 {
		return 0, ErrInvalidInput
	}
	return port, nil
}

func parseMaxAge(raw string) (int64, bool) {
	if raw == "" {
		return 0, false
	}

	negative := false
	switch raw[0] {
	case '-':
		negative = true
		raw = raw[1:]
	case '+':
		raw = raw[1:]
	}
	if raw == "" {
		return 0, false
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, false
		}
	}
	if negative {
		return 0, true
	}

	raw = strings.TrimLeft(raw, "0")
	if raw == "" {
		return 0, true
	}
	if len(raw) > len("604800") || len(raw) == len("604800") && raw > "604800" {
		return 604800, true
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 604800, true
	}
	return value, true
}

func validProof(originHost, candidateHost string, proof Proof) bool {
	sans := make(map[string]struct{}, len(proof.SANs))
	for _, raw := range proof.SANs {
		host, ok := canonicalHost(strings.TrimSpace(raw))
		if ok {
			sans[host] = struct{}{}
		}
	}
	if _, ok := sans[originHost]; !ok {
		return false
	}
	if _, ok := sans[candidateHost]; !ok {
		return false
	}

	ip := net.ParseIP(strings.TrimSpace(proof.ResolvedIP))
	if ip == nil {
		return false
	}
	return !(ip.IsUnspecified() ||
		ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast())
}

func (a *AltSvcAdmission) cleanupExpiredLocked(now time.Time) {
	for origin, pool := range a.candidates {
		for key, candidate := range pool {
			if !candidate.ExpiresAt.After(now) {
				delete(pool, key)
			}
		}
		if len(pool) == 0 {
			delete(a.candidates, origin)
		}
	}
}

func selectCandidate(pool map[candidateKey]Candidate) (Candidate, bool) {
	_, candidate, ok := selectCandidateKey(pool)
	return candidate, ok
}

func selectCandidateKey(pool map[candidateKey]Candidate) (candidateKey, Candidate, bool) {
	var bestKey candidateKey
	var best Candidate
	found := false
	for key, candidate := range pool {
		if candidate.Quarantined {
			continue
		}
		if !found || betterCandidate(candidate, best) {
			bestKey = key
			best = candidate
			found = true
		}
	}
	return bestKey, best, found
}

func betterCandidate(left, right Candidate) bool {
	if left.ExpiresAt.After(right.ExpiresAt) {
		return true
	}
	if right.ExpiresAt.After(left.ExpiresAt) {
		return false
	}
	if left.Protocol != right.Protocol {
		return left.Protocol < right.Protocol
	}
	if left.Host != right.Host {
		return left.Host < right.Host
	}
	return left.Port < right.Port
}

func sortCandidates(candidates []Candidate) {
	sort.Slice(candidates, func(i, j int) bool {
		left := candidates[i]
		right := candidates[j]
		if left.Protocol != right.Protocol {
			return left.Protocol < right.Protocol
		}
		if left.Host != right.Host {
			return left.Host < right.Host
		}
		return left.Port < right.Port
	})
}

func fallbackAlternative(origin originInfo) Alternative {
	return Alternative{
		Protocol: "origin",
		Host:     origin.Host,
		Port:     origin.Port,
	}
}
