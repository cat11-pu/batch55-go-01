package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示模式、路径或快照参数不符合约定。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownField 表示请求体里出现了当前模式没有登记的字段。
	ErrUnknownField = errors.New("unknown field")
	// ErrFieldReadOnly 表示更新模式下写到了只读字段。
	ErrFieldReadOnly = errors.New("field read only")
	// ErrAggregate 表示未知字段与只读字段同时出现。
	ErrAggregate = errors.New("aggregate reject")
)

// Mode 区分创建与更新两种字段映射。
type Mode int

const (
	// Create 是创建模式的字段白名单。
	Create Mode = iota
	// Update 是更新模式的字段白名单。
	Update
)

// Policy 是两套字段路径白名单与只读清单。
type Policy struct {
	Create   []string
	Update   []string
	ReadOnly []string
}

// GrantEntry 是一条登记过的字段路径。
type GrantEntry struct {
	Path     string
	ReadOnly bool
}

// Reject 汇总一次校验的两类问题。
type Reject struct {
	Unknown  []string
	ReadOnly []string
}

// GrantState 是字段登记表与计数的可持久化快照。
type GrantState struct {
	Version  int
	Create   []GrantEntry
	Update   []GrantEntry
	Checks   int
	Rejected int
}

// GrantStats 汇总两套白名单的条数与校验计数。
type GrantStats struct {
	CreatePaths int
	UpdatePaths int
	Checks      int
	Rejected    int
}

// FieldGrant 把请求体字段映射到实体时按模式校验字段路径。
type FieldGrant struct {
	policy Policy
}

// NewGrant 按策略载入两套字段路径白名单。
func NewGrant(policy Policy) *FieldGrant {
	return &FieldGrant{policy: policy}
}

// Check 按模式校验一组字段路径并聚合两类问题。
func (g *FieldGrant) Check(mode Mode, fields []string) (Reject, error) {
	return Reject{}, errNotImplemented
}

// Assignable 判断某个路径在指定模式下是否有登记。
func (g *FieldGrant) Assignable(mode Mode, path string) bool {
	return false
}

// ReadOnly 判断某个路径是否被登记为只读。
func (g *FieldGrant) ReadOnly(path string) bool {
	return false
}

// Unknown 返回两种模式都没有登记的字段。
func (g *FieldGrant) Unknown(fields []string) []string {
	return nil
}

// Register 在指定模式下登记一条字段路径。
func (g *FieldGrant) Register(mode Mode, path string, readOnly bool) error {
	return errNotImplemented
}

// Paths 返回指定模式下排序后的登记路径。
func (g *FieldGrant) Paths(mode Mode) []string {
	return nil
}

// Snapshot 导出登记表与计数。
func (g *FieldGrant) Snapshot() (GrantState, error) {
	return GrantState{}, errNotImplemented
}

// Restore 从快照恢复登记表与计数。
func (g *FieldGrant) Restore(s GrantState) error {
	return errNotImplemented
}

// Stats 返回两套白名单条数与校验计数。
func (g *FieldGrant) Stats() GrantStats {
	return GrantStats{}
}
