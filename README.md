赛季中段有玩家在论坛贴出截图：先三星通关再随便重打一星，结算面板的星掉回一颗，同一档奖励还能再领一次，运营后台的领取计数一晚上翻了三倍。客服按补偿方案回访了十几位玩家，又把三周的结算日志拉出来逐条比对，才发现星级、首通和奖励三块状态各写各的。范围是 gsb/batch55-go-game-07 的 stage_star_rating.go，包名 task，核心类型 StarRating，记录每关历史最高星、本赛季星级、首通与奖励领取位，构造入口是 NewStarRating(cfg RatingConfig) (*StarRating, error)。

1. RatingConfig 的 RewardTiers 不能为空，每个档位必须在 1 到 3 之间并且严格递增，重复或越界都返回 ErrInvalidInput。

2. SubmitClear(stageID string, result ClearResult) (int, error) 要求 stageID 非空，否则 ErrInvalidInput；result.Cleared 为 false 返回 ErrNotCleared，不生成任何关卡记录。

3. 星级等于满足的条件数：通关得一星，限时内完成再加一星，全程无死亡再加一星，返回值就是这一把的星级。

4. BestStar 是历史最高星，只升不降；重复挑战拿到更低星级时保持不变。

5. SeasonStar 是本赛季最高星，规则与历史最高星一致，赛季重置时清零。

6. FirstClear 在第一次通关后永久为真，之后的低星重打与赛季重置都不能清掉它。

7. ClaimReward(stageID string, tier int) error 的档位必须出现在 RewardTiers 里，否则 ErrInvalidTier；历史最高星没到该档返回 ErrRewardLocked；已经领过返回 ErrAlreadyClaimed。

8. 奖励只在首次达到该档时发放一次，同一星级反复通关不能重复领，RewardClaimed(stageID string, tier int) (bool, error) 与 RewardCount(stageID string) (int, error) 反映真实领取状态。

9. SeasonReset() 清空所有关卡的本赛季星级，保留历史最高星、首通记录与已发奖励标记。

10. BestStar、SeasonStar、FirstClear、RewardClaimed 与 RewardCount 对没有记录的关卡返回 ErrUnknownStage；StageCount() 与 ListStages() 按关卡标识升序返回有记录的关卡。

11. Snapshot() RatingSnapshot 的 Version 固定为 1，关卡按标识升序、领取档位按升序；Restore(snap RatingSnapshot) error 拒绝版本不符、空标识、星级越界、本赛季星级高于历史最高星、未知奖励档位、重复档位以及首通标记与星级矛盾，失败时旧记录保持原样。

硬约束：同一关的结算、领奖与重置必须在同一个临界区内完成，领奖判定不能和写入分离；首通记录与奖励标记一旦写下就不再回退，低星重打只能更新本赛季星级；快照要能跨重启把三个状态各自还原。

用 go test ./... 做最终自查，所有用例全绿，不得改测试、跳过或按固定关卡写死；只做本地实现且只用标准库，重复挑战与赛季重置自行补验。

结算核对表要覆盖：三星之后重打一星的历史最高星与奖励标记、同一档奖励第二次领取的返回码与领取计数，以及赛季重置后本赛季星级、首通记录与领取标记三列各自的取值。
