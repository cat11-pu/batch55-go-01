公会开荒第三晚，战士的怒气在脱战后一直挂在八十多不下来，法力职业连着放技能把蓝条扣成了负数，战斗日志里同一个 tick 还出现两笔扣除。同一场战斗里三名战士的结算结果互相矛盾：有人脱战后怒气被清成零，有人脱战后纹丝不动，还有人把一次怒气斩的消耗拆成前后两段扣减。团长把这三段日志一起贴进故障反馈，要求把资源计算收拢到一处。范围是 gsb/batch55-go-game-10 的 resource_pool_ledger.go，包名 task，核心类型 ResourcePool，负责为每个单位维护一份资源台账：当前值、上限、每 tick 恢复量、脱战基准与单次衰减量，并提供消耗、查询、快照与恢复。

公开接口：NewResourcePool() *ResourcePool；Register(unit string, spec PoolSpec) error；SetMax(unit string, max int) error；SetValue(unit string, value int) error；Value(unit string) (int, error)；Spend(unit string, cost int) error；Tick(units []string) error；LeaveCombat(units []string) error；Stats(unit string) (PoolStats, error)；Snapshot() PoolSnapshot；Restore(snap PoolSnapshot) error。PoolSpec 的四个字段分别是 Max、RegenPerTick、DecayFloor、DecayPerTick，依次表示上限、战斗内每个 tick 的恢复量、脱战衰减的下限与单次衰减的扣除量。

台账要满足的行为：

1. Register 的 unit 不能为空，Max、RegenPerTick、DecayPerTick 不能为负，DecayFloor 必须落在 0 到 Max 之间，任何一项不满足返回 ErrInvalidInput；重复登记返回 ErrDuplicateUnit；新单位的当前值从 0 开始。
2. SetMax 只接受非负上限，未知单位返回 ErrUnknownUnit；上限调低时，当前值要在同一次调用里立即压到新上限，之后 Tick 的恢复也不能越过它。
3. SetValue 拒绝负值，高于上限时按上限截断，未知单位返回 ErrUnknownUnit。
4. Spend 的 cost 必须为正，否则 ErrInvalidInput；余额不足返回 ErrInsufficient，此时当前值与累计消耗都不能变化，不允许先扣掉一部分再报错。
5. Tick 一次可以结算多个单位，但要先整体校验，任一单位没有登记就返回 ErrUnknownUnit，这一批谁都不恢复；恢复量取 RegenPerTick，封顶到上限，实际恢复量累加到 RegenTotal。
6. LeaveCombat 同样先整体校验；从当前值往下扣 DecayPerTick，扣到 DecayFloor 就停下，不允许继续往下清到 0，实际扣除量累加到 DecayTotal。
7. Value 返回当前余量，未知单位返回 ErrUnknownUnit。
8. Stats 返回当前值、上限、累计消耗、累计恢复、累计衰减，未知单位返回 ErrUnknownUnit。
9. Snapshot 的 Version 固定为 1，单位按名字升序排列，每一份状态都带上 spec 与三项累计值。
10. Restore 只接受 Version 1；空单位名、非法 spec、负值、当前值超过上限、单位重复都返回 ErrInvalidSnapshot，成功后整份台账被替换，旧单位不再存在。
11. 同一份台账上的 Spend、Tick、LeaveCombat、SetMax、SetValue 必须串行结算，并发调用既不能把资源扣成负数，也不能让同一笔消耗扣两次。

硬约束：所有变更在同一把锁内完成，余量、上限与累计计数必须来自同一时刻；快照要能跨重启把余量与三项计数原样带回，恢复失败时旧台账保持不变；Tick 与 LeaveCombat 对一批单位要么全做要么全不做；上限与脱战基准属于战斗配置，运行期只允许通过 SetMax 调整上限，不能顺手改动基准。

最终核对的是三张对账表：一次脱战衰减前后的余量变化、一笔余额不足的整账拒绝记录，以及上限下调后两个 tick 的余量走向。
