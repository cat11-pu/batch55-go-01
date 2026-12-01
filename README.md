内存保护加固推进到第三批进程时，测试环境报出两类异常：本来只想给堆上一小段加封印，结果前后相邻区间也跟着不能改了；另有一次合并操作把已封印和未封印的两段合成一段，之后整段都拒绝写保护。值班同学怀疑封印位在拆分和合并时被算错了。

范围是 gsb/batch55-go-sys-28 的 vma_seal_registry.go，包名 task，核心类型 VmaSealRegistry，负责维护区间表、给区间加封印位、拦截封印区间的解映射与改保护，并在分裂合并时保持封印边界。

公开接口：NewVmaSealRegistry() *VmaSealRegistry；Map(start, end uintptr, prot int, origin string) error；Seal(start, end uintptr) (int, error)；Query(start, end uintptr) (RangeInfo, bool)；Unmap(start, end uintptr) error；Mprotect(start, end uintptr, prot int) error；Remap(start, end uintptr, prot int, origin string) error；Split(addr uintptr) error；Merge(start, end uintptr) error；Fork() *VmaSealRegistry；Regions() []Region；Count() int；Stats() SealStats；Snapshot() SealSnapshot；Restore(snap SealSnapshot) error。保护位用 ProtRead、ProtWrite、ProtExec 组合表示，区间记录起止地址、保护位、封印位与来源。

需要落地的行为：
1. Map 校验起止地址，重叠返回 ErrOverlap，来源为空记为 anon，区间表按起始地址排序。
2. Seal 只对交集加封印，部分重叠时区间外保持原状，返回本次新封印的区间数。
3. Seal 与现有区间没有交集时返回 ErrNoOverlap；已经封印的部分重复封印不重复计数。
4. Unmap 要求范围被完整覆盖，任何一段落在封印区间就返回 ErrSealed 且不改动区间表；未封印时按范围裁剪并拆分剩余区间。
5. Mprotect 同样拒绝封印区间，未封印时按范围拆分并只改范围内的保护位。
6. Remap 拒绝封印区间，未封印时用新的保护位与来源替换整段范围。
7. Split 在区间内部地址一分为二，封印位与保护位随两段继承；地址落在边界或未映射处返回 ErrNoOverlap。
8. Merge 合并同保护位、同来源、同封印状态的连续区间；保护位或来源不同返回 ErrIncompatible。
9. Merge 跨越封印与未封印的边界必须整体拒绝并返回 ErrSealMerge，不得把封印扩散到未封印部分。
10. Query 要求范围被完整覆盖，返回范围内保护位、是否整段封印与覆盖区间数，存在空洞返回 false。
11. Fork 复制当前区间表，子实例继承封印位与保护位；子实例对封印区间的改保护与解映射同样被拒绝，父实例不受影响。
12. Snapshot 输出版本 1 的区间表，Restore 只接受版本 1，否则返回 ErrInvalidInput；Stats 汇总映射、封印、解映射、改保护、重映射、合并、拒绝与区间数。

硬约束：Map、Seal、Unmap、Mprotect、Remap、Split、Merge 之间互斥，一次操作读到的区间表必须来自同一时刻；封印只能增加不能解除，任何拒绝都不能留下半改的区间表；区间表与封印位要能通过快照跨重启延续，自查以 go test ./... 全量通过为准。

整理区间账本：每次封印、分裂、合并后的区间边界与封印位，四类拒绝操作各自的错误码，以及派生前后父子的封印继承对照。
