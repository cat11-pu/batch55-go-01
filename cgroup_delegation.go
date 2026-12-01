package task

import "errors"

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

// DelegationTree 维护 cgroup 分组树、subtree_control 授权、控制器启用集合与进程归属。
type DelegationTree struct{}

// NewDelegationTree 用本机控制器表建一棵只含根分组的树。
func NewDelegationTree(controllers []string) *DelegationTree {
	return &DelegationTree{}
}

// CreateGroup 在已有父分组下挂一个直接子分组。
func (t *DelegationTree) CreateGroup(path, parent string) error {
	return errNotImplemented
}

// RemoveGroup 删除一个没有子分组也没有进程的叶分组。
func (t *DelegationTree) RemoveGroup(path string) error {
	return errNotImplemented
}

// Groups 按字典序返回全部分组路径。
func (t *DelegationTree) Groups() []string {
	return nil
}

// Delegate 把控制器写进分组的 subtree_control 授权集合。
func (t *DelegationTree) Delegate(path string, controllers []string) error {
	return errNotImplemented
}

// Delegated 返回分组已委派的控制器，按字典序排列。
func (t *DelegationTree) Delegated(path string) []string {
	return nil
}

// EnableController 在分组上启用一个控制器。
func (t *DelegationTree) EnableController(path, controller string) error {
	return errNotImplemented
}

// Enabled 返回分组已启用的控制器，按字典序排列。
func (t *DelegationTree) Enabled(path string) []string {
	return nil
}

// DisableController 关闭分组上的一个控制器。
func (t *DelegationTree) DisableController(path, controller string) error {
	return errNotImplemented
}

// AddProcess 把一个进程直接挂到分组下。
func (t *DelegationTree) AddProcess(path, pid string) error {
	return errNotImplemented
}

// MoveProcess 把进程从来源分组迁到目标分组。
func (t *DelegationTree) MoveProcess(pid, from, to string) error {
	return errNotImplemented
}

// RemoveProcess 把一个进程从分组里摘掉。
func (t *DelegationTree) RemoveProcess(path, pid string) error {
	return errNotImplemented
}

// Processes 返回分组直接挂载的进程，按字典序排列。
func (t *DelegationTree) Processes(path string) []string {
	return nil
}

// Reclaim 回收一个分组及其后代的委派授权与启用集合。
func (t *DelegationTree) Reclaim(path string) error {
	return errNotImplemented
}

// Stats 返回分组、授权、启用与进程计数。
func (t *DelegationTree) Stats() DelegationStats {
	return DelegationStats{}
}

// Snapshot 导出整棵树的状态。
func (t *DelegationTree) Snapshot() DelegationSnapshot {
	return DelegationSnapshot{}
}

// Restore 从快照重建整棵树。
func (t *DelegationTree) Restore(snap DelegationSnapshot) error {
	return errNotImplemented
}
