package task

import (
	"errors"
	"fmt"
	"sync"
)

var (
	// ErrInvalidInput 表示线程编号为空或快照结构不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidTarget 表示目标凭证的 UID 或 GID 为负。
	ErrInvalidTarget = errors.New("invalid target credential")
	// ErrUnknownThread 表示线程没有登记在实例里。
	ErrUnknownThread = errors.New("unknown thread")
	// ErrDuplicateThread 表示线程编号被重复登记。
	ErrDuplicateThread = errors.New("duplicate thread")
	// ErrTxPending 表示已有事务处于挂起状态。
	ErrTxPending = errors.New("transaction pending")
	// ErrNoTransaction 表示当前没有可以操作的事务。
	ErrNoTransaction = errors.New("no active transaction")
	// ErrNoChange 表示目标凭证与发起线程当前凭证完全一致。
	ErrNoChange = errors.New("credential unchanged")
	// ErrNotPending 表示线程不在本次待报到集合里。
	ErrNotPending = errors.New("thread not pending")
	// ErrAlreadyAcked 表示线程本次已经报到过。
	ErrAlreadyAcked = errors.New("thread already acknowledged")
	// ErrIncomplete 表示仍有线程未报到。
	ErrIncomplete = errors.New("acknowledgements incomplete")
	// ErrNotInitiator 表示提交者不是事务发起者。
	ErrNotInitiator = errors.New("not transaction initiator")
	// ErrStaleTx 表示事务编号不匹配。
	ErrStaleTx = errors.New("stale transaction")
	// ErrAborted 表示事务已经作废。
	ErrAborted = errors.New("transaction aborted")
)

// Cred 是一组进程凭证。
type Cred struct {
	UID  int
	GID  int
	Caps uint64
}

// BarrierState 是一次事务的对外观察结果。
type BarrierState struct {
	TxID      uint64
	Status    string
	Initiator string
	Target    Cred
	Pending   []string
	Acked     []string
}

// ThreadRecord 是快照里的单条线程记录。
type ThreadRecord struct {
	ID   string
	Cred Cred
}

// TxRecord 是快照里的事务记录。
type TxRecord struct {
	ID        uint64
	Initiator string
	Target    Cred
	Pending   []string
	Acked     []string
	Status    string
}

// BarrierSnapshot 是可持久化的实例状态。
type BarrierSnapshot struct {
	Version int
	Cred    Cred
	NextTx  uint64
	Threads []ThreadRecord
	Tx      *TxRecord
}

// BarrierStats 汇总事务与线程计数。
type BarrierStats struct {
	Begins  int
	Acks    int
	Spawns  int
	Exits   int
	Commits int
	Aborts  int
	Rejects int
	Threads int
}

const (
	statusIdle      = "idle"
	statusPending   = "pending"
	statusCommitted = "committed"
	statusAborted   = "aborted"

	snapshotVersion = 1
	spawnIDPrefix   = "spawn-"
)

// threadRecord 是线程表里的一条存活线程。
type threadRecord struct {
	id   string
	cred Cred
}

// txRecord 是一次带编号的凭证切换事务。
type txRecord struct {
	id        uint64
	initiator string
	target    Cred
	status    string
	pending   []string
	acked     []string
	pendSet   map[string]struct{}
	ackSet    map[string]struct{}
}

// SetxidBarrier 维护进程线程表与凭证切换事务。
//
// 所有公开方法都在同一把互斥锁下执行：一次调用读到的线程表与事务状态
// 来自同一时刻，提交时对线程表的整表写入也不会被其它调用穿插观察到。
type SetxidBarrier struct {
	mu sync.Mutex

	// initial 是构造时给出的初始凭证，对之后每条 Register 的线程生效。
	initial Cred
	// current 是实例当前生效的凭证：Spawn 空闲时继承它，挂起期间它仍是
	// 切换前的旧凭证，提交成功后推进为事务目标凭证。
	current Cred

	threads []*threadRecord
	index   map[string]*threadRecord
	// retired 记录曾经登记后退出的编号，用于把“已退出线程”与从未出现的
	// 未知线程区分开。
	retired map[string]struct{}

	spawnSeq uint64
	nextTx   uint64

	// cur 始终指向最近一次事务（挂起或已结束）；首次 Begin 之前为 nil。
	cur *txRecord

	stats BarrierStats
}

// NewSetxidBarrier 以初始凭证创建一个空线程表的实例。
func NewSetxidBarrier(initial Cred) *SetxidBarrier {
	return &SetxidBarrier{
		initial: initial,
		current: initial,
		index:   make(map[string]*threadRecord),
		retired: make(map[string]struct{}),
		nextTx:  1,
	}
}

