package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示配额参数、用户组或文件路径不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrBlockHardLimit 表示新块用量会越过硬限。
	ErrBlockHardLimit = errors.New("block hard limit")
	// ErrInodeHardLimit 表示新建条目会越过 inode 硬限。
	ErrInodeHardLimit = errors.New("inode hard limit")
	// ErrBlockGraceExpired 表示块维度软限宽限期已过。
	ErrBlockGraceExpired = errors.New("block grace expired")
	// ErrInodeGraceExpired 表示 inode 维度软限宽限期已过。
	ErrInodeGraceExpired = errors.New("inode grace expired")
	// ErrNoSuchFile 表示账本里没有这条文件记录。
	ErrNoSuchFile = errors.New("no such file")
)

// QuotaSpec 一维配额的上软下限与宽限期，0 表示不限制。
type QuotaSpec struct {
	BlockSoft int64
	BlockHard int64
	InodeSoft int64
	InodeHard int64
	Grace     int64
}

// Usage 是一对用户与组的当前用量。
type Usage struct {
	Blocks int64
	Files  int64
}

// FileRecord 是账本里一条文件记录。
type FileRecord struct {
	User   string
	Group  string
	Path   string
	Blocks int64
}

// GraceState 是一对用户与组在某个判定维度上的宽限期进度。
type GraceState struct {
	User        string
	Group       string
	Scope       string
	BlockStart  int64
	BlockActive bool
	InodeStart  int64
	InodeActive bool
}

// QuotaStats 汇总配额配置与账本计数。
type QuotaStats struct {
	Users    int
	Groups   int
	Files    int
	Blocks   int64
	Rejected int
}

// QuotaSnapshot 是配额配置、文件账本与宽限期进度的可持久化快照。
type QuotaSnapshot struct {
	Version      int
	DefaultGrace int64
	Users        map[string]QuotaSpec
	Groups       map[string]QuotaSpec
	Files        []FileRecord
	Graces       []GraceState
}

const snapshotVersion = 1

const (
	scopeUser  = "user"
	scopeGroup = "group"
)

type lineKind int

const (
	blockLine lineKind = iota
	inodeLine
)

// pairKey 是记账与隔离的最小单元：用户与组的组合。
type pairKey struct {
	user  string
	group string
}

// QuotaLedger 按用户与组双维度记账块用量与 inode 数，并在写入前判定配额。
// 所有判定与记账都在 mu 同一把锁内完成，被拒绝的写入不会留下记录或宽限期变更。
type QuotaLedger struct {
	mu           sync.Mutex
	defaultGrace int64

	users  map[string]QuotaSpec
	groups map[string]QuotaSpec

	// files 以 (用户,组) 为键，值是 path -> 文件记录。
	files map[pairKey]map[string]*FileRecord
	// usage 记录每个 (用户,组) 组合当前的块数与文件数。
	usage map[pairKey]Usage
	// graces 以 (用户,组) -> 判定维度(user/group) -> 宽限期进度。
	graces map[pairKey]map[string]*GraceState

	rejected int
}

// NewQuotaLedger 创建空账本，grace 是未在配额里单独指定时的默认宽限期。
func NewQuotaLedger(grace int64) *QuotaLedger {
	return &QuotaLedger{
		defaultGrace: grace,
		users:        make(map[string]QuotaSpec),
		groups:       make(map[string]QuotaSpec),
		files:        make(map[pairKey]map[string]*FileRecord),
		usage:        make(map[pairKey]Usage),
		graces:       make(map[pairKey]map[string]*GraceState),
	}
}

// initLocked 惰性初始化零值 QuotaLedger，调用方必须持有 l.mu。
func (l *QuotaLedger) initLocked() {
	if l.users == nil {
		l.users = make(map[string]QuotaSpec)
	}
	if l.groups == nil {
		l.groups = make(map[string]QuotaSpec)
	}
	if l.files == nil {
		l.files = make(map[pairKey]map[string]*FileRecord)
	}
	if l.usage == nil {
		l.usage = make(map[pairKey]Usage)
	}
	if l.graces == nil {
		l.graces = make(map[pairKey]map[string]*GraceState)
	}
}

