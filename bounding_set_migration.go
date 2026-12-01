package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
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

const snapshotVersion = 1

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

type slotRecord struct {
	info SlotInfo
	seq  int
}

// BoundingMigration 维护能力边界集收窄与代际提交。
type BoundingMigration struct {
	mu      sync.Mutex
	wide    CapMask
	current int
	nextSeq int
	slots   map[string]*slotRecord
	seeds   map[int]string
	aborted map[int]struct{}
	stats   MigrationStats
}

// NewBoundingMigration 用进程初始的宽边界集创建模块。
func NewBoundingMigration(wide CapMask) (*BoundingMigration, error) {
	if wide == 0 {
		return nil, ErrInvalidInput
	}
	return &BoundingMigration{
		wide:    wide,
		slots:   make(map[string]*slotRecord),
		seeds:   make(map[int]string),
		aborted: make(map[int]struct{}),
	}, nil
}

// Seed 为下一代开一个种子槽，掩码不能超出宽边界集。
func (m *BoundingMigration) Seed(gen int, mask CapMask) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if gen <= 0 || mask == 0 {
		return "", ErrInvalidInput
	}
	if gen != m.current+1 {
		return "", ErrGenerationOrder
	}
	if _, ok := m.seeds[gen]; ok {
		return "", ErrGenerationExists
	}
	if _, aborted := m.aborted[gen]; aborted {
		return "", ErrGenerationExists
	}
	if mask&^m.wide != 0 {
		return "", ErrCannotWiden
	}

	id := fmt.Sprintf("g%d-seed", gen)
	if _, exists := m.slots[id]; exists {
		id = fmt.Sprintf("g%d-seed-%d", gen, m.nextSeq+1)
	}
	m.slots[id] = &slotRecord{
		info: SlotInfo{
			ID:         id,
			Generation: gen,
			Bounding:   mask,
			Seed:       true,
		},
		seq: m.nextSeq,
	}
	m.seeds[gen] = id
	m.stats.Seeds++
	return id, nil
}

// Fork 从种子槽派生一个子槽，目标掩码必须是种子边界的子集。
func (m *BoundingMigration) Fork(seedID string, target CapMask) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	seedRecord, ok := m.slots[seedID]
	if !ok || !seedRecord.info.Seed {
		return "", ErrUnknownSlot
	}
	seed := seedRecord.info
	if seed.Generation <= m.current {
		return "", ErrGenerationClosed
	}
	if target&^seed.Bounding != 0 {
		m.stats.ForkRejects++
		return "", ErrCannotWiden
	}

	m.nextSeq++
	childID := fmt.Sprintf("g%d-s%d", seed.Generation, m.nextSeq)
	for {
		if _, exists := m.slots[childID]; !exists {
			break
		}
		m.nextSeq++
		childID = fmt.Sprintf("g%d-s%d", seed.Generation, m.nextSeq)
	}

	child := SlotInfo{
		ID:         childID,
		Generation: seed.Generation,
		Bounding:   target,
		Seed:       false,
		SeedID:     seed.ID,
	}
	m.slots[childID] = &slotRecord{info: child, seq: m.nextSeq}
	m.stats.Forks++
	return childID, nil
}

// MarkReady 把子槽标记为就绪。
func (m *BoundingMigration) MarkReady(slotID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.slots[slotID]
	if !ok {
		return ErrUnknownSlot
	}
	if record.info.Seed {
		return ErrInvalidInput
	}
	if !record.info.Ready {
		record.info.Ready = true
		m.stats.Ready++
	}
	return nil
}

// Retire 退役一个槽位；退役种子槽会作废整代并回收子槽。
func (m *BoundingMigration) Retire(slotID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.slots[slotID]
	if !ok {
		return ErrUnknownSlot
	}

	generation := record.info.Generation
	if !record.info.Seed {
		delete(m.slots, slotID)
		m.stats.SlotReclaimed++
		return nil
	}

	var removed []string
	for id, candidate := range m.slots {
		if candidate.info.Generation == generation {
			removed = append(removed, id)
		}
	}
	for _, id := range removed {
		delete(m.slots, id)
		m.stats.SlotReclaimed++
	}
	delete(m.seeds, generation)
	m.aborted[generation] = struct{}{}
	return nil
}

