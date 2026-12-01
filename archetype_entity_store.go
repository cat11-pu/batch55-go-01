package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidConfig 表示组件位宽配置不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidInput 表示组件名为空等非法入参。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownComponent 表示组件未注册或掩码里带了未注册的位。
	ErrUnknownComponent = errors.New("unknown component")
	// ErrTooManyComponents 表示组件数量超过配置的位宽。
	ErrTooManyComponents = errors.New("too many components")
	// ErrDuplicateComponent 表示实体已经持有该组件。
	ErrDuplicateComponent = errors.New("duplicate component")
	// ErrNoComponent 表示实体没有该组件。
	ErrNoComponent = errors.New("no component")
	// ErrDeadEntity 表示句柄对应的实体已经销毁或从未存在。
	ErrDeadEntity = errors.New("dead entity")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// StoreConfig 是原型存储的静态配置。
type StoreConfig struct {
	MaxComponents int
}

// EntityHandle 是实体句柄，由自增序号与代号组成。
type EntityHandle struct {
	Index uint32
	Gen   uint32
}

// StoreStats 是累计统计。
type StoreStats struct {
	Created    int
	Destroyed  int
	Migrations int
	Flushes    int
}

// StoreMetrics 是当前状态读数。
type StoreMetrics struct {
	Entities   int
	Alive      int
	Pending    int
	Archetypes int
}

// EntityState 是快照里的单个实体。
type EntityState struct {
	Index   uint32
	Gen     uint32
	Mask    uint64
	Pending bool
	Seq     uint64
}

// FreeSlot 是被回收的序号及其最近一次代号。
type FreeSlot struct {
	Index uint32
	Gen   uint32
}

// StoreState 是快照里的存储状态。
type StoreState struct {
	Components []string
	Entities   []EntityState
	FreeSlots  []FreeSlot
	NextIndex  uint32
	NextSeq    uint64
}

// StoreSnapshot 是一份原型存储快照。
type StoreSnapshot struct {
	Version int
	State   StoreState
	Stats   StoreStats
}

// ArchetypeStore 按组件掩码把实体分进不同原型。
type ArchetypeStore struct {
	mu  sync.Mutex
	cfg StoreConfig
}

// NewArchetypeStore 校验配置并建立存储。
func NewArchetypeStore(cfg StoreConfig) (*ArchetypeStore, error) {
	return nil, errNotImplemented
}

// RegisterComponent 注册组件名并返回它对应的位。
func (s *ArchetypeStore) RegisterComponent(name string) (uint64, error) {
	return 0, errNotImplemented
}

// ComponentBit 查询已注册组件的位。
func (s *ArchetypeStore) ComponentBit(name string) (uint64, bool) { return 0, false }

// ComponentCount 返回已注册组件数量。
func (s *ArchetypeStore) ComponentCount() int { return 0 }

// ComponentNames 返回按位顺序排列的组件名副本。
func (s *ArchetypeStore) ComponentNames() []string { return nil }

// Create 按组件掩码创建实体。
func (s *ArchetypeStore) Create(mask uint64) (EntityHandle, error) {
	return EntityHandle{}, errNotImplemented
}

// AddComponent 给实体加组件并迁移原型。
func (s *ArchetypeStore) AddComponent(h EntityHandle, name string) error { return errNotImplemented }

// RemoveComponent 从实体删组件并迁移原型。
func (s *ArchetypeStore) RemoveComponent(h EntityHandle, name string) error { return errNotImplemented }

// HasComponent 判断实体是否持有某个组件。
func (s *ArchetypeStore) HasComponent(h EntityHandle, name string) (bool, error) {
	return false, errNotImplemented
}

// Query 返回包含掩码全部位的实体，按创建顺序排列。
func (s *ArchetypeStore) Query(mask uint64) ([]EntityHandle, error) { return nil, errNotImplemented }

// QueryByComponents 按组件名查询实体。
func (s *ArchetypeStore) QueryByComponents(names ...string) ([]EntityHandle, error) {
	return nil, errNotImplemented
}

// ArchetypeCount 返回掩码完全相同的实体数量。
func (s *ArchetypeStore) ArchetypeCount(mask uint64) int { return 0 }

// Destroy 标记实体在本帧末销毁。
func (s *ArchetypeStore) Destroy(h EntityHandle) error { return errNotImplemented }

// Flush 冲刷本帧的销毁命令。
func (s *ArchetypeStore) Flush() int { return 0 }

// Alive 判断句柄当前是否存活。
func (s *ArchetypeStore) Alive(h EntityHandle) bool { return false }

// Stats 返回累计统计副本。
func (s *ArchetypeStore) Stats() StoreStats { return StoreStats{} }

// Metrics 返回当前状态读数。
func (s *ArchetypeStore) Metrics() StoreMetrics { return StoreMetrics{} }

// Snapshot 输出一份存储快照。
func (s *ArchetypeStore) Snapshot() StoreSnapshot { return StoreSnapshot{} }

// Restore 用快照替换存储状态。
func (s *ArchetypeStore) Restore(snap StoreSnapshot) error { return errNotImplemented }
