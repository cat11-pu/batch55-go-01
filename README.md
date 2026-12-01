区域运营商的拨号网关在凌晨批量掉线，监控里隧道状态还停在协商第二步，会话表却已经被清空；重连的客户端拿着同一个对端编号又被分配了一次，第二天对账发现编号复用让两个用户的计费串到了一起。范围是 gsb/batch55-go-net-13 的 l2tp_session_registry.go，包名 task，核心类型 TunnelRegistry，负责登记隧道控制连接的两侧编号、维护协商状态、给会话分配带归属校验的标识，并在关闭或超时后级联回收。对账口径要求编号一旦关闭就进墓碑，只有进程重启才允许重新领取。

登记表接口：NewTunnelRegistry(cfg TunnelConfig) *TunnelRegistry；OpenTunnel(local, remote uint16, now time.Time) (Tunnel, error)；Advance(tunnelID uint16) (Tunnel, error)；OpenSession(tunnelID, local, remote uint16) (Session, error)；Keepalive(tunnelID uint16, now time.Time) error；CloseSession(tunnelID, sessionID uint16) error；CloseTunnel(tunnelID uint16) error；Active(tunnelID uint16) int；Tunnel(tunnelID uint16) (Tunnel, bool)；Sessions(tunnelID uint16) []Session；Expire(now time.Time) int；Stats() RegistryStats；Snapshot() (RegistryState, error)；Restore(s RegistryState) error。Tunnel 带两侧隧道编号、状态、会话上限、建立时间、最后活跃时间、在线会话数与保活次数。

登记规则：
1. OpenTunnel 在任一侧编号为 0 时返回 ErrInvalidInput；同一本端编号未拆除前再次建立返回 ErrTunnelConflict。
2. 同一对端编号未拆除前被另一条隧道占用时返回 ErrTunnelConflict，不能让两条隧道同时指向一个对端标识。
3. 新隧道从 sccrq 开始，Advance 依次推进到 sccrp 与 established，进入 established 之后再推进返回 ErrInvalidState。
4. OpenSession 要求隧道已经 established，否则返回 ErrTunnelNotEstablished；隧道已经关闭时返回 ErrIDNotReusable。
5. 会话任一侧编号为 0 返回 ErrInvalidInput；对端会话编号超过该隧道声明的上限返回 ErrSessionOwnerMismatch，上限来自实例配置，默认 65535。
6. 同一隧道内本端或对端会话编号重复返回 ErrSessionConflict，失败时不改变会话表。
7. Keepalive 只刷新最后活跃时间与保活次数，不改变隧道状态，也不重置或删除任何会话。
8. Keepalive 对未知隧道返回 ErrUnknownTunnel，对尚未建立的隧道返回 ErrTunnelNotEstablished。
9. CloseSession 删除指定会话，未知会话返回 ErrUnknownSession；对已关闭隧道调用返回 ErrTunnelClosed。
10. CloseTunnel 清空该隧道全部会话并登记已关闭记录，对已关闭隧道再次调用返回 ErrTunnelClosed；关闭过的本端编号在重启前不可再用于开隧道或开会话，否则 ErrIDNotReusable。
11. Expire 关闭最后活跃时间加空闲超时已到达的隧道并级联回收会话，返回关闭数量；Snapshot 导出隧道、会话、已关闭编号与计数，Restore 只接受版本 1 且配置一致的状态。

并发与时序：OpenTunnel、Advance、OpenSession、Keepalive、CloseTunnel、Expire 之间互斥，编号占用检查与写入必须在同一个临界区完成；同一对端编号不能被两条隧道同时持有；隧道状态、会话表与已关闭编号要能通过快照跨重启延续，恢复后仍按原空闲超时判定；保活与超时共用最后活跃时间，不能各自维护一份。

交付物是编号台账：对端编号冲突的那一次拒绝、保活前后的隧道状态与在线会话数、以及超时关闭后旧编号再次被使用时的返回码。
