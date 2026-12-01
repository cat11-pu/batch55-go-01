package task

import (
	"errors"
	"strings"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示策略行或会话信息缺参、越界。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownMethod 表示实例推导方法不在 user、level、context 之内。
	ErrUnknownMethod = errors.New("unknown method")
	// ErrDuplicateSession 表示同一个会话标识已经开始过。
	ErrDuplicateSession = errors.New("session exists")
	// ErrUnknownSession 表示会话标识没有开始过或已经结束。
	ErrUnknownSession = errors.New("unknown session")
	// ErrUnknownMount 表示挂载标识不在该会话的计划里。
	ErrUnknownMount = errors.New("unknown mount")
)

// PolicyRow 是一条登录目录策略。
type PolicyRow struct {
	PolicyDir      string
	InstancePrefix string
	Method         string
	Users          []string
}

// SessionInfo 描述一次登录会话的上下文。
type SessionInfo struct {
	ID      string
	User    string
	Level   string
	Context string
	HomeDir string
}

// MountPlan 是一条待建立的实例挂载。
type MountPlan struct {
	MountID      string
	PolicyDir    string
	InstanceName string
	PrivatePath  string
	TargetPath   string
	Method       string
	Key          string
}

// SkipRecord 记录一条被跳过的策略行及原因码。
type SkipRecord struct {
	PolicyDir string
	Reason    string
}

// SessionPlan 是一次会话推导出的挂载计划。
type SessionPlan struct {
	SessionID string
	Mounts    []MountPlan
	Skips     []SkipRecord
}

// ReclaimReport 是一次会话结束时的回收结果。
type ReclaimReport struct {
	SessionID string
	Reclaimed []MountPlan
	Kept      []string
}

// PolicyStats 汇总策略与挂载计数。
type PolicyStats struct {
	Policies  int
	Sessions  int
	Planned   int
	Skipped   int
	Mounted   int
	Reclaimed int
}

// PolicySnapshot 是策略、会话、计划与登记表的可持久化快照。
type PolicySnapshot struct {
	Version   int
	Rows      []PolicyRow
	Sessions  []SessionInfo
	Plans     []SessionPlan
	Registry  map[string][]string
	Reclaimed int
}

// InstancePolicy 为登录会话推导实例名并管理私有挂载登记。
type InstancePolicy struct {
	mu sync.Mutex

	rows []PolicyRow

	sessions     map[string]SessionInfo
	sessionOrder []string
	plans        map[string]SessionPlan

	registry       map[string][]string
	registered     map[string]map[string]bool
	refs           map[string]int
	reclaimedCount int
}

// NewInstancePolicy 创建一个空的实例策略管理器。
func NewInstancePolicy() *InstancePolicy {
	return &InstancePolicy{}
}

func (p *InstancePolicy) ensureInit() {
	if p.sessions == nil {
		p.sessions = make(map[string]SessionInfo)
	}
	if p.plans == nil {
		p.plans = make(map[string]SessionPlan)
	}
	if p.registry == nil {
		p.registry = make(map[string][]string)
	}
	if p.registered == nil {
		p.registered = make(map[string]map[string]bool)
	}
	if p.refs == nil {
		p.refs = make(map[string]int)
	}
}

