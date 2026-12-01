package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
)

const snapshotVersion = 1

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示分组路径、进程标识或参数不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrNoSuchGroup 表示分组路径在树里不存在。
	ErrNoSuchGroup = errors.New("no such group")
	// ErrDuplicateGroup 表示同名分组已经存在。
	ErrDuplicateGroup = errors.New("group exists")
	// ErrRootGroup 表示对根分组执行了不允许的操作。
	ErrRootGroup = errors.New("root group")
	// ErrBusyParent 表示父分组已经直接挂载了进程，不能再挂子分组。
	ErrBusyParent = errors.New("parent has processes")
	// ErrInvalidController 表示控制器不在本机控制器表里。
	ErrInvalidController = errors.New("invalid controller")
	// ErrNotDelegated 表示父分组没有在 subtree_control 里委派该控制器。
	ErrNotDelegated = errors.New("controller not delegated")
	// ErrHasProcesses 表示分组自身直接挂着进程，不能启用控制器。
	ErrHasProcesses = errors.New("group has processes")
	// ErrInternalProcess 表示分组已经有子分组，不能再直接挂进程。
	ErrInternalProcess = errors.New("group has child groups")
	// ErrProcessExists 表示该进程已经挂在树里某个分组下。
	ErrProcessExists = errors.New("process exists")
	// ErrUnknownProcess 表示进程不在指定分组里。
	ErrUnknownProcess = errors.New("unknown process")
	// ErrGroupNotEmpty 表示分组还有子分组或进程，不能删除。
	ErrGroupNotEmpty = errors.New("group not empty")
)

// DelegationStats 汇总树规模与授权计数。
type DelegationStats struct {
	Groups      int
	Delegations int
	Enabled     int
	Processes   int
}

// GroupState 是一个分组在快照里的完整状态。
type GroupState struct {
	Path      string
	Delegated []string
	Enabled   []string
	Processes []string
}

// DelegationSnapshot 是整棵委派树的可持久化快照。
type DelegationSnapshot struct {
	Version     int
	Controllers []string
	Groups      []GroupState
}

type groupNode struct {
	path      string
	parent    string
	children  map[string]struct{}
	delegated map[string]struct{}
	enabled   map[string]struct{}
	processes map[string]struct{}
}

// DelegationTree 维护 cgroup 分组树、subtree_control 授权、控制器启用集合与进程归属。
type DelegationTree struct {
	mu            sync.Mutex
	controllers   []string
	controllerSet map[string]struct{}
	groups        map[string]*groupNode
	processOwners map[string]string
}

// NewDelegationTree 用本机控制器表建一棵只含根分组的树。
func NewDelegationTree(controllers []string) *DelegationTree {
	controllerList := cloneStrings(controllers)
	controllerSet := make(map[string]struct{}, len(controllerList))
	for _, controller := range controllerList {
		controllerSet[controller] = struct{}{}
	}

	root := newGroupNode("/", "")
	return &DelegationTree{
		controllers:   controllerList,
		controllerSet: controllerSet,
		groups:        map[string]*groupNode{"/": root},
		processOwners: make(map[string]string),
	}
}

func newGroupNode(path, parent string) *groupNode {
	return &groupNode{
		path:      path,
		parent:    parent,
		children:  make(map[string]struct{}),
		delegated: make(map[string]struct{}),
		enabled:   make(map[string]struct{}),
		processes: make(map[string]struct{}),
	}
}

