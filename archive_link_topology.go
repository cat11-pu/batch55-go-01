package task

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

var (
	// ErrInvalidRoot 表示解压根不是绝对路径。
	ErrInvalidRoot = errors.New("invalid root")
	// ErrInvalidName 表示条目名不是根内相对路径。
	ErrInvalidName = errors.New("invalid entry name")
	// ErrInvalidEntry 表示条目类型或目标字段不合法。
	ErrInvalidEntry = errors.New("invalid entry")
	// ErrUnknownEntry 表示按名字查不到条目。
	ErrUnknownEntry = errors.New("unknown entry")
	// ErrEscape 表示链接目标落到了解压根之外。
	ErrEscape = errors.New("link escapes root")
	// ErrLinkCycle 表示符号链接沿引用回到自身。
	ErrLinkCycle = errors.New("link cycle")
	// ErrHardlinkTarget 表示硬链接指向目录或符号链接。
	ErrHardlinkTarget = errors.New("hardlink target not a regular file")
	// ErrHardlinkDangling 表示硬链接指向包内未声明的名字。
	ErrHardlinkDangling = errors.New("hardlink target missing")
	// ErrNameShadowed 表示被覆盖的同名条目仍被其他链接按名字引用。
	ErrNameShadowed = errors.New("entry name shadowed")
	// ErrStateMismatch 表示快照版本不受支持。
	ErrStateMismatch = errors.New("state version mismatch")
)

const topologyVersion = 1

// EntryKind 是归档条目的类型。
type EntryKind int

const (
	// Dir 是目录。
	Dir EntryKind = iota
	// File 是普通文件。
	File
	// Symlink 是符号链接。
	Symlink
	// Hardlink 是硬链接。
	Hardlink
)

// String 返回条目类型的名字。
func (k EntryKind) String() string {
	switch k {
	case Dir:
		return "Dir"
	case File:
		return "File"
	case Symlink:
		return "Symlink"
	case Hardlink:
		return "Hardlink"
	default:
		return fmt.Sprintf("EntryKind(%d)", int(k))
	}
}

// Entry 是一条归档条目声明。
type Entry struct {
	Name   string
	Kind   EntryKind
	Target string
}

// PlannedEntry 是求解后的一项落盘计划。
type PlannedEntry struct {
	Name   string
	Kind   EntryKind
	Path   string
	Target string
}

// LinkError 携带出错的条目与链路。
type LinkError struct {
	Code  error
	Entry string
	Chain []string
}

// Error 返回出错的类别、条目与链路。
func (e *LinkError) Error() string {
	var builder strings.Builder
	builder.WriteString("task: link topology error")
	if e != nil && e.Code != nil {
		builder.WriteString(": ")
		builder.WriteString(e.Code.Error())
	}
	if e != nil && e.Entry != "" {
		builder.WriteString(" (entry=")
		builder.WriteString(e.Entry)
		builder.WriteString(")")
	}
	if e != nil && len(e.Chain) > 0 {
		builder.WriteString(" chain=")
		builder.WriteString(strings.Join(e.Chain, " -> "))
	}
	return builder.String()
}

// Unwrap 让 errors.Is 能匹配底层错误码。
func (e *LinkError) Unwrap() error { return e.Code }

// TopologyState 是可持久化的拓扑快照。
type TopologyState struct {
	Version int
	Root    string
	Entries []Entry
}

// TopologyStats 按类型统计条目声明次数。
type TopologyStats struct {
	Entries   int
	Dirs      int
	Files     int
	Symlinks  int
	Hardlinks int
}

// LinkTopology 在落盘前整体求解归档链接拓扑。
type LinkTopology struct {
	mu     sync.Mutex
	root   string
	decls  []Entry
	order  []string
	latest map[string]Entry
}

// NewTopology 创建以 root 为解压根的拓扑求解器。
// root 原样保存，不做相对转绝对之类的修补；非绝对根由 Plan/Resolve 拒绝。
func NewTopology(root string) *LinkTopology {
	return &LinkTopology{
		root:   root,
		latest: make(map[string]Entry),
	}
}

// Add 声明一条归档条目。重复名字以后声明覆盖前声明，声明次数仍累计。
func (t *LinkTopology) Add(e Entry) error {
	name, err := validateEntryName(e.Name)
	if err != nil {
		return err
	}
	if e.Kind < Dir || e.Kind > Hardlink {
		return ErrInvalidEntry
	}
	if (e.Kind == Symlink || e.Kind == Hardlink) && e.Target == "" {
		return ErrInvalidEntry
	}
	e.Name = name

	t.mu.Lock()
	defer t.mu.Unlock()
	if t.latest == nil {
		t.latest = make(map[string]Entry)
	}
	t.decls = append(t.decls, e)
	if _, exists := t.latest[name]; !exists {
		t.order = append(t.order, name)
	}
	t.latest[name] = e
	return nil
}

