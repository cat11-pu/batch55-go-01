英雄本开荒到第三把，团长在战斗里把技能栏临时换成减速套路，切到一半被首领拉进战斗，结算时技能栏里躺着两个火球术，刚换下的冰锥术身上还挂着全队唯一的符文，整场仇恨循环全乱。范围是 gsb/batch55-go-game-05 的 skill_loadout_guard.go，包名 task，核心类型 Loadout，负责六格技能栏与三枚符文槽的装配、互斥约束、战斗锁定与整套预设切换，构造入口是 NewLoadout(cfg LoadoutConfig) (*Loadout, error)，SlotCount 与 RuneSlotCount 是两类槽位的数量，ExclusiveGroups 是互斥技能组。

1. 构造时 SlotCount 与 RuneSlotCount 都必须大于零，互斥组至少两个成员、组内成员不能为空也不能跨组重复，否则返回 ErrInvalidInput。

2. Equip(slot int, skill string) error 只接受 1 到 SlotCount 之间的槽位，越界返回 ErrInvalidSlot；skill 为空返回 ErrInvalidInput。

3. 同一技能只能占一格：把已经出战的技能再装进别的槽返回 ErrSkillEquipped，原槽位保持不变；装进它自己所在的槽按幂等处理，返回 nil。

4. 目标槽位已有别的技能时 Equip 返回 ErrSlotOccupied，不覆盖原技能；要换技能必须先卸下。

5. 互斥组里已经有一个技能出战，再装同组另一个技能返回 ErrExclusionConflict，两格都保持原样。

6. Unequip(skill string) error 处理没有出战的技能时返回 ErrUnknownSkill；卸下后排空该槽，挂在这个技能上的符文也一并卸掉，不留孤立符文。

7. AttachRune(skill, rune string) error 要求技能已经出战，否则 ErrUnknownSkill；符文已被别的技能占用返回 ErrRuneBound 且原绑定不动；全表符文数量达到 RuneSlotCount 时返回 ErrRuneLimit。DetachRune(rune string) error 对没有挂载的符文返回 ErrUnknownRune，卸下后这枚符文可以再挂到别的技能上。

8. EnterCombat() 之后整表只读，Equip、Unequip、AttachRune、DetachRune 与 ApplyPreset 都返回 ErrCombatLocked，六格技能与三枚符文必须全部保持原样，不能出现改了一半的状态；ExitCombat() 解除锁定，InCombat() 报告当前是否处于战斗。

9. DefinePreset(name string, entries []SlotSpec) error 登记整套配装，名字或条目为空返回 ErrInvalidInput，重名返回 ErrDuplicatePreset；ApplyPreset(name string) error 先整套校验槽位范围、重复技能与互斥关系，任何一条不过就返回对应错误且当前六格一格都不动，全部通过才整体替换。

10. Slot(index int) (string, bool)、RunesOf(skill string) ([]string, error)、RuneOwner(rune string) (string, bool) 都是只读查询，RunesOf 对未出战的技能返回 ErrUnknownSkill；Validate() error 检查全表有没有重复技能、互斥冲突，或挂在未出战技能上的符文。

11. Snapshot() LoadoutSnapshot 的 Version 固定为 1，槽位按格号升序、符文按名字升序；Restore(snap LoadoutSnapshot) error 拒绝版本不符、槽位越界、重复技能、互斥冲突、符文超限以及符文指向未出战技能，失败时旧表保持原样。

硬约束：战斗中所有写入口要在同一个临界区内先判定后返回，不能出现判定与写入分离导致的半套状态；预设切换要么整套生效要么整套回滚；槽位表与符文表必须来自同一时刻，快照恢复后空格、技能与符文绑定要和导出时逐格一致。

交付前用 go test ./... 自查，全部用例要通过，不得修改、跳过或按固定输入写死；实现只做本地、只用标准库，并发装配与快照恢复自行补验。

交付物定成三张清单：战斗锁定前后同一格的装配结果、卸下带符文技能后符文槽的变化，以及同一枚符文被第二个技能抢占时的返回码与原绑定状态。
