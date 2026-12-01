package task

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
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

type keyEntry struct {
	generations []KeyMaterial
	retired     bool
	active      int
}

// SignaturePolicy 管理多代公钥与分离签名校验。
type SignaturePolicy struct {
	mu       sync.Mutex
	now      func() time.Time
	keys     map[string]*keyEntry
	events   []KeyEvent
	verified map[string]struct{}
}

// NewSignaturePolicy 创建验签策略。
func NewSignaturePolicy(cfg PolicyConfig) *SignaturePolicy {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &SignaturePolicy{
		now:      now,
		keys:     make(map[string]*keyEntry),
		verified: make(map[string]struct{}),
	}
}

// RegisterKey 登记一个 kid 的首代密钥。
func (p *SignaturePolicy) RegisterKey(kid string, k KeyMaterial) error {
	if strings.TrimSpace(kid) == "" {
		return ErrInvalidKey
	}
	if err := validateMaterial(k); err != nil {
		return err
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if _, ok := p.keys[kid]; ok {
		return ErrKeyExists
	}
	p.keys[kid] = &keyEntry{
		generations: []KeyMaterial{copyMaterial(k)},
		active:      0,
	}
	p.events = append(p.events, KeyEvent{
		Op:         "register",
		Kid:        kid,
		Generation: 0,
		At:         p.now(),
	})
	return nil
}

// Rotate 给已登记的 kid 追加新一代密钥。
func (p *SignaturePolicy) Rotate(kid string, next KeyMaterial) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	entry, ok := p.keys[kid]
	if !ok {
		return ErrUnknownKey
	}
	if entry.retired {
		return ErrKeyRetired
	}

	now := p.now()
	if next.NotBefore.IsZero() {
		next.NotBefore = now
	}
	if err := validateMaterial(next); err != nil {
		return err
	}

	generation := len(entry.generations)
	entry.generations = append(entry.generations, copyMaterial(next))
	entry.active = generation
	p.events = append(p.events, KeyEvent{
		Op:         "rotate",
		Kid:        kid,
		Generation: generation,
		At:         now,
	})
	return nil
}

// Canonicalize 按固定规则重算头与负载的规范化字节。
func (p *SignaturePolicy) Canonicalize(headers map[string]string, body []byte) ([]byte, error) {
	names := make([]string, 0, len(headers))
	seen := make(map[string]struct{}, len(headers))
	for name := range headers {
		lower := strings.ToLower(name)
		if _, ok := seen[lower]; ok {
			continue
		}
		seen[lower] = struct{}{}
		names = append(names, lower)
	}
	sort.Strings(names)
	return buildCanonical(headers, names, body, false)
}

// Sign 用当前活跃代为一个信封生成签名。
func (p *SignaturePolicy) Sign(kid string, headers map[string]string, signed []string, body []byte) (Envelope, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	entry, ok := p.keys[kid]
	if !ok {
		return Envelope{}, ErrUnknownKey
	}
	if entry.retired {
		return Envelope{}, ErrKeyRetired
	}
	if len(entry.generations) == 0 || entry.active < 0 || entry.active >= len(entry.generations) {
		return Envelope{}, ErrKeyExpired
	}

	generation := entry.generations[entry.active]
	if !generationActive(generation, p.now()) {
		return Envelope{}, ErrKeyExpired
	}
	if len(generation.Algorithms) == 0 {
		return Envelope{}, ErrInvalidKey
	}

	canonical, err := canonicalSigned(headers, signed, body)
	if err != nil {
		return Envelope{}, err
	}

	mac := hmac.New(sha256.New, []byte(generation.Secret))
	_, _ = mac.Write(canonical)
	signature := hex.EncodeToString(mac.Sum(nil))

	return Envelope{
		Kid:           kid,
		Alg:           generation.Algorithms[0],
		Signature:     signature,
		Headers:       cloneHeaders(headers),
		SignedHeaders: cloneStrings(signed),
	}, nil
}

