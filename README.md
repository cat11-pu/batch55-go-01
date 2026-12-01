交易终端的被动模式上传通道连续三周被投诉：客户侧防火墙把数据连接判成来路不明的回连，明明是同一个会话刚拿到的端口，数据侧却是另一台机器抢先连进来；事后核对端口池，同一个号先后被发给了两个会话。范围是 gsb/batch55-go-net-11 的 pasv_data_channel.go，包名 task，核心类型 PasvGuard，负责在控制会话请求被动模式时从配置段租出监听端口、把租约绑定到会话与允许的数据源地址、并在传输结束或租约到期后把端口还回池子。

对外的调用面是 NewPasvGuard(cfg PasvConfig) *PasvGuard；Request(session, peer string, now time.Time) (Lease, error)；Accept(leaseID, peer string, now time.Time) error；Release(leaseID string) error；Renew(leaseID string, now time.Time) error；Lookup(port int) (Lease, bool)；Lease(leaseID string) (Lease, bool)；Expire(now time.Time) int；Stats() PasvStats；Snapshot() (PasvState, error)；Restore(s PasvState) error。Lease 带租约标识、端口、会话、绑定地址、是否已建立、过期时间与续租次数，PasvStats 带当前租约数、已建立数、独立会话数、接受数、拒绝数、过期回收数与耗尽次数。

要满足的条款：
1. Request 在会话标识或绑定地址为空时返回 ErrInvalidInput，否则从 PortLow 到 PortHigh 之间取当前空闲的最小端口，租约标识固定为 lease-<端口>，过期时间取当前时间加 TTL。
2. Request 发现该会话已经持有租约时，先把旧租约释放再分配新的，同一会话始终最多只有一条租约，不额外占用端口。
3. 端口段里没有空闲端口时返回 ErrNoPort，并带上最早可回收租约的剩余时间，调用方用 errors.As 取 *NoPortError 读 Earliest；这次失败不能覆盖或作废任何在用端口。
4. Accept 对不存在的租约返回 ErrUnknownLease，对已经建立过数据连接的租约返回 ErrLeaseInUse。
5. Accept 的来源地址与租约绑定地址不一致时返回 ErrDataPeerMismatch，拒绝计数加一，租约本身保持未建立且仍可被正确来源使用。
6. Accept 在租约已过期时返回 ErrLeaseExpired；成功时把租约标记为已建立、接受数加一，之后 Lookup 返回的 Bound 为真。
7. Release 对不存在的租约返回 ErrUnknownLease；成功时端口立刻回到空闲集合，后续请求可以再次拿到同一个号。
8. Renew 对不存在的租约返回 ErrUnknownLease，对已过期的租约返回 ErrLeaseExpired，成功时把过期时间改为当前时间加 TTL 并让续租次数加一。
9. Expire 回收所有过期时间不晚于给定时刻的租约，返回回收数量并累加过期计数，被回收的端口不再出现在 Lookup 里。
10. Lookup 与 Lease 都返回租约副本，调用方改动返回结构不能影响内部状态；Stats 汇总当前租约数、已建立数、独立会话数、接受数、拒绝数、过期回收数与耗尽次数，计数只增不减。
11. Snapshot 导出带版本号的配置、按端口升序排列的租约列表与计数；Restore 只接受版本 1 且端口段与 TTL 都与实例一致的状态，否则返回 ErrInvalidInput。

工程约束：Request、Accept、Release、Renew、Expire 之间互斥，端口从空闲集合取出与写入租约要在同一个临界区完成，同一时刻一个端口只能属于一条租约；端口耗尽时不得挤掉在用租约；租约与计数要能通过快照跨重启延续，恢复后仍按原有过期时间判定。

交付物是一份端口池账本：同一会话连续两次请求后的租约条数、绑定地址不符时的返回码与租约存活状态、以及端口耗尽时随错误带出的最早回收剩余时间。
