播放器连续运行时长统计连续两个月都被同一条告警打断：设备上报的 32 位媒体时间戳每 49 天左右回绕一次，录制切片的入点跟着错位，回绕前后几秒的片段被排到队列前面。同一版本做短时压测完全复现不出来，只有跑够时长的机器才出问题。范围是 gsb/batch55-go-av-03 的 media_clock_bridge.go，包名 task，核心类型 MediaClockBridge，负责在 32 位媒体时间戳域与主机单调时钟之间维护有限锚点窗口，做斜率拟合与回绕消歧，并在检测到跳变时重锚。

公开接口：NewMediaClockBridge(cfg BridgeConfig) *MediaClockBridge；Observe(rawTS uint32, hostNanos int64) (ClockPoint, error)；Translate(rawTS uint32) (int64, error)；Anchors() []Anchor；DriftRate() float64；Segment() int；LastPoint() (ClockPoint, bool)；Reanchor(rawTS uint32, hostNanos int64) (ClockPoint, error)；Reset() error；Snapshot() BridgeSnapshot；Restore(snap BridgeSnapshot) error；Stats() BridgeStats。BridgeConfig 带 WindowSize、TickNanos、JumpTicks；Anchor 记录序号、原始值、展开值、主机时间与分段号。

需要落地的行为：
1. 配置校验：WindowSize 小于 2、TickNanos 非正、JumpTicks 非正一律返回 ErrInvalidConfig，配置不合法时任何观测都不写入状态。
2. 第一条观测直接以到达的主机时间作为换算结果，展开值等于原始值，分段号从 1 开始，漂移率取标称 TickNanos。
3. 相邻观测按 32 位有符号差解释前进方向：差值为正即前进；回绕点前后的两次观测必须解析成前进的小步长，不能按无符号差解析成回退或巨大前跳。
4. 差值小于等于零返回 ErrTimestampRegression，不追加锚点，也不计入观测数。
5. 差值超过 JumpTicks 视为跳变：清空锚点窗口、分段号加一，并以本次到达时间重锚。
6. 正常前进时换算结果等于上一条锚点的主机时间加上漂移率乘以 tick 差；换算结果必须严格大于上一条。
7. 漂移率用窗口内的锚点做最小二乘拟合，窗口里只有一个锚点时取标称 TickNanos，单位是纳秒每 tick。
8. 锚点窗口有容量上限，满后淘汰最旧的锚点，之后的斜率只用窗口内剩下的锚点估计。
9. 跳变、重锚或窗口换代之后，不得把上一段的漂移率带进新段，新段必须从它自己的锚点重新估计。
10. Anchors 返回窗口内锚点的副本，LastPoint 返回最近一次换算结果，Segment 返回当前分段号，DriftRate 返回当前窗口估计出的斜率。
11. Translate 只做换算不登记锚点，不改窗口也不改计数；没有锚点时返回 ErrNoAnchor，往回取值返回 ErrTimestampRegression。
12. Snapshot 带版本号 1 与配置，Restore 只接受版本 1 且 WindowSize、TickNanos、JumpTicks 完全一致的快照，否则返回 ErrSnapshotMismatch；恢复后窗口内容、分段号、漂移率与换算结果必须延续。

硬约束：Observe、Translate、Reanchor、Snapshot 之间互斥，一次换算读到的窗口与分段必须来自同一时刻；窗口容量是硬上限，超出必须淘汰而不是无限增长；换算结果在并发观测下单调不减；锚点窗口与分段状态要能通过快照跨重启延续。

交付物是回绕点与窗口满两种现场的时间轴对照：回绕前后两次观测的 tick 差与主机时间差、窗口从第一条到第 N 条的淘汰顺序，以及跳变前后两段各自的漂移率数值。