// Verify 校验一个信封。
func (p *SignaturePolicy) Verify(env Envelope, body []byte) (Verdict, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	entry, ok := p.keys[env.Kid]
	if !ok {
		return failedVerdict(env, -1, ErrUnknownKey), ErrUnknownKey
	}
	if entry.retired {
		return failedVerdict(env, entry.active, ErrKeyRetired), ErrKeyRetired
	}

	now := p.now()
	canonical, canonicalErr := canonicalSigned(env.Headers, env.SignedHeaders, body)

	hasActiveWindow := false
	hasAllowedGeneration := false
	matched := -1
	matchedDisallowed := -1
	signatureMatched := false
	for i := range entry.generations {
		generation := &entry.generations[i]
		if !generationActive(*generation, now) {
			continue
		}
		hasActiveWindow = true
		allowed := algorithmAllowed(generation.Algorithms, env.Alg)
		if allowed {
			hasAllowedGeneration = true
		}
		if canonicalErr != nil {
			continue
		}
		mac := hmac.New(sha256.New, []byte(generation.Secret))
		_, _ = mac.Write(canonical)
		if signatureMatches(env.Signature, mac.Sum(nil)) {
			signatureMatched = true
			if allowed {
				if matched < 0 {
					matched = i
				}
			} else if matchedDisallowed < 0 {
				matchedDisallowed = i
			}
		}
	}

	eventGeneration := entry.active
	if matched >= 0 {
		eventGeneration = matched
	} else if matchedDisallowed >= 0 {
		eventGeneration = matchedDisallowed
	}
	p.recordVerify(env.Kid, env.Signature, eventGeneration, now)

	if canonicalErr != nil {
		return failedVerdict(env, eventGeneration, canonicalErr), canonicalErr
	}
	if !hasActiveWindow {
		return failedVerdict(env, eventGeneration, ErrKeyExpired), ErrKeyExpired
	}
	if matched < 0 && signatureMatched {
		return failedVerdict(env, eventGeneration, ErrAlgNotAllowed), ErrAlgNotAllowed
	}
	if !hasAllowedGeneration {
		return failedVerdict(env, eventGeneration, ErrAlgNotAllowed), ErrAlgNotAllowed
	}
	if matched < 0 {
		return failedVerdict(env, eventGeneration, ErrSignatureMismatch), ErrSignatureMismatch
	}
	return Verdict{
		Kid:        env.Kid,
		Valid:      true,
		Generation: matched,
		Alg:        env.Alg,
	}, nil
}

// VerifyBatch 逐条校验一批信封。
func (p *SignaturePolicy) VerifyBatch(envs []Envelope, body []byte) ([]Verdict, error) {
	if len(envs) == 0 {
		return nil, ErrEmptyBatch
	}

	verdicts := make([]Verdict, 0, len(envs))
	for _, env := range envs {
		verdict, err := p.Verify(env, body)
		if err != nil {
			verdict.Valid = false
			if verdict.Kid == "" {
				verdict.Kid = env.Kid
			}
			if verdict.Reason == "" {
				verdict.Reason = err.Error()
			}
		}
		verdicts = append(verdicts, verdict)
	}
	return verdicts, nil
}

// Retire 让一个 kid 退场。
func (p *SignaturePolicy) Retire(kid string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	entry, ok := p.keys[kid]
	if !ok {
		return ErrUnknownKey
	}
	if entry.retired {
		return ErrKeyRetired
	}
	entry.retired = true
	return nil
}

// Audit 返回密钥事件列表。
func (p *SignaturePolicy) Audit() []KeyEvent {
	p.mu.Lock()
	defer p.mu.Unlock()

	out := make([]KeyEvent, len(p.events))
	copy(out, p.events)
	return out
}

// Snapshot 导出策略快照。
func (p *SignaturePolicy) Snapshot() (PolicyState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	kids := make([]string, 0, len(p.keys))
	for kid := range p.keys {
		kids = append(kids, kid)
	}
	sort.Strings(kids)

	records := make([]KeyRecord, 0, len(kids))
	for _, kid := range kids {
		entry := p.keys[kid]
		records = append(records, KeyRecord{
			Kid:         kid,
			Generations: copyMaterials(entry.generations),
			Retired:     entry.retired,
			Active:      entry.active,
		})
	}
	return PolicyState{Version: 1, Keys: records}, nil
}