// Root 返回清洗后的解压根。
func (t *LinkTopology) Root() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return filepath.Clean(t.root)
}

// Count 返回声明条数，同名重复声明也逐条计数。
func (t *LinkTopology) Count() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.decls)
}

// Entries 按登记顺序返回去重后的条目名。
func (t *LinkTopology) Entries() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	names := make([]string, len(t.order))
	copy(names, t.order)
	return names
}

// Stats 返回按类型累计的声明次数。
func (t *LinkTopology) Stats() TopologyStats {
	t.mu.Lock()
	defer t.mu.Unlock()
	var stats TopologyStats
	for _, entry := range t.decls {
		stats.Entries++
		switch entry.Kind {
		case Dir:
			stats.Dirs++
		case File:
			stats.Files++
		case Symlink:
			stats.Symlinks++
		case Hardlink:
			stats.Hardlinks++
		}
	}
	return stats
}

// Snapshot 导出固定版本 1 的快照，保存解压根与完整声明顺序。
func (t *LinkTopology) Snapshot() (TopologyState, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	entries := make([]Entry, len(t.decls))
	copy(entries, t.decls)
	return TopologyState{Version: topologyVersion, Root: t.root, Entries: entries}, nil
}

// Restore 从快照恢复声明序列；只接受版本 1，否则返回 ErrStateMismatch。
func (t *LinkTopology) Restore(state TopologyState) error {
	if state.Version != topologyVersion {
		return ErrStateMismatch
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.root = state.Root
	t.decls = make([]Entry, len(state.Entries))
	copy(t.decls, state.Entries)
	t.order = t.order[:0]
	t.latest = make(map[string]Entry, len(t.decls))
	for _, entry := range t.decls {
		if _, exists := t.latest[entry.Name]; !exists {
			t.order = append(t.order, entry.Name)
		}
		t.latest[entry.Name] = entry
	}
	return nil
}

// Resolve 只查一个条目，返回它沿链接拓扑追踪后的最终绝对落点。
func (t *LinkTopology) Resolve(name string) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	view, err := t.viewLocked()
	if err != nil {
		return "", err
	}
	if _, ok := view.latest[name]; !ok {
		return "", ErrUnknownEntry
	}
	landing, _, err := view.follow(name)
	if err != nil {
		return "", err
	}
	return landing, nil
}

// Plan 先收集全部声明，再按条目名升序逐个求解；任一失败都返回空计划。
func (t *LinkTopology) Plan() ([]PlannedEntry, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	view, err := t.viewLocked()
	if err != nil {
		return nil, err
	}
	if err := view.checkShadowing(); err != nil {
		return nil, err
	}
	plan := make([]PlannedEntry, 0, len(view.sorted))
	for _, name := range view.sorted {
		item, err := view.buildPlanned(name)
		if err != nil {
			return nil, err
		}
		plan = append(plan, item)
	}
	return plan, nil
}

// topologyView 是一次求解时刻读到的声明快照；调用方必须持有 LinkTopology.mu。
type topologyView struct {
	root      string
	latest    map[string]Entry
	order     []string
	sorted    []string
	pathIndex map[string]string
	dups      map[string]int
}

func (t *LinkTopology) viewLocked() (*topologyView, error) {
	if !filepath.IsAbs(t.root) {
		return nil, ErrInvalidRoot
	}
	root := filepath.Clean(t.root)
	view := &topologyView{
		root:      root,
		latest:    make(map[string]Entry, len(t.latest)),
		order:     append([]string(nil), t.order...),
		sorted:    append([]string(nil), t.order...),
		pathIndex: make(map[string]string, len(t.latest)),
		dups:      make(map[string]int),
	}
	for name, entry := range t.latest {
		view.latest[name] = entry
	}
	sort.Strings(view.sorted)
	for _, name := range view.sorted {
		// 按升序写入，路径碰撞时由字典序最大的名字兜底，结果确定。
		view.pathIndex[entryAbsPath(root, name)] = name
	}
	for _, entry := range t.decls {
		view.dups[entry.Name]++
	}
	return view, nil
}

// validateEntryName 校验条目名：去空白后非空、相对、不含任何上跳段。
func validateEntryName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", ErrInvalidName
	}
	if filepath.IsAbs(name) {
		return "", ErrInvalidName
	}
	for _, segment := range strings.Split(name, "/") {
		if segment == ".." {
			return "", ErrInvalidName
		}
	}
	if filepath.Clean(name) == "." {
		return "", ErrInvalidName
	}
	return name, nil
}

func entryAbsPath(root, name string) string {
	return filepath.Clean(filepath.Join(root, name))
}

// withinRoot 判断 cleaned 后的绝对路径是否仍在解压根内。
func withinRoot(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return !filepath.IsAbs(rel)
}

