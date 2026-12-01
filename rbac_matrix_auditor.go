package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
func (e *CycleError) Error() string { return "" }

// Unwrap 让 errors.Is 能匹配 ErrCycle。
func (e *CycleError) Unwrap() error { return ErrCycle }

// RoleMatrix 维护角色继承与授权矩阵。
type RoleMatrix struct{}

// NewMatrix 创建空矩阵。
func NewMatrix() *RoleMatrix { return &RoleMatrix{} }

// AddRole 登记角色及其父角色。
func (m *RoleMatrix) AddRole(name string, inherits []string) error { return errNotImplemented }

// Grant 给角色直接授予权限。
func (m *RoleMatrix) Grant(role, resource, action string) error { return errNotImplemented }

// Deny 给角色直接配置拒绝权限。
func (m *RoleMatrix) Deny(role, resource, action string) error { return errNotImplemented }

// Effective 计算主体的有效权限。
func (m *RoleMatrix) Effective(subject Subject) ([]Perm, error) { return nil, errNotImplemented }

// Inherited 返回主体仅通过继承获得的权限。
func (m *RoleMatrix) Inherited(subject Subject) []Perm { return nil }

// Conflicts 汇总已复核主体中只经继承获得的权限组合。
func (m *RoleMatrix) Conflicts() []Conflict { return nil }

// Snapshot 导出矩阵快照。
func (m *RoleMatrix) Snapshot() (MatrixState, error) { return MatrixState{}, errNotImplemented }

// Restore 从快照恢复矩阵。
func (m *RoleMatrix) Restore(state MatrixState) error { return errNotImplemented }

// Stats 返回角色、授权与拒绝的数量。
func (m *RoleMatrix) Stats() MatrixStats { return MatrixStats{} }

// Roles 按名字升序返回角色表。
func (m *RoleMatrix) Roles() []string { return nil }

// HasRole 判断角色名是否已登记。
func (m *RoleMatrix) HasRole(name string) bool { return false }
