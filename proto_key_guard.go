package task

import (
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var (
	// ErrInvalidInput 表示配置、映射或快照参数不符合约定。
	ErrInvalidInput = errors.New("invalid input")
	// ErrProtectedKey 表示源对象里出现了受保护键。
	ErrProtectedKey = errors.New("protected key")
)

// snapshotVersion 是 MergeState 的固定版本号。
const snapshotVersion = 1

// defaultProtectedKeys 是所有看守默认拦截的原型相关段。
var defaultProtectedKeys = []string{"__proto__", "constructor", "prototype"}

// GuardConfig 保存追加的受保护键。
type GuardConfig struct {
	Extra []string
}

// Conflict 描述一次被拦下的键路径。
type Conflict struct {
	Path string
	Key  string
}

// MergeState 是目标对象与合并计数的可持久化快照。
type MergeState struct {
	Version   int            `json:"version"`
	Data      map[string]any `json:"data"`
	Conflicts int            `json:"conflicts"`
	Merges    int            `json:"merges"`
}

// GuardStats 汇总合并、拦截与路径展开的计数。
type GuardStats struct {
	Merges  int
	Blocked int
	Paths   int
}

// ProtoKeyGuard 在配置合并前展开键路径并拦截受保护键。
type ProtoKeyGuard struct {
	mu        sync.RWMutex
	protected map[string]struct{}

	merges        int
	blocked       int
	lastPathCount int
	lastConflict  Conflict
	hasConflict   bool
}

// pathEntry 是展开后的一个路径节点；segment 是该节点新增的原始键段，
// 数组下标节点的 segment 为空。
type pathEntry struct {
	path    string
	segment string
}

// NewGuard 用默认受保护段与追加段创建看守。
func NewGuard(cfg GuardConfig) *ProtoKeyGuard {
	g := &ProtoKeyGuard{protected: make(map[string]struct{})}
	for _, key := range defaultProtectedKeys {
		g.protected[FoldKey(key)] = struct{}{}
	}
	for _, key := range cfg.Extra {
		folded := FoldKey(key)
		if folded == "" {
			continue
		}
		g.protected[folded] = struct{}{}
	}
	return g
}

// FoldKey 把任意写法的键折叠成比较形态：全角折半角、全角空格折普通空格、
// 去首尾空白并转小写。
func FoldKey(key string) string {
	var builder strings.Builder
	builder.Grow(len(key))
	for _, r := range key {
		switch {
		case r == '\u3000': // 表意文字空格（全角空格）
			builder.WriteRune(' ')
		case r >= '\uFF01' && r <= '\uFF5E': // 全角 ASCII 区段
			builder.WriteRune(r - 0xFEE0)
		default:
			builder.WriteRune(r)
		}
	}
	return strings.ToLower(strings.TrimSpace(builder.String()))
}

// Fold 把键折叠成用于比较的兼容形态。
func (g *ProtoKeyGuard) Fold(key string) string {
	return FoldKey(key)
}

// Protected 判断单个键折叠后是否落在受保护集合里。
func (g *ProtoKeyGuard) Protected(key string) bool {
	folded := FoldKey(key)
	g.mu.RLock()
	defer g.mu.RUnlock()
	_, ok := g.protected[folded]
	return ok
}

// SetProtected 追加受保护键。每个键先折叠，任一折叠结果为空则整次调用
// 返回 ErrInvalidInput 且不产生部分登记；重复登记幂等。
func (g *ProtoKeyGuard) SetProtected(keys ...string) error {
	folded := make([]string, 0, len(keys))
	for _, key := range keys {
		normalized := FoldKey(key)
		if normalized == "" {
			return fmt.Errorf("%w: empty protected key", ErrInvalidInput)
		}
		folded = append(folded, normalized)
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	for _, key := range folded {
		g.protected[key] = struct{}{}
	}
	return nil
}

// Paths 展开源对象的全部键路径：父路径先于子路径，同级按字典序；
// 嵌套对象用点连接，数组元素写成 items[0]，数组内对象继续展开。
func (g *ProtoKeyGuard) Paths(src map[string]any) []string {
	entries := expandMap("", src)
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		paths = append(paths, entry.path)
	}
	g.mu.Lock()
	g.lastPathCount = len(paths)
	g.mu.Unlock()
	return paths
}

// Merge 先整份展开并逐段预检，全部通过后才把源一次性合并进目标。
// 任何受保护段命中都返回 ErrProtectedKey，且目标保持提交前状态。
func (g *ProtoKeyGuard) Merge(dst, src map[string]any) error {
	if dst == nil || src == nil {
		return fmt.Errorf("%w: dst and src must be non-nil maps", ErrInvalidInput)
	}

	// 同一把锁覆盖“预检 + 写入 + 计数”，保证两阶段对其他合并与
	// SetProtected 是一个不可插入的整体，并看到同一份保护集合。
	g.mu.Lock()
	defer g.mu.Unlock()

	entries := expandMap("", src)
	g.lastPathCount = len(entries)

	for _, entry := range entries {
		if entry.segment == "" {
			continue
		}
		folded := FoldKey(entry.segment)
		if _, protected := g.protected[folded]; protected {
			g.blocked++
			g.lastConflict = Conflict{Path: entry.path, Key: entry.segment}
			g.hasConflict = true
			return fmt.Errorf("%w: %s", ErrProtectedKey, entry.path)
		}
	}

	mergeInto(dst, src)
	g.merges++
	return nil
}

// Snapshot 导出目标对象的深拷贝以及合并、拦截计数，版本固定为 1。
func (g *ProtoKeyGuard) Snapshot(dst map[string]any) (MergeState, error) {
	if dst == nil {
		return MergeState{}, fmt.Errorf("%w: nil target", ErrInvalidInput)
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	return MergeState{
		Version:   snapshotVersion,
		Data:      deepCopyMap(dst),
		Conflicts: g.blocked,
		Merges:    g.merges,
	}, nil
}

// Restore 从快照恢复目标对象与合并、拦截计数；版本不符或目标为空时
// 返回 ErrInvalidInput，且不改动目标。
func (g *ProtoKeyGuard) Restore(dst map[string]any, state MergeState) error {
	if dst == nil {
		return fmt.Errorf("%w: nil target", ErrInvalidInput)
	}
	if state.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported snapshot version %d", ErrInvalidInput, state.Version)
	}
	copied := deepCopyMap(state.Data)

	g.mu.Lock()
	defer g.mu.Unlock()
	clear(dst)
	for key, value := range copied {
		dst[key] = value
	}
	g.merges = state.Merges
	g.blocked = state.Conflicts
	return nil
}

// LastConflict 返回最近一次被拦下的完整路径；从未拦截时 ok 为 false。
func (g *ProtoKeyGuard) LastConflict() (Conflict, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.lastConflict, g.hasConflict
}

// Stats 返回成功合并次数、拦截次数与最近一次展开的路径条数。
func (g *ProtoKeyGuard) Stats() GuardStats {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return GuardStats{
		Merges:  g.merges,
		Blocked: g.blocked,
		Paths:   g.lastPathCount,
	}
}

// expandMap 按字典序展开字符串键映射，父路径条目先于所有子条目。
func expandMap(prefix string, source map[string]any) []pathEntry {
	keys := make([]string, 0, len(source))
	for key := range source {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	entries := make([]pathEntry, 0, len(keys))
	for _, key := range keys {
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}
		entries = append(entries, pathEntry{path: path, segment: key})
		entries = append(entries, expandValue(path, source[key])...)
	}
	return entries
}

// expandValue 展开映射、数组/切片；其余类型视为叶子标量。
func expandValue(path string, value any) []pathEntry {
	switch typed := value.(type) {
	case map[string]any:
		return expandMap(path, typed)
	case []any:
		return expandArray(path, typed)
	}

	reflected := reflect.ValueOf(value)
	if !reflected.IsValid() {
		return nil
	}
	switch reflected.Kind() {
	case reflect.Map:
		if reflected.Type().Key().Kind() != reflect.String {
			return nil
		}
		converted := make(map[string]any, reflected.Len())
		iterator := reflected.MapRange()
		for iterator.Next() {
			converted[iterator.Key().String()] = iterator.Value().Interface()
		}
		return expandMap(path, converted)
	case reflect.Slice, reflect.Array:
		length := reflected.Len()
		converted := make([]any, length)
		for i := 0; i < length; i++ {
			converted[i] = reflected.Index(i).Interface()
		}
		return expandArray(path, converted)
	default:
		return nil
	}
}

// expandArray 为每个数组元素生成 path[i] 条目，并继续展开元素内部。
func expandArray(path string, elements []any) []pathEntry {
	entries := make([]pathEntry, 0, len(elements))
	for index, element := range elements {
		elementPath := path + "[" + strconv.Itoa(index) + "]"
		entries = append(entries, pathEntry{path: elementPath})
		entries = append(entries, expandValue(elementPath, element)...)
	}
	return entries
}

// mergeInto 把 src 合并进 dst：对象与对象递归合并，数组整体替换，
// 标量直接覆盖。写入的容器均做深拷贝，避免目标与片段共享可变底层。
func mergeInto(dst, src map[string]any) {
	for key, srcValue := range src {
		if srcMap, ok := asStringMap(srcValue); ok {
			if dstMap, ok := dst[key].(map[string]any); ok {
				mergeInto(dstMap, srcMap)
				continue
			}
			dst[key] = deepCopyAny(srcMap)
			continue
		}
		if srcSlice, ok := asAnySlice(srcValue); ok {
			dst[key] = deepCopyAny(srcSlice)
			continue
		}
		dst[key] = srcValue
	}
}

func asStringMap(value any) (map[string]any, bool) {
	if typed, ok := value.(map[string]any); ok {
		return typed, true
	}
	reflected := reflect.ValueOf(value)
	if !reflected.IsValid() || reflected.Kind() != reflect.Map || reflected.Type().Key().Kind() != reflect.String {
		return nil, false
	}
	converted := make(map[string]any, reflected.Len())
	iterator := reflected.MapRange()
	for iterator.Next() {
		converted[iterator.Key().String()] = iterator.Value().Interface()
	}
	return converted, true
}

func asAnySlice(value any) ([]any, bool) {
	if typed, ok := value.([]any); ok {
		return typed, true
	}
	reflected := reflect.ValueOf(value)
	if !reflected.IsValid() || (reflected.Kind() != reflect.Slice && reflected.Kind() != reflect.Array) {
		return nil, false
	}
	converted := make([]any, reflected.Len())
	for i := 0; i < reflected.Len(); i++ {
		converted[i] = reflected.Index(i).Interface()
	}
	return converted, true
}

// deepCopyMap 返回映射的深拷贝；nil 输入返回 nil。
func deepCopyMap(source map[string]any) map[string]any {
	if source == nil {
		return nil
	}
	copied, _ := deepCopyAny(source).(map[string]any)
	return copied
}

// deepCopyAny 递归深拷贝 JSON 风格的映射与切片，标量原样返回。
func deepCopyAny(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		copied := make(map[string]any, len(typed))
		for key, item := range typed {
			copied[key] = deepCopyAny(item)
		}
		return copied
	case []any:
		copied := make([]any, len(typed))
		for index, item := range typed {
			copied[index] = deepCopyAny(item)
		}
		return copied
	}

	reflected := reflect.ValueOf(value)
	if !reflected.IsValid() {
		return nil
	}
	switch reflected.Kind() {
	case reflect.Map:
		if reflected.Type().Key().Kind() != reflect.String {
			return value
		}
		copied := make(map[string]any, reflected.Len())
		iterator := reflected.MapRange()
		for iterator.Next() {
			copied[iterator.Key().String()] = deepCopyAny(iterator.Value().Interface())
		}
		return copied
	case reflect.Slice, reflect.Array:
		copied := make([]any, reflected.Len())
		for i := 0; i < reflected.Len(); i++ {
			copied[i] = deepCopyAny(reflected.Index(i).Interface())
		}
		return copied
	default:
		return value
	}
}
