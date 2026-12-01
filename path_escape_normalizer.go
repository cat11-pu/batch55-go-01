package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
	// ErrInvalidInput 表示快照版本或结构不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidPath 表示输入路径为空。
	ErrInvalidPath = errors.New("invalid path")
	// ErrNotAbsolute 表示路径不是以斜杠开头的绝对路径。
	ErrNotAbsolute = errors.New("path not absolute")
	// ErrInvalidRoot 表示根目录为空或不是绝对路径。
	ErrInvalidRoot = errors.New("invalid root")
	// ErrUnknownRoot 表示裁决用的根没有登记。
	ErrUnknownRoot = errors.New("unknown root")
	// ErrInvalidEncoding 表示百分号转义不完整或不是十六进制。
	ErrInvalidEncoding = errors.New("invalid encoding")
	// ErrUnstableEncoding 表示达到解码轮数上限后仍残留百分号转义。
	ErrUnstableEncoding = errors.New("unstable encoding")
)

// NormConfig 是归一化器的配置。
type NormConfig struct {
	MaxDecodeRounds int
	CacheSize       int
}

// Verdict 是一条路径的裁决结论。
type Verdict struct {
	Escaped    bool
	Root       string
	Normalized string
	Segments   []string
}

// PathState 是可持久化的归一化器状态。
type PathState struct {
	Version         int
	Roots           []string
	MaxDecodeRounds int
	CacheSize       int
}

// PathStats 汇总解码、归一与裁决计数。
type PathStats struct {
	Decodes     int
	Normalizes  int
	Decisions   int
	Escapes     int
	Rejects     int
	CacheHits   int
	CacheMisses int
}

const (
	defaultMaxDecodeRounds = 3
	defaultCacheSize       = 512
	snapshotVersion        = 1
)

type cacheKey struct {
	root string
	raw  string
}

// PathVerdict 维护根表与路径收敛逻辑。
// 根表、缓存与计数共用一把锁，一次裁决看到的根表来自同一时刻。
type PathVerdict struct {
	mu         sync.Mutex
	roots      []string
	rootSet    map[string]struct{}
	maxRounds  int
	cacheSize  int
	cache      map[cacheKey]Verdict
	cacheOrder []cacheKey
	stats      PathStats
}

// NewNormalizer 按配置创建一个归一化器。
func NewNormalizer(cfg NormConfig) *PathVerdict {
	maxRounds := cfg.MaxDecodeRounds
	if maxRounds < 1 {
		maxRounds = defaultMaxDecodeRounds
	}
	cacheSize := cfg.CacheSize
	if cacheSize < 1 {
		cacheSize = defaultCacheSize
	}
	return &PathVerdict{
		rootSet:   make(map[string]struct{}),
		maxRounds: maxRounds,
		cacheSize: cacheSize,
		cache:     make(map[cacheKey]Verdict),
	}
}

func isHex(b byte) bool {
	return ('0' <= b && b <= '9') || ('a' <= b && b <= 'f') || ('A' <= b && b <= 'F')
}

func hexVal(b byte) byte {
	switch {
	case '0' <= b && b <= '9':
		return b - '0'
	case 'a' <= b && b <= 'f':
		return b - 'a' + 10
	default:
		return b - 'A' + 10
	}
}

// decodeOnce 解码一轮百分号转义，返回结果与是否发生变化。
func decodeOnce(s string) (string, bool, error) {
	if !strings.Contains(s, "%") {
		return s, false, nil
	}
	var b strings.Builder
	b.Grow(len(s))
	changed := false
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			b.WriteByte(s[i])
			continue
		}
		if i+2 > len(s)-1 {
			return "", false, ErrInvalidEncoding
		}
		hi, lo := s[i+1], s[i+2]
		if !isHex(hi) || !isHex(lo) {
			return "", false, ErrInvalidEncoding
		}
		b.WriteByte(hexVal(hi)<<4 | hexVal(lo))
		i += 2
		changed = true
	}
	return b.String(), changed, nil
}

