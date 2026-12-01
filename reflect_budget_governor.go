package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示入参为空或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDuplicateUnit 表示单位已经登记过。
	ErrDuplicateUnit = errors.New("duplicate unit")
	// ErrUnknownUnit 表示单位没有登记。
	ErrUnknownUnit = errors.New("unknown unit")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// DefaultWindowMS 是反伤额度窗口的固定长度。
const DefaultWindowMS int64 = 1000

// ThornConfig 保存反伤结算的静态配置。
type ThornConfig struct {
	WindowMS int64
}

// ThornUnit 描述一个单位的反伤比例与每秒额度。
type ThornUnit struct {
	ID        string
	Ratio     float64
	CapPerSec int64
}

// ThornWindow 是一个受击目标与伤害来源二元组的窗口状态。
type ThornWindow struct {
	Target     string
	Source     string
	Start      int64
	Used       int64
	Suppressed int64
}

// ThornState 是可持久化的反伤状态。
type ThornState struct {
	Version int
	Units   map[string]ThornUnit
	Windows []ThornWindow
	Stats   ThornStats
}

// ThornStats 是累计统计。
type ThornStats struct {
	Hits       int64
	Reflected  int64
	Suppressed int64
	Windows    int
}

// ReflectResult 是一次受击的反伤结果。
type ReflectResult struct {
	Target         string
	Source         string
	Damage         int64
	Reflect        int64
	Suppressed     int64
	Depth          int
	WindowStart    int64
	WindowUsed     int64
	WindowSuppress int64
}

// ThornBudget 维护反伤额度并按受击目标与来源二元组记账。
type ThornBudget struct {
	mu sync.Mutex
}

// NewThornBudget 创建一张空的反伤额度表。
func NewThornBudget(cfg ThornConfig) *ThornBudget {
	return &ThornBudget{}
}

// RegisterUnit 登记单位的反伤比例与每秒额度。
func (b *ThornBudget) RegisterUnit(id string, ratio float64, capPerSec int64) error {
	return errNotImplemented
}

// SetCap 修改单位每秒额度，窗口内已用额度保持不变。
func (b *ThornBudget) SetCap(unitID string, capPerSec int64) error {
	return errNotImplemented
}

// RemoveUnit 移除单位及其作为受击目标的窗口。
func (b *ThornBudget) RemoveUnit(unitID string) error {
	return errNotImplemented
}

// Hit 结算一次受击产生的反伤。
func (b *ThornBudget) Hit(target, source string, damage, now int64) (ReflectResult, error) {
	return ReflectResult{}, errNotImplemented
}

// WindowUsed 返回二元组在窗口内已用的反伤额度。
func (b *ThornBudget) WindowUsed(target, source string) int64 {
	return 0
}

// Suppressed 返回二元组累计被削掉的反伤量。
func (b *ThornBudget) Suppressed(target, source string) int64 {
	return 0
}

// ResetWindow 清空一个二元组的窗口。
func (b *ThornBudget) ResetWindow(target, source string) error {
	return errNotImplemented
}

// Snapshot 导出单位、窗口与统计。
func (b *ThornBudget) Snapshot() (ThornState, error) {
	return ThornState{}, errNotImplemented
}

// Restore 从快照恢复单位、窗口与统计。
func (b *ThornBudget) Restore(st ThornState) error {
	return errNotImplemented
}

// Stats 返回累计统计。
func (b *ThornBudget) Stats() ThornStats {
	return ThornStats{}
}
