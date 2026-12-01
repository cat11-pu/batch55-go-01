声望面板在周三晚上被玩家顶上了热帖：同一个任务交完，主阵营只涨了三十点，两个盟友阵营一个涨二十三、一个涨四十六，第二天再交又变成另一组数；更奇怪的是有人一次跨了两个档位，晋升提示却刷了三次。范围是 gsb/batch55-go-game-21 的 reputation_spillover_ledger.go，包名 task，核心类型 ReputationTrack，负责主阵营配额、溢出分摊、档位晋升与周额度重置。

构造入口 NewReputationTrack(cfg RepConfig) *ReputationTrack 只保存配置；RegisterFaction(id string, weeklyCap int64) error 登记阵营与每周额度，SetAllies(faction string, weights map[string]int) error 设置主阵营的盟友权重。结算走 Award(charID, faction string, amount int64) (AwardResult, error)，查询用 Standing(charID, faction string) int64、Tier(charID, faction string) int、WeeklyLeft(charID, faction string) int64，周切点调用 ResetWeek() int。

需要落地的行为：
1. RegisterFaction 的空标识与负额度返回 ErrInvalidInput，重复登记返回 ErrDuplicateFaction；额度只限制本周增量，不写进累计值。
2. SetAllies 要求主阵营与每个盟友都已登记，权重必须为正且不能把主阵营自己列为盟友，否则分别返回 ErrUnknownFaction 或 ErrInvalidInput；再次调用整体替换旧权重表。
3. Award 的数量必须为正，否则 ErrInvalidAmount；主阵营未登记返回 ErrUnknownFaction；角色第一次结算时自动建立声望记录，不需要单独注册角色。
4. 主阵营先吃本周剩余额度，吃满后的溢出部分才进入分摊；本周额度只削减本次可记入的增量，已经累计的声望不因封顶而减少。
5. 溢出按盟友权重做整数分摊，每份取 floor(溢出乘权重除以权重和)；整除余数全部补给权重最高的盟友，权重并列时补给阵营标识字典序最小者；没有盟友时溢出直接丢弃。
6. 每个盟友拿到分摊份额后还要受自己的本周剩余额度约束，超出部分不再二次分配；Allocations 按阵营标识升序给出本次实际入账，Amount 为零的阵营不出现。
7. 档位按累计值划分：两千为友好、六千为尊敬、一万二为崇敬，低于两千为中立；Tier 返回 TierNeutral、TierFriendly、TierHonored、TierRevered 之一。
8. 单次 Award 里每个阵营最多产生一条晋升记录，即使一次跨过两个档位也只记一次；Promotions 按阵营标识升序，Stats 的 Promotions 累计这些记录。
9. ResetWeek 清空所有角色的本周已得并返回涉及的角色数，累计值、档位与溢出分摊的历史都不受影响；重置后 WeeklyLeft 回到该阵营的额度。
10. Snapshot(charID string) (RepState, error) 导出累计、本周已得与档位，角色没有任何记录时返回 ErrUnknownCharacter；Restore(charID string, st RepState) error 整体替换该角色，版本不是 1 返回 ErrInvalidSnapshot。
11. Stats() RepStats 给出 Characters、Awards、Promotions 三个累计值；Award、ResetWeek、Snapshot、Restore 共用一把锁，同一角色的并发结算必须串行。

硬约束：主阵营入账、溢出分摊、余数补给与晋升判定要在同一次加锁内完成，不能出现主阵营已满额而盟友还没分摊的中间态；周额度、累计值与档位要能通过快照跨重启延续，恢复后 WeeklyLeft 不能凭空回满。自查以 go test ./... 全量通过为准。

交付物是一份溢出分摊与晋升的对账单：一笔带两个盟友的结算里主阵营与各盟友的 Allocations、余数落点，以及跨档前后 Standing、Tier 与 Promotions 条数的逐项对照。