// ensureLocked 补齐内部映射与编号起点，使零值实例也能安全使用。
// 调用方必须持有 b.mu。
func (b *SetxidBarrier) ensureLocked() {
	if b.index == nil {
		b.index = make(map[string]*threadRecord)
	}
	if b.retired == nil {
		b.retired = make(map[string]struct{})
	}
	if b.nextTx == 0 {
		b.nextTx = 1
	}
}

// cloneIDs 返回列表的独立副本，空列表返回 nil。
func cloneIDs(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

// removeID 从有序列表中删除第一个匹配项，返回新的切片头。
func removeID(list []string, id string) []string {
	for i, value := range list {
		if value == id {
			return append(list[:i], list[i+1:]...)
		}
	}
	return list
}

// removeThread 从按登记顺序排列的线程表中删除指定线程。
func removeThread(list []*threadRecord, id string) []*threadRecord {
	for i, thread := range list {
		if thread.id == id {
			return append(list[:i], list[i+1:]...)
		}
	}
	return list
}

// Register 登记一条线程，线程编号不能为空且不能重复。
// 新登记线程获得构造时的初始凭证。
func (b *SetxidBarrier) Register(threadID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocked()

	if threadID == "" {
		b.stats.Rejects++
		return ErrInvalidInput
	}
	if _, exists := b.index[threadID]; exists {
		b.stats.Rejects++
		return ErrDuplicateThread
	}

	thread := &threadRecord{id: threadID, cred: b.initial}
	b.index[threadID] = thread
	b.threads = append(b.threads, thread)
	delete(b.retired, threadID)
	return nil
}

// Begin 发起一次凭证切换事务，返回事务编号。
//
// 校验顺序与任务契约一致：挂起事务 → 发起线程存在 → 目标凭证合法 →
// 目标与发起线程当前凭证不同。事务编号从 1 开始单调递增。
func (b *SetxidBarrier) Begin(initiator string, target Cred) (uint64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocked()

	if b.cur != nil && b.cur.status == statusPending {
		b.stats.Rejects++
		return 0, ErrTxPending
	}
	initiatorThread, ok := b.index[initiator]
	if !ok {
		b.stats.Rejects++
		return 0, ErrUnknownThread
	}
	if target.UID < 0 || target.GID < 0 {
		b.stats.Rejects++
		return 0, ErrInvalidTarget
	}
	if target == initiatorThread.cred {
		b.stats.Rejects++
		return 0, ErrNoChange
	}

	txID := b.nextTx
	b.nextTx++

	// 广播名单在发起时固定：除发起线程外的每条已登记线程都必须报到；
	// 发起线程在广播时即被排除，挂起期间新建的线程也不会进入该集合。
	pending := make([]string, 0, len(b.threads))
	for _, thread := range b.threads {
		if thread.id != initiator {
			pending = append(pending, thread.id)
		}
	}
	tx := &txRecord{
		id:        txID,
		initiator: initiator,
		target:    target,
		status:    statusPending,
		pending:   pending,
		acked:     []string{},
		pendSet:   make(map[string]struct{}, len(pending)),
		ackSet:    make(map[string]struct{}),
	}
	for _, id := range pending {
		tx.pendSet[id] = struct{}{}
	}

	b.cur = tx
	b.stats.Begins++
	return txID, nil
}

// Ack 让一条线程在安全点报到。
//
// 只有当前挂起事务的待报到集合成员可以报到；重复报到、非集合成员
// （发起者、挂起期新建线程、已退出线程）与从未登记的编号分别返回
// 契约规定的错误。成功报到只计数一次。
func (b *SetxidBarrier) Ack(threadID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocked()

	if b.cur == nil || b.cur.status != statusPending {
		b.stats.Rejects++
		return ErrNoTransaction
	}
	if _, live := b.index[threadID]; !live {
		if _, exited := b.retired[threadID]; exited {
			b.stats.Rejects++
			return ErrNotPending
		}
		b.stats.Rejects++
		return ErrUnknownThread
	}
	if _, already := b.cur.ackSet[threadID]; already {
		b.stats.Rejects++
		return ErrAlreadyAcked
	}
	if _, waiting := b.cur.pendSet[threadID]; !waiting {
		b.stats.Rejects++
		return ErrNotPending
	}

	delete(b.cur.pendSet, threadID)
	b.cur.pending = removeID(b.cur.pending, threadID)
	b.cur.ackSet[threadID] = struct{}{}
	b.cur.acked = append(b.cur.acked, threadID)
	b.stats.Acks++
	return nil
}

// Spawn 新建一条线程并返回实例内唯一的编号。
//
// 空闲时继承当前凭证；挂起期间 b.current 尚未推进，因此新线程按切换前的
// 旧凭证登记，并且不加入本次事务的待报到集合。
func (b *SetxidBarrier) Spawn() (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocked()

	b.spawnSeq++
	id := fmt.Sprintf("%s%d", spawnIDPrefix, b.spawnSeq)
	for {
		if _, exists := b.index[id]; !exists {
			break
		}
		b.spawnSeq++
		id = fmt.Sprintf("%s%d", spawnIDPrefix, b.spawnSeq)
	}

	thread := &threadRecord{id: id, cred: b.current}
	b.index[id] = thread
	b.threads = append(b.threads, thread)
	delete(b.retired, id)
	b.stats.Spawns++
	return id, nil
}

// Exit 让一条线程退出。
//
// 未知编号返回 ErrUnknownThread。挂起事务中，发起者或仍在待报到集合里的
// 线程退出会立即作废整次事务：所有线程保持旧凭证，已报到线程也不会被
// 提前改写；已报到线程或非参与的派生线程退出不影响事务继续。
func (b *SetxidBarrier) Exit(threadID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocked()

	if _, ok := b.index[threadID]; !ok {
		b.stats.Rejects++
		return ErrUnknownThread
	}

	delete(b.index, threadID)
	b.threads = removeThread(b.threads, threadID)
	b.retired[threadID] = struct{}{}
	b.stats.Exits++

	tx := b.cur
	if tx != nil && tx.status == statusPending {
		voided := threadID == tx.initiator
		if !voided {
			if _, waiting := tx.pendSet[threadID]; waiting {
				voided = true
			}
		}
		if voided {
			tx.status = statusAborted
			b.stats.Aborts++
		}

		// 退出线程不再是存活线程，把它从事务名单中摘除，使对外名单与
		// 线程表、快照引用始终保持同一时刻的一致。
		tx.pending = removeID(tx.pending, threadID)
		tx.acked = removeID(tx.acked, threadID)
		delete(tx.pendSet, threadID)
		delete(tx.ackSet, threadID)
	}
	return nil
}

// Commit 由发起者提交事务并把目标凭证一次写入所有当前线程。
func (b *SetxidBarrier) Commit(threadID string, txID uint64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocked()

	if b.cur == nil {
		b.stats.Rejects++
		return ErrNoTransaction
	}
	tx := b.cur

	// 只认当前事务的发起者与编号，顺序与契约的错误分类一致。
	if threadID != tx.initiator {
		b.stats.Rejects++
		return ErrNotInitiator
	}
	if txID != tx.id {
		b.stats.Rejects++
		return ErrStaleTx
	}
	switch tx.status {
	case statusAborted:
		b.stats.Rejects++
		return ErrAborted
	case statusCommitted:
		// 重复提交：事务已经落定，没有可再次提交的事务。
		b.stats.Rejects++
		return ErrNoTransaction
	}
	if len(tx.pending) != 0 {
		b.stats.Rejects++
		return ErrIncomplete
	}

	// 整表写入在同一把锁内一次完成：其它公开调用要么看到写入前的完整
	// 旧状态，要么看到写入后的完整新状态，不会观察到 UID/GID/Caps 各写
	// 一半的中间态。发起线程与挂起期派生的当前线程都在写入范围内。
	for _, thread := range b.threads {
		thread.cred = tx.target
	}

	tx.status = statusCommitted
	tx.pending = nil
	tx.acked = nil
	tx.pendSet = nil
	tx.ackSet = nil
	b.current = tx.target
	b.stats.Commits++
	return nil
}

// State 返回最近一次事务的观察结果。
//
// 从未发起过事务时状态为 idle；事务进行中为 pending；提交后为
// committed；放弃后为 aborted。事务结束后编号与结果一直保留到下一次
// Begin，三种终态/空闲态不会混用。
func (b *SetxidBarrier) State() BarrierState {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocked()

	if b.cur == nil {
		return BarrierState{Status: statusIdle}
	}
	return BarrierState{
		TxID:      b.cur.id,
		Status:    b.cur.status,
		Initiator: b.cur.initiator,
		Target:    b.cur.target,
		Pending:   cloneIDs(b.cur.pending),
		Acked:     cloneIDs(b.cur.acked),
	}
}

// Credentials 返回单条线程当前凭证，线程不存在时 ok 为 false。
func (b *SetxidBarrier) Credentials(threadID string) (Cred, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocked()

	thread, ok := b.index[threadID]
	if !ok {
		return Cred{}, false
	}
	return thread.cred, true
}

// Threads 按登记顺序返回全部存活线程编号。
func (b *SetxidBarrier) Threads() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocked()

	ids := make([]string, 0, len(b.threads))
	for _, thread := range b.threads {
		ids = append(ids, thread.id)
	}
	return ids
}

