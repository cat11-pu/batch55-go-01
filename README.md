值班组在灰度一台批处理网关时撞上一个解释不清的现象：工作线程已经切到业务账号，同一进程里另一条线程读到的仍是守护账号，日志里还夹着一次 UID 与 GID 各写一半的中间态。回滚脚本把整台进程重启才恢复，事后核对发现切换动作根本没有等其它线程同步。

范围是 gsb/batch55-go-sys-29 的 setxid_barrier.go，包名 task，核心类型 SetxidBarrier，把一次 UID、GID 或能力集变更做成带编号的事务，负责线程登记、广播报到、提交写入与中途放弃。凭证用 Cred 表达，含 UID、GID 与 Caps 三个字段，Caps 按位组合。

用 NewSetxidBarrier(initial Cred) 建实例，初始凭证对之后登记的每条线程生效；Register(threadID string) error 完成登记，空编号返回 ErrInvalidInput，重复编号返回 ErrDuplicateThread。Begin(initiator string, target Cred) (uint64, error) 发起事务，事务编号从 1 递增；已有挂起事务返回 ErrTxPending，发起线程未登记返回 ErrUnknownThread，UID 或 GID 为负返回 ErrInvalidTarget，目标与发起线程当前凭证完全一致返回 ErrNoChange。

需要落地的行为：
1. 事务挂起后，除发起线程外的每条已登记线程都必须报到；发起线程在广播时就被排除，不进入待报到集合，也不允许替自己报到。
2. State() BarrierState 给出事务编号、状态、发起者、目标凭证与待报到、已报到名单；空闲时状态为 idle，提交后为 committed，放弃后为 aborted。
3. Ack(threadID string) error 只接受待报到集合里的线程；没有挂起事务返回 ErrNoTransaction，未知线程返回 ErrUnknownThread，已报到的线程再次报到返回 ErrAlreadyAcked，其它线程包括发起者、挂起期新建与已退出线程返回 ErrNotPending。
4. Commit(threadID string, txID uint64) error 只认发起者与当前事务编号：线程不符返回 ErrNotInitiator，编号不符返回 ErrStaleTx，仍有线程未报到返回 ErrIncomplete，事务已放弃返回 ErrAborted，没有可提交事务返回 ErrNoTransaction。
5. 全部报到后 Commit 一次写入所有当前线程的 UID、GID 与 Caps，发起线程也在其中；写入完成后待报到与已报到名单清空，之后允许开始下一次事务。
6. Spawn() (string, error) 新建线程并返回实例内唯一的编号；空闲时继承当前凭证，挂起期间按旧凭证登记，并且不加入本次待报到集合。
7. Exit(threadID string) error 删除线程，未知编号返回 ErrUnknownThread；挂起期间尚未报到的线程退出，包括发起者，整次事务作废，所有线程保持旧凭证，不得先把已报到线程改成新值；已报到线程随后退出不影响事务。
8. Credentials(threadID string) (Cred, bool) 读取单条线程凭证，Threads() []string 按登记顺序返回编号。
9. Pending(txID uint64) []string 按事务编号返回待报到名单，编号不匹配时返回空；Stats() BarrierStats 汇总事务、报到、派生、退出、提交、作废、拒绝次数与当前线程数，被拒绝的调用也要计数。
10. Snapshot() BarrierSnapshot 输出版本 1 的凭证、线程表、下一事务编号与挂起事务名单；Restore 只接受版本 1，线程编号重复、名单引用不存在的线程或状态未知都返回 ErrInvalidInput，失败时实例保持原样。
11. 一次事务结束后 State 仍保留最近一次事务编号与结果，直到下一次 Begin；idle、committed、aborted 三种状态不能混用。

硬约束：所有公开方法在同一把锁下执行，一次调用看到的线程表与事务状态必须来自同一时刻；重复报到不重复计数，重复提交必须被拒绝，事务对同一条线程只生效一次；线程表、挂起事务与下一事务编号要能通过快照跨重启延续，恢复失败不得留下半改状态；自查以 go test ./... 全量通过为准。

交付一份线程凭证事务的对照材料：三线程切换前后的 UID、GID、Caps 三元组，挂起期新建线程的登记位置与所属集合，作废事务前后每条线程的凭证和事务状态，以及两份快照恢复后的线程表与下一事务编号。
