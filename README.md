赛季第一周的战场结算后，一名玩家一晚上从列兵冲到少校，周上限像是没写，晋升奖励还被他反复领了三次；另一名玩家跨过周切点后连军功总量都被清零，军衔跟着回退，客服只能手工补发奖励。范围是 gsb/batch55-go-game-14 的 rank_insignia_ledger.go，包名 task，核心类型 InsigniaLedger，负责军功总量、当前军衔、本周已获取军功与晋升记录的结算。

公开接口：NewInsigniaLedger(cfg InsigniaConfig) (*InsigniaLedger, error)；Award(points int) (AwardResult, error)；Honor() int；Rank() string；WeeklyGained() int；WeeklyRemaining() int；ClaimReward(rank string) (string, error)；PendingRewards() []string；Promotions() []Promotion；ResetWeek() error；RankTable() []RankTier；Snapshot() InsigniaSnapshot；Restore(snap InsigniaSnapshot) error。InsigniaConfig 带 WeeklyCap 与按阈值升序排列的 Ranks，每一项 RankTier 有 Name、Threshold、Reward。

结算口径：

1. 构造时 WeeklyCap 必须大于 0，军衔表不能为空，首档阈值必须是 0，阈值严格递增，军衔名与奖励不能为空也不能重名，任何一项不满足返回 ErrInvalidInput；初始军衔为首档、军功为 0、本周计数为 0。
2. Award 只接受正整数，否则返回 ErrInvalidInput；返回值里 Applied 是真正计入的部分，Discarded 是被丢弃的部分，两者之和等于传入值。
3. 本周已经获得的军功加上本次增量超过 WeeklyCap 时，只把余量部分计入军功总量，超出部分直接丢弃，不结转到下周，也不能以任何形式补记。
4. 军功只升不降，累加后从当前档位往上逐档比较阈值；同一档位只会晋升一次，之后再增加军功不会重复发奖，也不会生成第二条晋升记录。
5. 一次增加军功跨过多个阈值时，按阶梯顺序逐级晋升，每一级都产出一条晋升记录和一份奖励，返回结果里的 Promotions 与 Rewards 一一对应且按档位从低到高排列。
6. Rank 返回当前军衔名；WeeklyGained 返回本周已获取；WeeklyRemaining 返回本周余量，已经到达上限时返回 0，不出现负数。
7. ClaimReward 对未晋升过的军衔返回 ErrNoReward，对已经领取过的军衔返回 ErrAlreadyClaimed，首次领取返回该档奖励文本并把记录标记为已领取。
8. PendingRewards 只返回尚未领取的军衔名，Promotions 返回全部晋升记录副本，两者都按晋升发生顺序排列，调用方修改返回值不能影响台账。
9. ResetWeek 只在周切点调用，作用是清空本周已获取计数，军功总量、当前军衔与已有晋升记录都保持不变，重置后本周余量回到 WeeklyCap。
10. Snapshot 的 Version 固定为 1，带上军功总量、当前档位、本周计数与晋升记录；Restore 拒绝版本不符、负军功、档位越界、军功低于当前档位阈值、已经够到下一档却不晋升、本周计数超过上限以及晋升记录里军衔名重复的快照，失败时旧状态保持不变。

硬约束：Award 的计入、丢弃、晋升与发奖必须在一次加锁内完成，不能出现军功加了但晋升记录没写、或者奖励发了两次的中间态；周切点重置与军功增加互斥，重置前后读到的本周计数不能是半份状态；快照要能跨重启把军功、军衔、本周计数与领取标记原样带回。自查以 go test ./... 全量通过为准。

交付物是军衔结算的两张清单：一次跨档晋升的逐级奖励明细，以及周切点前后本周计数与军功总量的对照。