// Pending 返回指定事务编号当前的待报到名单；编号与最近事务不匹配时
// 返回空。
func (b *SetxidBarrier) Pending(txID uint64) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocked()

	if b.cur == nil || b.cur.id != txID {
		return nil
	}
	return cloneIDs(b.cur.pending)
}

// Stats 返回操作计数快照，Threads 为当前存活线程数。
func (b *SetxidBarrier) Stats() BarrierStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocked()

	stats := b.stats
	stats.Threads = len(b.threads)
	return stats
}

// Snapshot 导出版本 1 的实例状态：凭证、线程表、下一事务编号与最近
// 事务（挂起事务或保留的终态事务）记录。所有切片均为深拷贝。
func (b *SetxidBarrier) Snapshot() BarrierSnapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocked()

	snap := BarrierSnapshot{
		Version: snapshotVersion,
		Cred:    b.current,
		NextTx:  b.nextTx,
		Threads: make([]ThreadRecord, 0, len(b.threads)),
	}
	for _, thread := range b.threads {
		snap.Threads = append(snap.Threads, ThreadRecord{
			ID:   thread.id,
			Cred: thread.cred,
		})
	}
	if b.cur != nil {
		snap.Tx = &TxRecord{
			ID:        b.cur.id,
			Initiator: b.cur.initiator,
			Target:    b.cur.target,
			Pending:   cloneIDs(b.cur.pending),
			Acked:     cloneIDs(b.cur.acked),
			Status:    b.cur.status,
		}
	}
	return snap
}

