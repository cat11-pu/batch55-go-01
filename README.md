值班同事在话务割接时抓到一段呼叫记录：主叫侧已经收到 180 振铃，INVITE 仍按五百毫秒的节奏不断重发，直到三十二秒总超时才停；另一次收到 486 后事务直接消失，ACK 只发了一次，重传的 486 也没人再应答；交换机的抓包时间戳还显示 180 之后仍有重传，说明 1xx 没有真正停掉定时器。范围是 gsb/batch55-go-net-07 的 sip_invite_tx_fsm.go，包名 task，核心类型 SipInviteTx，按注入时钟推进 Calling、Proceeding、Completed、Terminated 四个状态，定时器 A、B、D 的取值全部由配置与当前状态推导。

公开接口：NewSipInviteTx(cfg TxConfig) *SipInviteTx；Send(req Request, now time.Time) error；Receive(resp Response, now time.Time) error；Tick(now time.Time) []Event；State() TxStateKind；NextTimer(now time.Time) (string, time.Time)；TimerValue(name string) time.Duration；SetT1(d time.Duration) error；Snapshot() (TxSnapshot, error)；Restore(s TxSnapshot) error；Stats() TxStats。

需要落地的行为：
1. Send 只接受方法为 INVITE、URI 与分支标识非空的请求，成功后进入 Calling，发送计数加一，再次 Send 返回 ErrAlreadySent。
2. 事务未发出时 Receive 返回 ErrNotSent；响应码不在 100 到 699 之间返回 ErrInvalidResponse，直接拒绝且不改变状态与计数。
3. 定时器 A 从 T1 起算，到期产生一次重传事件，间隔逐次翻倍并以 T2 封顶；Tick 一次跨过多个间隔时按每个到期点各给出一条事件，事件里带定时器名与到期时刻。
4. 定时器 B 固定为 64 倍 T1，截止时产生超时事件并进入 Terminated，超时事件带定时器名 B 与截止时刻，之后 Tick 不再产生事件，NextTimer 返回空。
5. TimerValue 对 A 返回当前间隔，对 B 返回 64 倍 T1，对 D 在不可靠传输下返回 32 秒、可靠传输下返回 0，未知名称返回 0；可靠传输下 D 为 0 表示不设停留窗口。
6. SetT1 只接受正数且只能在发出前调用，发出后调用返回 ErrTransactionActive，已有定时器取值不受影响。
7. 收到 1xx 进入 Proceeding 并停定时器 A，但 B 继续计时；后续 1xx 只刷新响应计数，不重启 A。
8. 收到 3xx 到 6xx 进入 Completed 并发一次 ACK，D 到期才 Terminated，重传的最终响应只重发 ACK 且不重置 D，Completed 期间重复到达的最终响应不改写完成时刻。
9. 收到 2xx 直接 Terminated，不启动 D，也不由事务层发 ACK，避免会话层重复确认。
10. NextTimer 在 Calling 取 A 与 B 的较早者，在 Proceeding 只返回 B，在 Completed 返回 D，终止后没有条目。
11. Snapshot 与 Restore 覆盖配置、状态、定时器剩余值与累计计数，只接受版本 1；恢复后继续 Tick 的事件序列与原事务一致。

硬约束：状态迁移、定时器取值与计数器在同一临界区提交；定时器推进只依赖传入时间，不做真实睡眠；终止结论不可回退；快照要能跨重启延续事务。

以 go test ./... 作为唯一判据，全部用例通过且不得跳过或改断言；并发收发与快照恢复需自行补验。

交付物是一张定时器推进表：A 的前四次到期时刻、B 的总超时点、486 之后的重传 ACK 次数、200 到达时 ACK 计数的取值、D 定时器在可靠传输下的取值，以及事务最终的状态取值。
