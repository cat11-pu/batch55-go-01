package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

var (
	// ErrInvalidInput 表示模式、路径或快照参数不符合约定。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownField 表示请求体里出现了当前模式没有登记的字段。
	ErrUnknownField = errors.New("unknown field")
	// ErrFieldReadOnly 表示更新模式下写到了只读字段。
	ErrFieldReadOnly = errors.New("field read only")
	// ErrAggregate 表示未知字段与只读字段同时出现。
	ErrAggregate = errors.New("aggregate reject")
)

// Mode 区分创建与更新两种字段映射。
type Mode int

const (
	// Create 是创建模式的字段白名单。
	Create Mode = iota
	// Update 是更新模式的字段白名单。
	Update
)

// Policy 是两套字段路径白名单与只读清单。
type Policy struct {
	Create   []string
	Update   []string
	ReadOnly []string
}

// GrantEntry 是一条登记过的字段路径。
type GrantEntry struct {
	Path     string
	ReadOnly bool
}

// Reject 汇总一次校验的两类问题。
type Reject struct {
	Unknown  []string
	ReadOnly []string
}

// GrantState 是字段登记表与计数的可持久化快照。
type GrantState struct {
	Version  int
	Create   []GrantEntry
	Update   []GrantEntry
	Checks   int
	Rejected int
}

// GrantStats 汇总两套白名单的条数与校验计数。
type GrantStats struct {
	CreatePaths int
	UpdatePaths int
	Checks      int
	Rejected    int
}

// grantTable 是不可变的登记表。写入方先复制再整体替换，读取方只读取
// 自己一次性取得的指针，因此一次校验不会看到半份清单。
type grantTable struct {
	create map[string]GrantEntry
	update map[string]GrantEntry
}

// FieldGrant 把请求体字段映射到实体时按模式校验字段路径。
type FieldGrant struct {
	mu       sync.Mutex
	table    atomic.Pointer[grantTable]
	checks   atomic.Int64
	rejected atomic.Int64
}

// NewGrant 按策略载入两套字段路径白名单。
func NewGrant(policy Policy) *FieldGrant {
	readOnly := make(map[string]struct{}, len(policy.ReadOnly))
	for _, path := range policy.ReadOnly {
		readOnly[path] = struct{}{}
	}

	create := make(map[string]GrantEntry, len(policy.Create))
	for _, path := range policy.Create {
		create[path] = GrantEntry{Path: path}
	}

	update := make(map[string]GrantEntry, len(policy.Update))
	for _, path := range policy.Update {
		_, ro := readOnly[path]
		update[path] = GrantEntry{Path: path, ReadOnly: ro}
	}

	g := &FieldGrant{}
	g.table.Store(&grantTable{create: create, update: update})
	return g
}

// Check 按模式校验一组字段路径并聚合两类问题。
func (g *FieldGrant) Check(mode Mode, fields []string) (Reject, error) {
	entries, ok := g.tableFor(mode)
	if !ok {
		return Reject{}, ErrInvalidInput
	}

	g.checks.Add(1)

	var reject Reject
	seenUnknown := make(map[string]struct{})
	seenReadOnly := make(map[string]struct{})

	for _, field := range fields {
		entry, found := lookupPath(entries, field)
		if !found {
			if _, seen := seenUnknown[field]; !seen {
				seenUnknown[field] = struct{}{}
				reject.Unknown = append(reject.Unknown, field)
			}
			continue
		}
		if mode == Update && entry.ReadOnly {
			if _, seen := seenReadOnly[field]; !seen {
				seenReadOnly[field] = struct{}{}
				reject.ReadOnly = append(reject.ReadOnly, field)
			}
		}
	}

	switch {
	case len(reject.Unknown) > 0 && len(reject.ReadOnly) > 0:
		g.rejected.Add(1)
		return reject, ErrAggregate
	case len(reject.Unknown) > 0:
		g.rejected.Add(1)
		return reject, ErrUnknownField
	case len(reject.ReadOnly) > 0:
		g.rejected.Add(1)
		return reject, ErrFieldReadOnly
	default:
		return reject, nil
	}
}

// Assignable 判断某个路径在指定模式下是否有登记。
func (g *FieldGrant) Assignable(mode Mode, path string) bool {
	entries, ok := g.tableFor(mode)
	if !ok {
		return false
	}
	_, found := lookupPath(entries, path)
	return found
}

// ReadOnly 判断某个路径是否被登记为只读。
func (g *FieldGrant) ReadOnly(path string) bool {
	entries, ok := g.tableFor(Update)
	if !ok {
		return false
	}
	entry, found := lookupPath(entries, path)
	return found && entry.ReadOnly
}

// Unknown 返回两种模式都没有登记的字段。
func (g *FieldGrant) Unknown(fields []string) []string {
	table := g.table.Load()
	if table == nil {
		table = &grantTable{}
	}

	var unknown []string
	seen := make(map[string]struct{})
	for _, field := range fields {
		if _, seenField := seen[field]; seenField {
			continue
		}
		seen[field] = struct{}{}

		if _, found := lookupPath(table.create, field); found {
			continue
		}
		if _, found := lookupPath(table.update, field); found {
			continue
		}
		unknown = append(unknown, field)
	}
	return unknown
}

