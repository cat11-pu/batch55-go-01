package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	// ErrInvalidInput 表示线程号、字数或参数越界。
	ErrInvalidInput = errors.New("invalid input")
	// ErrWordExists 表示该互斥字已经登记。
	ErrWordExists = errors.New("word already registered")
	// ErrNoWord 表示互斥字不存在。
	ErrNoWord = errors.New("no such word")
	// ErrHeld 表示互斥字已经被某个线程持有。
	ErrHeld = errors.New("word already owned")
	// ErrNotOwner 表示调用线程不是该字的属主。
	ErrNotOwner = errors.New("not the owner")
	// ErrNotWaiter 表示调用线程不是被退出放行的等待者。
	ErrNotWaiter = errors.New("not the awoken waiter")
	// ErrNoWaiters 表示等待队列为空。
	ErrNoWaiters = errors.New("no waiters")
	// ErrQueueFull 表示等待队列已达上限。
	ErrQueueFull = errors.New("wait queue full")
	// ErrWordLimit 表示互斥字数量已达上限。
	ErrWordLimit = errors.New("word limit reached")
	// ErrValueMismatch 表示字当前值与期望值不一致。
	ErrValueMismatch = errors.New("value mismatch")
	// ErrNoOwnerDied 表示字上没有属主已死标记。
	ErrNoOwnerDied = errors.New("no owner died flag")
	// ErrAlreadyRegistered 表示该字已经在线程的健壮链上。
	ErrAlreadyRegistered = errors.New("word already in robust list")
)

const (
	// OwnerDiedBit 是字里的属主已死标记位。
	OwnerDiedBit uint32 = 1 << 30
	// OwnerMask 取出低 30 位的属主线程号。
	OwnerMask uint32 = OwnerDiedBit - 1
	// highBit 是不允许使用的第 31 位。
	highBit uint32 = 1 << 31
	// validValueMask 是初始值允许使用的低 31 位。
	validValueMask = highBit - 1
	// snapshotVersion 是快照支持的唯一版本号。
	snapshotVersion = 1
)

// FutexConfig 是字表与等待队列的容量配置。
type FutexConfig struct {
	MaxWords   int
	MaxWaiters int
}

// WordInfo 是查询返回的互斥字状态。
type WordInfo struct {
	ID        uint64
	Value     uint32
	Owner     int
	OwnerDied bool
	Waiters   []int
}

// FutexStats 汇总字表的动作计数。
type FutexStats struct {
	Words      int
	Acquires   int
	Waits      int
	Wakes      int
	Takeovers  int
	Confirms   int
	Exits      int
	Marked     int
	Skipped    int
	Requeues   int
	Mismatches int
}

// WordRecord 是一条可持久化的互斥字记录。
type WordRecord struct {
	ID      uint64
	Value   uint32
	Waiters []int
	Awoken  int
}

// FutexSnapshot 是字表的可持久化快照。
type FutexSnapshot struct {
	Version int
	Words   map[uint64]WordRecord
	Chains  map[int][]uint64
	Stats   FutexStats
}

// RobustFutexTable 维护互斥字的值、等待队列与线程健壮链。
type RobustFutexTable struct {
	mu     sync.Mutex
	cfg    FutexConfig
	words  map[uint64]*wordEntry
	chains map[int][]uint64
	stats  FutexStats
}

// wordEntry 是单个互斥字的完整可变状态。
type wordEntry struct {
	value   uint32
	waiters []int
	awoken  int
}

// NewRobustFutexTable 按配置创建互斥字表。
func NewRobustFutexTable(cfg FutexConfig) *RobustFutexTable {
	return &RobustFutexTable{
		cfg:    cfg,
		words:  make(map[uint64]*wordEntry),
		chains: make(map[int][]uint64),
	}
}

// validTID 校验线程号落在 1 到 OwnerMask 之间。
func validTID(tid int) bool {
	return tid >= 1 && uint32(tid) <= OwnerMask
}

// containsTID 判断线程是否已经在队列里。
func containsTID(waiters []int, tid int) bool {
	for _, waiter := range waiters {
		if waiter == tid {
			return true
		}
	}
	return false
}

// containsWord 判断字 ID 是否已经在线程的健壮链上。
func containsWord(chain []uint64, id uint64) bool {
	for _, wordID := range chain {
		if wordID == id {
			return true
		}
	}
	return false
}

