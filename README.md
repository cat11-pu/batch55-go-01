内网出口的 NAT 在上个月被安全研究团队当面演示了一次突破：恶意网页连续发起大量出向连接，把出口端口摸成递增序列，再从外部按预测端口打进来，直接够到了办公网主机的内网服务。这种 slipstreaming 不依赖漏洞，只依赖端口分配可预测与入向过滤太松。范围是 gsb/batch55-go-net-10 的 nat_port_prediction_gate.go，包名 task，核心类型 PortPredictionGate，为每台主机分配随机端口块，块内按与块大小互质的固定步长跳选，并对入向报文做严格的映射与对端校验。

登记主机走 RegisterHost(host, secret string) error，秘密只用于导出块位置与步长；HostLayout(host string) (HostLayout, error) 把块起点与步长交给值班核对。出向分配是 OpenOutbound(req OutboundRequest) (uint16, error)，请求里带主机、内网源端口与外部目的地址端口；入向裁决是 AllowInbound(pkt InboundPacket) (InboundVerdict, error)，只认外部端口、源地址与源端口。释放映射用 Release(host string, externalPort uint16) error，巡检读取 MappingCount(host string) int、ActiveMappings() int 与 Stats() NATStats，Snapshot 与 Restore 搬迁主机块、映射和冷却表，Reset 清空网关。配置里的基础端口、块大小、块数量、冷却毫秒数与时钟函数都由 NATConfig 给出。

需要落地的行为：
1. 块大小小于 2、块数量非正、基础端口为零、冷却为负或端口范围越界时，构造返回 ErrInvalidConfig。
2. 主机名或秘密为空返回 ErrInvalidHost；同一主机重复登记返回 ErrHostExists。
3. 每台主机分到互不重叠的端口块，块起点由秘密导出并跳过已占用块，HostLayout 返回块起点与步长。
4. 外部端口在块内按与块大小互质的固定步长跳选，不按建立顺序从块首递增，攻击者观察到的序列不能还原成连续编号。
5. 入向报文只有在目标外部端口存在活动映射，且源地址、源端口与出向目的完全一致时才放行，裁决为 allowed。
6. 没有映射的端口、指向该主机却落在块外的报文、来自非对端的探测一律静默丢弃，不回 RST 或 ICMP 暴露端口状态，只累加 InboundDropped。
7. 映射释放后端口进入冷却毫秒数，冷却期内不复用给同一主机的新连接；块内其他端口都已占用时返回 ErrPortExhausted，并把这次失败计入 Exhausted 与 CooldownRejects。
8. 同一主机、同一内网源端口、同一外部目的的重复出向请求返回同一个外部端口，不新增映射也不推进候选游标。
9. 出向请求缺少目的地址或目的端口返回 ErrInvalidRequest；主机没有登记返回 ErrUnknownHost。
10. Release 对未登记主机返回 ErrUnknownHost，对已登记主机上不存在的映射返回 ErrNoMapping。
11. Snapshot 带版本号与主机块、候选游标、映射、冷却表，Restore 遇到未知版本返回 ErrSnapshotVersion 且保持原状态；Reset 清空主机、映射、冷却与全部计数。

硬约束：分配与入向裁决在同一把锁内完成，并发出向不能拿到同一个外部端口；快照恢复整体替换主机块、映射与冷却表，失败时旧状态仍可查询；端口块与冷却表是容量上限，不能靠扩大块或提前过期绕开。

交付物是一份端口预测防护的核对账：八次连续出向分配的外部端口序列、一次同四元组重复请求的端口复用、一组非对端探测的丢弃计数，以及释放后冷却期内分配失败的错误码。
