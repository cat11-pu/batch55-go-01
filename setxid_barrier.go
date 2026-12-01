package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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

// SetxidBarrier 维护进程线程表与凭证切换事务。
type SetxidBarrier struct{}

// NewSetxidBarrier 以初始凭证创建一个空线程表的实例。
func NewSetxidBarrier(initial Cred) *SetxidBarrier {
	return &SetxidBarrier{}
}

// Register 登记一条线程，线程编号不能为空且不能重复。
func (b *SetxidBarrier) Register(threadID string) error {
	return errNotImplemented
}

// Begin 发起一次凭证切换事务，返回事务编号。
func (b *SetxidBarrier) Begin(initiator string, target Cred) (uint64, error) {
	return 0, errNotImplemented
}

// Ack 让一条线程在安全点报到。
func (b *SetxidBarrier) Ack(threadID string) error {
	return errNotImplemented
}

// Spawn 新建一条线程并返回其编号。
func (b *SetxidBarrier) Spawn() (string, error) {
	return "", errNotImplemented
}

// Exit 让一条线程退出并返回处理结果。
func (b *SetxidBarrier) Exit(threadID string) error {
	return errNotImplemented
}

// Commit 由发起者提交事务并写入目标凭证。
func (b *SetxidBarrier) Commit(threadID string, txID uint64) error {
	return errNotImplemented
}

// State 返回当前事务的观察结果。
func (b *SetxidBarrier) State() BarrierState {
	return BarrierState{}
}

// Credentials 返回线程当前凭证。
func (b *SetxidBarrier) Credentials(threadID string) (Cred, bool) {
	return Cred{}, false
}

// Threads 按登记顺序返回线程编号。
func (b *SetxidBarrier) Threads() []string {
	return nil
}

// Pending 返回指定事务尚未报到的线程。
func (b *SetxidBarrier) Pending(txID uint64) []string {
	return nil
}

// Stats 返回操作计数。
func (b *SetxidBarrier) Stats() BarrierStats {
	return BarrierStats{}
}

// Snapshot 导出版本 1 的实例状态。
func (b *SetxidBarrier) Snapshot() BarrierSnapshot {
	return BarrierSnapshot{}
}

// Restore 从快照恢复实例状态。
func (b *SetxidBarrier) Restore(snap BarrierSnapshot) error {
	return errNotImplemented
}
