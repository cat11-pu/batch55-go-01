UDP 中继上线后，抓包同事发现同一关联里出现两个不同源端口的报文，中继把两个都当成客户端转发；带分片标志的数据报也被原样送出，接收端始终拼不起来；控制连接断开后，旧关联还能凭残留映射继续发数据。范围是 gsb/batch55-go-net-05 的 udp_associate_relay.go，包名 task，核心类型 UdpAssociate，围绕一张以控制连接为根的关联表管理客户端端点、目标映射与回收。

关联由 Associate(controlID string, requested Endpoint, now time.Time) (string, error) 建立，请求端点为 0.0.0.0:0 时进入待锁定状态。数据报走 HandleDatagram(assocID string, src Endpoint, packet []byte, now time.Time) (Forward, error)，入参是完整 SOCKS5 UDP 请求头加载荷；回程封装用 WrapReply(target Endpoint, payload []byte) ([]byte, error)。Sweep(now time.Time) int 回收空闲映射与关联，Close(assocID string) error 关闭单条关联，CloseControl(controlID string) int 关闭整条控制连接下的关联。Client(assocID string) (Endpoint, error) 与 Mappings(assocID string) ([]Endpoint, error) 用于核对，Snapshot 与 Restore 负责跨重启，Stats 统计关联、映射、转发与三类丢弃。

需要落地的行为：
1. 每条控制连接只允许一条关联，重复 Associate 返回 ErrControlInUse；空 controlID 返回 ErrInvalidControl。
2. 请求端点必须是合法 IP:port；0.0.0.0:0 之外的不确定地址按 ErrInvalidEndpoint 拒绝。
3. 请求端点为 0.0.0.0:0 时由首个通过校验的数据报锁定源端点，此后其他源端点按伪造丢弃且不建映射，锁定后不可改写。
4. 数据报头两个保留字节必须为零，地址类型只支持 IPv4、IPv6 与域名，端口为零或长度不足按 ErrMalformedPacket 丢弃并计数。
5. FRAG 非零的数据报整份丢弃，既不解析目标地址也不建映射，且不计入转发。
6. 源端点与已锁定客户端不一致时返回 ErrSpoofedSource，丢弃计数加一，映射保持不变。
7. 目标映射以地址与端口为键，同一目标重复出现只刷新活跃时间，不重复计数。
8. 单条关联的映射数达到上限返回 ErrMappingLimit，且不建立新映射。
9. 映射超过 MappingIdle 由 Sweep 回收，整个关联超过 AssocIdle 一并回收；Sweep 返回回收的映射数与关联数之和。
10. Close 关闭单条关联并释放其映射，重复关闭返回 ErrUnknownAssociation。
11. 控制连接关闭会级联销毁其全部关联与映射，之后的数据报按未知关联丢弃，不能凭残留映射继续转发。
12. WrapReply 生成保留位为零、FRAG 为零的回程头，地址与端口取自 target；数据报超过 MaxDatagram 返回 ErrDatagramTooLarge。

硬约束：关联、映射与锁定状态必须在同一张表里原子更新；控制连接关闭的级联回收不可留下孤儿映射；快照恢复要还原锁定端点、映射集合与关联编号推进。

自查以 go test ./... 全量通过为准，不得改动断言、跳过条目或按固定输入写死；锁定与级联回收请自行补验。

交付物是一份 UDP 中继对账：一条关联从建立到转发首个数据报的端点锁定记录，一次伪造源与一次分片丢弃各自的计数，一张映射上限前后的目标清单，以及 WrapReply 的逐字节回程头。
