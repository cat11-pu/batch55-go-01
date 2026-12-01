package task

import (
	"errors"
	"sort"
	"sync"
)

var (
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
	mu sync.Mutex

	maxComponents int
	components    []string
	componentBits map[string]uint64

	entities   map[uint32]*entityRecord
	archetypes map[uint64]map[uint32]*entityRecord

	freeSlots []FreeSlot
	nextIndex uint32
	nextSeq   uint64

	pendingCount int
	stats        StoreStats
}

type entityRecord struct {
	index   uint32
	gen     uint32
	mask    uint64
	seq     uint64
	pending bool
}

// NewArchetypeStore 校验配置并建立存储。
func NewArchetypeStore(cfg StoreConfig) (*ArchetypeStore, error) {
	if cfg.MaxComponents < 1 || cfg.MaxComponents > 64 {
		return nil, ErrInvalidConfig
	}
	return &ArchetypeStore{
		maxComponents: cfg.MaxComponents,
		componentBits: make(map[string]uint64),
		entities:      make(map[uint32]*entityRecord),
		archetypes:    make(map[uint64]map[uint32]*entityRecord),
		nextIndex:     1,
		nextSeq:       1,
	}, nil
}

// RegisterComponent 注册组件名并返回它对应的位。
func (s *ArchetypeStore) RegisterComponent(name string) (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if name == "" {
		return 0, ErrInvalidInput
	}
	if bit, ok := s.componentBits[name]; ok {
		return bit, nil
	}
	if len(s.components) >= s.maxComponents {
		return 0, ErrTooManyComponents
	}

	bit := uint64(1) << uint(len(s.components))
	s.components = append(s.components, name)
	s.componentBits[name] = bit
	return bit, nil
}

// ComponentBit 查询已注册组件的位。
func (s *ArchetypeStore) ComponentBit(name string) (uint64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	bit, ok := s.componentBits[name]
	return bit, ok
}

// ComponentCount 返回已注册组件数量。
func (s *ArchetypeStore) ComponentCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return len(s.components)
}

// ComponentNames 返回按位顺序排列的组件名副本。
func (s *ArchetypeStore) ComponentNames() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]string(nil), s.components...)
}

// Create 按组件掩码创建实体。
func (s *ArchetypeStore) Create(mask uint64) (EntityHandle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.validMask(mask) {
		return EntityHandle{}, ErrUnknownComponent
	}

	var (
		index uint32
		gen   uint32
	)
	if len(s.freeSlots) > 0 {
		last := len(s.freeSlots) - 1
		slot := s.freeSlots[last]
		s.freeSlots = s.freeSlots[:last]
		index = slot.Index
		gen = slot.Gen + 1
	} else {
		index = s.nextIndex
		s.nextIndex++
		gen = 1
	}

	rec := &entityRecord{
		index: index,
		gen:   gen,
		mask:  mask,
		seq:   s.nextSeq,
	}
	s.nextSeq++
	s.entities[index] = rec
	s.bucket(mask)[index] = rec
	s.stats.Created++

	return EntityHandle{Index: index, Gen: gen}, nil
}

// AddComponent 给实体加组件并迁移原型。
func (s *ArchetypeStore) AddComponent(h EntityHandle, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	bit, ok := s.componentBits[name]
	if !ok {
		return ErrUnknownComponent
	}
	rec, ok := s.liveEntity(h)
	if !ok {
		return ErrDeadEntity
	}
	if rec.mask&bit != 0 {
		return ErrDuplicateComponent
	}

	s.move(rec, rec.mask|bit)
	return nil
}

// RemoveComponent 从实体删组件并迁移原型。
func (s *ArchetypeStore) RemoveComponent(h EntityHandle, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	bit, ok := s.componentBits[name]
	if !ok {
		return ErrUnknownComponent
	}
	rec, ok := s.liveEntity(h)
	if !ok {
		return ErrDeadEntity
	}
	if rec.mask&bit == 0 {
		return ErrNoComponent
	}

	s.move(rec, rec.mask&^bit)
	return nil
}

// HasComponent 判断实体是否持有某个组件。
func (s *ArchetypeStore) HasComponent(h EntityHandle, name string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	bit, ok := s.componentBits[name]
	if !ok {
		return false, ErrUnknownComponent
	}
	rec, ok := s.liveEntity(h)
	if !ok {
		return false, ErrDeadEntity
	}
	return rec.mask&bit != 0, nil
}

