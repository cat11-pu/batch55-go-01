package task

import "errors"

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
type DelegatedLimitClamp struct{}

// NewDelegatedLimitClamp 创建一个裁决器，根组固定存在。
func NewDelegatedLimitClamp() *DelegatedLimitClamp { return &DelegatedLimitClamp{} }

// AddGroup 在已存在的父组下新建一个组。
func (c *DelegatedLimitClamp) AddGroup(path string, protected bool) error {
	return errNotImplemented
}

// SetProtected 修改组的受保护标记。
func (c *DelegatedLimitClamp) SetProtected(path string, protected bool) error {
	return errNotImplemented
}

// WriteMemoryMax 处理一次内存上限写入，value 为十进制字节数或 max。
func (c *DelegatedLimitClamp) WriteMemoryMax(path string, value string) error {
	return errNotImplemented
}

// EffectiveMemory 返回组的有效内存上限。
func (c *DelegatedLimitClamp) EffectiveMemory(path string) (uint64, bool, error) {
	return 0, false, errNotImplemented
}

// Violations 返回被拒绝的限额写入次数。
func (c *DelegatedLimitClamp) Violations() int { return 0 }

// AddTask 把一个任务放进组里并计入它的用量。
func (c *DelegatedLimitClamp) AddTask(taskID, group string, usage uint64) error {
	return errNotImplemented
}

// MoveTask 把任务迁到另一个组。
func (c *DelegatedLimitClamp) MoveTask(taskID, to string) error { return errNotImplemented }

// Usage 返回组当前用量。
func (c *DelegatedLimitClamp) Usage(group string) uint64 { return 0 }

// TaskGroup 返回任务当前所属组。
func (c *DelegatedLimitClamp) TaskGroup(taskID string) (string, bool) { return "", false }

// Groups 返回所有组的路径。
func (c *DelegatedLimitClamp) Groups() []string { return nil }

// Stats 返回状态汇总。
func (c *DelegatedLimitClamp) Stats() ClampStats { return ClampStats{} }

// Snapshot 导出当前状态。
func (c *DelegatedLimitClamp) Snapshot() ClampSnapshot { return ClampSnapshot{} }

// Restore 从快照恢复状态。
func (c *DelegatedLimitClamp) Restore(snap ClampSnapshot) error { return errNotImplemented }
