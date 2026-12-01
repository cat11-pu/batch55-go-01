package task

import (
	"container/list"
	"errors"
	"strconv"
	"sync"
)

var (
	// ErrInvalidInput 表示配置或参数不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownFactor 表示混合因子不在支持范围内。
	ErrUnknownFactor = errors.New("unknown blend factor")
	// ErrUnknownOp 表示混合运算不在支持范围内。
	ErrUnknownOp = errors.New("unknown blend op")
	// ErrEmptyWriteMask 表示写掩码为零。
	ErrEmptyWriteMask = errors.New("empty write mask")
	// ErrDualSourceMismatch 表示双源因子与双源标志不一致。
	ErrDualSourceMismatch = errors.New("dual source mismatch")
	// ErrLengthMismatch 表示两个像素切片长度不一致。
	ErrLengthMismatch = errors.New("length mismatch")
	// ErrInvalidState 表示快照版本或内容不合法。
	ErrInvalidState = errors.New("invalid state")
	// ErrUnknownPlan 表示计划没有指纹或未编译。
	ErrUnknownPlan = errors.New("unknown blend plan")
)

const (
	defaultCacheLimit = 64
	stateVersion      = 1
)

const (
	maskR uint8 = 1 << iota
	maskG
	maskB
	maskA
)

// Pixel 是四通道浮点像素。
type Pixel struct {
	R float64
	G float64
	B float64
	A float64
}

// BlendSpec 是一份混合状态描述。
type BlendSpec struct {
	SrcFactor  string
	DstFactor  string
	Op         string
	DualSource bool
	WriteMask  uint8
	SRGB       bool
}

// BlendPlan 是编译后的逐通道求值计划。
type BlendPlan struct {
	Fingerprint string
	Op          string
	SrcFactor   string
	DstFactor   string
	WriteMask   uint8
	SRGB        bool
	DualSource  bool
}

// BlendConfig 是混合器缓存配置。
type BlendConfig struct {
	CacheLimit int
}

// CacheStats 是混合计划缓存的计数视图。
type CacheStats struct {
	Size      int
	Hits      int
	Misses    int
	Evictions int
}

// BlendState 是混合器快照。
type BlendState struct {
	Version int
	Limit   int
	Entries []BlendSpec
}

type cacheEntry struct {
	spec BlendSpec
	plan BlendPlan
}

// BlendEquation 把混合状态编译成逐通道计划并执行像素混合。
type BlendEquation struct {
	cfg BlendConfig

	mu        sync.Mutex
	limit     int
	cache     map[string]*list.Element
	lru       *list.List
	hits      int
	misses    int
	evictions int
}

// NewBlendEquation 用给定配置建立混合器。
func NewBlendEquation(cfg BlendConfig) *BlendEquation {
	limit := cfg.CacheLimit
	if limit <= 0 {
		limit = defaultCacheLimit
	}
	cfg.CacheLimit = limit
	return &BlendEquation{
		cfg:   cfg,
		limit: limit,
		cache: make(map[string]*list.Element),
		lru:   list.New(),
	}
}

// ValidateState 校验一份混合状态描述。
func (b *BlendEquation) ValidateState(spec BlendSpec) error {
	if err := validateFactor(spec.SrcFactor, spec.DualSource); err != nil {
		return err
	}
	if err := validateFactor(spec.DstFactor, spec.DualSource); err != nil {
		return err
	}
	switch spec.Op {
	case "add", "sub", "rev_sub", "min", "max":
	default:
		return ErrUnknownOp
	}
	if spec.WriteMask == 0 {
		return ErrEmptyWriteMask
	}
	return nil
}

func validateFactor(factor string, dualSource bool) error {
	switch factor {
	case "src1_color", "src1_alpha":
		if !dualSource {
			return ErrDualSourceMismatch
		}
		return nil
	case "one", "zero",
		"src_alpha", "one_minus_src_alpha",
		"dst_alpha", "one_minus_dst_alpha",
		"src_color", "one_minus_src_color",
		"dst_color", "one_minus_dst_color":
		return nil
	default:
		return ErrUnknownFactor
	}
}

