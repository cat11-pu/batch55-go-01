package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示入参为空或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDuplicateBlast 表示爆炸标识重复。
	ErrDuplicateBlast = errors.New("duplicate blast")
	// ErrUnknownBlast 表示爆炸标识没有登记。
	ErrUnknownBlast = errors.New("unknown blast")
	// ErrDuplicateTarget 表示目标已经在本次爆炸里。
	ErrDuplicateTarget = errors.New("duplicate target")
	// ErrUnknownTarget 表示目标不在本次爆炸里。
	ErrUnknownTarget = errors.New("unknown target")
	// ErrAlreadyResolved 表示本次爆炸已经结算过。
	ErrAlreadyResolved = errors.New("already resolved")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// Vec3 是三维坐标。
type Vec3 struct {
	X float64
	Y float64
	Z float64
}

// BlastPlane 是一张无限大的遮挡平面。
type BlastPlane struct {
	Normal Vec3
	Offset float64
}

// TargetSpec 是一次爆炸里的目标包围球。
type TargetSpec struct {
	UnitID string
	Team   string
	Center Vec3
	Radius float64
}

// BlastEntry 是一个目标的结算条目。
type BlastEntry struct {
	UnitID   string
	Team     string
	Distance int64
	Coeff    int
	Occluded bool
	Damage   int64
}

// BlastReport 是一次爆炸的结算报告。
type BlastReport struct {
	BlastID     string
	Affected    int
	Entries     []BlastEntry
	TotalDamage int64
}

// BlastConfig 保存爆炸结算的静态配置。
type BlastConfig struct {
	BaseDamage   int64
	FriendlyFire bool
}

// BlastStats 是累计统计。
type BlastStats struct {
	Blasts   int
	Resolved int
	Targets  int
	Immune   int
}

// BlastState 是可持久化的单次爆炸状态。
type BlastState struct {
	Version  int
	BlastID  string
	Caster   string
	Team     string
	Center   Vec3
	Radius   float64
	Targets  []TargetSpec
	Blockers []BlastPlane
	Resolved bool
	Report   BlastReport
}

// BlastWave 管理范围爆炸的目标、遮挡与结算。
type BlastWave struct {
	mu sync.Mutex
}

// NewBlastWave 创建一张空的爆炸表。
func NewBlastWave(cfg BlastConfig) *BlastWave {
	return &BlastWave{}
}

// RegisterBlast 登记一次爆炸。
func (w *BlastWave) RegisterBlast(blastID, caster, team string, center Vec3, radius float64) error {
	return errNotImplemented
}

// AddTarget 往一次爆炸里加入一个目标包围球。
func (w *BlastWave) AddTarget(blastID, unitID, team string, center Vec3, radius float64) error {
	return errNotImplemented
}

// AddBlocker 往一次爆炸里加入一张遮挡平面。
func (w *BlastWave) AddBlocker(blastID string, plane BlastPlane) error {
	return errNotImplemented
}

// SetImmune 设置一个单位是否免疫范围伤害。
func (w *BlastWave) SetImmune(unitID string, immune bool) error {
	return errNotImplemented
}

// RemoveTarget 从一次爆炸里移除目标。
func (w *BlastWave) RemoveTarget(blastID, unitID string) error {
	return errNotImplemented
}

// Resolve 结算一次爆炸并返回报告。
func (w *BlastWave) Resolve(blastID string) (BlastReport, error) {
	return BlastReport{}, errNotImplemented
}

// Falloff 返回给定有效距离的伤害系数百分比。
func (w *BlastWave) Falloff(distance int64) int {
	return 0
}

// Snapshot 导出一次爆炸的目标、遮挡与报告。
func (w *BlastWave) Snapshot(blastID string) (BlastState, error) {
	return BlastState{}, errNotImplemented
}

// Restore 从快照恢复一次爆炸。
func (w *BlastWave) Restore(blastID string, st BlastState) error {
	return errNotImplemented
}

// Stats 返回爆炸与结算计数。
func (w *BlastWave) Stats() BlastStats {
	return BlastStats{}
}
