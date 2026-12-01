凌晨的一次 SIGKILL 之后，持锁线程没来得及释放就把锁带进了终止状态：同一把字上的等待队列里只应有一个线程被放行，结果两个线程同时被唤醒，先到的那个读到的是一个还没有任何标记的普通值；另一个线程随后接管，又在未确认前就看不到属主已死标记，第一次确认直接返回无可确认，现场无法区分“已经确认过”和“从来没有人死”。范围是 gsb/batch55-go-sys-05 的 robust_futex_registry.go，包名 task，核心类型 RobustFutexTable，负责维护互斥字的值、等待队列与线程健壮链。

字值前 30 位放属主线程号，第 30 位是 OwnerDiedBit，第 31 位不允许使用。RegisterWord(id, initial) 登记字并写入初始值，Acquire(id, tid) 让线程取得空闲字，Wait(id, tid, expected) 把线程挂到队列尾部；Acquire、Wait、RegisterRobust、ExitThread 的线程号都必须落在 1 到 OwnerMask 之间，字不存在返回 ErrNoWord。

需要落地的行为：
1. RegisterWord 要求 ID 大于零、初始值只使用低 31 位，否则返回 ErrInvalidInput；同一 ID 重复登记返回 ErrWordExists；字数达到 MaxWords 返回 ErrWordLimit。
2. Acquire 只接受空闲字，对已有属主的字一律拒绝并返回 ErrHeld；成功后字值等于新的线程号，属主已死标记一并清掉。
3. Wait 先比期望值：字当前值不等于 expected 就立即返回 ErrValueMismatch，不排队、不改队列；相等时按先来后到挂到尾部，队列达到 MaxWaiters 返回 ErrQueueFull，线程自己持有该字返回 ErrHeld，重复入队返回 ErrInvalidInput。
4. Wake(id) 只取队首一个等待者并返回它的线程号，队列为空返回 ErrNoWaiters，字值保持不变。
5. RegisterRobust(tid, id) 把字挂到线程的健壮链上，同一线程重复登记同一个字返回 ErrAlreadyRegistered。
6. ExitThread(tid) 沿健壮链逐个检查，只处理低 30 位仍等于退出线程的字：命中的字置 OwnerDiedBit、保留死亡线程号，并且只把队首一个等待者记为被放行；已经被别人接管的字原样保留，只计入跳过计数；返回命中的字 ID 升序列表。
7. Takeover(id, tid) 只接受被退出放行的那个等待者，其他线程返回 ErrNotWaiter；接管后字值为 OwnerDiedBit 加新线程号，标记位必须保留到显式确认。
8. Confirm(id, tid) 由属主确认共享状态一致后清标记；线程不是属主返回 ErrNotOwner；当前没有标记返回 ErrNoOwnerDied。
9. Requeue(srcID, dstID, count, expected) 先比源字的值与期望值，不等返回 ErrValueMismatch；相等时把源队列最老的若干个等待者接到目标队列尾部，保持原来的相对次序，返回实际移动数；请求数超过源队列长度时移完全部并返回源队列长度；count 小于等于零或两个字相同返回 ErrInvalidInput，目标队列放不下返回 ErrQueueFull 且不做部分移动。
10. Lookup 返回字值，Owner 返回当前属主，Waiters 返回等待者次序，三者在字不存在时给出零值与 false 或空列表。
11. Stats 汇总登记、等待、唤醒、退出、接管、确认与跳过计数，Words 始终等于当前登记的字数。
12. Snapshot 输出版本 1 的字表、健壮链与计数，Restore 只接受版本 1，其余返回 ErrInvalidInput。

硬约束：字值、等待队列与健壮链的所有变更都在同一把锁内完成，退出清理与唤醒不能拆成两步；字表、队列次序、被放行者与全部计数要能通过 Snapshot/Restore 跨重启延续；队列上限与字上限都要硬校验；接管时清位的实现会让未确认前的读已无标记，第一次确认就返回无可确认，自查时必须盯住这一条。本地跑 go test ./... 必须全绿，不得改测试或按固定输入写死。

交付物是一份互斥字状态流水：线程 7 退出后字 A 的原始值、被放行的是 8 还是同时放行了 8 与 9、8 接管到确认之间两次读取的值，以及一次重排把 11、12 接到目标队列后目标队列的完整次序和返回的移动数。
