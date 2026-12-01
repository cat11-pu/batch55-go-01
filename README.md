战斗场景的实体过去直接挂在同一个 map 上，技能范围查询要扫全表，销毁又和查询抢同一把锁；上线后同一帧里刚阵亡的单位还能被选中，技能打到空气，原型桶的计数也时高时低。范围是 gsb/batch55-go-game-01 的 archetype_entity_store.go，包名 task，核心类型 ArchetypeStore，负责把实体按组件掩码分进不同原型、维护实体句柄、承接增删组件引发的迁移，并把销毁统一推到帧末结算。

1. NewArchetypeStore(cfg StoreConfig) 只接受 1 到 64 的组件位宽，越界返回 ErrInvalidConfig。RegisterComponent(name string) 按注册顺序分配位，第一个是 1、第二个是 2、第三个是 4；名字为空返回 ErrInvalidInput，重复注册返回原来的位且不占新槽位，超过位宽返回 ErrTooManyComponents；ComponentBit 查位，ComponentCount 查数量，ComponentNames 返回按位顺序排好的名字副本。

2. Create(mask uint64) 只接受已经注册的位，掩码里带了未注册位返回 ErrUnknownComponent；掩码为 0 是合法的空原型，照样给句柄。

3. 每个实体拿到由序号与代号组成的句柄：序号从 1 开始连续分配，首次创建的代号为 1；序号回收后再次使用时代号加一，旧句柄必须判死，不能指向新实体。

4. Alive(h EntityHandle) 在句柄不存在或已经销毁时返回 false；未创建过的句柄也不能被当成存活。

5. AddComponent 与 RemoveComponent 按名字增删组件并触发原型迁移：实体从旧掩码的桶移到新掩码的桶，迁移计数加一；组件增删不重新分配句柄，序号与代号都保持原样；加一个已经持有的组件返回 ErrDuplicateComponent，不迁移也不计数。

6. 删除实体并不持有的组件返回 ErrNoComponent，原型归属与迁移计数都不动；组件名没注册过时，增删与查询都返回 ErrUnknownComponent。

7. Destroy(h EntityHandle) 只登记本帧末销毁；冲刷之前，被销毁的实体仍然出现在查询结果里，帧末 Flush() 之后才彻底消失；Flush 返回实际移除的数量；重复销毁同一个句柄或句柄从未存在返回 ErrDeadEntity。

8. Query(mask uint64) 返回掩码包含给定全部位的实体，按创建顺序排列；QueryByComponents(names ...string) 把名字解析成掩码再查，空名字列表等价于全量查询；ArchetypeCount(mask) 返回掩码完全相同的实体数量。

9. Snapshot 输出 Version 固定为 1 的快照，带上组件表、实体表（序号、代号、掩码、是否待销毁、创建序）、回收槽、下一个序号与下一个创建序以及累计统计；Restore 拒绝版本不符、组件为空或重名、序号重复、代号为零、掩码超出已注册位、创建序非严格递增、回收槽与在用序号冲突、下一个序号不大于最大序号、下一个创建序不大于最大创建序的快照，失败时不能留下半个原型。

10. Stats 给出 Created、Destroyed、Migrations、Flushes 四个累计值，Metrics 给出 Entities、Alive、Pending、Archetypes 四个当前读数；两者在帧末冲刷前后的变化必须自洽。

11. 创建、增删组件、查询、销毁与冲刷共用一把锁，销毁与迁移必须串行结算，不能出现实体已经换了原型而桶计数还停在旧位置的中间态；同一掩码重复查询结果一致，同一帧里对同一句柄重复销毁只有第一次成功。

硬约束：迁移与销毁的记账必须原子完成；快照要能跨重启把原型归属、回收槽与创建顺序原样带回；查询顺序按创建序号固定，不随内部桶的遍历顺序变化。自查以 go test ./... 全量通过为准。

交付物是一份原型迁移与销毁的时序对账：同一帧里创建、迁移、销毁、冲刷四步前后，各原型的实体数、存活与待销毁读数、回收槽与下一个序号分别落在什么值，以及序号被回收再用后旧句柄的存活判断结果。