// Restore 从快照恢复策略。
func (p *SignaturePolicy) Restore(s PolicyState) error {
	if s.Version != 1 {
		return ErrStateMismatch
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	keys := make(map[string]*keyEntry, len(s.Keys))
	for _, record := range s.Keys {
		if record.Kid == "" || len(record.Generations) == 0 {
			return ErrInvalidKey
		}
		if record.Active < 0 || record.Active >= len(record.Generations) {
			return ErrStateMismatch
		}
		if _, exists := keys[record.Kid]; exists {
			return ErrKeyExists
		}
		keys[record.Kid] = &keyEntry{
			generations: copyMaterials(record.Generations),
			retired:     record.Retired,
			active:      record.Active,
		}
	}
	p.keys = keys
	return nil
}

// Keys 按 kid 升序返回已登记密钥。
func (p *SignaturePolicy) Keys() []string {
	p.mu.Lock()
	defer p.mu.Unlock()

	kids := make([]string, 0, len(p.keys))
	for kid := range p.keys {
		kids = append(kids, kid)
	}
	sort.Strings(kids)
	return kids
}

// Stats 返回密钥与事件统计。
func (p *SignaturePolicy) Stats() PolicyStats {
	p.mu.Lock()
	defer p.mu.Unlock()

	stats := PolicyStats{
		Keys:   len(p.keys),
		Events: len(p.events),
	}
	for _, entry := range p.keys {
		stats.Generations += len(entry.generations)
		if entry.retired {
			stats.Retired++
		}
	}
	return stats
}

func validateMaterial(k KeyMaterial) error {
	if strings.TrimSpace(k.Secret) == "" || len(k.Algorithms) == 0 {
		return ErrInvalidKey
	}
	for _, algorithm := range k.Algorithms {
		if strings.TrimSpace(algorithm) == "" {
			return ErrInvalidKey
		}
	}
	if !k.NotAfter.IsZero() && k.NotBefore.After(k.NotAfter) {
		return ErrInvalidWindow
	}
	return nil
}

func generationActive(k KeyMaterial, at time.Time) bool {
	if at.Before(k.NotBefore) {
		return false
	}
	if !k.NotAfter.IsZero() && at.After(k.NotAfter) {
		return false
	}
	return true
}

func algorithmAllowed(algorithms []string, algorithm string) bool {
	for _, allowed := range algorithms {
		if allowed == algorithm {
			return true
		}
	}
	return false
}

func signatureMatches(signature string, expected []byte) bool {
	actual, err := hex.DecodeString(signature)
	if err != nil || len(actual) != len(expected) {
		return false
	}
	return hmac.Equal(actual, expected)
}

func canonicalSigned(headers map[string]string, signed []string, body []byte) ([]byte, error) {
	names := make([]string, 0, len(signed))
	seen := make(map[string]struct{}, len(signed))
	for _, name := range signed {
		lower := strings.ToLower(name)
		if _, ok := seen[lower]; ok {
			continue
		}
		seen[lower] = struct{}{}
		names = append(names, lower)
	}
	sort.Strings(names)
	return buildCanonical(headers, names, body, true)
}

func buildCanonical(headers map[string]string, names []string, body []byte, requireHeaders bool) ([]byte, error) {
	var builder strings.Builder
	for _, name := range names {
		value, ok := headerValue(headers, name)
		if !ok {
			if requireHeaders {
				return nil, ErrMissingHeader
			}
			continue
		}
		builder.WriteString(name)
		builder.WriteByte(':')
		builder.WriteString(value)
		builder.WriteByte('\n')
	}

	sum := sha256.Sum256(body)
	builder.WriteString("payload-sha256:")
	builder.WriteString(hex.EncodeToString(sum[:]))
	return []byte(builder.String()), nil
}

func headerValue(headers map[string]string, lowerName string) (string, bool) {
	var (
		bestKey   string
		bestValue string
		found     bool
	)
	for key, value := range headers {
		if strings.ToLower(key) != lowerName {
			continue
		}
		if !found || key < bestKey {
			bestKey = key
			bestValue = value
			found = true
		}
	}
	return bestValue, found
}

func (p *SignaturePolicy) recordVerify(kid, signature string, generation int, at time.Time) {
	key := kid + "\x00" + signature
	if _, ok := p.verified[key]; ok {
		return
	}
	p.verified[key] = struct{}{}
	p.events = append(p.events, KeyEvent{
		Op:         "verify",
		Kid:        kid,
		Generation: generation,
		At:         at,
	})
}

func failedVerdict(env Envelope, generation int, err error) Verdict {
	return Verdict{
		Kid:        env.Kid,
		Valid:      false,
		Generation: generation,
		Alg:        env.Alg,
		Reason:     err.Error(),
	}
}

func copyMaterial(k KeyMaterial) KeyMaterial {
	return KeyMaterial{
		Secret:     k.Secret,
		Algorithms: cloneStrings(k.Algorithms),
		NotBefore:  k.NotBefore,
		NotAfter:   k.NotAfter,
	}
}

func copyMaterials(materials []KeyMaterial) []KeyMaterial {
	out := make([]KeyMaterial, len(materials))
	for i, material := range materials {
		out[i] = copyMaterial(material)
	}
	return out
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	out := make([]string, len(values))
	copy(out, values)
	return out
}

func cloneHeaders(headers map[string]string) map[string]string {
	if headers == nil {
		return nil
	}
	out := make(map[string]string, len(headers))
	for key, value := range headers {
		out[key] = value
	}
	return out
}