// Register 在指定模式下登记一条字段路径。
func (g *FieldGrant) Register(mode Mode, path string, readOnly bool) error {
	if !validMode(mode) || !validPath(path) {
		return ErrInvalidInput
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	current := g.table.Load()
	var create, update map[string]GrantEntry
	if current != nil {
		create, update = current.create, current.update
	}

	if mode == Create {
		create = cloneEntries(create)
		create[path] = GrantEntry{Path: path, ReadOnly: readOnly}
	} else {
		update = cloneEntries(update)
		update[path] = GrantEntry{Path: path, ReadOnly: readOnly}
	}

	g.table.Store(&grantTable{create: create, update: update})
	return nil
}

// Paths 返回指定模式下排序后的登记路径。
func (g *FieldGrant) Paths(mode Mode) []string {
	entries, ok := g.tableFor(mode)
	if !ok {
		return nil
	}

	paths := make([]string, 0, len(entries))
	for path := range entries {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

// Snapshot 导出登记表与计数。
func (g *FieldGrant) Snapshot() (GrantState, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	table := g.table.Load()
	if table == nil {
		table = &grantTable{}
	}

	return GrantState{
		Version:  1,
		Create:   sortedEntries(table.create),
		Update:   sortedEntries(table.update),
		Checks:   int(g.checks.Load()),
		Rejected: int(g.rejected.Load()),
	}, nil
}

// Restore 从快照恢复登记表与计数。
func (g *FieldGrant) Restore(state GrantState) error {
	if state.Version != 1 {
		return ErrInvalidInput
	}

	create := make(map[string]GrantEntry, len(state.Create))
	for _, entry := range state.Create {
		create[entry.Path] = entry
	}
	update := make(map[string]GrantEntry, len(state.Update))
	for _, entry := range state.Update {
		update[entry.Path] = entry
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	// 先写计数、最后发布新表：恢复返回前的查询仍然读取旧表。
	g.checks.Store(int64(state.Checks))
	g.rejected.Store(int64(state.Rejected))
	g.table.Store(&grantTable{create: create, update: update})
	return nil
}

// Stats 返回两套白名单条数与校验计数。
func (g *FieldGrant) Stats() GrantStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	table := g.table.Load()
	if table == nil {
		table = &grantTable{}
	}

	return GrantStats{
		CreatePaths: len(table.create),
		UpdatePaths: len(table.update),
		Checks:      int(g.checks.Load()),
		Rejected:    int(g.rejected.Load()),
	}
}

func (g *FieldGrant) tableFor(mode Mode) (map[string]GrantEntry, bool) {
	table := g.table.Load()
	switch mode {
	case Create:
		if table == nil {
			return nil, true
		}
		return table.create, true
	case Update:
		if table == nil {
			return nil, true
		}
		return table.update, true
	default:
		return nil, false
	}
}

func validMode(mode Mode) bool {
	return mode == Create || mode == Update
}

func validPath(path string) bool {
	if path == "" || strings.ContainsAny(path, "*[]") {
		return false
	}
	for _, segment := range strings.Split(path, ".") {
		if segment == "" {
			return false
		}
	}
	return true
}

func cloneEntries(source map[string]GrantEntry) map[string]GrantEntry {
	cloned := make(map[string]GrantEntry, len(source)+1)
	for path, entry := range source {
		cloned[path] = entry
	}
	return cloned
}

func sortedEntries(entries map[string]GrantEntry) []GrantEntry {
	result := make([]GrantEntry, 0, len(entries))
	for _, entry := range entries {
		result = append(result, entry)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Path < result[j].Path
	})
	return result
}

// lookupPath 先做完整路径的逐段精确命中；未命中时只允许登记路径
// 作为一个完整的段前缀，且其后的第一段是纯数字下标。
func lookupPath(entries map[string]GrantEntry, path string) (GrantEntry, bool) {
	if entry, found := entries[path]; found {
		return entry, true
	}
	if path == "" || len(entries) == 0 {
		return GrantEntry{}, false
	}

	input := strings.Split(path, ".")
	var best GrantEntry
	bestSegments := -1

	for registered, entry := range entries {
		if registered == "" {
			continue
		}
		registeredSegments := strings.Split(registered, ".")
		if len(registeredSegments) >= len(input) {
			continue
		}

		matches := true
		for i := range registeredSegments {
			if registeredSegments[i] != input[i] {
				matches = false
				break
			}
		}
		if !matches || !isIndexSegment(input[len(registeredSegments)]) {
			continue
		}

		if len(registeredSegments) > bestSegments {
			best = entry
			bestSegments = len(registeredSegments)
		}
	}

	if bestSegments < 0 {
		return GrantEntry{}, false
	}
	return best, true
}

func isIndexSegment(segment string) bool {
	if segment == "" {
		return false
	}
	for i := 0; i < len(segment); i++ {
		if segment[i] < '0' || segment[i] > '9' {
			return false
		}
	}
	return true
}
