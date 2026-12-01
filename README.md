赛季末的补偿邮件发出去之后，客服后台的余额对账报表整页飘红：有人金币已经满了却还收到补发，有人仓里的条目在到期那一刻凭空消失，还有人的持有量、仓内与销毁三列加起来对不上累计发放。范围是 gsb/batch55-go-game-24 的 currency_overflow_vault.go，包名 task，核心类型 OverflowVault，负责超上限入账、按到期领取与总额守恒。

创建用 NewOverflowVault(cfg VaultConfig) *OverflowVault，EntryTTL 给出溢出条目的存活毫秒数。账户用 RegisterAccount(id string, balance, cap int64) error 登记，SetCap(account string, cap int64) error 调整上限；发放走 Grant(account string, amount, now int64) (GrantResult, error)，领取走 Claim(account string, now int64) (ClaimResult, error)，读取用 Balance(account string) int64 与 Entries(account string) []VaultEntry，全局过期清理用 Purge(now int64) int64。

需要落地的行为：
1. RegisterAccount 的空标识、负持有量、负上限以及持有量超过上限都返回 ErrInvalidInput，重复账户返回 ErrDuplicateAccount；初始持有量计入累计发放，保证守恒等式从一开始成立。
2. Grant 的数量必须为正，否则 ErrInvalidAmount；账户未登记返回 ErrUnknownAccount；先按当前持有量把能装下的部分记入持有，余量写成一条溢出仓条目。
3. 溢出条目带自增序号、入库时刻与到期时刻，到期时刻等于入库时刻加配置的存活时长；持有量封顶后不再增长。
4. 任意路径都保持守恒：持有量加仓内条目之和加销毁量等于累计发放，发放、领取、清理与上限调整都不能破坏这个等式。
5. Claim 在有领取空间时先清理该账户里严格早于当前时刻的过期条目并计入销毁，再按到期时刻升序领取，同到期按入库序号升序；不按条目金额大小排序。
6. 领取受当前持有上限约束，只能填到上限为止；单条额度可以部分领回，剩余部分留在原条目里继续等待。
7. 到期时刻恰好等于当前时刻的条目仍可领取，只有严格早于当前时刻才算过期；清理与领取都遵循这条边界。
8. 持有量已经达到上限时领取不改变任何条目，也不产生销毁，ClaimResult 的 Claimed 与 Purged 都为零，Remaining 保持原值。
9. Entries 返回按到期时刻、入库序号排好序的条目副本，调用方改返回值不影响仓内状态；Purge 对所有账户做严格过期清理并返回清理总量。
10. Snapshot(account string) (VaultState, error) 导出持有量、上限、序号、条目、销毁量与累计发放；Restore(account string, st VaultState) error 只接受版本 1，并在恢复前复核守恒等式与条目字段，失败返回 ErrInvalidSnapshot 且不改动账户。
11. Stats() VaultStats 给出 Accounts、Grants、Claims、Destroyed 四个累计读数；Grant、Claim、Purge、SetCap、Snapshot、Restore 共用一把锁，同一账户的发放与领取必须串行。

硬约束：发放时的封顶与条目写入、领取时的过期清理与部分回填必须在同一个临界区完成，不能出现持有量已加而条目未减的中间态；持有量、条目、销毁量与累计发放要能通过快照跨重启原样延续，恢复后守恒等式仍然成立。自查以 go test ./... 全量通过为准。

交付物是一份溢出仓的守恒对账：一笔超上限发放后的持有量与条目明细、按到期顺序两次领取的已领与剩余，以及一次严格过期清理前后的销毁量与三项加总。
