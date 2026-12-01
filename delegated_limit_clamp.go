package task

import (
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示入参不满足基本形态。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownGroup 表示组不存在。
	ErrUnknownGroup = errors.New("unknown group")
	// ErrDuplicateGroup 表示同名组已存在。
	ErrDuplicateGroup = errors.New("duplicate group")
	// ErrUnknownTask 表示任务不存在。
	ErrUnknownTask = errors.New("unknown task")
	// ErrDuplicateTask 表示任务标识重复。
	ErrDuplicateTask = errors.New("duplicate task")
	// ErrLimitAboveAncestor 表示请求的限额高于受保护祖先的上限。
	ErrLimitAboveAncestor = errors.New("limit above protected ancestor")
)

const rootPath = "/"

// snapshotVersion 是 ClampSnapshot 当前支持的版本号。
const snapshotVersion = 1

// GroupState 是一个 cgroup 组的配置与用量。
type GroupState struct {
	Path      string
	Protected bool
	Limit     uint64
	Unlimited bool
	Usage     uint64
}

// TaskState 是一个任务的归属与用量。
type TaskState struct {
	ID    string
	Group string
	Usage uint64
}

// ClampStats 汇总当前状态。
type ClampStats struct {
	Groups     int
	Tasks      int
	Violations int
	TotalUsage uint64
}

// ClampSnapshot 是导出状态。
type ClampSnapshot struct {
	Version    int
	Groups     []GroupState
	Tasks      []TaskState
	Violations int
}

// DelegatedLimitClamp 负责委派子树的限额写入裁决与任务迁移记账。
type DelegatedLimitClamp struct {
	mu         sync.Mutex
	groups     map[string]*GroupState
	tasks      map[string]*TaskState
	violations int
}

// NewDelegatedLimitClamp 创建一个裁决器，根组固定存在且不受限。
func NewDelegatedLimitClamp() *DelegatedLimitClamp {
	root := &GroupState{Path: rootPath, Protected: false, Unlimited: true}
	return &DelegatedLimitClamp{
		groups: map[string]*GroupState{rootPath: root},
		tasks:  map[string]*TaskState{},
	}
}

// pathParent 返回绝对路径的直接父组路径；顶层组的父组是根组。
func pathParent(path string) string {
	if idx := strings.LastIndexByte(path, '/'); idx > 0 {
		return path[:idx]
	}
	return rootPath
}

// isNewGroupPath 判定 path 是否是可新建的组路径：以斜杠开头、
// 不以斜杠结尾，且不是保留的根组。
func isNewGroupPath(path string) bool {
	if path == "" || path == rootPath {
		return false
	}
	if path[0] != '/' || path[len(path)-1] == '/' {
		return false
	}
	return true
}

// parseMemoryMaxValue 解析 memory.max 取值。第二个返回值表示是否为
// 字面量 max；第三个返回值表示取值形态是否合法。
func parseMemoryMaxValue(value string) (limit uint64, isMax bool, valid bool) {
	if value == "max" {
		return 0, true, true
	}
	if value == "" {
		return 0, false, false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return 0, false, false
		}
	}
	parsed, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return 0, false, false
	}
	return parsed, false, true
}

// chainLocked 返回从根组到 path（含两端）的组状态链，顺序为根 -> path。
// 调用方必须持有 mu。
func (c *DelegatedLimitClamp) chainLocked(path string) []*GroupState {
	chain := make([]*GroupState, 0, 4)
	for current := path; ; current = pathParent(current) {
		chain = append(chain, c.groups[current])
		if current == rootPath {
			break
		}
	}
	for left, right := 0, len(chain)-1; left < right; left, right = left+1, right-1 {
		chain[left], chain[right] = chain[right], chain[left]
	}
	return chain
}

// AddGroup 在已存在的父组下新建一个组。
func (c *DelegatedLimitClamp) AddGroup(path string, protected bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if path == rootPath {
		return ErrDuplicateGroup
	}
	if !isNewGroupPath(path) {
		return ErrInvalidInput
	}
	if _, exists := c.groups[path]; exists {
		return ErrDuplicateGroup
	}
	if _, ok := c.groups[pathParent(path)]; !ok {
		return ErrUnknownGroup
	}
	c.groups[path] = &GroupState{Path: path, Protected: protected, Unlimited: true}
	return nil
}

// SetProtected 修改组的受保护标记。
func (c *DelegatedLimitClamp) SetProtected(path string, protected bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	group, ok := c.groups[path]
	if !ok {
		return ErrUnknownGroup
	}
	group.Protected = protected
	return nil
}

