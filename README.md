合规审计上线第三周，值班同事在一条日志流里发现序号从四万三直接跳到四万五，中间那段既没有记录也没有说明；另一套环境的导出报表只表现为少了一行，事后谁都说不出少的是哪一条。审计必须能证明“少掉的部分是按策略丢弃的”，而不是被人从中抹掉，这条链路直接决定系统安全事件能不能被事后追责。范围是 gsb/batch55-go-sys-08 的 audit_gap_ledger.go，包名 task，核心类型 GapLedger，负责按级别决定哪些记录可以丢、把丢掉的连续序号压成缺口标记、读取时用标记解释跳号，并对整条流做连续性核验。

构造入口是 NewGapLedger(cfg LedgerConfig) *GapLedger，Capacity 小于等于零时按 8 处理。写入与读取走 Append(level Level, payload string) (uint64, error) 与 Read(n int) ([]Entry, error)，前者返回分配到的序号，后者按最旧优先交付；查看现状用 Peek() []Entry、Markers() []GapMarker、NextSeq() uint64、Dropped() int、Skipped() int、Len() int、Capacity() int 与 Stats() LedgerStats；完整性用 Verify() error；轮转与持久化用 Rotate() error、Epoch() int、Snapshot() LedgerSnapshot 与 Restore(LedgerSnapshot) error。

需要落地的行为：
1. Append 只接受 LevelInfo、LevelWarn、LevelCritical，其它值返回 ErrInvalidLevel 且不分配序号；序号从 1 开始，未满时按写入顺序连续分配。
2. 缓冲满时只从最低级别里挑最旧的一条丢弃，CRITICAL 一条都不许丢；容量按记录条数计算，不把标记计入。
3. 每丢一条就把它的序号压成一条缺口标记；缺口标记占一个序号但不占记录容量，丢完之后的下一条记录序号必须跳过标记号。
4. 标记区间必须精确等于被丢的那段连续序号；两段丢弃之间夹着已交付或仍保留的序号时不得合并，否则标记会盖住已交付序号或现存记录。
5. 缓冲里全是 CRITICAL 时再写入返回 ErrOverflow，且不分配序号、不动标记表与缓冲。
6. Read(n) 按最旧优先交付至多 n 条；n 小于等于零返回空且不消耗记录；遇到跳号先查标记，命中标记区间按区间跳过并计入 Skipped，标记自身占用的序号不计入。
7. 标记之外还有无法解释的跳号返回 ErrTampered；同一纪元内下一条记录的序号不大于已交付序号时返回 ErrSeqRegression。
8. Verify 校验同一纪元内序号严格递增、无重复，标记区间互不重叠且不盖住现存记录或已交付序号，任一不符分别返回 ErrSeqRegression、ErrSealOverlap 或 ErrTampered。
9. Rotate 进入新纪元：序号从 1 重来，记录、标记、已交付集合与计数全部清空；跨纪元的同号不算重复。
10. Snapshot 输出版本号与全部状态，Restore 只接受版本 1，其余返回 ErrInvalidInput；恢复后 NextSeq、Len、Peek 与标记表必须与快照一致。
11. Stats 汇总容量、长度、下一个序号、标记数、丢弃数、跳过数、纪元与已交付条数，这几个值必须能互相印证。

硬约束：Append、Read、Verify 共用一把锁，读取不能看到只写了一半的标记；同一 payload 重复写入也要各占一个序号，不按内容去重；序号在同一纪元内单调递增，Read 推进之后不会回退，标记表在读取过程中不被修改。

自查以 go test ./... 十五条全部通过为准，不得改测试、跳过或按固定输入写死；并发与轮转自行验证；只做本地实现，只用标准库。

交付物是一份丢弃与跳号的对账：容量 3 下第四次写入拿到的记录序号与 NextSeq、两次丢弃后标记表里的区间与各自占用的序号、Read 依次吐出的记录序号与 Skipped，以及 Verify 在三处人为错位下分别报出的错误码。
