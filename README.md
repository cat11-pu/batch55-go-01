一次服务换代演练里，平台组把新单元的边界集收窄之后，发现同代的另一个单元少了两个原本声明保留的能力；回滚时旧单元已经在上一代退役，新的种子开不出来，控制面停在半新半旧的状态。范围是 gsb/batch55-go-sys-21 的 bounding_set_migration.go，包名 task，核心类型 BoundingMigration，要把「只能收窄、不能回升」和「整代提交」两件事一起管住。

可调用的方法有 NewBoundingMigration(wide CapMask) (*BoundingMigration, error)，wide 是进程启动时的完整边界；Seed(gen int, mask CapMask) (string, error) 开新代的种子；Fork(seedID string, target CapMask) (string, error) 从种子派生子槽；MarkReady(slotID string) error 标记子槽就绪；Retire(slotID string) error 退役；Commit(gen int) error 提交整代；Bounding(slotID string) (CapMask, bool) 与 Generation(gen int) (string, bool) 查询；Slots() []SlotInfo、Current() int、Wide() CapMask 与 Stats() MigrationStats 汇总；Snapshot() MigrationSnapshot 与 Restore(snap MigrationSnapshot) error 负责延续。

要求逐条落到实现：
1. wide 为空时构造返回 ErrInvalidInput；新实例没有槽位，Current 为零，Wide 原样返回。
2. Seed 只接受正整数代与当前代的下一个，顺序不对返回 ErrGenerationOrder；同一代重复开种子返回 ErrGenerationExists；掩码为零或代号非正返回 ErrInvalidInput。
3. 种子掩码超出 wide 时返回 ErrCannotWiden，不留下槽位；合法种子记为对应代的种子槽，Bounding 返回它的掩码。
4. Fork 的目标掩码必须是种子掩码的子集，子槽边界就等于目标本身，子槽与种子同代并记住种子标识。
5. 目标里出现种子槽没有的位时整次派生失败，返回 ErrCannotWiden，不新增槽位，只增加派生拒绝计数。
6. 派生只写子槽，不改动种子槽与同代其它子槽的掩码；先后从同一个种子派生的兄弟槽各自持有所声明的边界。
7. MarkReady 对子槽有效，未知槽位返回 ErrUnknownSlot，种子槽返回 ErrInvalidInput；重复标记按幂等处理，就绪计数只加一次。
8. Retire 子槽后该槽从 Slots 消失、回收计数加一，兄弟槽不受影响；再次退役同一槽位返回 ErrUnknownSlot。
9. 退役种子槽会把整代作废：该代全部子槽立即回收，Current 保持上一代，之后对该代的提交返回 ErrSeedGone。
10. Commit 要求代号正好是当前代的下一个，没有种子返回 ErrUnknownGeneration；该代没有子槽返回 ErrEmptyGeneration；仍有子槽未就绪返回 ErrNotReady，Current 不动。
11. 提交成功后 Current 切到该代，该代种子不能再派生，继续 Fork 返回 ErrGenerationClosed；下一代可以按顺序重新 Seed。
12. 快照版本固定为 1，Slots 按代际排序、种子在前；Restore 拒绝版本不符、槽位掩码超出 wide、标识重复或代号非正的快照，返回 ErrInvalidInput 且不改动现有状态。

硬约束：Seed、Fork、Retire、Commit 与快照读写共用一把锁，一次派生的校验与写入必须是原子步骤，失败的派生不能留下半个子槽；边界集只允许沿位掩码收窄，任何路径都不能把槽位掩码改宽；槽位、代际、作废标记与计数要通过版本 1 的快照跨重启延续。

自查以 go test ./... 全量通过为准。最后交一份逐代迁移记录：每个槽位的边界掩码、被拒绝的那次派生用了哪些位、退役后回收的槽位数，以及提交前后的 Current 取值与就绪计数。