// Query 返回包含掩码全部位的实体，按创建顺序排列。
func (s *ArchetypeStore) Query(mask uint64) ([]EntityHandle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.validMask(mask) {
		return nil, ErrUnknownComponent
	}
	return s.queryLocked(mask), nil
}

// QueryByComponents 按组件名查询实体。
func (s *ArchetypeStore) QueryByComponents(names ...string) ([]EntityHandle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var mask uint64
	for _, name := range names {
		bit, ok := s.componentBits[name]
		if !ok {
			return nil, ErrUnknownComponent
		}
		mask |= bit
	}
	return s.queryLocked(mask), nil
}

// ArchetypeCount 返回掩码完全相同的实体数量。
func (s *ArchetypeStore) ArchetypeCount(mask uint64) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.validMask(mask) {
		return 0
	}
	return len(s.archetypes[mask])
}

// Destroy 标记实体在本帧末销毁。
func (s *ArchetypeStore) Destroy(h EntityHandle) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.liveEntity(h)
	if !ok {
		return ErrDeadEntity
	}
	rec.pending = true
	s.pendingCount++
	return nil
}

// Flush 冲刷本帧的销毁命令。
func (s *ArchetypeStore) Flush() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	pending := make([]*entityRecord, 0, s.pendingCount)
	for _, rec := range s.entities {
		if rec.pending {
			pending = append(pending, rec)
		}
	}
	sort.Slice(pending, func(i, j int) bool {
		return pending[i].seq < pending[j].seq
	})

	for _, rec := range pending {
		bucket := s.archetypes[rec.mask]
		delete(bucket, rec.index)
		if len(bucket) == 0 {
			delete(s.archetypes, rec.mask)
		}
		delete(s.entities, rec.index)
		s.freeSlots = append(s.freeSlots, FreeSlot{
			Index: rec.index,
			Gen:   rec.gen,
		})
	}

	removed := len(pending)
	s.pendingCount = 0
	s.stats.Destroyed += removed
	s.stats.Flushes++
	return removed
}

// Alive 判断句柄当前是否存活。
func (s *ArchetypeStore) Alive(h EntityHandle) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, ok := s.liveEntity(h)
	return ok
}

// Stats 返回累计统计副本。
func (s *ArchetypeStore) Stats() StoreStats {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.stats
}

// Metrics 返回当前状态读数。
func (s *ArchetypeStore) Metrics() StoreMetrics {
	s.mu.Lock()
	defer s.mu.Unlock()

	return StoreMetrics{
		Entities:   len(s.entities),
		Alive:      len(s.entities) - s.pendingCount,
		Pending:    s.pendingCount,
		Archetypes: len(s.archetypes),
	}
}

// Snapshot 输出一份存储快照。
func (s *ArchetypeStore) Snapshot() StoreSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()

	entities := make([]*entityRecord, 0, len(s.entities))
	for _, rec := range s.entities {
		entities = append(entities, rec)
	}
	sort.Slice(entities, func(i, j int) bool {
		return entities[i].seq < entities[j].seq
	})

	state := StoreState{
		Components: append([]string(nil), s.components...),
		Entities:   make([]EntityState, 0, len(entities)),
		FreeSlots:  append([]FreeSlot(nil), s.freeSlots...),
		NextIndex:  s.nextIndex,
		NextSeq:    s.nextSeq,
	}
	for _, rec := range entities {
		state.Entities = append(state.Entities, EntityState{
			Index:   rec.index,
			Gen:     rec.gen,
			Mask:    rec.mask,
			Pending: rec.pending,
			Seq:     rec.seq,
		})
	}
	return StoreSnapshot{
		Version: 1,
		State:   state,
		Stats:   s.stats,
	}
}