// ResolveBlend 编译混合状态并返回逐通道计划。
func (b *BlendEquation) ResolveBlend(spec BlendSpec) (BlendPlan, error) {
	if err := b.ValidateState(spec); err != nil {
		return BlendPlan{}, err
	}

	fingerprint := planFingerprint(spec)

	b.mu.Lock()
	defer b.mu.Unlock()

	if element, ok := b.cache[fingerprint]; ok {
		b.hits++
		b.lru.MoveToFront(element)
		return element.Value.(*cacheEntry).plan, nil
	}

	b.misses++
	plan := compilePlan(spec, fingerprint)
	element := b.lru.PushFront(&cacheEntry{spec: spec, plan: plan})
	b.cache[fingerprint] = element
	if b.lru.Len() > b.limit {
		oldest := b.lru.Back()
		if oldest != nil {
			delete(b.cache, oldest.Value.(*cacheEntry).plan.Fingerprint)
			b.lru.Remove(oldest)
			b.evictions++
		}
	}
	return plan, nil
}

func compilePlan(spec BlendSpec, fingerprint string) BlendPlan {
	return BlendPlan{
		Fingerprint: fingerprint,
		Op:          spec.Op,
		SrcFactor:   spec.SrcFactor,
		DstFactor:   spec.DstFactor,
		WriteMask:   spec.WriteMask,
		SRGB:        spec.SRGB,
		DualSource:  spec.DualSource,
	}
}

func planFingerprint(spec BlendSpec) string {
	return "blend-v1" +
		"|op=" + spec.Op +
		"|src=" + spec.SrcFactor +
		"|dst=" + spec.DstFactor +
		"|dual=" + strconv.FormatBool(spec.DualSource) +
		"|mask=" + strconv.FormatUint(uint64(spec.WriteMask), 16) +
		"|srgb=" + strconv.FormatBool(spec.SRGB)
}

// BlendPixel 按计划混合一对像素。
func (b *BlendEquation) BlendPixel(plan BlendPlan, src, dst Pixel) (Pixel, error) {
	if err := validatePlan(plan); err != nil {
		return Pixel{}, err
	}
	return evaluatePixel(plan, src, dst), nil
}

func validatePlan(plan BlendPlan) error {
	if plan.Fingerprint == "" {
		return ErrUnknownPlan
	}
	if err := validateFactor(plan.SrcFactor, plan.DualSource); err != nil {
		return err
	}
	if err := validateFactor(plan.DstFactor, plan.DualSource); err != nil {
		return err
	}
	switch plan.Op {
	case "add", "sub", "rev_sub", "min", "max":
	default:
		return ErrUnknownOp
	}
	if plan.WriteMask == 0 {
		return ErrEmptyWriteMask
	}
	return nil
}

func evaluatePixel(plan BlendPlan, src, dst Pixel) Pixel {
	out := dst
	if plan.WriteMask&maskR != 0 {
		out.R = blendChannel(plan, src, dst, 0)
	}
	if plan.WriteMask&maskG != 0 {
		out.G = blendChannel(plan, src, dst, 1)
	}
	if plan.WriteMask&maskB != 0 {
		out.B = blendChannel(plan, src, dst, 2)
	}
	if plan.WriteMask&maskA != 0 {
		out.A = blendChannel(plan, src, dst, 3)
	}
	return out
}

func blendChannel(plan BlendPlan, src, dst Pixel, channel int) float64 {
	s := channelValue(src, channel)
	d := channelValue(dst, channel)

	switch plan.Op {
	case "min":
		return clamp01(minValue(s, d))
	case "max":
		return clamp01(maxValue(s, d))
	}

	sf := factorValue(plan.SrcFactor, src, dst, channel)
	df := factorValue(plan.DstFactor, src, dst, channel)
	value := 0.0
	switch plan.Op {
	case "add":
		value = s*sf + d*df
	case "sub":
		value = s*sf - d*df
	case "rev_sub":
		value = d*df - s*sf
	}
	return clamp01(value)
}