// validQuotaSpec 校验配额：各项不得为负；硬限为 0 表示该线不限，
// 仅在硬限已配置(>0)时要求软限不得高于硬限。
func validQuotaSpec(spec QuotaSpec) bool {
	if spec.BlockSoft < 0 || spec.BlockHard < 0 ||
		spec.InodeSoft < 0 || spec.InodeHard < 0 || spec.Grace < 0 {
		return false
	}
	if spec.BlockHard > 0 && spec.BlockSoft > spec.BlockHard {
		return false
	}
	if spec.InodeHard > 0 && spec.InodeSoft > spec.InodeHard {
		return false
	}
	return true
}

func (l *QuotaLedger) effectiveGrace(spec QuotaSpec) int64 {
	if spec.Grace != 0 {
		return spec.Grace
	}
	return l.defaultGrace
}

// SetUserQuota 设置或覆盖一个用户的配额。非法输入返回 ErrInvalidInput
// 且不会落库，已有配置在覆盖失败时保持不变。
func (l *QuotaLedger) SetUserQuota(user string, spec QuotaSpec) error {
	if user == "" || !validQuotaSpec(spec) {
		return ErrInvalidInput
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.initLocked()
	l.users[user] = spec
	return nil
}

// SetGroupQuota 设置或覆盖一个组的配额。非法输入返回 ErrInvalidInput
// 且不会落库，已有配置在覆盖失败时保持不变。
func (l *QuotaLedger) SetGroupQuota(group string, spec QuotaSpec) error {
	if group == "" || !validQuotaSpec(spec) {
		return ErrInvalidInput
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.initLocked()
	l.groups[group] = spec
	return nil
}

// UserQuota 返回用户配额。
func (l *QuotaLedger) UserQuota(user string) (QuotaSpec, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	spec, ok := l.users[user]
	return spec, ok
}

// GroupQuota 返回组配额。
func (l *QuotaLedger) GroupQuota(group string) (QuotaSpec, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	spec, ok := l.groups[group]
	return spec, ok
}

func graceLineActive(state *GraceState, line lineKind) bool {
	if line == blockLine {
		return state.BlockActive
	}
	return state.InodeActive
}

func graceLineStart(state *GraceState, line lineKind) int64 {
	if line == blockLine {
		return state.BlockStart
	}
	return state.InodeStart
}

func setGraceLine(state *GraceState, line lineKind, active bool, start int64) {
	if line == blockLine {
		state.BlockActive = active
		state.BlockStart = start
	} else {
		state.InodeActive = active
		state.InodeStart = start
	}
}

// graceRowLocked 返回某个 (用户,组) 组合在指定判定维度上的宽限期行，不存在返回 nil。
func (l *QuotaLedger) graceRowLocked(key pairKey, scope string) *GraceState {
	scopes, ok := l.graces[key]
	if !ok {
		return nil
	}
	return scopes[scope]
}

// ensureGraceRowLocked 取得或创建宽限期行，调用方必须持有 l.mu。
func (l *QuotaLedger) ensureGraceRowLocked(key pairKey, scope string) *GraceState {
	scopes := l.graces[key]
	if scopes == nil {
		scopes = make(map[string]*GraceState)
		l.graces[key] = scopes
	}
	state := scopes[scope]
	if state == nil {
		state = &GraceState{User: key.user, Group: key.group, Scope: scope}
		scopes[scope] = state
	}
	return state
}

// pruneGraceRowLocked 在某条线的进度清空后，移除两条线都不再活跃的宽限期行。
func (l *QuotaLedger) pruneGraceRowLocked(key pairKey, scope string, state *GraceState) {
	if state.BlockActive || state.InodeActive {
		return
	}
	scopes := l.graces[key]
	if scopes == nil {
		return
	}
	delete(scopes, scope)
	if len(scopes) == 0 {
		delete(l.graces, key)
	}
}

// adjudicateLine 判定单一维度(用户或组)上的一条线(块或 inode)。
// 硬限越界直接返回对应错误；软限首次越过时登记一个提交动作把 now 记为起点，
// 持续超额期间保留既有起点，超过宽限期返回过期错误。判定阶段不修改共享状态，
// 所有宽限期变更通过 pending 在整次写入全部通过后统一提交，保证拒绝即无副作用。
func (l *QuotaLedger) adjudicateLine(
	key pairKey,
	scope string,
	spec QuotaSpec,
	line lineKind,
	projected int64,
	now int64,
	pending *[]func(),
) error {
	var soft, hard int64
	var hardErr, graceErr error
	if line == blockLine {
		soft, hard = spec.BlockSoft, spec.BlockHard
		hardErr, graceErr = ErrBlockHardLimit, ErrBlockGraceExpired
	} else {
		soft, hard = spec.InodeSoft, spec.InodeHard
		hardErr, graceErr = ErrInodeHardLimit, ErrInodeGraceExpired
	}

	if hard > 0 && projected > hard {
		return hardErr
	}

	if soft <= 0 || projected <= soft {
		// 未越过软限：若该线残留宽限期进度则安排清除（用量回落到软限以下）。
		state := l.graceRowLocked(key, scope)
		if state != nil && graceLineActive(state, line) {
			*pending = append(*pending, func() {
				row := l.ensureGraceRowLocked(key, scope)
				setGraceLine(row, line, false, 0)
				l.pruneGraceRowLocked(key, scope, row)
			})
		}
		return nil
	}

	grace := l.effectiveGrace(spec)
	state := l.graceRowLocked(key, scope)
	if state == nil || !graceLineActive(state, line) {
		// 软限首次被越过：把当前 now 记为宽限期起点并放行。
		start := now
		*pending = append(*pending, func() {
			row := l.ensureGraceRowLocked(key, scope)
			row.User = key.user
			row.Group = key.group
			row.Scope = scope
			setGraceLine(row, line, true, start)
		})
		return nil
	}

	// 持续超额：起点不重置；严格超过宽限期窗口才判过期（窗口边界仍放行）。
	if now-graceLineStart(state, line) > grace {
		return graceErr
	}
	return nil
}

// Write 在 now 时刻尝试写入 blocks 个块，必要时新建文件条目。
// 记账单元是 (user, group) 组合：新路径同时增加块数与 inode(文件)数，
// 已存在路径只增加块数。块线先判用户维度再判组维度；inode 线仅对新建路径判定。
func (l *QuotaLedger) Write(user, group, path string, blocks int64, now int64) error {
	if user == "" || group == "" || path == "" || blocks <= 0 {
		return ErrInvalidInput
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.initLocked()

	key := pairKey{user: user, group: group}
	records := l.files[key]
	record, exists := records[path]
	isNew := !exists

	current := l.usage[key]
	projectedBlocks := current.Blocks + blocks
	projectedFiles := current.Files
	if isNew {
		projectedFiles++
	}

	var pending []func()
	reject := func(err error) error {
		l.rejected++
		return err
	}

	// 块维度：先所属用户配额，再所属组配额；各自独立判定，互不兜底。
	if spec, ok := l.users[user]; ok {
		if err := l.adjudicateLine(key, scopeUser, spec, blockLine, projectedBlocks, now, &pending); err != nil {
			return reject(err)
		}
	}
	if spec, ok := l.groups[group]; ok {
		if err := l.adjudicateLine(key, scopeGroup, spec, blockLine, projectedBlocks, now, &pending); err != nil {
			return reject(err)
		}
	}

	// inode 维度只约束新建条目：追加已有路径不计数、不判定。
	if isNew {
		if spec, ok := l.users[user]; ok {
			if err := l.adjudicateLine(key, scopeUser, spec, inodeLine, projectedFiles, now, &pending); err != nil {
				return reject(err)
			}
		}
		if spec, ok := l.groups[group]; ok {
			if err := l.adjudicateLine(key, scopeGroup, spec, inodeLine, projectedFiles, now, &pending); err != nil {
				return reject(err)
			}
		}
	}

	// 全部准入通过：统一提交宽限期变更与账本记账。
	for _, apply := range pending {
		apply()
	}

	if records == nil {
		records = make(map[string]*FileRecord)
		l.files[key] = records
	}
	if isNew {
		records[path] = &FileRecord{User: user, Group: group, Path: path, Blocks: blocks}
		current.Files++
	} else {
		record.Blocks += blocks
	}
	current.Blocks += blocks
	l.usage[key] = current

	return nil
}

// reconcileGraceAfterRemoval 在删除释放用量后，按各维度自己的软限清理
// 已回落到软限以下的宽限期进度。
func (l *QuotaLedger) reconcileGraceAfterRemoval(key pairKey, usage Usage) {
	if spec, ok := l.users[key.user]; ok {
		if state := l.graceRowLocked(key, scopeUser); state != nil {
			if state.BlockActive && (spec.BlockSoft <= 0 || usage.Blocks <= spec.BlockSoft) {
				setGraceLine(state, blockLine, false, 0)
			}
			if state.InodeActive && (spec.InodeSoft <= 0 || usage.Files <= spec.InodeSoft) {
				setGraceLine(state, inodeLine, false, 0)
			}
			l.pruneGraceRowLocked(key, scopeUser, state)
		}
	}
	if spec, ok := l.groups[key.group]; ok {
		if state := l.graceRowLocked(key, scopeGroup); state != nil {
			if state.BlockActive && (spec.BlockSoft <= 0 || usage.Blocks <= spec.BlockSoft) {
				setGraceLine(state, blockLine, false, 0)
			}
			if state.InodeActive && (spec.InodeSoft <= 0 || usage.Files <= spec.InodeSoft) {
				setGraceLine(state, inodeLine, false, 0)
			}
			l.pruneGraceRowLocked(key, scopeGroup, state)
		}
	}
}

// Remove 删除一条文件记录并释放它的块与 inode 占用；路径不存在返回 ErrNoSuchFile。
func (l *QuotaLedger) Remove(user, group, path string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.initLocked()

	key := pairKey{user: user, group: group}
	records := l.files[key]
	record := records[path]
	if record == nil {
		return ErrNoSuchFile
	}

	delete(records, path)
	if len(records) == 0 {
		delete(l.files, key)
	}

	usage := l.usage[key]
	usage.Blocks -= record.Blocks
	usage.Files--
	l.usage[key] = usage

	l.reconcileGraceAfterRemoval(key, usage)
	return nil
}

// Usage 返回一对用户与组的当前块数与文件数。
func (l *QuotaLedger) Usage(user, group string) Usage {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.usage[pairKey{user: user, group: group}]
}

// FileSize 返回一条文件记录的块数。
func (l *QuotaLedger) FileSize(user, group, path string) (int64, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	record := l.files[pairKey{user: user, group: group}][path]
	if record == nil {
		return 0, false
	}
	return record.Blocks, true
}

// Files 返回一对用户与组下的文件路径，按字典序排列。
func (l *QuotaLedger) Files(user, group string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	records := l.files[pairKey{user: user, group: group}]
	paths := make([]string, 0, len(records))
	for path := range records {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

// Stats 返回配额配置与账本计数：用户数、组数、文件数、总块数与被拒绝次数。
func (l *QuotaLedger) Stats() QuotaStats {
	l.mu.Lock()
	defer l.mu.Unlock()

	stats := QuotaStats{
		Users:    len(l.users),
		Groups:   len(l.groups),
		Rejected: l.rejected,
	}
	for _, records := range l.files {
		stats.Files += len(records)
		for _, record := range records {
			stats.Blocks += record.Blocks
		}
	}
	return stats
}

// Snapshot 导出配额配置、全部文件记录与宽限期进度，版本固定为 1。
// 返回的是深拷贝，调用方修改快照不会影响账本。
func (l *QuotaLedger) Snapshot() QuotaSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.initLocked()

	users := make(map[string]QuotaSpec, len(l.users))
	for user, spec := range l.users {
		users[user] = spec
	}
	groups := make(map[string]QuotaSpec, len(l.groups))
	for group, spec := range l.groups {
		groups[group] = spec
	}

	files := make([]FileRecord, 0)
	for _, records := range l.files {
		for _, record := range records {
			files = append(files, FileRecord{
				User:   record.User,
				Group:  record.Group,
				Path:   record.Path,
				Blocks: record.Blocks,
			})
		}
	}
	sort.Slice(files, func(i, j int) bool {
		a, b := files[i], files[j]
		if a.User != b.User {
			return a.User < b.User
		}
		if a.Group != b.Group {
			return a.Group < b.Group
		}
		return a.Path < b.Path
	})

	graces := make([]GraceState, 0)
	for _, scopes := range l.graces {
		for _, state := range scopes {
			graces = append(graces, GraceState{
				User:        state.User,
				Group:       state.Group,
				Scope:       state.Scope,
				BlockStart:  state.BlockStart,
				BlockActive: state.BlockActive,
				InodeStart:  state.InodeStart,
				InodeActive: state.InodeActive,
			})
		}
	}
	sort.Slice(graces, func(i, j int) bool {
		a, b := graces[i], graces[j]
		if a.User != b.User {
			return a.User < b.User
		}
		if a.Group != b.Group {
			return a.Group < b.Group
		}
		return a.Scope < b.Scope
	})

	return QuotaSnapshot{
		Version:      snapshotVersion,
		DefaultGrace: l.defaultGrace,
		Users:        users,
		Groups:       groups,
		Files:        files,
		Graces:       graces,
	}
}

// Restore 只接受版本 1 快照；字段缺失、配额非法或文件块数非正返回 ErrInvalidInput。
// 全部校验与新状态构造完成后才整体替换，恢复失败不会破坏当前账本。
func (l *QuotaLedger) Restore(snap QuotaSnapshot) error {
	if snap.Version != snapshotVersion || snap.DefaultGrace < 0 {
		return ErrInvalidInput
	}

	users := make(map[string]QuotaSpec, len(snap.Users))
	for user, spec := range snap.Users {
		if user == "" || !validQuotaSpec(spec) {
			return ErrInvalidInput
		}
		users[user] = spec
	}
	groups := make(map[string]QuotaSpec, len(snap.Groups))
	for group, spec := range snap.Groups {
		if group == "" || !validQuotaSpec(spec) {
			return ErrInvalidInput
		}
		groups[group] = spec
	}

	files := make(map[pairKey]map[string]*FileRecord)
	usage := make(map[pairKey]Usage)
	seenFiles := make(map[pairKey]map[string]struct{})
	for _, record := range snap.Files {
		if record.User == "" || record.Group == "" || record.Path == "" || record.Blocks <= 0 {
			return ErrInvalidInput
		}
		key := pairKey{user: record.User, group: record.Group}
		if seenFiles[key] == nil {
			seenFiles[key] = make(map[string]struct{})
		}
		if _, duplicated := seenFiles[key][record.Path]; duplicated {
			return ErrInvalidInput
		}
		seenFiles[key][record.Path] = struct{}{}

		if files[key] == nil {
			files[key] = make(map[string]*FileRecord)
		}
		rec := record
		files[key][record.Path] = &rec

		current := usage[key]
		current.Blocks += record.Blocks
		current.Files++
		usage[key] = current
	}

	graces := make(map[pairKey]map[string]*GraceState)
	for _, state := range snap.Graces {
		if state.User == "" || state.Group == "" || state.Scope == "" {
			return ErrInvalidInput
		}
		key := pairKey{user: state.User, group: state.Group}
		scopes := graces[key]
		if scopes == nil {
			scopes = make(map[string]*GraceState)
			graces[key] = scopes
		}
		if _, duplicated := scopes[state.Scope]; duplicated {
			return ErrInvalidInput
		}
		copied := state
		scopes[state.Scope] = &copied
	}

	l.mu.Lock()
	l.defaultGrace = snap.DefaultGrace
	l.users = users
	l.groups = groups
	l.files = files
	l.usage = usage
	l.graces = graces
	l.rejected = 0
	l.mu.Unlock()
	return nil
}
