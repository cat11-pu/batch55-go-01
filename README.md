值班同事在核对设备登录审计时发现，同一条到 TACACS+ 服务器的长连接上，两个会话的响应互相顶掉：后到的那条响应把先到的会话整条关掉，同连接其余会话跟着全部不可用；重连之后 session ID 还出现了重复使用，旧请求的响应被投递到新会话上。运维要求把会话表、包序校验、报文框架校验三件事拆开，一次异常只影响该影响的范围。范围是 gsb/batch55-go-net-21 的 tacacs_session_multiplex.go，包名 task，核心类型 TacacsMux，负责一条连接上按 session ID 多路复用会话、记录每个会话的包序与未完成交互、并在框架错误时标记整条连接，错误统一用导出的 Err 变量表达。

公开接口：NewTacacsMux(cfg MuxConfig) *TacacsMux；OpenSession(user string, flags int) (SessionID, error)；Send(sid SessionID, seq uint8, body []byte) (RequestID, error)；FrameHeader(declared int) error；OnResponse(sid SessionID, seq uint8, status int, body []byte) (Delivery, error)；CloseSession(sid SessionID) error；Active() int；Stats() MuxStats；Snapshot() (MuxState, error)；Restore(s MuxState) error。MuxConfig 含 MaxSessions、MaxBody、MaxInteractions，小于等于零时分别按 16、4096、4 处理；flags 取 FlagAuthen、FlagAuthor、FlagAcct，status 取 StatusOK、StatusContinue、StatusError，Delivery 要带上会话、请求序号、seq、status、body 与是否终态。

需要落地的行为：
1. OpenSession 每次分配严格递增的非零 SessionID，user 为空、flags 为 0 或含 FlagAuthen/FlagAuthor/FlagAcct 之外的位都返回 ErrInvalidInput。
2. 活动会话数达到 MaxSessions 时 OpenSession 返回 ErrTooManySessions；连接已因框架错误失败时返回 ErrConnFailed。
3. Send 对未知会话返回 ErrNoSession，对已关闭会话返回 ErrSessionClosed；seq 必须严格大于该会话上一次发送的 seq，否则返回 ErrSeqRegression。
4. Send 的 body 长度超过 MaxBody 返回 ErrBodyTooLarge；该会话未完成交互数达到 MaxInteractions 时返回 ErrTooManyInteractions。
5. Send 返回全局递增的 RequestID，同时累加 Stats 的 Sent 与 Interactions；一次终态响应或 CONTINUE 响应会腾出一个交互配额。
6. FrameHeader 校验报文头声明的 body 长度，声明值不在 1 到 MaxBody 之间返回 ErrFrameLength，并把整条连接标记为失败。
7. 连接标记失败后，全部会话一并失败、活动会话数归零、Stats 的 ConnFailed 加一，之后的 OpenSession 与 Send 都返回 ErrConnFailed。
8. OnResponse 对未知会话返回 ErrNoSession；此前声明过长度时，响应 body 的实际长度与声明值不一致同样按框架错误处理，整条连接不可用。
9. 响应 seq 与该会话最后一次请求的 seq 不一致时返回 ErrSeqMismatch，SeqErrors 加一，并且只终止这一条会话，同连接的其他会话继续可用。
10. status 为 StatusOK 或 StatusError 时本次交互结束，Delivery 的 Final 为 true、未完成交互数减一；status 为 StatusContinue 且会话带 AUTHOR 或 ACCT 标志时 Final 为 false，会话保留并可继续发送下一个 seq，不提前释放 SessionID。
11. 纯 AUTHEN 会话收到 CONTINUE 返回 ErrUnexpectedStatus 并终止该会话；CloseSession 关闭会话并计数，重复关闭返回 ErrSessionClosed，未知会话返回 ErrNoSession。

硬约束：Send、OnResponse、CloseSession、FrameHeader 之间互斥，一次响应读到的会话记录与统计必须来自同一时刻；会话表、请求序号、连接失败标记与全部计数要能通过 Snapshot/Restore 跨重启延续，Restore 只接受版本 1，其余版本返回 ErrInvalidInput；自查以 go test ./... 全量通过为准。

交付物是三条会话的交错时序记录：每条会话的 SessionID、每次 Send 的 seq 与 RequestID、CONTINUE 之后续发的 seq 值，以及一次声明长度越界后的连接状态与失败会话数。
