下载集群的运维群在一天里三次收到同一条投诉：大文件传到九成左右突然断开，客户端报连接被对端重置，可服务端抓包里根本没有自己发出过 RST。安全组复现后确认，攻击者只要猜到四元组和一段接收窗口内的序号，就能凭伪造的 RST 把连接掐断；另一路探测则用 SYN 扰乱同一连接。范围是 gsb/batch55-go-net-02 的 reset_injection_guard.go，包名 task，核心类型 ResetInjectionGuard，按接收窗口裁决 RST 与 SYN，把能确认的关闭与仅需挑战的可疑注入分开处理。

连接表用本地地址与对端地址组成的 ConnKey 做键。NewResetInjectionGuard(cfg ResetGuardConfig) (*ResetInjectionGuard, error) 负责校验配置，接收窗口、每秒挑战预算、窗口毫秒数与重复注入冷却毫秒数都在 ResetGuardConfig 里，时钟由 Now 字段注入以便核对时间窗。OpenConnection(key ConnKey, rcvNxt uint32) error 登记已建立连接，CloseConnection(key ConnKey) error 主动下线，AdvanceRCVNxt(key ConnKey, delta uint32) error 在收到确认后推进期望序号。InjectRST(key ConnKey, seq uint32) (InjectionVerdict, error) 与 InjectSYN 同样签名，返回 closed、challenged、dropped、suppressed、ignored 五种裁决之一。巡检需要 ActiveConnections() int、State(key ConnKey) (ConnState, bool)、ChallengeBudgetRemaining() int、Stats() GuardStats 与 PrefixStats(prefix string) PrefixCounters，Snapshot 与 Restore 搬迁连接表，Reset 清空。

需要落地的行为：
1. 配置里接收窗口为 0、挑战预算非正、窗口或冷却时长为 0 时，构造返回 ErrInvalidConfig。
2. 键的本地地址或对端地址为空时 OpenConnection 返回 ErrInvalidConnection；同一键重复登记返回 ErrDuplicateConnection。
3. RST 序号精确等于 RCV.NXT 时立即关闭连接，裁决为 closed，活动连接数减一，后续注入按迟到处理。
4. 落在 [RCV.NXT, RCV.NXT+窗口) 之外、或小于 RCV.NXT 的 RST 一律静默丢弃，裁决 dropped，连接保持 ESTABLISHED。
5. 落在窗口内但不等于 RCV.NXT 的 RST 只回挑战应答，裁决 challenged，连接不关闭。
6. 窗口内非期望序号的 SYN 同样只回挑战应答并累加 SYNChallenges，连接不进入 SYN-RECEIVED；窗口外 SYN 直接丢弃。
7. 每秒挑战预算按当前活动连接数均分，每条连接在每个窗口内最多用掉自己那一份，用尽后同类注入裁决 suppressed。
8. 同一四元组在冷却毫秒数内的重复注入合并计数，只保留一次挑战机会，重复部分计入 Suppressed 与 Coalesced。
9. 连接关闭后迟到的 RST 或 SYN 只记入 LateInjections 与对应前缀的 Late，不改状态、不产生挑战。
10. Stats 汇总打开、关闭、RST 检查、SYN 检查、挑战、抑制、丢弃、合并与迟到九类计数；PrefixStats 按对端地址前缀聚合注入、挑战、抑制、丢弃与迟到。
11. AdvanceRCVNxt 只对未关闭连接生效，推进后原期望序号落入窗口外，按 dropped 处理；未知或已关闭连接返回 ErrUnknownConnection。
12. Snapshot 带版本号，Restore 遇到未知版本返回 ErrSnapshotVersion 且连接表保持原样；Reset 清空连接表、前缀计数与全部统计。

硬约束：所有读写在同一把锁下完成，并发注入不能丢计数；快照恢复整体替换连接表，失败时旧表仍可查询；挑战预算按窗口重算，不能凭累计值无限透支。

交付物是一份离路注入的处置账：精确命中期望序号、窗口外、关闭后迟到三类 RST 的裁决与计数，一次推进期望序号后旧序号被丢弃的记录，以及跨进程恢复后仍保持的已建立与已关闭连接清单。