// WriteMemoryMax 处理一次内存上限写入，value 为十进制字节数或 max。
func (c *DelegatedLimitClamp) WriteMemoryMax(path string, value string) error {
	requested, isMax, valid := parseMemoryMaxValue(value)
	if !valid {
		return ErrInvalidInput
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	group, ok := c.groups[path]
	if !ok {
		return ErrUnknownGroup
	}

	// 裁决只看目标组的严格祖先链；目标组自身的旧限额会被本次写入替换，
	// 不参与对新请求的约束。
	chain := c.chainLocked(path)
	ancestors := chain[:len(chain)-1]

	if isMax {
		// max 表示正无穷：只要链上存在受保护祖先就一律拒绝并记违规，
		// 绝不悄悄夹成祖先值后返回成功。
		for _, ancestor := range ancestors {
			if ancestor.Protected {
				c.violations++
				return ErrLimitAboveAncestor
			}
		}
		group.Limit = 0
		group.Unlimited = true
		return nil
	}

	// 受保护祖先中已设置的有限限额取最小值，作为委派子树的硬上限。
	ceiling := uint64(0)
	hasCeiling := false
	for _, ancestor := range ancestors {
		if ancestor.Protected && !ancestor.Unlimited {
			if !hasCeiling || ancestor.Limit < ceiling {
				ceiling = ancestor.Limit
				hasCeiling = true
			}
		}
	}
	if hasCeiling && requested > ceiling {
		c.violations++
		return ErrLimitAboveAncestor
	}

	group.Limit = requested
	group.Unlimited = false
	return nil
}

// EffectiveMemory 返回组的有效内存上限：祖先链（含自身）上所有已设置
// 有限限额的最小值；没有任何有限限额时返回无限。
func (c *DelegatedLimitClamp) EffectiveMemory(path string) (uint64, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if _, ok := c.groups[path]; !ok {
		return 0, false, ErrUnknownGroup
	}

	best := uint64(0)
	found := false
	for _, group := range c.chainLocked(path) {
		if group.Unlimited {
			continue
		}
		if !found || group.Limit < best {
			best = group.Limit
			found = true
		}
	}
	return best, !found, nil
}

// Violations 返回被拒绝的限额写入次数。
func (c *DelegatedLimitClamp) Violations() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.violations
}

// AddTask 把一个任务放进组里并计入它的用量。
func (c *DelegatedLimitClamp) AddTask(taskID, group string, usage uint64) error {
	if taskID == "" {
		return ErrInvalidInput
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	target, ok := c.groups[group]
	if !ok {
		return ErrUnknownGroup
	}
	if _, exists := c.tasks[taskID]; exists {
		return ErrDuplicateTask
	}

	c.tasks[taskID] = &TaskState{ID: taskID, Group: group, Usage: usage}
	target.Usage += usage
	return nil
}

// MoveTask 把任务迁到另一个组，并按任务携带的记账额同步两边用量。
func (c *DelegatedLimitClamp) MoveTask(taskID, to string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	task, ok := c.tasks[taskID]
	if !ok {
		return ErrUnknownTask
	}
	target, ok := c.groups[to]
	if !ok {
		return ErrUnknownGroup
	}
	if task.Group == to {
		// 同组迁移幂等，不改变任何计数。
		return nil
	}
	source, ok := c.groups[task.Group]
	if !ok {
		return ErrUnknownGroup
	}

	carried := task.Usage
	if source.Usage >= carried {
		source.Usage -= carried
	} else {
		// 防御性兜底：扣到零为止，账面不出现负数。
		source.Usage = 0
	}
	target.Usage += carried
	task.Group = to
	return nil
}

// Usage 返回组当前用量；未知组返回零。
func (c *DelegatedLimitClamp) Usage(group string) uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()

	state, ok := c.groups[group]
	if !ok {
		return 0
	}
	return state.Usage
}

// TaskGroup 返回任务当前所属组；未知任务返回 false。
func (c *DelegatedLimitClamp) TaskGroup(taskID string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	task, ok := c.tasks[taskID]
	if !ok {
		return "", false
	}
	return task.Group, true
}

// Groups 返回所有组路径的字典序切片，根组包含在内。
func (c *DelegatedLimitClamp) Groups() []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	paths := make([]string, 0, len(c.groups))
	for path := range c.groups {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

// Stats 返回当前状态汇总。
func (c *DelegatedLimitClamp) Stats() ClampStats {
	c.mu.Lock()
	defer c.mu.Unlock()

	var totalUsage uint64
	for _, group := range c.groups {
		totalUsage += group.Usage
	}
	return ClampStats{
		Groups:     len(c.groups),
		Tasks:      len(c.tasks),
		Violations: c.violations,
		TotalUsage: totalUsage,
	}
}

// Snapshot 导出当前状态的确定性副本。
func (c *DelegatedLimitClamp) Snapshot() ClampSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()

	groupPaths := make([]string, 0, len(c.groups))
	for path := range c.groups {
		groupPaths = append(groupPaths, path)
	}
	sort.Strings(groupPaths)
	groups := make([]GroupState, 0, len(groupPaths))
	for _, path := range groupPaths {
		groups = append(groups, *c.groups[path])
	}

	taskIDs := make([]string, 0, len(c.tasks))
	for id := range c.tasks {
		taskIDs = append(taskIDs, id)
	}
	sort.Strings(taskIDs)
	tasks := make([]TaskState, 0, len(taskIDs))
	for _, id := range taskIDs {
		tasks = append(tasks, *c.tasks[id])
	}

	return ClampSnapshot{
		Version:    snapshotVersion,
		Groups:     groups,
		Tasks:      tasks,
		Violations: c.violations,
	}
}

// Restore 从版本 1 的快照恢复状态；其他版本返回 ErrInvalidInput。
func (c *DelegatedLimitClamp) Restore(snap ClampSnapshot) error {
	if snap.Version != snapshotVersion {
		return ErrInvalidInput
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	groups := make(map[string]*GroupState, len(snap.Groups))
	for i := range snap.Groups {
		state := snap.Groups[i]
		stateCopy := state
		groups[stateCopy.Path] = &stateCopy
	}

	tasks := make(map[string]*TaskState, len(snap.Tasks))
	for i := range snap.Tasks {
		state := snap.Tasks[i]
		stateCopy := state
		tasks[stateCopy.ID] = &stateCopy
	}

	c.groups = groups
	c.tasks = tasks
	c.violations = snap.Violations
	return nil
}
