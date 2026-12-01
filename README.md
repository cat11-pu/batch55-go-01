凌晨两点，邮件网关的 SASL 认证成功率从九成九掉到四成，抓包显示同一个 client-final 被网关重发了两遍，两遍都拿到了不同的服务端签名；另有一批已经过了存活时间的会话仍在被继续推进，运维只能整批踢掉连接重来。网关侧的重试策略是失败后原样重放同一个 client-final，而两次返回的签名并不相同，审计里只剩下两条对不上的记录。范围是 gsb/batch55-go-auth-11 的 scram_handshake.go，包名 task，核心类型 ScramHandshake，负责服务端侧的 SCRAM-SHA-256 会话：下发 nonce 与盐、校验 client-final 的每一段、产出服务端签名，并在会话表上维护存活时间与终结语义。

公开接口：NewScramHandshake(cfg ScramConfig) *ScramHandshake；SetPassword(user, password string) error；SetChannelBinding(mode string) error；Start(user, clientFirst string) (ScramOffer, error)；Continue(sessionID, clientFinal string) (ScramFinish, error)；Abort(sessionID string) error；SessionState(sessionID string) (SessionInfo, bool)；SessionCount() int；Sweep() int；Stats() ScramStats；Snapshot() ScramSnapshot；Restore(snap ScramSnapshot) error。client-first 只接受 n,, 前缀，用户名与 nonce 从消息里取；口令材料按迭代数做 PBKDF2 派生，proof 校验走 ClientKey 异或还原。

需要落地的行为：
1. SetPassword 用随机盐与配置的迭代数派生存储材料，用户名或口令为空返回 ErrInvalidInput；Start 对没有登记口令的用户返回 ErrUnknownUser。
2. Start 解析 n,, 之后的用户名与 nonce，前缀不对、字段缺失或用户名与入参不一致都返回 ErrClientFirstInvalid。
3. 服务端 nonce 以客户端 nonce 为前缀追加随机后缀，会话标识独立生成，同一用户连续两次 Start 得到不同会话与不同 nonce。
4. client-final 必须同时带 c、r、p 三个字段，缺任何一个或 proof 不是三十二字节都返回 ErrClientFinalInvalid。
5. client-final 的 r 必须以服务端下发的 nonce 为前缀，不以它为前缀时在 client-final 阶段就返回 ErrNonceMismatch 并终结会话，不能等 proof 算完再失败。
6. c 字段按 base64 解出 gs2 头，n,, 表示无通道绑定，p=tls-unique 表示声明通道绑定；声明值与会话协商值不一致返回 ErrChannelBindingMismatch 并终结会话。
7. 会话只在 started 状态接受 client-final，同一会话第二次提交必须拒绝并返回 ErrSessionClosed，不能给出第二个服务端签名。
8. 超过存活时间的会话返回 ErrSessionExpired 并转入终结态；Sweep 按同一口径清理并返回清理数量。
9. proof 用存储的 StoredKey 与认证消息算出 ClientSignature，再与提交值异或还原 ClientKey，哈希对不上返回 ErrProofInvalid。
10. 校验通过返回 ServerSignature，会话转入 finished；SessionState 能查到用户、nonce 与状态，SessionCount 只统计 started。
11. Abort 把 started 会话转成 aborted 并计数，未知会话返回 ErrUnknownSession；Stats 给出 Created、Finished、Aborted、Rejected、Active 五个计数。
12. Snapshot 导出账户材料与会话表，Restore 只接受版本 1 否则返回 ErrInvalidInput。

硬约束：Start、Continue、Abort、Sweep 与会话表读写互斥，同一会话的两次 client-final 不能交叉推进；proof 校验与状态迁移必须原子，失败时先落终结态再返回错误；账户材料与会话表要能通过快照跨重启延续，恢复后同一个 client-final 仍能完成握手；会话一旦终结，除 Sweep 之外没有任何入口可以把它重新打开；自查以 go test ./... 全量通过为准。

交付物是三种失败情形的落点对照：nonce 前缀不符停在哪个阶段、重复 client-final 返回什么、通道绑定不符后会话处于什么状态，外加一次成功握手返回的服务端签名。