// Restore 用快照替换存储状态。
func (s *ArchetypeStore) Restore(snap StoreSnapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if snap.Version != 1 {
		return ErrInvalidSnapshot
	}
	if len(snap.State.Components) > s.maxComponents {
		return ErrInvalidSnapshot
	}

	names := make([]string, len(snap.State.Components))
	bits := make(map[string]uint64, len(names))
	for i, name := range snap.State.Components {
		if name == "" {
			return ErrInvalidSnapshot
		}
		if _, exists := bits[name]; exists {
			return ErrInvalidSnapshot
		}
		names[i] = name
		bits[name] = uint64(1) << uint(i)
	}
	allowed := uint64(0)
	if len(names) == 64 {
		allowed = ^uint64(0)
	} else if len(names) > 0 {
		allowed = (uint64(1) << uint(len(names))) - 1
	}

	entities := make(map[uint32]*entityRecord, len(snap.State.Entities))
	archetypes := make(map[uint64]map[uint32]*entityRecord)
	var (
		previousSeq uint64
		maxIndex    uint32
		pending     int
	)
	for _, state := range snap.State.Entities {
		if state.Index == 0 || state.Gen == 0 || state.Seq == 0 {
			return ErrInvalidSnapshot
		}
		if state.Seq <= previousSeq {
			return ErrInvalidSnapshot
		}
		if state.Mask&^allowed != 0 {
			return ErrInvalidSnapshot
		}
		if _, exists := entities[state.Index]; exists {
			return ErrInvalidSnapshot
		}

		rec := &entityRecord{
			index:   state.Index,
			gen:     state.Gen,
			mask:    state.Mask,
			seq:     state.Seq,
			pending: state.Pending,
		}
		entities[rec.index] = rec
		bucket := archetypes[rec.mask]
		if bucket == nil {
			bucket = make(map[uint32]*entityRecord)
			archetypes[rec.mask] = bucket
		}
		bucket[rec.index] = rec
		previousSeq = rec.seq
		if rec.pending {
			pending++
		}
		if rec.index > maxIndex {
			maxIndex = rec.index
		}
	}

	freeSlots := make([]FreeSlot, len(snap.State.FreeSlots))
	freeSeen := make(map[uint32]bool, len(freeSlots))
	for i, slot := range snap.State.FreeSlots {
		if slot.Index == 0 || slot.Gen == 0 || freeSeen[slot.Index] {
			return ErrInvalidSnapshot
		}
		if _, exists := entities[slot.Index]; exists {
			return ErrInvalidSnapshot
		}
		freeSlots[i] = slot
		freeSeen[slot.Index] = true
		if slot.Index > maxIndex {
			maxIndex = slot.Index
		}
	}

	if snap.State.NextIndex <= maxIndex {
		return ErrInvalidSnapshot
	}
	if snap.State.NextSeq <= previousSeq {
		return ErrInvalidSnapshot
	}

	s.components = names
	s.componentBits = bits
	s.entities = entities
	s.archetypes = archetypes
	s.freeSlots = freeSlots
	s.nextIndex = snap.State.NextIndex
	s.nextSeq = snap.State.NextSeq
	s.pendingCount = pending
	s.stats = snap.Stats
	return nil
}

func (s *ArchetypeStore) validMask(mask uint64) bool {
	if len(s.components) == 64 {
		return true
	}
	allowed := uint64(0)
	if len(s.components) > 0 {
		allowed = (uint64(1) << uint(len(s.components))) - 1
	}
	return mask&^allowed == 0
}

func (s *ArchetypeStore) bucket(mask uint64) map[uint32]*entityRecord {
	bucket := s.archetypes[mask]
	if bucket == nil {
		bucket = make(map[uint32]*entityRecord)
		s.archetypes[mask] = bucket
	}
	return bucket
}

func (s *ArchetypeStore) liveEntity(h EntityHandle) (*entityRecord, bool) {
	rec, ok := s.entities[h.Index]
	if !ok || rec.gen != h.Gen || rec.pending {
		return nil, false
	}
	return rec, true
}

func (s *ArchetypeStore) move(rec *entityRecord, mask uint64) {
	oldBucket := s.archetypes[rec.mask]
	delete(oldBucket, rec.index)
	if len(oldBucket) == 0 {
		delete(s.archetypes, rec.mask)
	}

	rec.mask = mask
	s.bucket(mask)[rec.index] = rec
	s.stats.Migrations++
}

func (s *ArchetypeStore) queryLocked(mask uint64) []EntityHandle {
	matches := make([]*entityRecord, 0)
	for bucketMask, bucket := range s.archetypes {
		if bucketMask&mask != mask {
			continue
		}
		for _, rec := range bucket {
			matches = append(matches, rec)
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		return matches[i].seq < matches[j].seq
	})

	handles := make([]EntityHandle, len(matches))
	for i, rec := range matches {
		handles[i] = EntityHandle{Index: rec.index, Gen: rec.gen}
	}
	return handles
}
