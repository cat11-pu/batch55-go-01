存储团队排查了一次数据错乱：同一个设备名之下，两台应用读到了两个不同的卷，后写入的一方把前一个卷的元数据覆盖了。追溯发现，设备名在删除后被重新分配给新卷，而调用方只保存了名字；另有一次并发创建把同一个名字登记了两次，其中一条记录的 uuid 是空的。名字会被复用，uuid 不会，服务必须在打开时核对调用方钉扎的身份，并让删除过的 uuid 永远不能再被占用。这条绑定是系统安全的设备准入面。范围是 gsb/batch55-go-sys-16 的 dm_identity_binding.go，包名 task，核心类型 DeviceIdentityBinding，负责设备名与 uuid 的绑定、删除墓碑、打开计数与快照恢复。

入口是 NewDeviceIdentityBinding() *DeviceIdentityBinding。创建与删除用 Create(name, uuid string) error、Delete(name string) error；打开用 Open(name, pinnedUUID string) (Device, error)，返回的 Device 带名字、uuid、容量与序列号；查询用 Get(name string) (Device, bool)、List() []Device、OpenCount(name string) int、Tombstone(uuid string) (Tombstone, bool) 与 UUIDs() []string；另有 SetGeometry(name string, size uint64, serial string) error、Stats() BindingStats、Snapshot() BindingSnapshot 与 Restore(BindingSnapshot) error。

需要落地的行为：
1. Create 的名字与 uuid 都不能为空，否则返回 ErrInvalidInput；名字已被活动设备占用返回 ErrNameBusy。
2. uuid 在活动设备与墓碑之间全局唯一，重复返回 ErrUuidTaken，且失败不得留下任何条目。
3. Open 必须同时给出名字与调用方钉扎的 uuid；名字不存在返回 ErrUnknownName，uuid 不一致返回 ErrUuidMismatch 且不返回设备内容。
4. 名字解析成功但 uuid 不同时不得回落到最近一次解析结果，也不得把同名的新设备当成旧设备交出去。
5. 成功打开按次累计 OpenCount，失败打开不计；OpenCount 对未知名字返回零。
6. Delete 删除活动设备并写入墓碑，墓碑记录删除时的名字与单调递增的删除序号；对不存在或已删除的名字返回 ErrUnknownName。
7. 墓碑不释放 uuid，删除后重建同名设备必须换新 uuid，用已删除的 uuid 创建返回 ErrUuidTaken。
8. Tombstone 按 uuid 查墓碑，返回名字与删除序号；已删除设备不能再被打开或再次删除。
9. 同名并发创建恰好一个成功，另一个返回 ErrNameBusy，且不留目录、设备号或 uuid 为空的半建条目。
10. SetGeometry 设置容量与序列号，未知名字返回 ErrUnknownName；Get 返回活动设备副本，改动副本不影响内部状态。
11. List 按名字排序返回活动设备，UUIDs 返回活动设备与墓碑占用的 uuid 并排序；重复的 uuid 只出现一次。
12. Snapshot 输出版本号、活动设备、墓碑、删除序号与打开次数，Restore 只接受版本 1，其余返回 ErrInvalidInput；恢复后 Open、List 与 UUIDs 必须与导出时一致。

硬约束：创建、打开、删除共用一把锁，同名并发创建只能有一个成功；删除序号在同一实例内单调递增，墓碑一经写入不再改变，uuid 的占用集合只增不减；同一 uuid 不能同时挂在活动设备与墓碑上。

自查以 go test ./... 十五条全部通过为准，不得改测试、跳过或按固定输入写死；并发与快照恢复自行验证；只做本地实现，只用标准库。

交付物是一份名字复用的取证记录：删除 data 后以 u2 重建、再用钉扎 u1 打开时拿到的错误码、u1 墓碑里的名字与删除序号、并发创建同一个名字后 List 的条数与 uuid 是否为空，以及快照恢复前后 UUIDs 的逐项比对结果。
