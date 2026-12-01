内核密钥保留服务在业务高峰期被压出重复上呼：同一个密钥描述同时来了七八个请求，每个请求各自触发一次外部构造，回调方日志里同一份密钥被造了多次，授权密钥却没起任何拦截作用。更糟的是某次外部构造超时之后，这个密钥在接下来一分钟里既没有重新上呼，也没有把失败原因告诉等待者；而另一个毫不相干的密钥也跟着被拒了。

范围是 gsb/batch55-go-sys-25 的 request_key_upcall_broker.go，包名 task，核心类型 UpcallBroker，负责把同一密钥的构造请求归并到一次上呼、校验认领者携带的授权密钥、按提交顺序向等待者广播结果，以及维护带期限的负向状态。

公开接口：NewUpcallBroker(cfg BrokerConfig) *UpcallBroker；Submit(req KeyRequest) (Ticket, error)；Claim(description, authKey string) (Claim, error)；Complete(description, authKey, payload string) (string, error)；Fail(description, authKey, reason string) error；Wait(t Ticket) (string, error)；Status(description string) (KeyState, bool)；Expire() int；UpcallCount() int；Waiters(description string) int；Stats() BrokerStats；Snapshot() BrokerSnapshot；Restore(snap BrokerSnapshot) error。摘要按密钥描述、一个零字节与提交内容拼接后做 SHA-256，输出小写十六进制。

需要落地的行为：
1. Submit 要求密钥描述、请求者、授权密钥都非空，缺一项返回 ErrInvalidInput；同一描述第一次提交建立待构造记录并从 1 开始发票据。
2. 同一密钥已有在途或已完成的记录时，后续提交不再触发上呼，只追加等待票据，序号按到达顺序递增。
3. Claim 遇到不存在的描述返回 ErrUnknownKey；授权密钥为空或不匹配返回 ErrNoAuthority，这次拒绝不得删除请求，之后携带正确授权密钥的认领仍能完成它。
4. 授权匹配且仍在等待认领时，Claim 返回 callout 信息与截止时刻，状态转为已认领；重复认领返回 ErrAlreadyClaimed，已完成的密钥返回 ErrAlreadyComplete。
5. Complete 要求该密钥已被认领且授权密钥匹配，未认领返回 ErrNotClaimed，授权不符返回 ErrNoAuthority；成功后摘要写入记录，所有等待者拿到同一份摘要，整条链只发生一次上呼。
6. Fail 只在已认领状态生效，未认领返回 ErrNotClaimed；失败原因写入负向记录，负向期限从配置读取，reason 为空时记为 callout-failed。
7. 负向状态只作用于同一密钥：有效期内新的 Submit 返回 ErrNegative 且不计新上呼；超过期限后由 Expire 清掉记录，同一密钥可以重新触发一次上呼。其它密钥的上呼与认领不受影响。
8. Expire 把超过截止时刻的待构造或已认领记录转成负向，原因记为 timeout，返回本次转换条数；同时清理已经过期的负向记录。
9. Wait 按票据取结果：描述不存在返回 ErrUnknownKey，票据序号不在该密钥的等待队列返回 ErrUnknownTicket，构造未完成返回 ErrPending，负向返回 ErrNegative，完成则返回摘要。
10. Status 返回状态、原因、摘要、等待者数、上呼数与两个时刻；状态取值只能是 pending、claimed、ready、negative。
11. Snapshot 输出版本 1 的记录表与累计上呼数，Restore 只接受版本 1，否则返回 ErrInvalidInput；记录里的等待者顺序与摘要必须原样恢复。
12. Stats 汇总上呼总数、各状态条数、等待者总数、负向命中数与超时转换数；Expire 的转换结果与统计计数保持一致。

硬约束：Submit、Claim、Complete、Fail、Expire 共用一把锁，同一密钥的并发提交只能产生一条记录与一次上呼；等待者按票据序号取结果，先完成的写入对之后所有 Wait 可见；负向状态与记录表要能通过快照跨重启延续，Restore 之后票据仍然有效，自查以 go test ./... 全量通过为准。

汇总时请给出同一密钥三次并发提交的时序说明：上呼次数、两张票据拿到的摘要、被拒绝的认领之后请求是否还在，以及负向状态解除前后同一密钥与另一密钥的对照结果。
