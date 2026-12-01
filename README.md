QUIC 网关换上新拥塞控制之后，弱网机房的丢包统计和对端观测对不上：抓包里同一批报文被反复重发，探测定时器却在一次超时后按固定间隔响，连接空闲下来还在继续翻倍等待；新连接首包阶段还会一口气把可发字节放出去，超出对端已收字节三倍的限制。范围是 gsb/batch55-go-net-03 的 pto_loss_tracker.go，包名 task，核心类型 PtoTracker，按 Initial、Handshake、App 三个报文号空间分别维护发送、确认与探测状态。

发送登记用 Sent(space uint8, pn uint64, now time.Time, size int) error，确认登记用 Acked(space uint8, pn uint64, now time.Time) error 并在同一次调用里更新平滑 RTT 与方差；对端已收字节通过 Received(n int) error 累加，地址验证完成后调用 MarkValidated()。丢失判定走 Detect(space uint8, now time.Time) (LossReport, error)，探测截止由 NextDeadline(now time.Time) time.Time 给出，到期处理走 OnTimeout(now time.Time) (PtoAction, error)。抗放大额度用 AmplificationBudget(space uint8) int 查询，确认区间用 AckRange(space uint8) (uint64, uint64) 取最小与最大报文号；Snapshot 与 Restore 负责跨重启，Stats 统计发送、确认、丢失、PTO 与探测五类计数。

需要落地的行为：
1. 三个空间彼此独立：同一报文号在不同空间各算一条，确认、丢失与区间查询都不串空间。
2. 没有任何确认时 Detect 只报告没有确认基准，不能把全部在途报文判成丢失。
3. 包阈值按已确认的最大报文号回退三个号判定丢失，刚好落在阈值边界上的报文不算。
4. 时间阈值取平滑 RTT 与四倍方差之和再乘九分之八，发送时长超过它的未确认报文判丢。
5. 已确认报文从在途表移除，后续丢失判定不能再把它算进来。
6. RTT 样本只在确认时更新，平滑值与方差按固定权重推进，倒退样本不参与。
7. 探测基础间隔为平滑 RTT 加四倍方差；首次发送后未收到确认时，下一次探测截止由基础间隔决定。
8. 每次超时把退避次数加一并返回本次探测动作；连续超时按翻倍推进，封顶六十秒，发送探测包本身不清零计数。
9. 地址验证完成前，任一空间可发字节不得超过已收字节的三倍；额度耗尽时到期处理返回 ErrAmplificationLimited。
10. 收到 Handshake 空间的确认即视为地址验证完成，此后 AmplificationBudget 返回 -1。
11. 同一空间重复登记同一报文号返回 ErrPacketExists，确认未登记报文号返回 ErrUnknownPacket，空间取值越界返回 ErrInvalidSpace。
12. Snapshot 带版本号并保留三个空间的发送表、确认集合、RTT 与计数；Restore 遇到未知版本返回 ErrSnapshotVersion，且失败时旧状态保持可用。

硬约束：同一空间内的发送、确认与丢失判定必须看到一致的发送表；退避计数只能由确认清零，探测发送不得改变它；抗放大额度要按空间分别扣减，不能用全局已发字节糊弄。

自查以 go test ./... 全量通过为准，不得改动断言、跳过条目或按固定输入写死；时间阈值边界与快照恢复请自行补验。

交付物是一份丢失与探测对账：一次包阈值判丢的报文号清单，一次时间阈值判丢的单号与时延，七次连续超时各自的退避档位，以及一次额度耗尽前后的可发字节数。
