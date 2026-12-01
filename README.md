运维在凌晨收到一批 SSH 爆破告警，按来源核对后发现敲门端口被逐个试探，试探到一半的序列在窗口超时之后仍然保留着进度，服务端口就对试探来源放行了，签发的票据还在多个连接里重复使用。范围是 gsb/batch55-go-net-18 的 port_knock_sequence.go，包名 task，核心类型 KnockGate，负责按来源维护敲门进度、计算封禁并在序列完整命中后签发一次性票据。

公开接口：NewKnockGate(cfg KnockConfig) *KnockGate；Configure(sequence []int) error；Knock(src string, port int, now time.Time) (KnockResult, error)；Progress(src string) int；Ticket(src string) (string, bool)；Redeem(src string, ticket string, port int, now time.Time) error；Ban(src string, now time.Time) error；Expire(now time.Time) int；Stats() KnockStats；Snapshot() (KnockState, error)；Restore(s KnockState) error。

需要落地的行为：
1. Configure 要求序列非空、端口为正且不重复，非法输入返回 ErrInvalidInput；重新配置后所有来源的进度与票据作废。
2. Knock 要求来源非空、端口为正且配置里存在序列，否则返回 ErrInvalidInput；每个来源独立维护进度游标、首次敲门时间与最近敲门时间。
3. 敲门必须按序列逐位命中；命中错位时游标归零并累计失败，本次结果带 Reset 标记，进度保持 0，错位的那一次敲门本身不推进游标。
4. 相邻两次敲门超过 StepWindow，或从首次敲门起超过 TotalWindow，都要把游标归零并累计失败，不能保留已经命中的前缀，两个窗口同时生效，任一超时都要重置。
5. 失败次数达到 MaxFailures 时立即封禁该来源，封禁时长为 BanDuration，本次结果带 Banned 标记并累计封禁次数。
6. 封禁期内的敲门直接丢弃：返回 Banned 结果，既不推进进度也不增加失败次数；封禁过期后从零重新开始。
7. 序列完整命中后签发绑定来源与目标端口的一次性票据，票据有效期为 TicketTTL，该来源的序列随即作废，后续敲门只返回 Ignored。
8. Redeem 依次核对票据存在、内容一致、未兑换、端口一致与未过期，分别返回 ErrTicketUnknown、ErrTicketMismatch、ErrTicketUsed、ErrPortMismatch 与 ErrTicketExpired；兑换失败不消耗票据，只有成功才置为已用。
9. Ticket 只在票据存在且未兑换时返回真值；Progress 对未知来源返回 0。
10. Ban 可以立即封禁任意来源；Expire 清理封禁已过且票据已结束的来源，返回清理条数。
11. Snapshot 导出全部来源的游标、时间、票据与计数；Restore 只接受版本 1 且配置一致的快照。

硬约束：同一来源的敲门、兑换与清理互斥，进度、失败数与票据不得出现半更新；票据必须绑定来源与端口，兑换顺序不影响最终状态；游标与票据状态要能通过快照跨重启延续；封禁计数按来源累计，来源之间互不影响。

把核查结果整理成一份门槛核对表：一条完整序列的进度推进记录、三次错位后的封禁时刻与计数、同一票据兑换两次的返回，以及冷却结束后的重新计数。
