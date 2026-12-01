跨境专线上的一组长肥管道跑了整整一个季度，吞吐始终卡在链路带宽的三成，抓包看到两端在 SYN 里各报各的 MSS 与窗口缩放，接收侧还把时间戳回绕当成乱序段丢掉，过期段没有被拦截。范围是 gsb/batch55-go-net-16 的 tcp_option_negotiation.go，包名 task，核心类型 OptionNegotiator，负责把本地能力与对端 SYN 选项逐项收窄成一份生效结果，并在连接生命周期内为接收侧维护时间戳门禁。

公开接口：NewOptionNegotiator(cfg OptionConfig) *OptionNegotiator；Offer() SynOptions；ApplyPeer(syn SynOptions) (Negotiated, error)；Current() Negotiated；EffectiveMSS() int；EncodeScale(window uint32) uint32；CheckTimestamp(tsval uint32, now time.Time) (Verdict, error)；EnableSack(dir int) error；SackDirections() (bool, bool)；Stats() OptionStats；Snapshot() (OptionState, error)；Restore(s OptionState) error。

需要落地的行为：
1. Offer 返回本地要携带的选项：MSS 取 LocalMSS，窗口缩放带本地移位，SACK 与时间戳按配置声明，每次调用累计发出次数。
2. ApplyPeer 必须在 Offer 之后调用，否则返回 ErrHandshakeOrder；同一连接只协商一次，重复调用返回 ErrAlreadyApplied 且不改动已经生效的结果。
3. MSS 取对端 MSS 与出口 MTU 减 40 的较小值，再钳制到 536 至 65495；对端不带 MSS 时直接取 536，不能用出口 MTU 推算值顶替；出口 MTU 未配置时只按对端值钳制，两个方向都只影响本端发送的分片上限。
4. 窗口缩放只在双方都带该选项时启用，生效移位取两侧较小值且上限 14；任一侧没有提供时缩放整体关闭，缺失不等于 0。
5. 时间戳必须双向都声明才启用；只有一侧声明时按关闭处理，CheckTimestamp 返回 ErrTimestampsOff。
6. SACK permitted 单向声明即对该方向生效：对端声明后本端可以外发 SACK 区块，本端声明后允许接收对端区块；EnableSack 方向 0 要求对端声明且时间戳已启用，否则分别返回 ErrSackNotOffered 与 ErrTimestampsRequired，方向 1 只要求本端声明过，其它方向返回 ErrInvalidInput，两个方向互不牵连。
7. EncodeScale 按生效移位右移通告窗口，缩放未启用时原样返回。
8. CheckTimestamp 只在线路启用时间戳后可用，用于校验到达段的先后；第一条 TSval 直接接受并记入最近有效值。
9. 之后更小的 TSval 判为过期，返回 ErrTimestampStale 且 Reason 为 paws，最近有效值保持不变；相等值接受；接收与拦截分别计数。
10. 回绕附近按有符号差值判定新旧，最近有效值为 0xFFFFFFF0 时再出现 5 要视为更新而不是过期。
11. Snapshot 导出配置、生效选项、最近 TSval 与全部计数；Restore 只接受版本 1 且配置一致的快照，恢复后判定从上次位置继续。

硬约束：协商结果在连接生命周期内不再改变，Current、EffectiveMSS 与 EncodeScale 读到的必须是同一次协商的产物；PAWS 最近值与计数要能通过快照跨重启延续；同一实例上的调用互斥，不得出现半更新的协商状态；过期段的判定只累计接收侧计数，不回头改动已经生效的选项。

整理成一页协商对照：MSS 取小与钳制后的生效值、两侧窗口移位的组合结果、时间戳回绕前后的两次判定，以及 SACK 两个方向各自是否放行。
