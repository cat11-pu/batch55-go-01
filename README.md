弹性副本改成按人数缩放之后，五人队去打三人难度的怪，血量条上出现了小数点后的半血，掉落的品质也跟着人数变来变去；更麻烦的是有人中途退队，怪的血量当场重算，已经打掉的那一截又长回来。范围是 gsb/batch55-go-game-03 的 encounter_scale_table.go，包名 task，核心类型 ScaleTable，负责按人数档位给出生命与伤害倍率、在副本开启瞬间锁定档位、换算怪物属性并记录伤害。

1. NewScaleTable(cfg EncounterConfig) 收表之前先过一遍校验：档位表非空，人数从 1 起严格递增，生命倍率与伤害倍率都用千分比表示且大于 0，掉落条目的物品编号非空、数量为正、品质不为负，奖励品质也不为负，任何一项不满足返回 ErrInvalidConfig；Tiers 返回档位表副本。

2. TierFor(partySize int) 在人数小于 1 时返回 ErrInvalidInput，否则取不超过该人数的最大档位；人数小于最小档位时按最小档处理。

3. SetPartySize 与 PartySize 记录当前队伍人数，传入 0 或负数返回 ErrInvalidInput 且已记录的人数不变。

4. Lock(partySize, baseHealth, baseDamage int) 在副本开启的瞬间锁定档位并换算属性：人数或基础值小于 1 返回 ErrInvalidInput，已经锁定过再调用返回 ErrAlreadyLocked 且不改动任何读数；锁定后 Locked、LockedTier、LockedPartySize、MaxHealth、MaxDamage、CurrentHealth 一并给出锁定档位与换算结果，当前生命从生命上限起算。

5. 锁定取的是进入瞬间的队伍人数，之后 SetPartySize 只更新队伍人数，不会改动锁定档位，也不会回补已经损失的生命。

6. 缩放只作用于怪物生命与伤害：掉落条目、掉落数量、掉落品质与奖励品质都按配置原样返回，不随人数档位变化。

7. 倍率换算先做千分比整数乘法再向下取整，结果至少为 1，不能出现 0 生命，也不能四舍五入成另一个整值。

8. ScaleHealth(base int) 与 ScaleDamage(base int) 用锁定档位换算任意基础值；没有锁定返回 ErrNotLocked，基础值小于 1 返回 ErrInvalidInput。

9. Hit(amount int) 扣减当前生命，伤害超过剩余生命时只扣到 0 并返回剩余生命；非正数返回 ErrInvalidInput，未锁定返回 ErrNotLocked；统计里的 Locks、Hits、DamageDealt 分别记锁定次数、命中次数与实际扣掉的生命。

10. Unlock 清除锁定状态，未锁定时返回 ErrNotLocked；Snapshot 固定 Version 为 1，带上锁定状态、队伍人数、档位倍率、生命与伤害上限、当前生命与统计；Restore 拒绝版本不符、锁定人数与倍率对不上档位表、当前生命超过上限、未锁定却带着锁定读数等快照，失败时状态不动；锁定、命中、解锁、快照与恢复共用一把锁，任何读数都不能落在半次结算里。

硬约束：锁定后的档位与属性必须一次写成，不能出现档位已换而上限还没换的中间态；快照要能跨重启把锁定档位、当前生命与统计原样带回；重复锁定一律拒绝而不是重算。自查以 go test ./... 全量通过为准。

交付物是一份档位换算对账：三人档与五人档在同一组基础属性下各自换算出的生命与伤害、一次人数变动前后的锁定档位与剩余生命，以及按档位列出的掉落数量与品质保持不变的对照。
