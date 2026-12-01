package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数为空或取值范围不对。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidKind 表示命名空间类型不受支持。
	ErrInvalidKind = errors.New("invalid namespace kind")
	// ErrNamespaceExists 表示同类型同 inode 的命名空间已经登记。
	ErrNamespaceExists = errors.New("namespace exists")
	// ErrNoNamespace 表示命名空间不存在或已回收。
	ErrNoNamespace = errors.New("no such namespace")
	// ErrPermission 表示调用者缺少管理能力。
	ErrPermission = errors.New("permission denied")
	// ErrNotOwner 表示调用者不在该命名空间的属主链上。
	ErrNotOwner = errors.New("not in owner chain")
	// ErrNoMember 表示 PID 不是该命名空间的成员。
	ErrNoMember = errors.New("no such member")
	// ErrMemberLimit 表示命名空间成员数已达上限。
	ErrMemberLimit = errors.New("member limit reached")
)

// NsKind 是命名空间类型。
type NsKind string

const (
	// NsUser 表示 user 命名空间，参与属主链。
	NsUser NsKind = "user"
	// NsPID 表示 pid 命名空间。
	NsPID NsKind = "pid"
	// NsMnt 表示 mount 命名空间。
	NsMnt NsKind = "mnt"
	// NsNet 表示 network 命名空间。
	NsNet NsKind = "net"
)

// NamespaceRef 是命名空间的类型与 inode 组合。
type NamespaceRef struct {
	Kind  NsKind
	Inode uint64
}

// NamespaceSpec 是一条命名空间登记信息。
type NamespaceSpec struct {
	Ref   NamespaceRef
	Owner NamespaceRef
}

// Caller 是发起 join 的进程上下文。
type Caller struct {
	PID     int
	UserNS  NamespaceRef
	Capable bool
}

// NamespaceInfo 是查询返回的命名空间信息。
type NamespaceInfo struct {
	Ref     NamespaceRef
	Owner   NamespaceRef
	Members int
}

// RegistryConfig 是注册表的容量配置。
type RegistryConfig struct {
	MaxMembers int
}

// NamespaceRecord 是一条可持久化的命名空间记录。
type NamespaceRecord struct {
	Ref     NamespaceRef
	Owner   NamespaceRef
	Members []int
}

// RegistryStats 汇总创建、加入、退出与回收计数。
type RegistryStats struct {
	Created    int
	Joined     int
	Exited     int
	Reclaimed  int
	Denied     int
	Namespaces int
	Members    int
}

// RegistryState 是注册表的可持久化快照。
type RegistryState struct {
	Version    int
	Namespaces map[string]NamespaceRecord
	Stats      RegistryStats
}

// NamespaceOwnerRegistry 登记命名空间成员并校验 user 命名空间属主链。
type NamespaceOwnerRegistry struct {
	cfg RegistryConfig
}

// NewNamespaceOwnerRegistry 按配置创建注册表。
func NewNamespaceOwnerRegistry(cfg RegistryConfig) *NamespaceOwnerRegistry {
	return &NamespaceOwnerRegistry{cfg: cfg}
}

// Create 登记一个命名空间。
func (r *NamespaceOwnerRegistry) Create(spec NamespaceSpec) error {
	return errNotImplemented
}

// Join 把一个进程加入指定命名空间。
func (r *NamespaceOwnerRegistry) Join(ref NamespaceRef, caller Caller) error {
	return errNotImplemented
}

// Exit 把一个进程从指定命名空间移除。
func (r *NamespaceOwnerRegistry) Exit(ref NamespaceRef, pid int) error {
	return errNotImplemented
}

// Lookup 查询命名空间信息。
func (r *NamespaceOwnerRegistry) Lookup(ref NamespaceRef) (NamespaceInfo, bool) {
	return NamespaceInfo{}, false
}

// Members 返回命名空间当前成员数。
func (r *NamespaceOwnerRegistry) Members(ref NamespaceRef) int {
	return 0
}

// Count 返回指定类型的活动命名空间数。
func (r *NamespaceOwnerRegistry) Count(kind NsKind) int {
	return 0
}

// Active 返回全部活动命名空间的成员总数。
func (r *NamespaceOwnerRegistry) Active() int {
	return 0
}

// Stats 返回创建、加入、退出与回收计数。
func (r *NamespaceOwnerRegistry) Stats() RegistryStats {
	return RegistryStats{}
}

// Snapshot 导出命名空间表与计数。
func (r *NamespaceOwnerRegistry) Snapshot() (RegistryState, error) {
	return RegistryState{}, errNotImplemented
}

// Restore 从快照恢复命名空间表与计数。
func (r *NamespaceOwnerRegistry) Restore(state RegistryState) error {
	return errNotImplemented
}
