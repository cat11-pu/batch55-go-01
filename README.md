正向代理按主体放行上线两周后，安全评审在隧道台账里发现三类对不上的记录：一个只允许访问公司域的账号，把目标域名解析到内网地址后仍然建起了隧道；并发额度按已建立连接算，临时隧道在解析阶段就把名额吃满，拒绝时又冒出一个新编号；控制连接断开重连后，空闲回收把仍在传数据的隧道算了进去。范围是 gsb/batch55-go-net-04 的 connect_tunnel_policy.go，包名 task，核心类型 TunnelArbiter，负责 CONNECT 目标的两轮裁决、每主体并发上限与空闲回收。

准入先走 Grant(user, authority string, now time.Time) (TunnelGrant, error)：端口必须在白名单里，主体必须有一条目标域允许列表，字面 IP 是否放行由配置决定，名额已满时直接拒绝。解析结果回来后调用 ResolveHook(authority string, ips []string) error 做第二轮裁决；已建立的隧道用 Revalidate(id string) error 重新核对当前允许列表。归还走 Release(id string) error，空闲回收走 SweepIdle(now time.Time) []string，数据活动用 Touch(id string, now time.Time) error 刷新，控制连接重建用 RebuildControl(id string, now time.Time) error 登记。Active(user string) int 与 Inspect(id string) (TunnelGrant, error) 供台账核对，SetACL 支持按主体热更新，Snapshot 与 Restore 负责跨重启，Stats 统计发放、拒绝、解析、归还、撤销、回收与占用七类数字，Reset 清空全部状态。

需要落地的行为：
1. authority 必须是 host:port，端口缺失、为零或非数字按 ErrInvalidAuthority 拒绝，主机名统一小写。
2. 端口不在白名单返回 ErrPortDenied；主体不在允许列表返回 ErrUserNotAllowed；目标域不在该主体允许范围返回 ErrTargetNotAllowed。
3. 允许列表里的 *.corp.example 只匹配至少多一层标签的名字，apex 本身不算命中。
4. 字面 IP 在配置未放行时返回 ErrLiteralIPDenied，不进入解析阶段。
5. 第一轮通过后分配单调递增的隧道号并返回 pending 状态，编号不复用；被拒绝的请求不占用编号与名额。
6. 解析结果落入禁止地址段时整体拒绝，撤销临时隧道并归还名额，返回 ErrResolvedTargetDenied。
7. 每主体并发上限按 pending 与 established 合计计算，达到上限返回 ErrTunnelLimit，且不分配新编号。
8. 解析通过的临时隧道转为 established；对 pending 隧道调用 Revalidate 返回 ErrTunnelNotReady。
9. SetACL 删掉某个目标后，Revalidate 必须撤销已建立隧道并返回 ErrGrantRevoked，名额同步释放。
10. 空闲按最后一次数据活动计时，控制连接重建不刷新计时；超过 IdleTimeout 的隧道由 SweepIdle 回收并返回编号。
11. Release 未登记编号返回 ErrUnknownTunnel；快照恢复后未释放的隧道仍占名额，NextID 不回退。
12. Snapshot 带版本号，Restore 遇到未知版本返回 ErrSnapshotVersion，失败时台账保持原样。

硬约束：两轮裁决之间不得把未解析的目标当成已放行；名额判定必须先于编号分配；快照恢复要整体替换台账，恢复后的并发额度与编号推进保持连续。

自查以 go test ./... 全量通过为准，不得改动断言、跳过条目或按固定输入写死；并发准入与快照恢复请自行补验。

交付物是一份隧道准入台账：两次放行各自的编号与状态变化，一次解析后拒绝的撤销记录，一个主体占满额度时的编号计数，以及重建控制连接前后同一隧道的空闲计时对照。
