客服工单里同一件胸甲出现了三次流转：穿上、脱下、挂上交易行，最后那次成交把跨服经济组拖停了一天。追查下来，绑定判定只写在客户端提示里，服务端既没有记录绑定时刻，也没有区分账号绑定和普通绑定，脱下装备就被当成未绑定物品放行。范围是 gsb/batch55-go-game-12 的 equipment_bind_ledger.go，包名 task，核心类型 BindLedger，负责为每件装备维护绑定类型、绑定时刻、归属角色与绑定事件链，并提供交易判定和账号内转移。

公开接口：NewBindLedger() *BindLedger；Register(spec ItemSpec) error；BindOnPickup(itemID string) error；Equip(itemID string) error；Unequip(itemID string) error；MarkUsed(itemID string) error；BindType(itemID string) (string, error)；CanTrade(itemID string) (bool, error)；Transfer(itemID, toAccount, toCharacter string) error；Trade(itemID, toAccount string) error；Audit(itemID string) (BindAudit, error)；Snapshot() BindSnapshot；Restore(snap BindSnapshot) error。绑定类型取值固定为 none、pickup、equip、use、account。

行为与边界：

1. Register 要求 ItemID、AccountID、CharacterID、Slot 都非空，Level 与 LevelRequired 非负，否则 ErrInvalidInput；重复登记返回 ErrDuplicateItem；普通物品登记后为 none，AccountBound 为真时登记即进入账号绑定并记一条事件。
2. BindOnPickup 只把 none 推进到 pickup；已经有绑定的装备保持原类型，不降级也不覆盖。
3. Equip 依次检查：已经装备返回 ErrAlreadyEquipped，等级不足返回 ErrLevelTooLow，同角色同槽位已有装备返回 ErrSlotConflict；任何一步失败都不改变绑定类型，也不写入绑定事件。
4. Equip 成功时装备标记置位；原为 none 的推进到 equip，已经有 pickup、use、account 绑定的保持原类型。
5. Unequip 只清除装备标记，绑定类型原样保留，已绑定装备脱下后依旧不可交易。
6. MarkUsed 把 none 推进到 use，重复调用保持 use，不会重复记事件。
7. BindType 与 CanTrade 对未知物品返回 ErrUnknownItem；CanTrade 只有在绑定类型为 none 时才返回 true。
8. Transfer 只作用于账号绑定：目标账号与物品账号一致且目标角色非空时改归属；跨账号返回 ErrCrossAccount；非账号绑定返回 ErrNotTransferable；参数为空返回 ErrInvalidInput。
9. Trade 只放行未绑定物品，pickup、equip、use、account 一律返回 ErrNotTradeable；交易成功后物品的归属账号与角色都切到目标账号。
10. Audit 返回绑定类型、绑定时刻、归属角色、装备标记与事件链，未绑定物品的绑定时刻为 0、事件为空；事件序号单调递增。
11. Snapshot 的 Version 固定为 1、按物品标识升序；Restore 拒绝空标识、负等级、非法绑定类型、未绑定却有绑定时刻、重复物品与空归属，失败时旧台账保持不变，恢复后的新事件序号接着快照里的最大值往后排。

硬约束：绑定只能沿 none 到 pickup、equip、use、account 单向推进，任何路径都不能回退，脱下、卸下、交易失败都不解除绑定；交易判定与账号内转移是两套独立规则，账号绑定可以同账号转角色但绝不能出现在交易放行名单里；Register、Equip、Unequip、Transfer、Trade 之间互斥，绑定类型、绑定时刻与事件链必须一起提交，快照恢复要能把绑定状态与事件链原样带回。自查以 go test ./... 全量通过为准。

交付物是绑定审计的三个片段：一次穿戴失败前后的绑定类型对照、一件装备脱下后仍被交易行拒绝的判定，以及同一件账号绑定装备在账号内转移与跨账号尝试上的两种结论。