// validateSnapshot 只做纯校验，不触碰接收者。
func validateSnapshot(snap BarrierSnapshot) error {
	if snap.Version != snapshotVersion {
		return ErrInvalidInput
	}

	seen := make(map[string]struct{}, len(snap.Threads))
	for _, record := range snap.Threads {
		if record.ID == "" {
			return ErrInvalidInput
		}
		if _, duplicate := seen[record.ID]; duplicate {
			return ErrInvalidInput
		}
		seen[record.ID] = struct{}{}
	}

	if snap.Tx != nil {
		switch snap.Tx.Status {
		case statusPending, statusCommitted, statusAborted:
		default:
			return ErrInvalidInput
		}
		for _, id := range snap.Tx.Pending {
			if _, exists := seen[id]; !exists {
				return ErrInvalidInput
			}
		}
		for _, id := range snap.Tx.Acked {
			if _, exists := seen[id]; !exists {
				return ErrInvalidInput
			}
		}
	}
	return nil
}

// Restore 从快照恢复实例状态。
//
// 只接受版本 1；线程编号为空或重复、事务名单引用不存在的线程、事务状态
// 未知都返回 ErrInvalidInput。所有校验与新状态构造在局部完成，全部通过
// 后才整体替换接收者，因此失败时实例保持原样，不会留下半改状态。
func (b *SetxidBarrier) Restore(snap BarrierSnapshot) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocked()

	if err := validateSnapshot(snap); err != nil {
		b.stats.Rejects++
		return err
	}

	threads := make([]*threadRecord, 0, len(snap.Threads))
	index := make(map[string]*threadRecord, len(snap.Threads))
	for _, record := range snap.Threads {
		thread := &threadRecord{id: record.ID, cred: record.Cred}
		threads = append(threads, thread)
		index[record.ID] = thread
	}

	var tx *txRecord
	if snap.Tx != nil {
		tx = &txRecord{
			id:        snap.Tx.ID,
			initiator: snap.Tx.Initiator,
			target:    snap.Tx.Target,
			status:    snap.Tx.Status,
			pending:   cloneIDs(snap.Tx.Pending),
			acked:     cloneIDs(snap.Tx.Acked),
			pendSet:   make(map[string]struct{}),
			ackSet:    make(map[string]struct{}),
		}
		for _, id := range tx.pending {
			tx.pendSet[id] = struct{}{}
		}
		for _, id := range tx.acked {
			tx.ackSet[id] = struct{}{}
		}
	}

	nextTx := snap.NextTx
	if nextTx == 0 {
		nextTx = 1
	}

	// 整体提交新状态。
	b.initial = snap.Cred
	b.current = snap.Cred
	b.threads = threads
	b.index = index
	b.retired = make(map[string]struct{})
	b.spawnSeq = 0
	b.nextTx = nextTx
	b.cur = tx
	b.stats = BarrierStats{}
	return nil
}
