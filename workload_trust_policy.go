package task

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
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

type policyRecord struct {
	id              string
	issuer          string
	audience        string
	subjectPattern  string
	subjectScheme   string
	subjectSegments []string
	maxLifetime     time.Duration
	conditions      map[string]string
	disabled        bool
}

// TrustPolicy 按 issuer 索引并求值工作负载身份策略。
type TrustPolicy struct {
	mu       sync.Mutex
	cfg      TrustConfig
	policies map[string]*policyRecord
	byIssuer map[string][]string
	seq      int
	tokenSeq uint64
	stats    TrustStats
}

// NewTrustPolicy 按实例配置创建策略集合。
func NewTrustPolicy(cfg TrustConfig) *TrustPolicy {
	return &TrustPolicy{
		cfg:      cfg,
		policies: make(map[string]*policyRecord),
		byIssuer: make(map[string][]string),
	}
}

// Define 登记一条策略并返回策略标识。
func (t *TrustPolicy) Define(spec PolicySpec) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if spec.Issuer == "" || spec.Audience == "" || spec.SubjectPattern == "" || spec.MaxLifetime <= 0 {
		return "", ErrInvalidInput
	}
	scheme, segments, err := compileSubjectPattern(spec.SubjectPattern)
	if err != nil {
		return "", err
	}

	if t.policies == nil {
		t.policies = make(map[string]*policyRecord)
	}
	if t.byIssuer == nil {
		t.byIssuer = make(map[string][]string)
	}

	id := spec.ID
	if id == "" {
		for {
			t.seq++
			id = "policy-" + strconv.Itoa(t.seq)
			if _, exists := t.policies[id]; !exists {
				break
			}
		}
	} else if _, exists := t.policies[id]; exists {
		return "", ErrPolicyExists
	}

	t.policies[id] = &policyRecord{
		id:              id,
		issuer:          spec.Issuer,
		audience:        spec.Audience,
		subjectPattern:  spec.SubjectPattern,
		subjectScheme:   scheme,
		subjectSegments: segments,
		maxLifetime:     spec.MaxLifetime,
		conditions:      cloneConditions(spec.Conditions),
	}
	t.byIssuer[spec.Issuer] = append(t.byIssuer[spec.Issuer], id)
	return id, nil
}

// Disable 停用一条策略。
func (t *TrustPolicy) Disable(id string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	rec, ok := t.policies[id]
	if !ok {
		return ErrPolicyUnknown
	}
	rec.disabled = true
	return nil
}

// Enable 重新启用一条策略。
func (t *TrustPolicy) Enable(id string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	rec, ok := t.policies[id]
	if !ok {
		return ErrPolicyUnknown
	}
	rec.disabled = false
	return nil
}

// Policy 查询一条策略的只读视图。
func (t *TrustPolicy) Policy(id string) (PolicyInfo, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()

	rec, ok := t.policies[id]
	if !ok {
		return PolicyInfo{}, false
	}
	return policyInfo(rec), true
}

// PoliciesFor 返回某个 issuer 下已启用的策略，按标识升序。
func (t *TrustPolicy) PoliciesFor(issuer string) []PolicyInfo {
	t.mu.Lock()
	defer t.mu.Unlock()

	ids := append([]string(nil), t.byIssuer[issuer]...)
	sort.Strings(ids)

	result := make([]PolicyInfo, 0, len(ids))
	for _, id := range ids {
		rec, ok := t.policies[id]
		if !ok || rec.disabled {
			continue
		}
		result = append(result, policyInfo(rec))
	}
	return result
}

// Evaluate 求值一次身份请求并签发凭证。
func (t *TrustPolicy) Evaluate(req IdentityRequest) (Decision, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.stats.Evaluations++

	var best *policyRecord
	for _, id := range t.byIssuer[req.Issuer] {
		rec, ok := t.policies[id]
		if !ok || rec.disabled {
			continue
		}
		if rec.audience != req.Audience {
			continue
		}
		if !matchSubject(rec, req.Subject) {
			continue
		}
		if !matchConditions(rec.conditions, req.Conditions) {
			continue
		}
		if best == nil || rec.maxLifetime < best.maxLifetime ||
			(rec.maxLifetime == best.maxLifetime && rec.id < best.id) {
			best = rec
		}
	}

	if best == nil {
		t.stats.Denied++
		return Decision{}, ErrNoPolicy
	}
	if t.cfg.MaxLifetime > 0 && req.RequestedLifetime > t.cfg.MaxLifetime {
		t.stats.Denied++
		return Decision{}, ErrTTLExceeded
	}

	lifetime := req.RequestedLifetime
	if lifetime > best.maxLifetime {
		lifetime = best.maxLifetime
	}
	now := t.now()
	t.tokenSeq++

	t.stats.Issued++
	return Decision{
		PolicyID:  best.id,
		Subject:   req.Subject,
		Audience:  req.Audience,
		Lifetime:  lifetime,
		IssuedAt:  now,
		ExpiresAt: now.Add(lifetime),
		Token:     newToken(best.id, t.tokenSeq, now),
	}, nil
}