// CreateGroup 在已有父分组下挂一个直接子分组。
func (t *DelegationTree) CreateGroup(path, parent string) error {
	if !isValidGroupPath(path) {
		return ErrInvalidInput
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	parentNode := t.groups[parent]
	if parentNode == nil {
		return ErrNoSuchGroup
	}
	derivedParent, valid := parentPath(path)
	if !valid || derivedParent != parent {
		return ErrInvalidInput
	}
	if _, exists := t.groups[path]; exists {
		return ErrDuplicateGroup
	}
	if len(parentNode.processes) > 0 {
		return ErrBusyParent
	}

	group := newGroupNode(path, parent)
	t.groups[path] = group
	parentNode.children[path] = struct{}{}
	return nil
}

// RemoveGroup 删除一个没有子分组也没有进程的叶分组。
func (t *DelegationTree) RemoveGroup(path string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	group, exists := t.groups[path]
	if !exists {
		return ErrNoSuchGroup
	}
	if path == "/" {
		return ErrRootGroup
	}
	if len(group.children) > 0 || len(group.processes) > 0 {
		return ErrGroupNotEmpty
	}

	if parent := t.groups[group.parent]; parent != nil {
		delete(parent.children, path)
	}
	delete(t.groups, path)
	return nil
}

// Groups 按字典序返回全部分组路径。
func (t *DelegationTree) Groups() []string {
	t.mu.Lock()
	defer t.mu.Unlock()

	paths := make([]string, 0, len(t.groups))
	for path := range t.groups {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

// Delegate 把控制器写进分组的 subtree_control 授权集合。
func (t *DelegationTree) Delegate(path string, controllers []string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	group, exists := t.groups[path]
	if !exists {
		return ErrNoSuchGroup
	}

	for _, controller := range controllers {
		if !t.hasController(controller) {
			return ErrInvalidController
		}
	}
	for _, controller := range controllers {
		group.delegated[controller] = struct{}{}
	}
	return nil
}

// Delegated 返回分组已委派的控制器，按字典序排列。
func (t *DelegationTree) Delegated(path string) []string {
	t.mu.Lock()
	defer t.mu.Unlock()

	group, exists := t.groups[path]
	if !exists {
		return nil
	}
	return sortedSet(group.delegated)
}

// EnableController 在分组上启用一个控制器。
func (t *DelegationTree) EnableController(path, controller string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	group, exists := t.groups[path]
	if !exists {
		return ErrNoSuchGroup
	}
	if !t.hasController(controller) {
		return ErrInvalidController
	}
	if path != "/" {
		parent := t.groups[group.parent]
		if parent == nil {
			return ErrNoSuchGroup
		}
		if _, delegated := parent.delegated[controller]; !delegated {
			return ErrNotDelegated
		}
	}
	if len(group.processes) > 0 {
		return ErrHasProcesses
	}

	group.enabled[controller] = struct{}{}
	return nil
}

// Enabled 返回分组已启用的控制器，按字典序排列。
func (t *DelegationTree) Enabled(path string) []string {
	t.mu.Lock()
	defer t.mu.Unlock()

	group, exists := t.groups[path]
	if !exists {
		return nil
	}
	return sortedSet(group.enabled)
}

// DisableController 关闭分组上的一个控制器。
func (t *DelegationTree) DisableController(path, controller string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	group, exists := t.groups[path]
	if !exists {
		return ErrNoSuchGroup
	}
	delete(group.enabled, controller)
	return nil
}

// AddProcess 把一个进程直接挂到分组下。
func (t *DelegationTree) AddProcess(path, pid string) error {
	if pid == "" {
		return ErrInvalidInput
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	group, exists := t.groups[path]
	if !exists {
		return ErrNoSuchGroup
	}
	if len(group.children) > 0 {
		return ErrInternalProcess
	}
	if _, exists := t.processOwners[pid]; exists {
		return ErrProcessExists
	}

	group.processes[pid] = struct{}{}
	t.processOwners[pid] = path
	return nil
}

// MoveProcess 把进程从来源分组迁到目标分组。
func (t *DelegationTree) MoveProcess(pid, from, to string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	source, exists := t.groups[from]
	if !exists {
		return ErrNoSuchGroup
	}
	if _, owns := source.processes[pid]; !owns {
		return ErrUnknownProcess
	}
	if from == to {
		return nil
	}

	target, exists := t.groups[to]
	if !exists {
		return ErrNoSuchGroup
	}
	if len(target.children) > 0 {
		return ErrInternalProcess
	}

	delete(source.processes, pid)
	target.processes[pid] = struct{}{}
	t.processOwners[pid] = to
	return nil
}

// RemoveProcess 把一个进程从分组里摘掉。
func (t *DelegationTree) RemoveProcess(path, pid string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	group, exists := t.groups[path]
	if !exists {
		return ErrNoSuchGroup
	}
	if _, owns := group.processes[pid]; !owns {
		return ErrUnknownProcess
	}

	delete(group.processes, pid)
	if t.processOwners[pid] == path {
		delete(t.processOwners, pid)
	}
	return nil
}

// Processes 返回分组直接挂载的进程，按字典序排列。
func (t *DelegationTree) Processes(path string) []string {
	t.mu.Lock()
	defer t.mu.Unlock()

	group, exists := t.groups[path]
	if !exists {
		return nil
	}
	return sortedSet(group.processes)
}

// Reclaim 回收一个分组及其后代的委派授权与启用集合。
func (t *DelegationTree) Reclaim(path string) error {
	if path == "/" {
		return ErrRootGroup
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	root, exists := t.groups[path]
	if !exists {
		return ErrNoSuchGroup
	}

	subtree := make([]*groupNode, 0, len(t.groups))
	queue := []*groupNode{root}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		subtree = append(subtree, current)

		for childPath := range current.children {
			if child := t.groups[childPath]; child != nil {
				queue = append(queue, child)
			}
		}
	}

	for _, group := range subtree {
		group.delegated = make(map[string]struct{})
		group.enabled = make(map[string]struct{})
	}
	return nil
}

// Stats 返回分组、授权、启用与进程计数。
func (t *DelegationTree) Stats() DelegationStats {
	t.mu.Lock()
	defer t.mu.Unlock()

	stats := DelegationStats{
		Groups:    len(t.groups),
		Processes: len(t.processOwners),
	}
	for _, group := range t.groups {
		stats.Delegations += len(group.delegated)
		stats.Enabled += len(group.enabled)
	}
	return stats
}

// Snapshot 导出整棵树的状态。
func (t *DelegationTree) Snapshot() DelegationSnapshot {
	t.mu.Lock()
	defer t.mu.Unlock()

	paths := make([]string, 0, len(t.groups))
	for path := range t.groups {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	groups := make([]GroupState, 0, len(paths))
	for _, path := range paths {
		group := t.groups[path]
		groups = append(groups, GroupState{
			Path:      path,
			Delegated: sortedSet(group.delegated),
			Enabled:   sortedSet(group.enabled),
			Processes: sortedSet(group.processes),
		})
	}

	return DelegationSnapshot{
		Version:     snapshotVersion,
		Controllers: cloneStrings(t.controllers),
		Groups:      groups,
	}
}

// Restore 从快照重建整棵树。
func (t *DelegationTree) Restore(snap DelegationSnapshot) error {
	if snap.Version != snapshotVersion {
		return ErrInvalidInput
	}

	candidate, err := treeFromSnapshot(snap)
	if err != nil {
		return err
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	t.controllers = candidate.controllers
	t.controllerSet = candidate.controllerSet
	t.groups = candidate.groups
	t.processOwners = candidate.processOwners
	return nil
}

func (t *DelegationTree) hasController(controller string) bool {
	_, exists := t.controllerSet[controller]
	return exists
}

func parentPath(path string) (string, bool) {
	if path == "/" || !isValidGroupPath(path) {
		return "", false
	}
	index := strings.LastIndex(path, "/")
	if index == 0 {
		return "/", true
	}
	return path[:index], true
}

func isValidGroupPath(path string) bool {
	if !strings.HasPrefix(path, "/") || strings.HasSuffix(path, "/") || strings.Contains(path, "//") {
		return false
	}
	for _, segment := range strings.Split(path, "/")[1:] {
		if segment == "" {
			return false
		}
	}
	return true
}

func sortedSet(values map[string]struct{}) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func stringSet(values []string) map[string]struct{} {
	result := make(map[string]struct{}, len(values))
	for _, value := range values {
		result[value] = struct{}{}
	}
	return result
}

func cloneStrings(values []string) []string {
	return append([]string(nil), values...)
}

func treeFromSnapshot(snap DelegationSnapshot) (*DelegationTree, error) {
	controllers := cloneStrings(snap.Controllers)
	controllerSet := make(map[string]struct{}, len(controllers))
	for _, controller := range controllers {
		controllerSet[controller] = struct{}{}
	}

	root := newGroupNode("/", "")
	groups := map[string]*groupNode{"/": root}

	for _, state := range snap.Groups {
		if state.Path == "/" {
			root.delegated = stringSet(state.Delegated)
			root.enabled = stringSet(state.Enabled)
			root.processes = stringSet(state.Processes)
			continue
		}

		parent, valid := parentPath(state.Path)
		if !valid {
			return nil, ErrInvalidInput
		}
		if _, duplicate := groups[state.Path]; duplicate {
			return nil, ErrInvalidInput
		}

		group := newGroupNode(state.Path, parent)
		group.delegated = stringSet(state.Delegated)
		group.enabled = stringSet(state.Enabled)
		group.processes = stringSet(state.Processes)
		groups[state.Path] = group
	}

	for path, group := range groups {
		if path == "/" {
			continue
		}
		parent, exists := groups[group.parent]
		if !exists {
			return nil, ErrInvalidInput
		}
		parent.children[path] = struct{}{}
	}

	processOwners := make(map[string]string)
	for _, group := range groups {
		if len(group.children) > 0 && len(group.processes) > 0 {
			return nil, ErrInvalidInput
		}
		for pid := range group.processes {
			if owner, exists := processOwners[pid]; exists && owner != group.path {
				return nil, ErrInvalidInput
			}
			processOwners[pid] = group.path
		}
	}

	return &DelegationTree{
		controllers:   controllers,
		controllerSet: controllerSet,
		groups:        groups,
		processOwners: processOwners,
	}, nil
}