func factorValue(factor string, src, dst Pixel, channel int) float64 {
	switch factor {
	case "one":
		return 1
	case "zero":
		return 0
	case "src_alpha", "src1_alpha":
		return src.A
	case "one_minus_src_alpha":
		return 1 - src.A
	case "dst_alpha":
		return dst.A
	case "one_minus_dst_alpha":
		return 1 - dst.A
	case "src_color", "src1_color":
		return channelValue(src, channel)
	case "one_minus_src_color":
		return 1 - channelValue(src, channel)
	case "dst_color":
		return channelValue(dst, channel)
	case "one_minus_dst_color":
		return 1 - channelValue(dst, channel)
	default:
		return 0
	}
}

func channelValue(p Pixel, channel int) float64 {
	switch channel {
	case 0:
		return p.R
	case 1:
		return p.G
	case 2:
		return p.B
	default:
		return p.A
	}
}

func clamp01(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}

func minValue(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func maxValue(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// BlendRect 按计划逐像素混合两个等长切片。
func (b *BlendEquation) BlendRect(plan BlendPlan, src, dst []Pixel) ([]Pixel, error) {
	if len(src) != len(dst) {
		return nil, ErrLengthMismatch
	}
	if err := validatePlan(plan); err != nil {
		return nil, err
	}

	out := make([]Pixel, len(src))
	for i := range src {
		out[i] = evaluatePixel(plan, src[i], dst[i])
	}
	return out, nil
}

// PlanEqual 判断两个计划的指纹与字段是否一致。
func (b *BlendEquation) PlanEqual(a, b2 BlendPlan) bool {
	return a.Fingerprint == b2.Fingerprint &&
		a.Op == b2.Op &&
		a.SrcFactor == b2.SrcFactor &&
		a.DstFactor == b2.DstFactor &&
		a.WriteMask == b2.WriteMask &&
		a.SRGB == b2.SRGB &&
		a.DualSource == b2.DualSource
}

// CacheStats 返回缓存大小与命中计数。
func (b *BlendEquation) CacheStats() CacheStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	return CacheStats{
		Size:      b.lru.Len(),
		Hits:      b.hits,
		Misses:    b.misses,
		Evictions: b.evictions,
	}
}

// ResetCache 清空计划缓存。
func (b *BlendEquation) ResetCache() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.cache = make(map[string]*list.Element)
	b.lru.Init()
	b.hits = 0
	b.misses = 0
	b.evictions = 0
}

// Snapshot 输出可恢复的缓存快照。
func (b *BlendEquation) Snapshot() (BlendState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	entries := make([]BlendSpec, 0, b.lru.Len())
	for element := b.lru.Front(); element != nil; element = element.Next() {
		entries = append(entries, element.Value.(*cacheEntry).spec)
	}
	return BlendState{
		Version: stateVersion,
		Limit:   b.limit,
		Entries: entries,
	}, nil
}

// Restore 从快照恢复缓存配置与条目。
func (b *BlendEquation) Restore(st BlendState) error {
	if st.Version != stateVersion {
		return ErrInvalidState
	}

	limit := st.Limit
	if limit <= 0 {
		limit = defaultCacheLimit
	}

	type restoredEntry struct {
		spec BlendSpec
		plan BlendPlan
	}
	entries := make([]restoredEntry, 0, len(st.Entries))
	seen := make(map[string]struct{}, len(st.Entries))
	for _, spec := range st.Entries {
		if err := b.ValidateState(spec); err != nil {
			return ErrInvalidState
		}
		fingerprint := planFingerprint(spec)
		if _, ok := seen[fingerprint]; ok {
			continue
		}
		seen[fingerprint] = struct{}{}
		entries = append(entries, restoredEntry{
			spec: spec,
			plan: compilePlan(spec, fingerprint),
		})
	}
	if len(entries) > limit {
		entries = entries[:limit]
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	b.cfg.CacheLimit = limit
	b.limit = limit
	b.cache = make(map[string]*list.Element, len(entries))
	b.lru.Init()
	b.hits = 0
	b.misses = 0
	b.evictions = 0

	// Snapshot stores entries from most recently used to least recently used.
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		element := b.lru.PushFront(&cacheEntry{spec: entry.spec, plan: entry.plan})
		b.cache[entry.plan.Fingerprint] = element
	}
	return nil
}
