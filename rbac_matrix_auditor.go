package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var (
	// ErrInvalidRole 表示角色名为空或继承项为空字符串。
	ErrInvalidRole = errors.New("invalid role name")
	// ErrRoleExists 表示角色已经显式登记过。
	ErrRoleExists = errors.New("role exists")
	// ErrUnknownRole 表示角色名从未出现在角色表里。
	ErrUnknownRole = errors.New("unknown role")
	// ErrInvalidPerm 表示资源或动作为空。
	ErrInvalidPerm = errors.New("invalid permission")
	// ErrCycle 表示角色继承出现环。
	ErrCycle = errors.New("role inheritance cycle")
	// ErrStateMismatch 表示快照版本不受支持。
	ErrStateMismatch = errors.New("state version mismatch")
)

// Perm 是一条资源加动作的权限点。
type Perm struct {
	Resource string
	Action   string
}

// Subject 是被复核的主体，带一个名字和若干直接角色。
type Subject struct {
	Name  string
	Roles []string
}

// RoleSpec 是快照里的一条角色记录。
type RoleSpec struct {
	Name     string
	Inherits []string
	Grants   []Perm
	Denies   []Perm
}

// MatrixState 是角色矩阵的可持久化快照。
type MatrixState struct {
	Version int
	Roles   []RoleSpec
}

// MatrixStats 汇总角色表规模。
type MatrixStats struct {
	Roles  int
	Grants int
	Denies int
}

// Conflict 是一条只经继承获得、未被直接授予的权限组合。
type Conflict struct {
	Subject  string
	Resource string
	Action   string
}

// CycleError 携带环上的角色名。
type CycleError struct {
	Roles []string
}

// Error 返回环的可读描述。
func (e *CycleError) Error() string {
	if e == nil || len(e.Roles) == 0 {
		return ErrCycle.Error()
	}
	return fmt.Sprintf("%s: %s", ErrCycle, strings.Join(e.Roles, ", "))
}

// Unwrap 让 errors.Is 能匹配 ErrCycle。
func (e *CycleError) Unwrap() error { return ErrCycle }

type roleRecord struct {
	name       string
	inherits   []string
	grants     map[Perm]struct{}
	denies     map[Perm]struct{}
	registered bool
}

// RoleMatrix 维护角色继承与授权矩阵。
type RoleMatrix struct {
	mu       sync.RWMutex
	roles    map[string]*roleRecord
	reviewed map[string]Subject
}

// NewMatrix 创建空矩阵。
func NewMatrix() *RoleMatrix {
	return &RoleMatrix{
		roles:    make(map[string]*roleRecord),
		reviewed: make(map[string]Subject),
	}
}

// AddRole 登记角色及其父角色。
func (m *RoleMatrix) AddRole(name string, inherits []string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return ErrInvalidRole
	}

	parents := make([]string, len(inherits))
	for i, parent := range inherits {
		parent = strings.TrimSpace(parent)
		if parent == "" {
			return ErrInvalidRole
		}
		parents[i] = parent
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	if role, ok := m.roles[name]; ok && role.registered {
		return ErrRoleExists
	}

	role := m.roleLocked(name)
	role.inherits = append([]string(nil), parents...)
	role.registered = true
	for _, parent := range parents {
		m.roleLocked(parent)
	}
	return nil
}

// Grant 给角色直接授予权限。
func (m *RoleMatrix) Grant(role, resource, action string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, ok := m.roles[role]
	if !ok {
		return ErrUnknownRole
	}
	if strings.TrimSpace(resource) == "" || strings.TrimSpace(action) == "" {
		return ErrInvalidPerm
	}
	if r.grants == nil {
		r.grants = make(map[Perm]struct{})
	}
	r.grants[Perm{Resource: resource, Action: action}] = struct{}{}
	return nil
}

// Deny 给角色直接配置拒绝权限。
func (m *RoleMatrix) Deny(role, resource, action string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, ok := m.roles[role]
	if !ok {
		return ErrUnknownRole
	}
	if strings.TrimSpace(resource) == "" || strings.TrimSpace(action) == "" {
		return ErrInvalidPerm
	}
	if r.denies == nil {
		r.denies = make(map[Perm]struct{})
	}
	r.denies[Perm{Resource: resource, Action: action}] = struct{}{}
	return nil
}