// AddPolicy 追加一条策略行。
func (p *InstancePolicy) AddPolicy(row PolicyRow) error {
	if err := validateRow(row); err != nil {
		return err
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureInit()
	p.rows = append(p.rows, cloneRow(row))
	return nil
}

func validateRow(row PolicyRow) error {
	if row.PolicyDir == "" || row.InstancePrefix == "" {
		return ErrInvalidInput
	}
	switch row.Method {
	case "user", "level", "context":
		return nil
	default:
		return ErrUnknownMethod
	}
}

func cloneRow(row PolicyRow) PolicyRow {
	row.Users = append([]string(nil), row.Users...)
	return row
}

func cloneRows(rows []PolicyRow) []PolicyRow {
	if rows == nil {
		return nil
	}
	out := make([]PolicyRow, len(rows))
	for i, row := range rows {
		out[i] = cloneRow(row)
	}
	return out
}

func cloneMount(m MountPlan) MountPlan {
	return m
}

func cloneMounts(mounts []MountPlan) []MountPlan {
	if mounts == nil {
		return nil
	}
	out := make([]MountPlan, len(mounts))
	for i, m := range mounts {
		out[i] = cloneMount(m)
	}
	return out
}

func cloneSkips(skips []SkipRecord) []SkipRecord {
	if skips == nil {
		return nil
	}
	return append([]SkipRecord(nil), skips...)
}

func clonePlan(plan SessionPlan) SessionPlan {
	plan.Mounts = cloneMounts(plan.Mounts)
	plan.Skips = cloneSkips(plan.Skips)
	return plan
}

func cloneSession(sess SessionInfo) SessionInfo {
	return sess
}

// Policies 按加入顺序返回策略行副本。
func (p *InstancePolicy) Policies() []PolicyRow {
	p.mu.Lock()
	defer p.mu.Unlock()
	return cloneRows(p.rows)
}

// BeginSession 为一次登录会话推导挂载计划。
func (p *InstancePolicy) BeginSession(sess SessionInfo) (SessionPlan, error) {
	if sess.ID == "" || sess.User == "" {
		return SessionPlan{}, ErrInvalidInput
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureInit()

	if _, exists := p.sessions[sess.ID]; exists {
		return SessionPlan{}, ErrDuplicateSession
	}

	plan := SessionPlan{SessionID: sess.ID}
	seenDirs := make(map[string]bool)
	for _, row := range p.rows {
		if seenDirs[row.PolicyDir] {
			plan.Skips = append(plan.Skips, SkipRecord{PolicyDir: row.PolicyDir, Reason: "DuplicatePolicy"})
			continue
		}

		mount, reason := deriveMount(row, sess)
		if reason != "" {
			plan.Skips = append(plan.Skips, SkipRecord{PolicyDir: row.PolicyDir, Reason: reason})
			continue
		}

		seenDirs[row.PolicyDir] = true
		plan.Mounts = append(plan.Mounts, mount)
	}

	p.sessions[sess.ID] = cloneSession(sess)
	p.sessionOrder = append(p.sessionOrder, sess.ID)
	p.plans[sess.ID] = clonePlan(plan)
	return clonePlan(plan), nil
}

func deriveMount(row PolicyRow, sess SessionInfo) (MountPlan, string) {
	if !userAllowed(row.Users, sess.User) {
		if isExclusionList(row.Users) {
			return MountPlan{}, "ExclusionListed"
		}
		return MountPlan{}, "NotListed"
	}

	var key, instanceName string
	switch row.Method {
	case "user":
		key = sess.User
		instanceName = "user." + key
	case "level":
		if sess.Level == "" {
			return MountPlan{}, "MissingLevel"
		}
		key = sess.Level
		instanceName = "level." + key
	case "context":
		if sess.Context == "" {
			return MountPlan{}, "MissingContext"
		}
		key = sess.Context
		instanceName = "context." + key
	default:
		return MountPlan{}, "UnknownMethod"
	}

	prefix := row.InstancePrefix
	if strings.HasPrefix(prefix, "~") {
		if sess.HomeDir == "" {
			return MountPlan{}, "MissingHome"
		}
		prefix = sess.HomeDir + strings.TrimPrefix(prefix, "~")
	}
	prefix = strings.ReplaceAll(prefix, "%u", sess.User)
	prefix = strings.TrimRight(prefix, "/")

	privatePath := prefix + "/" + instanceName
	return MountPlan{
		MountID:      row.PolicyDir + "|" + instanceName,
		PolicyDir:    row.PolicyDir,
		InstanceName: instanceName,
		PrivatePath:  privatePath,
		TargetPath:   row.PolicyDir,
		Method:       row.Method,
		Key:          key,
	}, ""
}

func isExclusionList(users []string) bool {
	if len(users) == 0 {
		return false
	}
	return strings.HasPrefix(strings.TrimSpace(users[0]), "~")
}

func userAllowed(users []string, user string) bool {
	if len(users) == 0 {
		return true
	}

	exclude := isExclusionList(users)
	listed := false
	for _, entry := range users {
		name := strings.TrimSpace(entry)
		name = strings.TrimSpace(strings.TrimPrefix(name, "~"))
		if name == user {
			listed = true
			break
		}
	}
	if exclude {
		return !listed
	}
	return listed
}

// Plan 取回指定会话最近一次推导出的计划。
func (p *InstancePolicy) Plan(sessionID string) (SessionPlan, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	plan, ok := p.plans[sessionID]
	if !ok {
		return SessionPlan{}, false
	}
	return clonePlan(plan), true
}

// Register 把计划中的一条挂载登记为已建立。
func (p *InstancePolicy) Register(sessionID, mountID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureInit()

	if _, ok := p.sessions[sessionID]; !ok {
		return ErrUnknownSession
	}
	plan, ok := p.plans[sessionID]
	if !ok || !planHasMount(plan, mountID) {
		return ErrUnknownMount
	}
	if p.registered[sessionID] == nil {
		p.registered[sessionID] = make(map[string]bool)
	}
	if p.registered[sessionID][mountID] {
		return nil
	}

	p.registered[sessionID][mountID] = true
	p.registry[sessionID] = append(p.registry[sessionID], mountID)
	p.refs[mountID]++
	return nil
}

func planHasMount(plan SessionPlan, mountID string) bool {
	for _, m := range plan.Mounts {
		if m.MountID == mountID {
			return true
		}
	}
	return false
}

func mountFromPlan(plan SessionPlan, mountID string) (MountPlan, bool) {
	for _, m := range plan.Mounts {
		if m.MountID == mountID {
			return m, true
		}
	}
	return MountPlan{}, false
}

// Mounts 返回该会话已登记的挂载。
func (p *InstancePolicy) Mounts(sessionID string) []MountPlan {
	p.mu.Lock()
	defer p.mu.Unlock()

	ids := p.registry[sessionID]
	if len(ids) == 0 {
		return nil
	}
	plan := p.plans[sessionID]
	out := make([]MountPlan, 0, len(ids))
	for _, id := range ids {
		if m, ok := mountFromPlan(plan, id); ok {
			out = append(out, cloneMount(m))
		}
	}
	return out
}

// EndSession 结束会话并按登记表回收本会话的实例。
func (p *InstancePolicy) EndSession(sessionID string) (ReclaimReport, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureInit()

	if _, ok := p.sessions[sessionID]; !ok {
		return ReclaimReport{}, ErrUnknownSession
	}

	plan := p.plans[sessionID]
	report := ReclaimReport{SessionID: sessionID}
	for _, mountID := range p.registry[sessionID] {
		p.refs[mountID]--
		if p.refs[mountID] > 0 {
			report.Kept = append(report.Kept, mountID)
			continue
		}

		delete(p.refs, mountID)
		if m, ok := mountFromPlan(plan, mountID); ok {
			report.Reclaimed = append(report.Reclaimed, cloneMount(m))
		}
		p.reclaimedCount++
	}

	delete(p.registry, sessionID)
	delete(p.registered, sessionID)
	delete(p.plans, sessionID)
	delete(p.sessions, sessionID)
	p.removeSessionFromOrder(sessionID)
	return report, nil
}

func (p *InstancePolicy) removeSessionFromOrder(sessionID string) {
	for i, id := range p.sessionOrder {
		if id == sessionID {
			p.sessionOrder = append(p.sessionOrder[:i], p.sessionOrder[i+1:]...)
			return
		}
	}
}

// Mounted 判断一个挂载标识当前是否仍有会话持有。
func (p *InstancePolicy) Mounted(mountID string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.refs[mountID] > 0
}

// Stats 返回策略、会话与挂载计数。
func (p *InstancePolicy) Stats() PolicyStats {
	p.mu.Lock()
	defer p.mu.Unlock()

	stats := PolicyStats{
		Policies:  len(p.rows),
		Sessions:  len(p.sessions),
		Mounted:   len(p.refs),
		Reclaimed: p.reclaimedCount,
	}
	for _, plan := range p.plans {
		stats.Planned += len(plan.Mounts)
		stats.Skipped += len(plan.Skips)
	}
	return stats
}

// Snapshot 导出策略、会话、计划与登记表。
func (p *InstancePolicy) Snapshot() PolicySnapshot {
	p.mu.Lock()
	defer p.mu.Unlock()

	snap := PolicySnapshot{
		Version:   1,
		Rows:      cloneRows(p.rows),
		Registry:  make(map[string][]string),
		Reclaimed: p.reclaimedCount,
	}

	snap.Sessions = make([]SessionInfo, 0, len(p.sessionOrder))
	snap.Plans = make([]SessionPlan, 0, len(p.sessionOrder))
	for _, id := range p.sessionOrder {
		sess, ok := p.sessions[id]
		if !ok {
			continue
		}
		snap.Sessions = append(snap.Sessions, cloneSession(sess))
		if plan, ok := p.plans[id]; ok {
			snap.Plans = append(snap.Plans, clonePlan(plan))
		}
		if ids, ok := p.registry[id]; ok {
			snap.Registry[id] = append([]string(nil), ids...)
		}
	}
	return snap
}

// Restore 从快照恢复状态。
func (p *InstancePolicy) Restore(snap PolicySnapshot) error {
	if snap.Version != 1 {
		return ErrInvalidInput
	}

	for _, row := range snap.Rows {
		if err := validateRow(row); err != nil {
			return ErrInvalidInput
		}
	}

	sessions := make(map[string]SessionInfo)
	sessionOrder := make([]string, 0, len(snap.Sessions))
	for _, sess := range snap.Sessions {
		if sess.ID == "" || sess.User == "" {
			return ErrInvalidInput
		}
		if _, exists := sessions[sess.ID]; exists {
			return ErrInvalidInput
		}
		sessions[sess.ID] = cloneSession(sess)
		sessionOrder = append(sessionOrder, sess.ID)
	}

	plans := make(map[string]SessionPlan, len(snap.Plans))
	for _, plan := range snap.Plans {
		if plan.SessionID == "" {
			return ErrInvalidInput
		}
		if _, exists := plans[plan.SessionID]; exists {
			return ErrInvalidInput
		}
		if _, exists := sessions[plan.SessionID]; !exists {
			return ErrInvalidInput
		}
		plans[plan.SessionID] = clonePlan(plan)
	}

	registry := make(map[string][]string)
	registered := make(map[string]map[string]bool)
	refs := make(map[string]int)

	for key, values := range snap.Registry {
		if _, ok := sessions[key]; ok {
			if err := addRegistrations(key, values, plans, registry, registered, refs); err != nil {
				return err
			}
			continue
		}

		// 兼容 mountID -> sessionIDs 形式的登记表。
		reverse := true
		for _, sessionID := range values {
			if _, ok := sessions[sessionID]; !ok {
				reverse = false
				break
			}
		}
		if !reverse {
			return ErrInvalidInput
		}
		for _, sessionID := range values {
			if err := addRegistrations(sessionID, []string{key}, plans, registry, registered, refs); err != nil {
				return err
			}
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.rows = cloneRows(snap.Rows)
	p.sessions = sessions
	p.sessionOrder = sessionOrder
	p.plans = plans
	p.registry = registry
	p.registered = registered
	p.refs = refs
	p.reclaimedCount = snap.Reclaimed
	return nil
}

func addRegistrations(
	sessionID string,
	mountIDs []string,
	plans map[string]SessionPlan,
	registry map[string][]string,
	registered map[string]map[string]bool,
	refs map[string]int,
) error {
	plan, ok := plans[sessionID]
	if !ok {
		return ErrInvalidInput
	}
	if registered[sessionID] == nil {
		registered[sessionID] = make(map[string]bool)
	}
	for _, mountID := range mountIDs {
		if !planHasMount(plan, mountID) {
			return ErrInvalidInput
		}
		if registered[sessionID][mountID] {
			continue
		}
		registered[sessionID][mountID] = true
		registry[sessionID] = append(registry[sessionID], mountID)
		refs[mountID]++
	}
	return nil
}