// RegisterWord 登记一个互斥字并写入初始值。
func (t *RobustFutexTable) RegisterWord(id uint64, initial uint32) error {
	if id == 0 || initial&^validValueMask != 0 {
		return ErrInvalidInput
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, exists := t.words[id]; exists {
		return ErrWordExists
	}
	if t.cfg.MaxWords > 0 && len(t.words) >= t.cfg.MaxWords {
		return ErrWordLimit
	}
	t.words[id] = &wordEntry{value: initial}
	t.stats.Words = len(t.words)
	return nil
}

// Acquire 让线程取得一个空闲字的所有权。
func (t *RobustFutexTable) Acquire(id uint64, tid int) error {
	if !validTID(tid) {
		return ErrInvalidInput
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	entry, ok := t.words[id]
	if !ok {
		return ErrNoWord
	}
	if entry.value&OwnerMask != 0 {
		return ErrHeld
	}
	entry.value = uint32(tid)
	entry.awoken = 0
	t.stats.Acquires++
	return nil
}

// Wait 在字当前值等于期望值时把线程挂到队列尾部。
func (t *RobustFutexTable) Wait(id uint64, tid int, expected uint32) error {
	if !validTID(tid) {
		return ErrInvalidInput
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	entry, ok := t.words[id]
	if !ok {
		return ErrNoWord
	}
	if entry.value != expected {
		t.stats.Mismatches++
		return ErrValueMismatch
	}
	if len(entry.waiters) >= t.cfg.MaxWaiters {
		return ErrQueueFull
	}
	if entry.value&OwnerMask == uint32(tid) {
		return ErrHeld
	}
	if containsTID(entry.waiters, tid) {
		return ErrInvalidInput
	}
	entry.waiters = append(entry.waiters, tid)
	t.stats.Waits++
	return nil
}

// Wake 按先来后到唤醒队首的一个等待者并返回它的线程号。
func (t *RobustFutexTable) Wake(id uint64) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	entry, ok := t.words[id]
	if !ok {
		return 0, ErrNoWord
	}
	if len(entry.waiters) == 0 {
		return 0, ErrNoWaiters
	}
	tid := entry.waiters[0]
	entry.waiters = entry.waiters[1:]
	t.stats.Wakes++
	return tid, nil
}

// Requeue 把源队列最老的若干个等待者接到目标队列尾部。
func (t *RobustFutexTable) Requeue(srcID, dstID uint64, count int, expected uint32) (int, error) {
	if count <= 0 || srcID == dstID {
		return 0, ErrInvalidInput
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	src, ok := t.words[srcID]
	if !ok {
		return 0, ErrNoWord
	}
	dst, ok := t.words[dstID]
	if !ok {
		return 0, ErrNoWord
	}
	if src.value != expected {
		t.stats.Mismatches++
		return 0, ErrValueMismatch
	}
	move := count
	if move > len(src.waiters) {
		move = len(src.waiters)
	}
	if move == 0 {
		return 0, nil
	}
	if len(dst.waiters)+move > t.cfg.MaxWaiters {
		return 0, ErrQueueFull
	}
	moved := append([]int(nil), src.waiters[:move]...)
	dst.waiters = append(dst.waiters, moved...)
	src.waiters = src.waiters[move:]
	t.stats.Requeues++
	return move, nil
}

// Takeover 让被退出放行的等待者接管字的所有权。
func (t *RobustFutexTable) Takeover(id uint64, tid int) error {
	if !validTID(tid) {
		return ErrInvalidInput
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	entry, ok := t.words[id]
	if !ok {
		return ErrNoWord
	}
	if entry.awoken != tid {
		return ErrNotWaiter
	}
	entry.value = OwnerDiedBit | uint32(tid)
	entry.awoken = 0
	t.stats.Takeovers++
	return nil
}

// Confirm 由属主确认共享状态一致并清除属主已死标记。
func (t *RobustFutexTable) Confirm(id uint64, tid int) error {
	if !validTID(tid) {
		return ErrInvalidInput
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	entry, ok := t.words[id]
	if !ok {
		return ErrNoWord
	}
	if entry.value&OwnerMask != uint32(tid) {
		return ErrNotOwner
	}
	if entry.value&OwnerDiedBit == 0 {
		return ErrNoOwnerDied
	}
	entry.value &^= OwnerDiedBit
	t.stats.Confirms++
	return nil
}

// RegisterRobust 把一个字登记到线程的健壮链上。
func (t *RobustFutexTable) RegisterRobust(tid int, id uint64) error {
	if !validTID(tid) {
		return ErrInvalidInput
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.words[id]; !ok {
		return ErrNoWord
	}
	chain := t.chains[tid]
	if containsWord(chain, id) {
		return ErrAlreadyRegistered
	}
	t.chains[tid] = append(chain, id)
	return nil
}

// ExitThread 沿健壮链清理仍归该线程的字并返回命中的字。
func (t *RobustFutexTable) ExitThread(tid int) ([]uint64, error) {
	if !validTID(tid) {
		return nil, ErrInvalidInput
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stats.Exits++
	var marked []uint64
	for _, id := range t.chains[tid] {
		entry, ok := t.words[id]
		if !ok {
			continue
		}
		if entry.value&OwnerMask != uint32(tid) {
			t.stats.Skipped++
			continue
		}
		entry.value |= OwnerDiedBit
		if len(entry.waiters) > 0 {
			entry.awoken = entry.waiters[0]
			entry.waiters = entry.waiters[1:]
		}
		t.stats.Marked++
		marked = append(marked, id)
	}
	sort.Slice(marked, func(i, j int) bool { return marked[i] < marked[j] })
	return marked, nil
}

// Lookup 返回字的原始值。
func (t *RobustFutexTable) Lookup(id uint64) (uint32, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	entry, ok := t.words[id]
	if !ok {
		return 0, false
	}
	return entry.value, true
}

// Owner 返回字的当前属主。
func (t *RobustFutexTable) Owner(id uint64) (int, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	entry, ok := t.words[id]
	if !ok {
		return 0, false
	}
	owner := int(entry.value & OwnerMask)
	if owner == 0 {
		return 0, false
	}
	return owner, true
}

// Waiters 返回字上的等待者次序。
func (t *RobustFutexTable) Waiters(id uint64) []int {
	t.mu.Lock()
	defer t.mu.Unlock()
	entry, ok := t.words[id]
	if !ok || len(entry.waiters) == 0 {
		return []int{}
	}
	return append([]int(nil), entry.waiters...)
}

// Stats 汇总登记、等待、唤醒、退出与确认计数。
func (t *RobustFutexTable) Stats() FutexStats {
	t.mu.Lock()
	defer t.mu.Unlock()
	stats := t.stats
	stats.Words = len(t.words)
	return stats
}

// Snapshot 导出字表、健壮链与计数。
func (t *RobustFutexTable) Snapshot() (FutexSnapshot, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	snap := FutexSnapshot{
		Version: snapshotVersion,
		Words:   make(map[uint64]WordRecord, len(t.words)),
		Chains:  make(map[int][]uint64, len(t.chains)),
	}
	ids := make([]uint64, 0, len(t.words))
	for id := range t.words {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		entry := t.words[id]
		snap.Words[id] = WordRecord{
			ID:      id,
			Value:   entry.value,
			Waiters: append([]int(nil), entry.waiters...),
			Awoken:  entry.awoken,
		}
	}
	tids := make([]int, 0, len(t.chains))
	for tid := range t.chains {
		tids = append(tids, tid)
	}
	sort.Ints(tids)
	for _, tid := range tids {
		snap.Chains[tid] = append([]uint64(nil), t.chains[tid]...)
	}
	snap.Stats = t.stats
	snap.Stats.Words = len(t.words)
	return snap, nil
}

// Restore 从快照恢复字表、健壮链与计数。
func (t *RobustFutexTable) Restore(snap FutexSnapshot) error {
	if snap.Version != snapshotVersion {
		return ErrInvalidInput
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	words := make(map[uint64]*wordEntry, len(snap.Words))
	for id, record := range snap.Words {
		words[id] = &wordEntry{
			value:   record.Value,
			waiters: append([]int(nil), record.Waiters...),
			awoken:  record.Awoken,
		}
	}
	chains := make(map[int][]uint64, len(snap.Chains))
	for tid, chain := range snap.Chains {
		chains[tid] = append([]uint64(nil), chain...)
	}
	stats := snap.Stats
	stats.Words = len(words)
	t.words = words
	t.chains = chains
	t.stats = stats
	return nil
}
