容器平台回收闲置命名空间时出现了成员表残留：一个 pid 命名空间的两个进程先后退出，第二个退出之后同 inode 的 join 仍然能拿到旧成员，管理端据此判断该命名空间还在被使用，回收任务一直不结束。另一处问题是跨类型引用，mnt 命名空间的 inode 数字碰巧和某个 pid 命名空间相同，权限校验直接放过了跨类型的 join。范围是 gsb/batch55-go-sys-03 的 namespace_owner_registry.go，包名 task，核心类型 NamespaceOwnerRegistry，负责按类型与 inode 登记命名空间、校验 user 命名空间属主链、维护成员表并在最后一个成员退出时回收，错误统一用导出的 Err 变量表达。

公开接口：NewNamespaceOwnerRegistry(cfg RegistryConfig) *NamespaceOwnerRegistry；Create(spec NamespaceSpec) error；Join(ref NamespaceRef, caller Caller) error；Exit(ref NamespaceRef, pid int) error；Lookup(ref NamespaceRef) (NamespaceInfo, bool)；Members(ref NamespaceRef) int；Count(kind NsKind) int；Active() int；Stats() RegistryStats；Snapshot() (RegistryState, error)；Restore(state RegistryState) error。NsKind 只有 user、pid、mnt、net 四种；RegistryConfig 只有 MaxMembers，小于等于零时按 64 处理；Caller 带 PID、UserNS 与 Capable。

需要落地的行为：
1. Create 只接受四种 NsKind，其余返回 ErrInvalidKind；Inode 为 0 返回 ErrInvalidInput；同类型同 inode 重复登记返回 ErrNamespaceExists。
2. 非 user 命名空间的 Owner 必须是已登记的 user 命名空间，Owner 类型不对返回 ErrInvalidKind、不存在返回 ErrNoNamespace；user 命名空间的 Owner 留空表示根 user 命名空间，非空时必须是已登记的 user 命名空间。
3. Join 按类型与 inode 共同定位命名空间，不存在返回 ErrNoNamespace；跨类型 join 一律拒绝，即使两侧 inode 数字相同也不能命中。
4. Join 要求 caller.PID 大于 0、caller.Capable 为真，分别返回 ErrInvalidInput 与 ErrPermission；调用者所在 user 命名空间必须已登记为 user 类型，否则返回 ErrNoNamespace。
5. 属主链校验只看 user 命名空间的父子链：调用者 user 命名空间必须是目标命名空间 Owner 本身或它的祖先，否则返回 ErrNotOwner；pid、mnt、net 类型的命名空间不参与链的延伸。
6. 同一 PID 重复 join 同一命名空间按幂等返回 nil，成员数不变；成员数达到 MaxMembers 时再 join 返回 ErrMemberLimit。
7. Exit 要求给定的 PID 是成员，否则返回 ErrNoMember；退出成功后成员数减一，拒绝与退出都要计入 Stats。
8. 最后一个成员退出后命名空间立即回收，之后同 inode 的 Lookup 返回 false、Join 返回 ErrNoNamespace，不允许复用旧成员表。
9. 回收 user 命名空间时级联回收其名下已无成员的子 user 命名空间，并继续向下递归；仍有成员的子命名空间保留。
10. Lookup 返回 Ref、Owner 与当前成员数；Members 返回成员数，命名空间不存在时返回 0；Count 按类型统计活动命名空间数。
11. Active 返回全部活动命名空间的成员总数；Stats 汇总创建、加入、退出、回收与拒绝计数；Snapshot 输出版本 1 的命名空间表，Restore 只接受版本 1，其余返回 ErrInvalidInput。

硬约束：Create、Join、Exit 与查询之间互斥，成员表与回收动作必须原子完成，不能出现回收后仍能读到旧成员；命名空间表、成员集合与全部计数要能通过 Snapshot/Restore 跨重启延续；成员上限 MaxMembers 与命名空间唯一性都要硬校验；自查以 go test ./... 全量通过为准。

交付物是一份成员表核对记录：pid 命名空间的 inode、每个 PID 的加入与退出顺序、属主链上被拒的一次 join 的错误码，以及最后一个成员退出后同 inode 的查询结果。
