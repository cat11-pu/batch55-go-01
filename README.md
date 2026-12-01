坦克组在副本里连续报了三次异常：防御姿态下按狂暴技能，界面自己把姿态切了过去，公共冷却像被吞掉一样立刻归零，仇恨循环当场乱掉；另一个案例里角色死亡复活后还停在狂暴姿态，第一口怒气技直接打空。范围是 gsb/batch55-go-game-11 的 stance_switch_arbiter.go，包名 task，核心类型 StanceArbiter，负责维护当前姿态、可用姿态集合、姿态专属技能表与公共冷却，并支持死亡与复活时的姿态复位。

对外方法：NewStanceArbiter(cfg StanceConfig) (*StanceArbiter, error)；RegisterStance(name string) error；RegisterSkill(skill, stance string) error；Switch(stance string) error；Current() string；Cooldown() int；Advance(seconds int) error；SkillStance(skill string) (string, error)；UseSkill(skill string) error；Die() error；Respawn() error；Dead() bool；Snapshot() StanceSnapshot；Restore(snap StanceSnapshot) error。StanceConfig 里的 GCDSeconds 是公共冷却秒数，DefaultStance 是初始姿态，默认姿态在构造时自动进入可用集合。

仲裁口径：

1. 构造时 GCDSeconds 必须大于 0、DefaultStance 不能为空，否则返回 ErrInvalidInput；构造成功后当前姿态等于默认姿态、冷却为 0、未死亡。
2. RegisterStance 拒绝空名并返回 ErrInvalidInput，与默认姿态或已有姿态重名返回 ErrDuplicateStance。
3. RegisterSkill 的 skill 与 stance 都不能为空，姿态没有登记返回 ErrUnknownStance，同一技能重复绑定返回 ErrDuplicateSkill。
4. Switch 的目标姿态必须已登记，否则 ErrUnknownStance；目标与当前相同直接返回成功，且不启动也不重置公共冷却。
5. 冷却未结束时切换返回 ErrStanceCooldown；这次失败既不能改动当前姿态，也不能消耗或重置公共冷却，下一次合法切换仍按原来的剩余时间计算。
6. 切换成功后当前姿态更新，公共冷却置为 GCDSeconds；Advance 只接受非负秒数，把冷却减到 0 为止。
7. SkillStance 返回技能归属姿态，未知技能返回 ErrUnknownSkill。
8. UseSkill 只做姿态门禁：技能未登记返回 ErrUnknownSkill，归属姿态与当前姿态不一致返回 ErrWrongStance，且不得为了让技能通过而悄悄切换姿态；一致时返回成功。
9. Die 把角色标记为死亡，可重复调用；未死亡时调用 Respawn 返回 ErrNotDead。
10. 死亡后 Respawn 成功，角色回到默认姿态，公共冷却清零；姿态集合与技能绑定保持不变，并可通过快照继续恢复。

硬约束：Switch、Advance、UseSkill、Die、Respawn 之间互斥，姿态与冷却必须在同一次加锁里一起更新，不能出现姿态已改、冷却没改的中间态；冷却只由 Advance 推进，不依赖真实时钟，重启后也不会凭空走秒；每次切换的结论只有成功、冷却中、姿态不存在三种，三者互斥且要有明确错误值；切换失败是零副作用，姿态、冷却、技能表都不动；快照要带上当前姿态、冷却、死亡标记、姿态集合与技能绑定，恢复时拒绝未知姿态、负冷却、重复技能与版本不符的快照，失败时旧状态不变；同一技能重复使用保持幂等，不额外消耗公共冷却。自查以 go test ./... 全量通过为准。

要归档三条门禁记录：一次冷却期内被拒的切换及其剩余冷却、一次错误姿态下的技能拒绝，以及一次死亡复活后的姿态与冷却复原对照。
