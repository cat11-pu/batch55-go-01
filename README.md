投屏盒在 4K60 片源上偶发花屏：先闪出几帧灰块，随后整段卡住，换到 30 帧片源又完全正常。现场抓帧发现晚到的帧被丢掉之后，后面的帧还在引用它，解码器一直等一个永远不会来的参考帧；把片源切到 24 帧同样能看到灰块，只是间隔更长。范围是 gsb/batch55-go-av-04 的 present_slot_scheduler.go，包名 task，核心类型 PresentSlotScheduler，负责给解码帧分配显示节拍：登记帧与参考关系、按节拍取出待显示帧、上报作废并处理依赖。

公开接口：NewPresentSlotScheduler(cfg SchedulerConfig) *PresentSlotScheduler；Register(f Frame) error；Next(nowNanos int64) (ScheduledFrame, bool)；MarkLate(seq int, nowNanos int64) ([]int, error)；Pending() []int；Presented() []int；Invalidated() []int；Frame(seq int) (Frame, bool)；Slots() (used, capacity int)；Snapshot() SlotSnapshot；Restore(snap SlotSnapshot) error；Stats() SlotStats；Reset() error。SchedulerConfig 带 Slots 与 ToleranceNanos；Frame 带序号、到达时刻、截止期、参考帧序号与参考层级。

需要落地的行为：
1. 配置校验：Slots 非正或 ToleranceNanos 为负返回 ErrInvalidConfig；帧的截止期非正、到达时刻为负返回 ErrInvalidFrame，被拒绝的帧不计入登记数。
2. 帧序号唯一，重复登记返回 ErrDuplicateFrame；参考帧序号必须已经登记，否则返回 ErrUnknownReference。
3. 参考层级必须自洽：参考序号为 -1 表示不依赖任何帧，其层级必须为 0；依赖帧的层级必须恰好是参考帧层级加一，否则返回 ErrLayerMismatch。
4. 节拍表有容量上限，挂起帧数达到 Slots 后新登记返回 ErrSlotTableFull，已挂起的帧不得被挤出。
5. Next 只从已到达的帧里取，到达时刻晚于当前时刻的帧留在表里；没有可取的帧时返回空结果和 false。
6. 可取帧按截止期升序排列，截止期相同按帧序号升序，序号小的先出队；截止期只表达显示时刻，不表达参考先后。
7. 依赖帧必须等参考帧显示完成之后才能出队；参考帧被作废时，依赖帧不能靠等待继续出队。
8. 容差窗口内只允许同一参考层级的帧交换出队先后；跨参考层级不得交换，即使两帧的截止期落在容差之内。
9. 每次出队分配一个从 0 开始递增的节拍号，同一帧只能出队一次；Pending、Presented、Slots 与 Stats 随出队同步更新。
10. MarkLate 作废一帧时必须级联作废所有直接或间接依赖它的帧，返回的序号按升序排列；已显示的帧返回 ErrFramePresented，未登记的帧返回 ErrUnknownFrame，重复作废同一帧不再计数。
11. Snapshot 带版本号 1 与配置，Restore 只接受版本 1 且 Slots、ToleranceNanos 完全一致的快照，否则返回 ErrSnapshotMismatch；Reset 清空帧表、节拍号与计数。

硬约束：Register、Next、MarkLate、Snapshot 之间互斥，一次取帧看到的帧状态与节拍号必须来自同一时刻；节拍表容量是硬上限，超限报错而不是覆盖旧帧；同一帧的出队与作废互斥且幂等；帧状态与节拍号要能通过快照跨重启延续。

交付物是节拍表的排程对账单：链式依赖三帧的出队顺序与节拍号、一个失败参考帧带走的依赖帧清单，以及容差窗口内同层级换序前后各一帧的序号。
