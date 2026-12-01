解析服务的上游连接数在晚高峰翻了三倍，超时集中在同一个上游，事后核对发现应答按查询号交付时没有核对问题区，连接池还把仍有在途查询的连接当成空闲回收了。范围是 gsb/batch55-go-net-19 的 dns_tcp_pipeline.go，包名 task，核心类型 TcpPipeline，负责为每个上游连接维护发送队列、在途查询表与等待队列，并按两字节长度前缀切分报文。

公开接口：NewTcpPipeline(cfg PipelineConfig) *TcpPipeline；Acquire(server string) (ConnID, error)；Release(conn ConnID) error；Send(conn ConnID, q Query, now time.Time) (QueryID, error)；NextFrame(conn ConnID) ([]byte, error)；OnFrame(conn ConnID, raw []byte, now time.Time) (Response, error)；Cancel(conn ConnID, id QueryID) error；Reap(now time.Time) int；Inflight(conn ConnID) int；Stats() PipelineStats；Snapshot() (PipelineState, error)；Restore(s PipelineState) error。

需要落地的行为：
1. Acquire 对同一上游返回同一个连接号；连接数达到 MaxConns 时新上游返回 ErrTooManyConnections；空上游返回 ErrInvalidInput。
2. Send 校验查询号、名字与类型，缺一返回 ErrInvalidInput；未知连接返回 ErrUnknownConnection；报文按两字节长度前缀加头部与单条问题区编码，压入该连接的发送队列，编码使用标准查询标志。
3. NextFrame 按先进先出取出一帧；队列为空返回 ErrNoFrame；未知连接返回 ErrUnknownConnection。
4. 同一连接的在途查询达到 MaxInflight 时，新查询进入等待队列并返回 ErrQueued；等待窗口用尽或等待队列也满时返回 ErrPipelineFull，不无限排队。
5. OnFrame 先校验长度前缀与报文结构，前缀与剩余长度不一致、头部不足或域名标签越界都返回 ErrBadFrame，域名标签长度为零表示结束，累计长度不得超过报文剩余字节。
6. 应答按查询号匹配在途查询；匹配后还要校验问题区的名字与类型，不一致时把该查询移出在途表并拒绝交付，累计错配并返回 ErrQuestionMismatch，不能按查询号直接交付。
7. 问题区一致时交付应答并释放名额，等待队列里最早的一条随即转入在途并补进发送队列，补进去的那一帧沿用原查询号。
8. 查询号没有登记时返回 ErrUnknownQuery，在途状态保持不变。
9. Cancel 可以撤销在途或等待中的查询并释放名额，重复撤销返回 ErrUnknownQuery。
10. Reap 只关闭空闲超过 IdleTimeout 且没有在途查询与等待查询的连接，返回关闭条数；带回在途查询的连接一律保留。
11. Snapshot 导出连接、在途、等待、发送队列与计数；Restore 只接受版本 1 且配置一致的快照。

硬约束：同一连接上的 Send、OnFrame、Cancel 与 Reap 互斥，在途表与发送队列必须同时更新；等待队列里的查询被提升时不能丢帧，也不能重复计数；连接号与在途状态要能通过快照跨重启延续；关闭连接前未完成的查询不再接受迟到的应答。

最后交一份管道核对单：一帧查询的长度前缀与问题区字段、一次乱序应答的匹配结果、一次问题区不符的丢弃与计数，以及空闲回收前后连接号是否还能使用。
