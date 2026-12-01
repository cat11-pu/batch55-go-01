package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数为空或取值越界。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidType 表示传播类型不受支持。
	ErrInvalidType = errors.New("invalid propagation type")
	// ErrMountExists 表示挂载 ID 或挂载路径已经登记。
	ErrMountExists = errors.New("mount already registered")
	// ErrNoMount 表示挂载点不存在。
	ErrNoMount = errors.New("no such mount")
	// ErrMountLimit 表示挂载点数量已达上限。
	ErrMountLimit = errors.New("mount limit reached")
	// ErrUnbindable 表示挂载点被标记为 unbindable，不参与任何传播。
	ErrUnbindable = errors.New("unbindable mount")
	// ErrDuplicateEvent 表示同一挂载 ID 的事件已经生效过。
	ErrDuplicateEvent = errors.New("duplicate mount event")
	// ErrNotAttached 表示该挂载 ID 不在挂载点上。
	ErrNotAttached = errors.New("mount not attached")
	// ErrMasterInvalid 表示 slave 的 master 挂载不合法。
	ErrMasterInvalid = errors.New("invalid master mount")
)

// PropType 是挂载点的传播类型。
type PropType string

const (
	// PropPrivate 表示私有挂载，不参与传播。
	PropPrivate PropType = "private"
	// PropShared 表示共享挂载，组内双向传播。
	PropShared PropType = "shared"
	// PropSlave 表示从属挂载，只接收 master 组的事件。
	PropSlave PropType = "slave"
	// PropUnbindable 表示不可绑定挂载，与外界完全隔离。
	PropUnbindable PropType = "unbindable"
)

// MountSpec 是一条挂载点登记信息。
type MountSpec struct {
	ID       uint64
	Name     string
	ParentID uint64
	Type     PropType
	MasterID uint64
}

// MountInfo 是查询返回的挂载点信息。
type MountInfo struct {
	ID       uint64
	Path     string
	Type     PropType
	Group    uint64
	MasterID uint64
	Receipts []uint64
}

// AttachRequest 描述一次在挂载点上发生的挂载事件。
type AttachRequest struct {
	PointID uint64
	MountID uint64
	Name    string
}

// DetachRequest 描述一次在挂载点上发生的卸载事件。
type DetachRequest struct {
	PointID uint64
	MountID uint64
}

// PeerTableConfig 是挂载表的容量配置。
type PeerTableConfig struct {
	MaxPoints int
}

// MountRecord 是一条可持久化的挂载点记录。
type MountRecord struct {
	ID       uint64
	Name     string
	ParentID uint64
	Type     PropType
	Group    uint64
	MasterID uint64
	Receipts []uint64
}

// PeerTableState 是挂载表的可持久化快照。
type PeerTableState struct {
	Version   int
	NextGroup uint64
	Points    map[uint64]MountRecord
	Events    int
}

// PropagationPeerTable 维护挂载点拓扑、peer group 与挂载事件的单向传播。
type PropagationPeerTable struct {
	cfg PeerTableConfig
}

// NewPropagationPeerTable 按配置创建挂载传播表。
func NewPropagationPeerTable(cfg PeerTableConfig) *PropagationPeerTable {
	return &PropagationPeerTable{cfg: cfg}
}

// AddMount 登记一个挂载点并确定它的 peer group 与 master 关系。
func (t *PropagationPeerTable) AddMount(spec MountSpec) error {
	return errNotImplemented
}

// Attach 在挂载点上记录一次挂载事件并返回收到传播的挂载点。
func (t *PropagationPeerTable) Attach(req AttachRequest) ([]uint64, error) {
	return nil, errNotImplemented
}

// Detach 从挂载点及其接收者上移除该挂载 ID。
func (t *PropagationPeerTable) Detach(req DetachRequest) ([]uint64, error) {
	return nil, errNotImplemented
}

// Bind 把一个挂载点复制到新的父挂载下，不复制子树。
func (t *PropagationPeerTable) Bind(sourceID, newID, parentID uint64, name string) error {
	return errNotImplemented
}

// RecursiveBind 连同子树一起复制挂载点。
func (t *PropagationPeerTable) RecursiveBind(sourceID, newID, parentID uint64, name string) error {
	return errNotImplemented
}

// SetType 修改挂载点的传播类型。
func (t *PropagationPeerTable) SetType(id uint64, propType PropType) error {
	return errNotImplemented
}

// Lookup 查询挂载点信息。
func (t *PropagationPeerTable) Lookup(id uint64) (MountInfo, bool) {
	return MountInfo{}, false
}

// PeerGroup 返回挂载点所属的 peer group。
func (t *PropagationPeerTable) PeerGroup(id uint64) uint64 {
	return 0
}

// Members 按挂载 ID 升序返回组内全部挂载点。
func (t *PropagationPeerTable) Members(group uint64) []uint64 {
	return nil
}

// Children 返回挂载点上记录的全部挂载 ID。
func (t *PropagationPeerTable) Children(id uint64) []uint64 {
	return nil
}

// Events 返回成功的挂载与卸载事件总数。
func (t *PropagationPeerTable) Events() int {
	return 0
}

// Snapshot 导出挂载表、组计数与事件计数。
func (t *PropagationPeerTable) Snapshot() (PeerTableState, error) {
	return PeerTableState{}, errNotImplemented
}

// Restore 从快照恢复挂载表。
func (t *PropagationPeerTable) Restore(state PeerTableState) error {
	return errNotImplemented
}
