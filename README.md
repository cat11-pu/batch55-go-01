副本门口的伤害统计插件突然显示同一个火球术打出了两种数字：站得近的队员只掉一半血，站在火球边缘的反而掉得更多；换成有掩体的墙角，躲在墙后的怪物又几乎不掉血。范围是 gsb/batch55-go-game-23 的 blast_falloff_arbiter.go，包名 task，核心类型 BlastWave，负责按目标包围球表面距离查衰减、在遮挡时改用交点距离，并把免疫单位计入波及数。

坐标用 Vec3 表示，遮挡平面 BlastPlane 由法线与偏移量组成。创建用 NewBlastWave(cfg BlastConfig) *BlastWave，RegisterBlast(blastID, caster, team string, center Vec3, radius float64) error 登记爆心与半径，AddTarget(blastID, unitID, team string, center Vec3, radius float64) error 加入目标包围球，AddBlocker(blastID string, plane BlastPlane) error 加入遮挡平面，SetImmune(unitID string, immune bool) error 标记免疫，RemoveTarget(blastID, unitID string) error 移除目标。结算走 Resolve(blastID string) (BlastReport, error)，衰减表查询用 Falloff(distance int64) int。

需要落地的行为：
1. RegisterBlast 要求标识非空、半径为正，重复标识返回 ErrDuplicateBlast；AddTarget 要求目标在本次爆炸里未出现过、半径非负，重复目标返回 ErrDuplicateTarget；未知爆炸标识在增删目标与挡板时都返回 ErrUnknownBlast。
2. Falloff 按分段线性返回百分比：有效距离不超过五时为满值一百，五到十五之间每增加一减少十，达到十五及以后为零。
3. Resolve 只处理球心到爆心距离不超过爆炸半径的目标；同队目标按 BlastConfig 的 FriendlyFire 决定是否豁免，豁免目标既不产生伤害条目也不计入波及数。
4. 有效距离取目标包围球表面到爆心的最近距离，即球心距离减去目标半径并下限取零，不能用球心距离直接查表。
5. 从爆心指向目标球心的射线只要与任一遮挡平面相交，就改用最近的交点距离查表，并把条目里的 Occluded 标为真；交点落在目标之后也按交点距离处理，不把伤害直接判零。
6. 伤害等于基础伤害乘衰减百分比再整除一百，BlastReport 给出每个目标的距离、系数、是否遮挡与伤害，条目按目标标识升序，TotalDamage 为各条之和。
7. 免疫单位跳过伤害条目，但仍计入 BlastReport 的 Affected 与统计里的免疫计数，波及数不因免疫而减少。
8. 一次爆炸只能结算一次，第二次 Resolve 返回 ErrAlreadyResolved；结算后再增删目标或挡板同样返回 ErrAlreadyResolved。
9. RemoveTarget 删除指定目标，目标不在本次爆炸里返回 ErrUnknownTarget；未被结算的爆炸可以继续加入目标与挡板。
10. Snapshot(blastID string) (BlastState, error) 导出爆心、半径、目标、挡板、是否已结算与报告；Restore(blastID string, st BlastState) error 只接受版本 1 且标识一致，版本不符、半径为非正或目标字段不合法返回 ErrInvalidSnapshot。
11. Stats() BlastStats 给出 Blasts、Resolved、Targets、Immune 四个读数；Resolve、AddTarget、AddBlocker、RemoveTarget、Snapshot、Restore 共用一把锁，结算期间的目标表与挡板表不能被子调用改动。
12. 多个爆炸各自独立：重叠区域内同一目标会分别出现在两次爆炸的报告里，互不合并，也不共享免疫与遮挡配置。

硬约束：一次结算里目标遍历、遮挡求交、免疫判定与报告落盘必须在同一个临界区完成，不能出现结算到一半目标表被改的中间态；已结算标记与报告要能通过快照跨重启带回，恢复后重复结算仍被拒绝。自查以 go test ./... 全量通过为准。

交付物是一份爆炸结算的三段对照：球面距离与球心距离各查出的系数、同一目标在遮挡前后的 Occluded 与伤害，以及三个目标里含一个免疫单位时的 Affected、条目数与免疫计数。
