package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示节点类型、进程号或快照字段不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownNode 表示节点标识不存在。
	ErrUnknownNode = errors.New("unknown node")
	// ErrRootImmutable 表示根节点不能改型。
	ErrRootImmutable = errors.New("root immutable")
	// ErrDomainUnderThreaded 表示 threaded 节点下不能放 domain 子节点。
	ErrDomainUnderThreaded = errors.New("domain under threaded")
	// ErrThreadedParent 表示 threaded 节点的父节点类型不对。
	ErrThreadedParent = errors.New("threaded parent required")
	// ErrThreadGranularity 表示不能把整个进程挂进 threaded 节点。
	ErrThreadGranularity = errors.New("thread granularity required")
	// ErrThreadedDescendant 表示改回 domain 时仍有 threaded 后代。
	ErrThreadedDescendant = errors.New("threaded descendant")
	// ErrProcessesAttached 表示子树里还有直属进程，不能整体改型。
	ErrProcessesAttached = errors.New("processes attached")
	// ErrNotThreaded 表示目标节点不是 threaded 类型。
	ErrNotThreaded = errors.New("not a threaded node")
	// ErrUnknownThread 表示线程记录不存在。
	ErrUnknownThread = errors.New("unknown thread")
)

// NodeType 是 cgroup v2 节点的类型。
type NodeType int

const (
	// NodeDomain 是普通域节点。
	NodeDomain NodeType = iota
	// NodeDomainThreaded 是线程化子树的根。
	NodeDomainThreaded
	// NodeThreaded 是线程化节点。
	NodeThreaded
)

// String 返回节点类型的可读名称。
func (t NodeType) String() string {
	return ""
}

// ThreadRef 是一条线程归属记录。
type ThreadRef struct {
	PID int
	TID int
}

// NodeInfo 是一个节点的完整状态。
type NodeInfo struct {
	ID        string
	Parent    string
	Type      NodeType
	Processes []int
	Threads   []ThreadRef
	Children  []string
}

// DomainStats 汇总节点、进程与线程计数。
type DomainStats struct {
	Nodes          int
	Domain         int
	DomainThreaded int
	Threaded       int
	Processes      int
	Threads        int
}

// DomainSnapshot 是整棵树的快照。
type DomainSnapshot struct {
	Version int
	Nodes   []NodeInfo
	NextID  int
}

// ThreadedDomain 维护线程化子树的类型格架与归属。
type ThreadedDomain struct{}

// NewThreadedDomain 创建只有根节点的树。
func NewThreadedDomain() *ThreadedDomain {
	return &ThreadedDomain{}
}

// Create 在父节点下创建一个指定类型的子节点。
func (d *ThreadedDomain) Create(parentID string, typ NodeType) (string, error) {
	return "", errNotImplemented
}

// CreateThreaded 在线程化子树下创建一个 threaded 子节点。
func (d *ThreadedDomain) CreateThreaded(parentID string) (string, error) {
	return "", errNotImplemented
}

// SetType 改变节点类型，必要时整棵子树一起改型。
func (d *ThreadedDomain) SetType(nodeID string, typ NodeType) error {
	return errNotImplemented
}

// AttachProcess 把一个进程整体挂到节点上，节点必须是 domain 或 domain threaded。
func (d *ThreadedDomain) AttachProcess(nodeID string, pid int) error {
	return errNotImplemented
}

// AttachThread 把一条线程挂到 threaded 节点上。
func (d *ThreadedDomain) AttachThread(nodeID string, pid, tid int) error {
	return errNotImplemented
}

// MigrateThread 把已有线程记录迁移到另一个 threaded 节点。
func (d *ThreadedDomain) MigrateThread(targetID string, pid, tid int) error {
	return errNotImplemented
}

// EffectiveType 返回节点的当前类型。
func (d *ThreadedDomain) EffectiveType(nodeID string) (NodeType, bool) {
	return 0, false
}

// Node 返回节点状态副本。
func (d *ThreadedDomain) Node(nodeID string) (NodeInfo, bool) {
	return NodeInfo{}, false
}

// Children 返回子节点标识。
func (d *ThreadedDomain) Children(nodeID string) []string {
	return nil
}

// Threads 返回节点上的线程记录。
func (d *ThreadedDomain) Threads(nodeID string) []ThreadRef {
	return nil
}

// ValidateSubtree 校验子树类型与进程归属是否自洽。
func (d *ThreadedDomain) ValidateSubtree(nodeID string) error {
	return errNotImplemented
}

// Stats 统计节点、进程与线程数量。
func (d *ThreadedDomain) Stats() DomainStats {
	return DomainStats{}
}

// Snapshot 导出整棵树。
func (d *ThreadedDomain) Snapshot() DomainSnapshot {
	return DomainSnapshot{}
}

// Restore 从快照恢复整棵树。
func (d *ThreadedDomain) Restore(snap DomainSnapshot) error {
	return errNotImplemented
}