// decodeRaw 反复解码直到稳定或达到轮数上限。
func decodeRaw(raw string, maxRounds int) (string, error) {
	cur := raw
	for round := 0; round < maxRounds; round++ {
		next, changed, err := decodeOnce(cur)
		if err != nil {
			return "", err
		}
		if !changed {
			return cur, nil
		}
		cur = next
	}
	// 轮数耗尽，检查残留。
	for i := 0; i < len(cur); i++ {
		if cur[i] != '%' {
			continue
		}
		if i+2 < len(cur) && isHex(cur[i+1]) && isHex(cur[i+2]) {
			return "", ErrUnstableEncoding
		}
		return "", ErrInvalidEncoding
	}
	return cur, nil
}

// Decode 反复解码百分号转义直到稳定或达到轮数上限。
func (n *PathVerdict) Decode(raw string, maxRounds int) (string, error) {
	n.mu.Lock()
	rounds := n.maxRounds
	n.stats.Decodes++
	n.mu.Unlock()

	if maxRounds >= 1 && maxRounds < rounds {
		rounds = maxRounds
	}
	out, err := decodeRaw(raw, rounds)
	if err != nil {
		n.mu.Lock()
		n.stats.Rejects++
		n.mu.Unlock()
		return "", err
	}
	return out, nil
}

// normalizeLocked 收敛路径：解码、统一分隔符、消除点段。
// 调用方须持有锁；会累计归一计数。
func (n *PathVerdict) normalizeLocked(raw string) (string, error) {
	n.stats.Normalizes++
	n.stats.Decodes++
	if raw == "" {
		return "", ErrInvalidPath
	}
	decoded, err := decodeRaw(raw, n.maxRounds)
	if err != nil {
		return "", err
	}
	if decoded == "" {
		return "", ErrInvalidPath
	}
	decoded = strings.ReplaceAll(decoded, "\\", "/")
	if !strings.HasPrefix(decoded, "/") {
		return "", ErrNotAbsolute
	}
	var stack []string
	for _, seg := range strings.Split(decoded, "/") {
		switch seg {
		case "", ".":
			continue
		case "..":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		default:
			stack = append(stack, seg)
		}
	}
	if len(stack) == 0 {
		return "/", nil
	}
	return "/" + strings.Join(stack, "/"), nil
}

// Normalize 把原始路径收敛成可比较的绝对路径。
func (n *PathVerdict) Normalize(raw string) (string, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	out, err := n.normalizeLocked(raw)
	if err != nil {
		n.stats.Rejects++
		return "", err
	}
	return out, nil
}

// Decide 判断原始路径是否逃出指定根。
func (n *PathVerdict) Decide(root, raw string) (Verdict, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.stats.Decisions++

	normRoot, err := n.normalizeLocked(root)
	if err != nil {
		n.stats.Rejects++
		return Verdict{}, ErrUnknownRoot
	}
	if _, ok := n.rootSet[normRoot]; !ok {
		n.stats.Rejects++
		return Verdict{}, ErrUnknownRoot
	}

	key := cacheKey{root: normRoot, raw: raw}
	if cached, ok := n.cache[key]; ok {
		n.stats.CacheHits++
		return cloneVerdict(cached), nil
	}
	n.stats.CacheMisses++

	normalized, err := n.normalizeLocked(raw)
	if err != nil {
		n.stats.Rejects++
		return Verdict{}, err
	}
	verdict := Verdict{
		Escaped:    !containment(normRoot, normalized),
		Root:       normRoot,
		Normalized: normalized,
		Segments:   splitSegments(normalized),
	}
	if verdict.Escaped {
		n.stats.Escapes++
	}
	n.storeCacheLocked(key, verdict)
	return cloneVerdict(verdict), nil
}

func cloneVerdict(v Verdict) Verdict {
	out := v
	if v.Segments != nil {
		out.Segments = append([]string(nil), v.Segments...)
	}
	return out
}

// storeCacheLocked 写入缓存，容量到达上限后按写入顺序淘汰。
func (n *PathVerdict) storeCacheLocked(key cacheKey, v Verdict) {
	if _, ok := n.cache[key]; ok {
		n.cache[key] = v
		return
	}
	for len(n.cache) >= n.cacheSize && len(n.cacheOrder) > 0 {
		oldest := n.cacheOrder[0]
		n.cacheOrder = n.cacheOrder[1:]
		delete(n.cache, oldest)
	}
	n.cache[key] = v
	n.cacheOrder = append(n.cacheOrder, key)
}