func newLinkError(code error, entry string, chain []string) *LinkError {
	return &LinkError{Code: code, Entry: entry, Chain: chain}
}

func extendChain(trail []string, extra ...string) []string {
	chain := make([]string, 0, len(trail)+len(extra))
	chain = append(chain, trail...)
	chain = append(chain, extra...)
	return chain
}

// follow 从 start 条目出发沿链接引用追踪，返回最终绝对落点与经过的条目名链路。
// 符号链接按其自身所在目录做词法解析，解析到已声明链接条目时继续追踪；
// 硬链接按目标名字引用，最终必须落到普通文件。
func (v *topologyView) follow(start string) (string, []string, error) {
	visited := make(map[string]int)
	trail := make([]string, 0, 4)
	current := start
	for {
		entry, ok := v.latest[current]
		if !ok {
			chain := extendChain(trail, current)
			return "", chain, newLinkError(ErrUnknownEntry, start, chain)
		}
		if index, seen := visited[current]; seen {
			ring := extendChain(trail[index:], current)
			return "", ring, newLinkError(ErrLinkCycle, start, ring)
		}
		visited[current] = len(trail)
		trail = append(trail, current)

		switch entry.Kind {
		case Dir, File:
			return entryAbsPath(v.root, current), trail, nil

		case Hardlink:
			target := entry.Target
			targetEntry, exists := v.latest[target]
			if !exists {
				chain := extendChain(trail, target)
				return "", chain, newLinkError(ErrHardlinkDangling, start, chain)
			}
			if targetEntry.Kind == Dir || targetEntry.Kind == Symlink {
				chain := extendChain(trail, target)
				return "", chain, newLinkError(ErrHardlinkTarget, start, chain)
			}
			// 目标仍是硬链接时沿引用继续，直到普通文件。
			current = target

		case Symlink:
			// 绝对目标不锚定解压根，一律视为根外逃逸。
			if filepath.IsAbs(entry.Target) {
				escapeTarget := filepath.Clean(entry.Target)
				chain := extendChain(trail, escapeTarget)
				return "", chain, newLinkError(ErrEscape, start, chain)
			}
			linkDir := filepath.Dir(entryAbsPath(v.root, current))
			resolved := filepath.Clean(filepath.Join(linkDir, entry.Target))
			if !withinRoot(v.root, resolved) {
				chain := extendChain(trail, resolved)
				return "", chain, newLinkError(ErrEscape, start, chain)
			}
			if next, matched := v.pathIndex[resolved]; matched {
				current = next
				continue
			}
			// 根内但无对应声明的词法落点，即为该符号链接的最终落点。
			return resolved, trail, nil

		default:
			chain := extendChain(trail, current)
			return "", chain, newLinkError(ErrInvalidEntry, start, chain)
		}
	}
}

func (v *topologyView) buildPlanned(name string) (PlannedEntry, error) {
	entry := v.latest[name]
	landing, _, err := v.follow(name)
	if err != nil {
		return PlannedEntry{}, err
	}
	item := PlannedEntry{
		Name: name,
		Kind: entry.Kind,
		Path: entryAbsPath(v.root, name),
	}
	if entry.Kind == Symlink || entry.Kind == Hardlink {
		item.Target = landing
	}
	return item, nil
}

// checkShadowing 检查被后声明覆盖的同名条目是否仍被有效链接按名字引用。
func (v *topologyView) checkShadowing() error {
	duplicated := make([]string, 0, len(v.dups))
	for name, count := range v.dups {
		if count > 1 {
			duplicated = append(duplicated, name)
		}
	}
	sort.Strings(duplicated)
	for _, shadowed := range duplicated {
		wantPath := entryAbsPath(v.root, shadowed)
		for _, referrerName := range v.sorted {
			if referrerName == shadowed {
				continue
			}
			referrer := v.latest[referrerName]
			switch referrer.Kind {
			case Hardlink:
				if referrer.Target == shadowed {
					return newLinkError(ErrNameShadowed, shadowed, []string{shadowed, referrerName})
				}
			case Symlink:
				if v.symlinkPointsAt(referrer, referrerName, wantPath) {
					return newLinkError(ErrNameShadowed, shadowed, []string{shadowed, referrerName})
				}
			}
		}
	}
	return nil
}

// symlinkPointsAt 判断符号链接的词法解析结果是否正好落在目标条目路径上。
func (v *topologyView) symlinkPointsAt(entry Entry, referrerName, wantPath string) bool {
	if filepath.IsAbs(entry.Target) {
		return filepath.Clean(entry.Target) == wantPath
	}
	linkDir := filepath.Dir(entryAbsPath(v.root, referrerName))
	resolved := filepath.Clean(filepath.Join(linkDir, entry.Target))
	return resolved == wantPath
}