// Effective 计算主体的有效权限。
func (m *RoleMatrix) Effective(subject Subject) ([]Perm, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	perms, err := m.effectiveLocked(subject)
	if err != nil {
		return nil, err
	}

	if strings.TrimSpace(subject.Name) != "" {
		m.initLocked()
		m.reviewed[subject.Name] = cloneSubject(subject)
	}
	return perms, nil
}

// Inherited 返回主体仅通过继承获得的权限。
func (m *RoleMatrix) Inherited(subject Subject) []Perm {
	m.mu.RLock()
	defer m.mu.RUnlock()

	closure, err := m.closureLocked(subject.Roles)
	if err != nil {
		return []Perm{}
	}

	direct := make(map[string]struct{}, len(subject.Roles))
	for _, role := range subject.Roles {
		direct[role] = struct{}{}
	}

	grants := make(map[Perm]struct{})
	denies := make(map[Perm]struct{})
	for name := range closure {
		role := m.roles[name]
		if role == nil {
			continue
		}
		for perm := range role.denies {
			denies[perm] = struct{}{}
		}
		if _, isDirect := direct[name]; isDirect {
			continue
		}
		for perm := range role.grants {
			grants[perm] = struct{}{}
		}
	}
	for perm := range denies {
		delete(grants, perm)
	}
	return sortedPerms(grants)
}

// Conflicts 汇总已复核主体中只经继承获得的权限组合。
func (m *RoleMatrix) Conflicts() []Conflict {
	m.mu.RLock()
	defer m.mu.RUnlock()

	conflicts := make([]Conflict, 0)
	for _, subject := range m.reviewed {
		perms, err := m.effectiveLocked(subject)
		if err != nil {
			continue
		}

		directGrants := make(map[Perm]struct{})
		for _, roleName := range subject.Roles {
			role := m.roles[roleName]
			if role == nil {
				continue
			}
			for perm := range role.grants {
				directGrants[perm] = struct{}{}
			}
		}

		for _, perm := range perms {
			if _, directlyGranted := directGrants[perm]; directlyGranted {
				continue
			}
			conflicts = append(conflicts, Conflict{
				Subject:  subject.Name,
				Resource: perm.Resource,
				Action:   perm.Action,
			})
		}
	}

	sort.Slice(conflicts, func(i, j int) bool {
		if conflicts[i].Subject != conflicts[j].Subject {
			return conflicts[i].Subject < conflicts[j].Subject
		}
		if conflicts[i].Resource != conflicts[j].Resource {
			return conflicts[i].Resource < conflicts[j].Resource
		}
		return conflicts[i].Action < conflicts[j].Action
	})
	return conflicts
}

// Snapshot 导出矩阵快照。
func (m *RoleMatrix) Snapshot() (MatrixState, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	names := m.roleNamesLocked()
	specs := make([]RoleSpec, 0, len(names))
	for _, name := range names {
		role := m.roles[name]
		specs = append(specs, RoleSpec{
			Name:     name,
			Inherits: append([]string(nil), role.inherits...),
			Grants:   sortedPerms(role.grants),
			Denies:   sortedPerms(role.denies),
		})
	}
	return MatrixState{Version: 1, Roles: specs}, nil
}

// Restore 从快照恢复矩阵。
func (m *RoleMatrix) Restore(state MatrixState) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if state.Version != 1 {
		return ErrStateMismatch
	}

	restored := make(map[string]*roleRecord, len(state.Roles))
	for _, spec := range state.Roles {
		role := newRoleRecord(spec.Name)
		role.registered = true
		role.inherits = append([]string(nil), spec.Inherits...)
		role.grants = permSet(spec.Grants)
		role.denies = permSet(spec.Denies)
		restored[spec.Name] = role
	}
	for _, role := range restored {
		for _, parent := range role.inherits {
			if _, ok := restored[parent]; !ok {
				restored[parent] = newRoleRecord(parent)
			}
		}
	}

	m.roles = restored
	m.reviewed = make(map[string]Subject)
	return nil
}