// Commit 提交一整代；种子不在位或子槽未就绪都会失败。
func (m *BoundingMigration) Commit(gen int) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, aborted := m.aborted[gen]; aborted {
		return ErrSeedGone
	}
	if _, ok := m.seeds[gen]; !ok {
		return ErrUnknownGeneration
	}
	if gen != m.current+1 {
		return ErrGenerationOrder
	}

	var children []SlotInfo
	for _, record := range m.slots {
		if !record.info.Seed && record.info.Generation == gen {
			children = append(children, record.info)
		}
	}
	if len(children) == 0 {
		return ErrEmptyGeneration
	}
	for _, child := range children {
		if !child.Ready {
			return ErrNotReady
		}
	}

	m.current = gen
	m.stats.Commits++
	return nil
}

// Bounding 返回槽位的边界集。
func (m *BoundingMigration) Bounding(slotID string) (CapMask, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.slots[slotID]
	if !ok {
		return 0, false
	}
	return record.info.Bounding, true
}

// Slots 返回全部槽位副本，按代际与种子优先排序。
func (m *BoundingMigration) Slots() []SlotInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sortedSlotsLocked()
}

// Current 返回当前已提交的代际。
func (m *BoundingMigration) Current() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.current
}

// Wide 返回进程初始的宽边界集。
func (m *BoundingMigration) Wide() CapMask {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.wide
}

// Generation 返回某一代的种子槽标识。
func (m *BoundingMigration) Generation(gen int) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.seeds[gen]
	return id, ok
}

// Stats 返回种子、派生、回收与提交计数。
func (m *BoundingMigration) Stats() MigrationStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stats
}

// Snapshot 导出槽位、代际与计数。
func (m *BoundingMigration) Snapshot() MigrationSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()

	aborted := make([]int, 0, len(m.aborted))
	for gen := range m.aborted {
		aborted = append(aborted, gen)
	}
	sort.Ints(aborted)

	return MigrationSnapshot{
		Version: snapshotVersion,
		Wide:    m.wide,
		Current: m.current,
		NextSeq: m.nextSeq,
		Slots:   m.sortedSlotsLocked(),
		Aborted: aborted,
		Stats:   m.stats,
	}
}

// Restore 从快照恢复槽位、代际与计数。
func (m *BoundingMigration) Restore(snap MigrationSnapshot) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if snap.Version != snapshotVersion {
		return ErrInvalidInput
	}
	if snap.Current < 0 || snap.NextSeq < 0 {
		return ErrInvalidInput
	}

	seenIDs := make(map[string]struct{}, len(snap.Slots))
	seeds := make(map[int]string)
	records := make(map[string]*slotRecord, len(snap.Slots))
	for index, slot := range snap.Slots {
		if slot.ID == "" || slot.Generation <= 0 {
			return ErrInvalidInput
		}
		if slot.Bounding&^snap.Wide != 0 {
			return ErrInvalidInput
		}
		if _, duplicate := seenIDs[slot.ID]; duplicate {
			return ErrInvalidInput
		}
		seenIDs[slot.ID] = struct{}{}

		if slot.Seed {
			if _, exists := seeds[slot.Generation]; exists {
				return ErrInvalidInput
			}
			seeds[slot.Generation] = slot.ID
		}
		records[slot.ID] = &slotRecord{info: slot, seq: index}
	}

	for _, slot := range snap.Slots {
		if slot.Seed || slot.SeedID == "" {
			continue
		}
		parent, ok := records[slot.SeedID]
		if !ok || !parent.info.Seed || parent.info.Generation != slot.Generation {
			return ErrInvalidInput
		}
	}

	aborted := make(map[int]struct{}, len(snap.Aborted))
	for _, gen := range snap.Aborted {
		if gen <= 0 {
			return ErrInvalidInput
		}
		if _, hasSeed := seeds[gen]; hasSeed {
			return ErrInvalidInput
		}
		aborted[gen] = struct{}{}
	}

	m.wide = snap.Wide
	m.current = snap.Current
	m.nextSeq = snap.NextSeq
	m.stats = snap.Stats
	m.slots = records
	m.seeds = seeds
	m.aborted = aborted
	return nil
}

func (m *BoundingMigration) sortedSlotsLocked() []SlotInfo {
	records := make([]*slotRecord, 0, len(m.slots))
	for _, record := range m.slots {
		records = append(records, record)
	}
	sort.SliceStable(records, func(i, j int) bool {
		left := records[i].info
		right := records[j].info
		if left.Generation != right.Generation {
			return left.Generation < right.Generation
		}
		if left.Seed != right.Seed {
			return left.Seed
		}
		return records[i].seq < records[j].seq
	})

	slots := make([]SlotInfo, 0, len(records))
	for _, record := range records {
		slots = append(slots, record.info)
	}
	return slots
}
