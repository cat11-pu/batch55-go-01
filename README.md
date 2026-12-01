一名满级角色转生后等级归零，转生点却按最高档单价乘以全部等级算出来，比面板多了四十点；同一笔请求因为客户端重发被结算了两次，点数直接翻倍；背包里的绑定礼券本来标着不可重置，也跟着金币一起被清空。范围是 gsb/batch55-go-game-18 的 prestige_reset_ledger.go，包名 task，核心类型 PrestigeRun，负责分段换算、重置等级经验、按白名单保留货币与请求号幂等。按等级升序、首尾相接的分段表随 NewPrestigeRun(cfg PrestigeConfig) 进入台账，角色登记交给 RegisterCharacter(id string, level, exp int64, wallet map[string]int64)；换算与结算分成两步，Preview(level int64) 只算不发，Commit(reqID, charID string) 才落账；回查用 Status(reqID string)、Points(charID string) 与 Wallet(charID string)；SetWhitelist(keys []string) 设定保留键，GainExp(charID string, amount int64) 追加经验；Snapshot(charID string)、Restore(charID string, st PrestigeState) 与 Stats 负责持久化与汇总。

1. 分段表不能为空，第一段必须从 1 级开始，段与段首尾相接，每段上限不小于下限、每级点数必须为正；不满足时任何登记、换算与结算都返回 ErrInvalidConfig。
2. 角色号不能为空、等级必须为正、经验不得为负，钱包键不能为空、金额不得为负，任何一项不满足返回 ErrInvalidInput；重复登记返回 ErrDuplicateCharacter。
3. Preview 对低于 1 的等级返回 ErrInvalidInput；超出分段表末尾的等级按表内最高等级封顶换算，不报错。
4. 换算按段累计：每一段只取该段覆盖的等级数乘以该段每级点数，逐段相加；不是用一个单价乘全部等级。
5. Commit 只接受非空请求号与已登记角色，未知角色返回 ErrUnknownCharacter；同一请求号已经结算在别的角色上返回 ErrRequestConflict。
6. 同一请求号重复提交返回首次结果，不重复清零、不重复发点，累计点数保持不变。
7. 结算时按当前等级算出本次转生点并累加到角色点数，等级重置为 1、经验清零，结果里带回本次点数、累计点数与重置后的等级。
8. 钱包按白名单保留：键与白名单完全一致才保留，其余键连同金额一起清除；绑定标识不在白名单里也同样清除，结果里分别列出清除键与保留键。
9. 结算期间该角色的成长写入返回 ErrFrozen；并发提交同一角色只允许一个成功，另一个直接失败而不是排队补算。
10. Points 返回角色累计转生点，Wallet 返回钱包副本，修改返回值不影响台账。
11. 快照版本固定为 1，保存等级、经验、累计点数、钱包与该角色的请求号结算记录；恢复时拒绝版本不符、负值、请求号与结果不匹配、结算记录属于其他角色的内容，失败时旧状态不变。
12. 恢复后请求号仍可查：Status 对快照里带回来的请求号返回首次结果，GainExp 在该角色未冻结时正常累加并返回新经验。

硬约束：同一角色的结算、经验写入与快照导出必须互斥，不能出现等级已清零但点数没加上、或同一请求号被结算两次的中间态；请求号占位必须先于状态清零，重复提交只返回首次结果；白名单在结算时读取当前值，修改白名单不会回溯已完成的结算。

交付物是一张转生结算单：分段换算的逐段点数、同一请求号两次提交前后的点数余额，以及白名单内外货币的变动。