// Stats 返回角色、授权与拒绝的数量。
func (m *RoleMatrix) Stats() MatrixStats {
	m.mu.RLock()
	defer m.mu.RUnlock()

	stats := MatrixStats{Roles: len(m.roles)}
	for _, role := range m.roles {
		stats.Grants += len(role.grants)
		stats.Denies += len(role.denies)
	}
	return stats
}

// Roles 按名字升序返回角色表。
func (m *RoleMatrix) Roles() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.roleNamesLocked()
}

// HasRole 判断角色名是否已登记。
func (m *RoleMatrix) HasRole(name string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.roles[name]
	return ok
}

func (m *RoleMatrix) initLocked() {
	if m.roles == nil {
		m.roles = make(map[string]*roleRecord)
	}
	if m.reviewed == nil {
		m.reviewed = make(map[string]Subject)
	}
}

func (m *RoleMatrix) roleLocked(name string) *roleRecord {
	if role, ok := m.roles[name]; ok {
		return role
	}
	role := newRoleRecord(name)
	m.roles[name] = role
	return role
}

func newRoleRecord(name string) *roleRecord {
	return &roleRecord{
		name:   name,
		grants: make(map[Perm]struct{}),
		denies: make(map[Perm]struct{}),
	}
}

func (m *RoleMatrix) effectiveLocked(subject Subject) ([]Perm, error) {
	closure, err := m.closureLocked(subject.Roles)
	if err != nil {
		return nil, err
	}

	grants := make(map[Perm]struct{})
	denies := make(map[Perm]struct{})
	for name := range closure {
		role := m.roles[name]
		if role == nil {
			continue
		}
		for perm := range role.grants {
			grants[perm] = struct{}{}
		}
		for perm := range role.denies {
			denies[perm] = struct{}{}
		}
	}
	for perm := range denies {
		delete(grants, perm)
	}
	return sortedPerms(grants), nil
}

func (m *RoleMatrix) closureLocked(direct []string) (map[string]struct{}, error) {
	for _, name := range direct {
		if _, ok := m.roles[name]; !ok {
			return nil, ErrUnknownRole
		}
	}

	closure := make(map[string]struct{})
	visiting := make(map[string]bool)
	visited := make(map[string]bool)
	stack := make([]string, 0)

	var visit func(string) error
	visit = func(name string) error {
		if visiting[name] {
			start := 0
			for i := len(stack) - 1; i >= 0; i-- {
				if stack[i] == name {
					start = i
					break
				}
			}
			cycle := append([]string(nil), stack[start:]...)
			sort.Strings(cycle)
			return &CycleError{Roles: cycle}
		}
		if visited[name] {
			closure[name] = struct{}{}
			return nil
		}

		visiting[name] = true
		stack = append(stack, name)
		closure[name] = struct{}{}

		role := m.roles[name]
		if role != nil {
			for _, parent := range role.inherits {
				if err := visit(parent); err != nil {
					return err
				}
			}
		}

		stack = stack[:len(stack)-1]
		visiting[name] = false
		visited[name] = true
		return nil
	}

	for _, name := range direct {
		if err := visit(name); err != nil {
			return nil, err
		}
	}
	return closure, nil
}

func (m *RoleMatrix) roleNamesLocked() []string {
	names := make([]string, 0, len(m.roles))
	for name := range m.roles {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func cloneSubject(subject Subject) Subject {
	return Subject{
		Name:  subject.Name,
		Roles: append([]string(nil), subject.Roles...),
	}
}

func permSet(perms []Perm) map[Perm]struct{} {
	set := make(map[Perm]struct{}, len(perms))
	for _, perm := range perms {
		set[perm] = struct{}{}
	}
	return set
}

func sortedPerms(set map[Perm]struct{}) []Perm {
	perms := make([]Perm, 0, len(set))
	for perm := range set {
		perms = append(perms, perm)
	}
	sort.Slice(perms, func(i, j int) bool {
		if perms[i].Resource != perms[j].Resource {
			return perms[i].Resource < perms[j].Resource
		}
		return perms[i].Action < perms[j].Action
	})
	return perms
}