// invalidateCacheLocked 清空缓存，SetRoots 与 Restore 之后调用。
func (n *PathVerdict) invalidateCacheLocked() {
	n.cache = make(map[cacheKey]Verdict)
	n.cacheOrder = nil
}

func splitSegments(p string) []string {
	var out []string
	for _, seg := range strings.Split(p, "/") {
		if seg != "" {
			out = append(out, seg)
		}
	}
	return out
}

// Segments 按分隔符切出非空路径段。
func (n *PathVerdict) Segments(p string) []string {
	return splitSegments(p)
}

// containment 用段序列前缀判断 p 是否仍在 root 内。
func containment(root, p string) bool {
	rootSegs := splitSegments(root)
	pSegs := splitSegments(p)
	if len(pSegs) < len(rootSegs) {
		return false
	}
	for i, seg := range rootSegs {
		if pSegs[i] != seg {
			return false
		}
	}
	return true
}

// Containment 判断路径是否仍在根内。
func (n *PathVerdict) Containment(root, p string) bool {
	return containment(root, p)
}

// SetRoots 登记允许的根目录。
func (n *PathVerdict) SetRoots(roots []string) error {
	n.mu.Lock()
	defer n.mu.Unlock()

	normalized := make([]string, 0, len(roots))
	for _, root := range roots {
		if root == "" {
			n.stats.Rejects++
			return ErrInvalidRoot
		}
		norm, err := n.normalizeLocked(root)
		if err != nil {
			n.stats.Rejects++
			return ErrInvalidRoot
		}
		normalized = append(normalized, norm)
	}
	sort.Strings(normalized)
	deduped := normalized[:0]
	for i, root := range normalized {
		if i > 0 && root == normalized[i-1] {
			continue
		}
		deduped = append(deduped, root)
	}

	n.roots = deduped
	n.rootSet = make(map[string]struct{}, len(deduped))
	for _, root := range deduped {
		n.rootSet[root] = struct{}{}
	}
	n.invalidateCacheLocked()
	return nil
}

// Roots 返回按字典序排列的根表。
func (n *PathVerdict) Roots() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.roots...)
}

// Snapshot 导出版本 1 的状态。
func (n *PathVerdict) Snapshot() (PathState, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return PathState{
		Version:         snapshotVersion,
		Roots:           append([]string(nil), n.roots...),
		MaxDecodeRounds: n.maxRounds,
		CacheSize:       n.cacheSize,
	}, nil
}

// Restore 从快照恢复根表与配置。
func (n *PathVerdict) Restore(state PathState) error {
	if state.Version != snapshotVersion {
		n.mu.Lock()
		n.stats.Rejects++
		n.mu.Unlock()
		return ErrInvalidInput
	}

	n.mu.Lock()
	defer n.mu.Unlock()

	// 先完整校验，失败不得留下半套根。
	normalized := make([]string, 0, len(state.Roots))
	for _, root := range state.Roots {
		if root == "" {
			n.stats.Rejects++
			return ErrInvalidInput
		}
		norm, err := n.normalizeLocked(root)
		if err != nil {
			n.stats.Rejects++
			return ErrInvalidInput
		}
		normalized = append(normalized, norm)
	}
	sort.Strings(normalized)
	deduped := normalized[:0]
	for i, root := range normalized {
		if i > 0 && root == normalized[i-1] {
			continue
		}
		deduped = append(deduped, root)
	}

	maxRounds := state.MaxDecodeRounds
	if maxRounds < 1 {
		maxRounds = defaultMaxDecodeRounds
	}
	cacheSize := state.CacheSize
	if cacheSize < 1 {
		cacheSize = defaultCacheSize
	}

	n.roots = deduped
	n.rootSet = make(map[string]struct{}, len(deduped))
	for _, root := range deduped {
		n.rootSet[root] = struct{}{}
	}
	n.maxRounds = maxRounds
	n.cacheSize = cacheSize
	n.invalidateCacheLocked()
	return nil
}

// Stats 返回归一化计数。
func (n *PathVerdict) Stats() PathStats {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.stats
}
