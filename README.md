边缘节点上线后的第二周，值班监控发现同一条连接把内存吃到水位线：抓包里只有 HEADERS 后面跟着一长串 CONTINUATION，END_HEADERS 始终不来，对端也不发 RST。逆向同事在测试连接上复现了这条路径，确认攻击者是在用永不结束的头块把解压前的头表缓冲撑爆，而路由层已经提前收到了半截头字段。范围是 gsb/batch55-go-net-06 的 continuation_flood_gate.go，包名 task，核心类型 ContinuationBudget，为每条连接建立头块账本，把帧数、字节与连接额度分开记账，超限时按连接级错误终止。

这套账本围绕 ContinuationBudget 展开，构造入口 NewContinuationBudget(cfg ContinuationConfig) (*ContinuationBudget, error) 校验单头块帧数上限、解压前字节上限、连接级帧额度与时间窗毫秒数，时钟从 Now 字段取。BeginHeaders(streamID uint32, frag HeaderFragment) error 开启头块并把首帧计入预算，AppendContinuation 追加后续片段，两处都接收同一个 HeaderFragment，其中 EndHeaders 标记头块是否收尾，PayloadBytes 与 PaddingBytes 分别描述有效载荷和填充，FieldCount 是解析出的头字段条数。AbortStream 放弃未结束头块，RoutingReady 回答某条流的完整头块能否交给路由层，PendingStreams 给出尚未收尾的流数，ConnectionFramesRemaining 返回当前窗口剩余额度。巡检还要 Stats() ContinuationStats、Snapshot 与 Restore，以及清空账本的 Reset。

需要落地的行为：
1. 单头块帧数上限、字节上限、连接帧额度或时间窗任一非正时，构造返回 ErrInvalidConfig。
2. 流号为零返回 ErrInvalidStreamID；PayloadBytes、PaddingBytes 或 FieldCount 为负返回 ErrInvalidFragment。
3. 同一流已经存在未结束头块时再次开启返回 ErrDuplicateHeaderBlock，不能覆盖原账目。
4. 没有未结束头块却收到 CONTINUATION 返回 ErrNoPendingHeaderBlock。
5. 单个头块的帧数超过上限返回 ErrHeaderFlood，整条连接终止，之后任何开启或追加都返回 ErrConnectionClosed。
6. 解压前累计字节超过上限返回 ErrHeaderBytesExceeded，同样按连接级错误终止并清掉该连接所有未结束头块。
7. 连接级帧额度按固定时间窗恢复，窗口内耗尽返回 ErrConnectionBudget，进入下一个窗口后重新获得完整额度。
8. END_HEADERS 未到达前头块片段不交给路由层，也不为该流分配业务处理，RoutingReady 只对已收尾头块为真。
9. PADDED 片段的填充计入解压前字节预算，但不计入头字段数；只有 FieldCount 参与字段统计。
10. AbortStream 只移除未结束头块，已消耗的连接帧额度不退还；未知流返回 ErrNoPendingHeaderBlock。
11. Snapshot 带版本号与未结束头块、已就绪流和帧用量，Restore 遇到未知版本返回 ErrSnapshotVersion 并保持原账本；Reset 清空全部账目与计数。

硬约束：账本的读写与窗口滚动在同一把锁内完成，并发片段不能重复扣减额度；快照恢复整体替换未结束头块与已就绪流，失败时旧账本仍可用；连接级额度只按时间窗恢复，不能因为流结束而提前返还。

交付物是一份头块越限的处置记录：帧数超限、字节超限与连接额度耗尽三组输入各自的错误码与累计计数，一个带填充的头块在解压前的字节账，以及连接终止后路由层仍为空的就绪集合。
