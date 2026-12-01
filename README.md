上一轮口令参数升级只做了一半：新注册的账号用的是新参数，老账号却一直停在旧参数上，安全扫描报告里被标成长期未迁移。范围是 gsb/batch55-go-auth-07 的 credential_rehash_ladder.go，包名 task，核心类型 RehashLadder，负责口令的登记、校验与参数代际迁移。

构造走 NewRehashLadder(cfg RehashConfig) *RehashLadder，当前代与支持下限来自配置。注册是 Register(account, secret, salt string) error，迁移外部记录用 Import(rec StoredCredential) error，校验用 Verify(account, secret string) (VerifyResult, error)，派生算法由 HashPassword(secret, salt string, generation int) string 给出，记录查询是 Stored(account string) (StoredCredential, bool)，升级写入次数用 UpgradeCount(account string) int 读。代际推进用 SetCurrentGeneration(gen int) error，CurrentGeneration() int 与 MinGeneration() int 只读当前值。整体用 Stats() LadderStats 汇总，Snapshot() LadderSnapshot 与 Restore(snap LadderSnapshot) error 负责跨重启延续。

需要落地的行为：
1. 代际从 1 起算，当前代与支持下限都从配置读取，小于 1 的取值按 1 处理；支持下限高于当前代时，当前代抬到下限。
2. HashPassword 对同一口令、盐与代际给出稳定的十六进制串，代际或口令变化都会改变结果，派生迭代次数随代际增加。
3. Register 在当前代写入记录，账号、口令、盐任一为空返回 ErrInvalidInput，账号重复返回 ErrAccountExists。
4. Import 允许把外部迁移来的记录原样放入，代际可以为 0，账号、盐或哈希为空返回 ErrInvalidInput，重复账号返回 ErrAccountExists。
5. Verify 遇到未知账号返回 ErrUnknownAccount，并把失败计数加一。
6. Verify 口令不匹配返回 ErrPasswordMismatch，失败计数加一；校验失败路径不得写回任何哈希，存储的哈希与代际保持原样。
7. Verify 成功且存储代际落后于当前代时，用当前代重算并写回，结果里的 Upgraded 为真，该账号的升级写入次数只加一。
8. 存储代际低于支持下限时，即使口令正确也返回 ErrGenerationRetired，提示走口令重置；存储代际高于当前代返回 ErrGenerationAhead，两种情况都不改写记录。
9. SetCurrentGeneration 只允许前进，回退返回 ErrGenerationRegress，低于支持下限返回 ErrInvalidInput，等于当前代按幂等处理。
10. 两次并发成功校验都基于同一旧代时，只允许一次真实写入，升级写入次数只加一，最终代际不回退。
11. Stats 给出账号数、当前代、升级写入总数与失败次数；Snapshot 输出当前代、下限、记录与逐账号升级计数，Restore 只接受版本 1，记录代际与升级计数与快照一致，未知版本返回 ErrInvalidInput。

硬约束：同一账号的写入必须带代际比较，写回前先确认存储代际仍等于读出时的值，防止并发把新哈希覆盖回旧参数；代际只能前进，任何路径都不能把已写入的记录改回更低代际；失败校验与未知账号不得触碰存储，快照恢复后仍按同一规则判断。

自查用 go test ./...，全部用例必须通过，不得改测试、跳过或按固定输入写死；并发升级与重启恢复需要自行补验；只依赖标准库。

交付物是一份代际推进核对表：每个账号迁移前后的代际与哈希前十六位、并发成功校验只落一次写入的升级计数，以及低于下限时返回的重置提示码。
