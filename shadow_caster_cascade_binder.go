package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidCascade 表示级联编号、顺序或区间不合法。
	ErrInvalidCascade = errors.New("invalid cascade")
	// ErrInvalidCaster 表示投影体键为空或包围盒区间不合法。
	ErrInvalidCaster = errors.New("invalid caster")
	// ErrNotCovered 表示投影体没有落在任何级联范围内。
	ErrNotCovered = errors.New("caster not covered")
	// ErrUnknownCaster 表示投影体键没有登记。
	ErrUnknownCaster = errors.New("unknown caster")
	// ErrInvalidBudget 表示每级预算为负。
	ErrInvalidBudget = errors.New("invalid budget")
	// ErrInvalidSnapshot 表示快照版本或字段不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// Span 是一个闭区间。
type Span struct {
	Min, Max float64
}

// Box3 是光源空间的三轴包围盒。
type Box3 struct {
	X, Y, Depth Span
}

// Cascade 是一级级联的正交范围。
type Cascade struct {
	Index int
	X     Span
	Y     Span
	Depth Span
}

// Caster 是一个投影体。
type Caster struct {
	Key string
	Box Box3
}

// CascadeBinding 是一级级联上的投影体键列表。
type CascadeBinding struct {
	Cascade int
	Keys    []string
}

// PlanEntry 是一条提交计划。
type PlanEntry struct {
	Cascade  int
	Key      string
	DepthMax float64
}

// CascadeStats 是当前登记统计。
type CascadeStats struct {
	Cascades int
	Casters  int
	Bound    int
}

// BinderState 是级联、投影体与预算的快照。
type BinderState struct {
	Version  int
	Cascades []Cascade
	Casters  []Caster
	Budget   int
}

// CasterCascadeMap 计算投影体到级联的归属并生成提交计划。
type CasterCascadeMap struct {
	mu       sync.Mutex
	cascades []Cascade
	casters  map[string]Box3
	order    []string
	budget   int
	dropped  []string
}

// NewCasterCascadeMap 构造一个空绑定表。
func NewCasterCascadeMap() *CasterCascadeMap { return &CasterCascadeMap{} }

// SetCascades 替换级联范围。
func (m *CasterCascadeMap) SetCascades(cs []Cascade) error { return errNotImplemented }

// Cascades 返回当前级联范围。
func (m *CasterCascadeMap) Cascades() []Cascade { return nil }

// SubmitCaster 登记或更新一个投影体，返回覆盖位图。
func (m *CasterCascadeMap) SubmitCaster(c Caster) (uint64, error) {
	return 0, errNotImplemented
}

// Unregister 移除一个投影体。
func (m *CasterCascadeMap) Unregister(key string) error { return errNotImplemented }

// Bindings 返回每级级联上的投影体键列表。
func (m *CasterCascadeMap) Bindings() []CascadeBinding { return nil }

// Plan 生成按级联号、深度上界与键排序的提交计划。
func (m *CasterCascadeMap) Plan() ([]PlanEntry, error) { return nil, errNotImplemented }

// SetBudget 设置每级预算，0 表示不设上限。
func (m *CasterCascadeMap) SetBudget(n int) error { return errNotImplemented }

// Dropped 返回最近一次计划里被丢弃的键。
func (m *CasterCascadeMap) Dropped() []string { return nil }

// Invalidate 清空最近一次计划结果。
func (m *CasterCascadeMap) Invalidate() {}

// Snapshot 导出绑定表快照。
func (m *CasterCascadeMap) Snapshot() (BinderState, error) { return BinderState{}, errNotImplemented }

// Restore 从快照恢复绑定表。
func (m *CasterCascadeMap) Restore(st BinderState) error { return errNotImplemented }

// Stats 返回当前登记统计。
func (m *CasterCascadeMap) Stats() CascadeStats { return CascadeStats{} }
