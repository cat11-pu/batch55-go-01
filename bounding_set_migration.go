package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示掩码、代号或快照字段不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrCannotWiden 表示目标边界集超出了来源边界集。
	ErrCannotWiden = errors.New("cannot widen bounding set")
	// ErrUnknownSlot 表示槽位不存在或不是种子槽。
	ErrUnknownSlot = errors.New("unknown slot")
	// ErrUnknownGeneration 表示代号没有对应的待提交种子。
	ErrUnknownGeneration = errors.New("unknown generation")
	// ErrGenerationOrder 表示代号不是当前代的下一个。
	ErrGenerationOrder = errors.New("generation out of order")
	// ErrGenerationExists 表示该代已经有种子槽。
	ErrGenerationExists = errors.New("generation exists")
	// ErrNotReady 表示仍有子槽没有就绪。
	ErrNotReady = errors.New("generation not ready")
	// ErrEmptyGeneration 表示该代没有任何子槽。
	ErrEmptyGeneration = errors.New("empty generation")
	// ErrGenerationClosed 表示该代已经提交，不能再派生。
	ErrGenerationClosed = errors.New("generation closed")
	// ErrSeedGone 表示种子槽已退役，整代作废。
	ErrSeedGone = errors.New("seed retired")
)

// CapMask 是能力边界集的位掩码。
type CapMask uint32

const (
	// CapChown 允许修改文件属主。
	CapChown CapMask = 1 << iota
	// CapNetBindService 允许绑定低端口。
	CapNetBindService
	// CapSysAdmin 允许系统管理操作。
	CapSysAdmin
	// CapSetUID 允许切换用户。
	CapSetUID
	// CapKill 允许向任意进程发信号。
	CapKill
)

// SlotInfo 是一个能力槽位的状态。
type SlotInfo struct {
	ID         string
	Generation int
	Bounding   CapMask
	Seed       bool
	SeedID     string
	Ready      bool
}

// MigrationStats 汇总种子、派生、回收与提交计数。
type MigrationStats struct {
	Seeds         int
	Forks         int
	ForkRejects   int
	SlotReclaimed int
	Commits       int
	Ready         int
}

// MigrationSnapshot 是槽位、代际与计数的可持久化快照。
type MigrationSnapshot struct {
	Version int
	Wide    CapMask
	Current int
	NextSeq int
	Slots   []SlotInfo
	Aborted []int
	Stats   MigrationStats
}

// BoundingMigration 维护能力边界集收窄与代际提交。
type BoundingMigration struct{}

// NewBoundingMigration 用进程初始的宽边界集创建模块。
func NewBoundingMigration(wide CapMask) (*BoundingMigration, error) {
	return &BoundingMigration{}, errNotImplemented
}

// Seed 为下一代开一个种子槽，掩码不能超出宽边界集。
func (m *BoundingMigration) Seed(gen int, mask CapMask) (string, error) {
	return "", errNotImplemented
}

// Fork 从种子槽派生一个子槽，目标掩码必须是种子边界的子集。
func (m *BoundingMigration) Fork(seedID string, target CapMask) (string, error) {
	return "", errNotImplemented
}

// MarkReady 把子槽标记为就绪。
func (m *BoundingMigration) MarkReady(slotID string) error {
	return errNotImplemented
}

// Retire 退役一个槽位；退役种子槽会作废整代并回收子槽。
func (m *BoundingMigration) Retire(slotID string) error {
	return errNotImplemented
}

// Commit 提交一整代；种子不在位或子槽未就绪都会失败。
func (m *BoundingMigration) Commit(gen int) error {
	return errNotImplemented
}

// Bounding 返回槽位的边界集。
func (m *BoundingMigration) Bounding(slotID string) (CapMask, bool) {
	return 0, false
}

// Slots 返回全部槽位副本，按代际与种子优先排序。
func (m *BoundingMigration) Slots() []SlotInfo {
	return nil
}

// Current 返回当前已提交的代际。
func (m *BoundingMigration) Current() int {
	return 0
}

// Wide 返回进程初始的宽边界集。
func (m *BoundingMigration) Wide() CapMask {
	return 0
}

// Generation 返回某一代的种子槽标识。
func (m *BoundingMigration) Generation(gen int) (string, bool) {
	return "", false
}

// Stats 返回种子、派生、回收与提交计数。
func (m *BoundingMigration) Stats() MigrationStats {
	return MigrationStats{}
}

// Snapshot 导出槽位、代际与计数。
func (m *BoundingMigration) Snapshot() MigrationSnapshot {
	return MigrationSnapshot{}
}

// Restore 从快照恢复槽位、代际与计数。
func (m *BoundingMigration) Restore(snap MigrationSnapshot) error {
	return errNotImplemented
}
