称号上线第一周就出了两笔糊涂账：一名玩家把同一个称号反复解锁了三次，奖励邮件收了三封；另一名玩家换称号时发现攻击加成越换越高，卸下之后也没掉回去，客服查了半天只能手工改属性。范围是 gsb/batch55-go-game-04 的 title_registry.go，包名 task，核心类型 TitleRegistry，负责记录称号解锁条件、解锁时间与奖励发放标记，处理佩戴、卸下与赛季回收。

1. 初始化时 NewTitleRegistry(cfg RegistryConfig) 要核对赛季号至少为 1，称号表非空，编号、名称与奖励文本都非空且编号不重复，攻击与防御加成、荣誉点花费、解锁条件里的击杀与声望下限都不为负，任何一项不满足返回 ErrInvalidConfig；Titles 返回配置副本，Title 查单个配置，Season 返回赛季号。

2. GrantHonor(amount int) 增加可支配荣誉点，非正数返回 ErrInvalidInput；Honor 返回当前余额。

3. Unlock(id string, stats PlayerStats) 的结算顺序是固定的：未知称号返回 ErrUnknownTitle；已经解锁过的称号返回 ErrAlreadyUnlocked，不重复发放奖励，也不再扣荣誉点；条件未达成，也就是击杀或声望低于门槛、或者荣誉点不够花费，返回 ErrConditionNotMet，此时不写解锁记录、不扣荣誉点、不发奖励；三条都通过才扣掉花费、写入带赛季号与发放标记的记录、把奖励文本记进发放清单。

4. 解锁记录按解锁顺序排列，序号从 1 开始递增；IsUnlocked 对未知称号返回 ErrUnknownTitle；UnlockedCount 返回已解锁数量；Records 与 Rewards 都返回副本，改动返回值不影响台账。

5. Equip(id string) 在称号未知时返回 ErrUnknownTitle，未解锁返回 ErrNotUnlocked，重复佩戴同一个称号返回 ErrAlreadyEquipped；佩戴是互斥的，换称号先卸旧再挂新，属性按新旧差值加减，不能把两个称号的加成叠在一起。

6. Unequip 卸下当前称号并回退属性，没有佩戴时返回 ErrNotEquipped；Attack、Defense、Bonus 反映当前佩戴称号的加成。

7. Recycle(id string) 回收单个称号：未知称号返回 ErrUnknownTitle，未解锁返回 ErrNotUnlocked；佩戴中的称号被回收时必须强制卸下并把它的加成一起回退，不能留下悬空加成；已经发放的奖励文本留在发放清单里，不因回收消失。

8. RecycleSeason 回收本赛季全部已解锁称号，按解锁顺序返回被回收的编号，每条都计入回收统计；不属于本赛季的记录不动。

9. 统计：Unlocks、Recycles、Equips、Rewards 分别记成功解锁、回收、佩戴与发放奖励的次数，失败调用一律不计数。

10. Snapshot 固定 Version 为 1，带上赛季、荣誉点余额、解锁记录、当前佩戴、属性加成与发放清单；Restore 拒绝版本不符、赛季号非法、记录编号未知或重复、序号非递增、佩戴的称号不在解锁记录里、加成与佩戴称号配置对不上、发放清单里出现配置之外的奖励文本等快照，失败时状态不动。

11. 解锁、佩戴、卸下、回收、快照与恢复共用一把锁，换称号时的卸旧与挂新必须一次完成，不能出现旧加成已经扣掉、新加成还没加上的中间态；快照恢复后佩戴状态与属性加成必须一致。

硬约束：解锁的扣费、写记录与发奖励必须原子完成，不能出现扣了荣誉点却没有记录的半截状态；快照要能跨重启把解锁记录、佩戴状态与属性加成原样带回；重复解锁按拒绝处理，而不是再发一份。自查以 go test ./... 全量通过为准。

交付物是一份称号结算对账：同一称号连续两次解锁后的奖励条数与荣誉点余额、换称号前后的属性加成、佩戴中被回收后的当前称号与加成，以及条件未达成时解锁记录与荣誉点是否纹丝不动。
