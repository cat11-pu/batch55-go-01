一台业务机被要求在两个网络命名空间之间搬动网卡做灰度：搬过去之后，原命名空间里的业务仍然按旧路由把流量送到那张网卡，连接悬在已经不属于本空间的设备上；把网卡搬回来的那一次，旧条目又没有恢复，流量继续走默认路由。更麻烦的是，原命名空间里有人手动加了一条指向该网卡的路由，设备名字还在，属主已经变了，校验只看名字就放行了；路由归属一错，系统安全的出口就落到了不该落的地方。范围是 gsb/batch55-go-sys-18 的 netns_iface_migration.go，包名 task，核心类型 IfaceMigrationGuard，负责在迁移时把源命名空间的引用置为孤置、在查找时跳过孤置条目并继续沿策略链往下走，以及校验新增路由的出接口归属。

入口是 NewIfaceMigrationGuard() *IfaceMigrationGuard，命名空间与接口用 AddNamespace(ns string) error、AddInterface(ns, name string) error 与 Owner(name string) (string, bool) 维护，迁移用 MoveInterface(name, to string) error；路由与策略用 AddRoute(ns, dst, dev string, metric, table int) error、AddRule(ns string, priority, table int) error 登记，查找用 Lookup(ns, ip string) (Route, error)；查看用 Routes(ns string) []Route、Rules(ns string) []Rule、Orphans(ns string) []Route、Stats() MigrationStats、Snapshot() MigrationSnapshot 与 Restore(MigrationSnapshot) error。

需要落地的行为：
1. 命名空间与接口的名字不能为空，重复登记返回 ErrDuplicate；接口名在全部命名空间内唯一。
2. AddInterface 与 MoveInterface 对不存在的命名空间返回 ErrUnknownNamespace，对不存在的接口返回 ErrUnknownInterface。
3. MoveInterface 把接口的归属改到目标命名空间，源命名空间里引用该接口的路由置为 orphaned，metric、表号与目的前缀原样保留，不删除条目。
4. 迁回原命名空间时，该命名空间里被置为 orphaned 且出接口正是它的路由恢复 active，属性不变；不允许重建出优先级不同的新条目。
5. 查找按策略优先级逐表进行，遇到 orphaned 条目按空表处理并继续下一条规则，不能在第一张表没有命中时就整条链早退。
6. 一个表里有多条匹配时先取前缀最长者，前缀长度相同再取 metric 最小者。
7. 策略链上没有命中返回 ErrNoRoute；IP 不合法返回 ErrInvalidInput。
8. 新增路由必须校验出接口的当前归属命名空间：接口从未登记返回 ErrUnknownDevice，名字还在但属主不是本命名空间返回 ErrForeignDevice。
9. 新增路由的目的地址必须是合法的 CIDR，metric 不得为负、表号必须为正，重复的目的、出接口、metric、表号组合返回 ErrDuplicate。
10. 同一命名空间内策略优先级不能重复；Rules 按优先级升序返回，Routes 返回全部路由（含 orphaned），Orphans 只返回 orphaned。
11. Stats 汇总命名空间、接口、路由、孤置条目与迁移次数；Snapshot 输出版本号与全部状态，Restore 只接受版本 1，其余返回 ErrInvalidInput。

硬约束：迁移、登记、查找共用一把锁，查找过程中不能看到只改了一半的归属；孤置状态在同一命名空间内只由迁移产生，迁回后同一条路由不得同时保留两份；迁移次数单调递增，快照恢复后 Routes、Rules 与 Orphans 必须与导出时一致。

自查以 go test ./... 十五条全部通过为准，不得改测试、跳过或按固定输入写死；并发与快照恢复自行验证；只做本地实现，只用标准库。

交付物是一份迁移前后的策略链走位记录：eth0 迁出后 Routes 里那条条目的状态、metric 与表号，第一张表落空时 Lookup 最终命中的出接口与表号，迁回后同一条目重新命中的结果，以及 eth0 在别的命名空间时新增路由拿到的错误码与条目计数。
