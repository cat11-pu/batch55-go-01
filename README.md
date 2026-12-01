运维把登录目录的私有实例规则从旧版本迁移到新登录链路后，值班同事发现两件事同时出现：同一台机器上两个会话互相把对方的私有目录卸掉了，另有几个账号明明配置了排除，登录后还是建出了实例目录。旧规则里还有按安全级别和 SELinux 上下文建实例的行，新链路上这些行要么整行消失，要么退化成了按用户名建。范围是 gsb/batch55-go-sys-24 的 namespace_instance_policy.go，包名 task，核心类型 InstancePolicy，负责保存策略行、为一次登录会话推导实例名并生成挂载计划、登记已建立的实例，以及会话结束时按登记表回收。

公开接口：NewInstancePolicy() *InstancePolicy；AddPolicy(row PolicyRow) error；Policies() []PolicyRow；BeginSession(sess SessionInfo) (SessionPlan, error)；Plan(sessionID string) (SessionPlan, bool)；Register(sessionID, mountID string) error；Mounts(sessionID string) []MountPlan；EndSession(sessionID string) (ReclaimReport, error)；Mounted(mountID string) bool；Stats() PolicyStats；Snapshot() PolicySnapshot；Restore(snap PolicySnapshot) error。策略行包含 PolicyDir、InstancePrefix、Method 与 Users；会话信息包含 ID、User、Level、Context 与 HomeDir。

需要落地的行为：
1. AddPolicy 校验策略目录与实例前缀非空，Method 只接受 user、level、context，未知方法返回 ErrUnknownMethod，其余缺参返回 ErrInvalidInput；Policies 按加入顺序返回副本，调用方之后改动能影响不到内部记录。
2. BeginSession 要求会话 ID 与用户名非空，同一个 ID 重复开始返回 ErrDuplicateSession；成功后可用 Plan 取回这次计划，未知会话返回 false；挂载标识不在计划里的登记返回 ErrUnknownMount。
3. Method 为 user 时实例名取 user.<用户名>，为 level 时取 level.<级别>，为 context 时取 context.<上下文>；实例路径由展开后的实例前缀、斜杠与实例名拼成，挂载目标就是策略目录。
4. 实例前缀以波浪号开头表示用户主目录，HomeDir 为空时整行跳过并记 MissingHome；前缀中的 %u 替换为用户名，展开结果去掉末尾斜杠。
5. 用户清单为空表示所有用户都建实例；清单不以波浪号开头是包含列表，当前用户不在其中时跳过并记 NotListed。
6. 用户清单以波浪号开头时是排除列表，当前用户命中列表必须跳过并记 ExclusionListed，不能把它当包含列表继续建实例。
7. level 或 context 方法取不到会话里的对应值时整行跳过，分别记 MissingLevel 与 MissingContext，不得退化成 user 方法继续建实例。
8. 同一策略目录在一次会话内只建一个实例，后面命中同一目录的行跳过并记 DuplicatePolicy；跳过的行不影响后面其它目录。
9. MountPlan 要带 MountID、实例名、私有路径、策略目录、方法与取值；MountID 由策略目录与实例名拼成，同一策略目录同一实例名在不同会话里必须得到相同 MountID。
10. Register 要求会话已开始且 MountID 在该会话计划中，未知会话返回 ErrUnknownSession；重复登记同一 MountID 按幂等处理，不重复增加引用。
11. EndSession 只回收本会话登记过的实例，其它会话对同名 MountID 的登记继续生效、Mounted 仍为 true；回收报告列出本会话回收的挂载与仍被其它会话持有的 MountID；未知会话返回 ErrUnknownSession。

硬约束：BeginSession、Register、EndSession 之间互斥，一次计划读到的策略行与会话信息必须来自同一时刻；登记表按会话隔离并带引用计数，回收按引用递减而不是按路径批量卸载。计划、登记表与计数要能通过版本 1 的快照跨重启延续，Restore 只接受版本 1，否则返回 ErrInvalidInput；Stats 汇总策略数、会话数、计划挂载数、跳过数、当前挂载数与累计回收数，自查以 go test ./... 全量通过为准。

最后要给出挂载计划核对表：每个策略目录对应的实例名、展开后的私有路径、被跳过的原因码，以及会话结束后的回收清单。
