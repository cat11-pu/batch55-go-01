反伤流派的攻略帖下面，玩家贴出了两段几乎一样的受击日志：同一只怪在第二秒内先打六十再打六十，第一次全额弹回，第二次只弹回四十，剩下的二十像被吞了；换成两个不同的怪打同一个坦克，额度又各自算各自的。范围是 gsb/batch55-go-game-22 的 reflect_budget_governor.go，包名 task，核心类型 ThornBudget，负责按受击目标与伤害来源维护每秒反伤额度，并让反伤链在第二跳终止。

创建用 NewThornBudget(cfg ThornConfig) *ThornBudget，ThornConfig 的 WindowMS 以毫秒给出窗口长度，未填时按一千毫秒。单位侧用 RegisterUnit(id string, ratio float64, capPerSec int64) error 登记反伤比例与每秒额度，SetCap(unitID string, capPerSec int64) error 调整额度，RemoveUnit(unitID string) error 移除单位。结算走 Hit(target, source string, damage, now int64) (ReflectResult, error)，窗口读数用 WindowUsed(target, source string) int64 与 Suppressed(target, source string) int64，重置用 ResetWindow(target, source string) error。

需要落地的行为：
1. RegisterUnit 的空标识、负比例、超出一百的比例与负额度返回 ErrInvalidInput，重复登记返回 ErrDuplicateUnit；比例为零的单位照常登记，只是不产生反伤。
2. Hit 要求受击目标已经登记，否则 ErrUnknownUnit；伤害必须为正，来源不能为空，时间戳不能为负，违反返回 ErrInvalidInput。
3. 反伤量按伤害乘比例向下取整，再由该二元组的每秒额度截断；被截掉的部分不丢弃，累加进 Suppressed，Reflect 只记实际生效的数量。
4. 额度窗口以该二元组第一次反伤的时刻为起点固定一千毫秒，窗口内后续受击沿用同一个起点，不在每次受击时向后滑动；当前时刻到达起点加窗口长度时开新窗口，已用与抑制量归零。
5. 额度按受击目标与伤害来源的二元组独立记账，同一目标对不同来源各有一份额度，不同目标之间互不影响。
6. 反伤造成的伤害只走一跳：它不再触发伤害来源身上的反伤，ReflectResult 的 Depth 最多为一，不出现二段反弹或多段递归。
7. WindowUsed 与 Suppressed 返回二元组在当前窗口内的已用额度与累计抑制量，二者只读，不改变窗口。
8. SetCap 修改单位额度后，窗口内已经用掉的数量保留；新额度低于已用量时后续反伤全部进抑制，直到窗口重置。
9. ResetWindow 清空一个二元组的窗口并保留统计，目标未登记返回 ErrUnknownUnit；RemoveUnit 同时移除该单位作为受击目标的窗口，之后再用它受击返回 ErrUnknownUnit。
10. Snapshot() (ThornState, error) 导出单位表、按目标与来源排序的窗口（起点、已用、抑制）与统计；Restore(st ThornState) error 只接受版本 1，版本不符或窗口字段为负返回 ErrInvalidSnapshot。
11. Stats() ThornStats 给出 Hits、Reflected、Suppressed、Windows 四个读数；Hit、SetCap、RemoveUnit、ResetWindow、Snapshot、Restore 共用一把锁，同一二元组的额度扣减必须原子完成。

硬约束：额度截断、抑制累计与窗口重置必须在同一个临界区完成，不能出现两次受击都读到旧已用量的情况；窗口起点与已用额度要能通过快照跨重启延续，恢复后不能把窗口重新拉长。自查以 go test ./... 全量通过为准。

交付物是一份每秒额度的时间线核对：同一二元组在窗口起点、半程与跨窗时刻的三次 Hit 各自的 Reflect、Suppressed、WindowUsed，外加两个不同来源打同一目标时的两份独立额度读数。
