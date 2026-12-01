园区接入交换机上周出现一次典型的学习表耗尽攻击：一台被感染的办公主机在几十秒内伪造了成百上千个源 MAC，芯片地址表瞬间打满，同网段正常主机的单播开始泛洪，抓包能看到同一端口每秒新增几百个陌生源地址，网关侧还观测到同一个 MAC 在两个端口之间来回跳动。攻击者想用地址表溢出把流量打成广播，再顺手劫持同网段会话；现有实现只做了全表容量判断，既没有按端口配额，也没有把漂移和粘滞条目区分开。

范围是 gsb/batch55-go-net-17 的 mac_learning_quota.go，包名 task，核心类型 MacLearningQuota，按端口维护动态与粘滞 MAC 学习集，新 MAC 超配额只丢新帧，同一 MAC 换端口按漂移冻结归属，违规累计到上限禁用端口一段时间。

行为要求：
1. NewMacLearningQuota(cfg QuotaConfig) 接收默认配额、老化窗口、违规上限与禁用时长；Learn(port, mac string, now time.Time) 要求端口非空，MAC 必须是六段两位十六进制冒号分隔，组播位、广播与全零地址按 ErrInvalidInput 拒绝。
2. 每个端口有独立配额，SetPortQuota(port string, quota int) 只接受正数配额，端口为空或配额非正返回 ErrInvalidInput，未设置的端口回落到默认配额。
3. 学习到新 MAC 且端口占用未达配额时建立绑定，记录首次出现时刻；同一端口再次出现同一 MAC 只刷新活跃时间，不新增条目。
4. 端口达到配额后，未学习的新 MAC 只丢弃当前帧并记一次违规，已学习 MAC 的流量继续正常转发，不能把整个端口停掉。
5. 同一 MAC 从另一个端口出现按漂移处理，拒绝新端口并记违规，原端口绑定不被覆盖，原绑定也不因这次漂移刷新活跃时间。
6. MarkSticky(mac string) 把 MAC 标记为粘滞，已绑定条目立即变为粘滞，之后学习的同名 MAC 也保持粘滞；非法 MAC 返回 ErrInvalidInput。
7. Age(now time.Time) 只删除超过老化窗口未活动的非粘滞条目并释放配额，返回删除数量；粘滞 MAC 跨老化窗口保留。
8. 违规累计到端口上限后禁用该端口一段时间，禁用期内 Learn 返回 port_disabled 并丢弃；到期后第一次访问自动恢复，违规计数清零，学习表保留。
9. IsDisabled(port string, now time.Time) 与 PortState(port string, now time.Time) 返回恢复结算后的状态，EnablePort(port string, now time.Time) 可提前解除禁用并清零违规。
10. Binding(mac string)、Used(port string) 与 Ports() 提供只读视图，Ports 按字典序返回出现过的端口；每次丢弃只落一个分类计数。
11. Stats 汇总成功学习、漂移、配额丢弃、禁用丢弃、老化与禁用次数，计数用于判断攻击是否仍在持续。
12. Snapshot 导出绑定、粘滞集合、端口配额、违规与禁用截止时间，版本号固定 1；Restore 只接受版本 1 且 MAC 与端口合法的状态，恢复后粘滞标记与老化时刻不回退。

硬约束：Learn、Age 与 EnablePort 可能并发进入，端口占用统计、漂移判定与禁用结算必须在同一个临界区内完成，同一 MAC 在任意时刻只能有一个归属；老化按传入时刻计算，窗口边界按大于等于处理，粘滞条目永不参与老化；快照恢复后已禁用端口与违规计数继续生效。

交付物是一份学习表处置记录：配额打满后已学习 MAC 仍被接受的裁决、同一 MAC 漂移到第二端口后原归属与违规计数、以及老化一轮之后粘滞条目与动态条目的数量对照。