// Count 返回已登记的策略数量。
func (t *TrustPolicy) Count() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.policies)
}

// Stats 返回求值与签发计数。
func (t *TrustPolicy) Stats() TrustStats {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.stats
}

// Snapshot 导出策略集合。
func (t *TrustPolicy) Snapshot() TrustSnapshot {
	t.mu.Lock()
	defer t.mu.Unlock()

	snap := TrustSnapshot{
		Version:  1,
		Policies: make(map[string]PolicyInfo, len(t.policies)),
		Seq:      t.seq,
	}
	for id, rec := range t.policies {
		snap.Policies[id] = policyInfo(rec)
	}
	return snap
}

// Restore 从快照恢复策略集合。
func (t *TrustPolicy) Restore(snap TrustSnapshot) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if snap.Version != 1 {
		return ErrInvalidInput
	}

	policies := make(map[string]*policyRecord, len(snap.Policies))
	byIssuer := make(map[string][]string)
	for key, info := range snap.Policies {
		id := key
		if id == "" {
			id = info.ID
		}
		if id == "" || info.Issuer == "" || info.Audience == "" ||
			info.SubjectPattern == "" || info.MaxLifetime <= 0 {
			return ErrInvalidInput
		}
		scheme, segments, err := compileSubjectPattern(info.SubjectPattern)
		if err != nil {
			return ErrInvalidInput
		}
		policies[id] = &policyRecord{
			id:              id,
			issuer:          info.Issuer,
			audience:        info.Audience,
			subjectPattern:  info.SubjectPattern,
			subjectScheme:   scheme,
			subjectSegments: segments,
			maxLifetime:     info.MaxLifetime,
			conditions:      cloneConditions(info.Conditions),
			disabled:        info.Disabled,
		}
		byIssuer[info.Issuer] = append(byIssuer[info.Issuer], id)
	}

	t.policies = policies
	t.byIssuer = byIssuer
	t.seq = snap.Seq
	return nil
}

func (t *TrustPolicy) now() time.Time {
	if t.cfg.Clock != nil {
		return t.cfg.Clock()
	}
	return time.Now()
}

func compileSubjectPattern(pattern string) (string, []string, error) {
	colon := strings.IndexByte(pattern, ':')
	if colon <= 0 || colon == len(pattern)-1 {
		return "", nil, ErrPatternInvalid
	}

	scheme := pattern[:colon]
	if strings.Contains(scheme, "*") {
		return "", nil, ErrPatternInvalid
	}

	segments := strings.Split(pattern[colon+1:], "/")
	last := len(segments) - 1
	for i, segment := range segments {
		if !strings.Contains(segment, "*") {
			continue
		}
		if i != last || segment != "*" {
			return "", nil, ErrPatternInvalid
		}
	}
	return scheme, segments, nil
}

func matchSubject(rec *policyRecord, subject string) bool {
	colon := strings.IndexByte(subject, ':')
	if colon <= 0 || colon == len(subject)-1 {
		return false
	}
	if subject[:colon] != rec.subjectScheme {
		return false
	}

	segments := strings.Split(subject[colon+1:], "/")
	if len(segments) != len(rec.subjectSegments) {
		return false
	}
	for i, patternSegment := range rec.subjectSegments {
		if patternSegment == "*" {
			if segments[i] == "" {
				return false
			}
			continue
		}
		if patternSegment != segments[i] {
			return false
		}
	}
	return true
}

func matchConditions(want, got map[string]string) bool {
	for key, value := range want {
		actual, ok := got[key]
		if !ok || actual != value {
			return false
		}
	}
	return true
}

func cloneConditions(src map[string]string) map[string]string {
	if src == nil {
		return nil
	}
	dst := make(map[string]string, len(src))
	for key, value := range src {
		dst[key] = value
	}
	return dst
}

func policyInfo(rec *policyRecord) PolicyInfo {
	return PolicyInfo{
		ID:             rec.id,
		Issuer:         rec.issuer,
		Audience:       rec.audience,
		SubjectPattern: rec.subjectPattern,
		MaxLifetime:    rec.maxLifetime,
		Conditions:     cloneConditions(rec.conditions),
		Disabled:       rec.disabled,
	}
}

func newToken(policyID string, seq uint64, now time.Time) string {
	var random [16]byte
	if _, err := rand.Read(random[:]); err == nil {
		return fmt.Sprintf("%s-%d-%d-%s", policyID, now.UnixNano(), seq, hex.EncodeToString(random[:]))
	}
	return fmt.Sprintf("%s-%d-%d", policyID, now.UnixNano(), seq)
}
