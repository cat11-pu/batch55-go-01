开放世界的树影在两级阴影级联交界处断了一截，靠边的那段影子只在一侧出现；把每级预算调小以后，远处的大树还有影子，贴着镜头的角色反而没影子了。范围是 gsb/batch55-go-gfx-04 的 shadow_caster_cascade_binder.go，包名 task，核心类型 CasterCascadeMap，负责投影体登记、级联归属位图、逐级绑定与提交计划。

SetCascades(cs []Cascade) error、SubmitCaster(c Caster) (uint64, error) 与 Unregister(key string) error 分别负责级联替换、投影体登记与移除；Bindings() []CascadeBinding 与 Plan() ([]PlanEntry, error) 给出绑定和计划，SetBudget(n int) error 与 Dropped() []string 管预算和丢弃，失效重算用 Invalidate。

需要落地的行为：
1. SetCascades 要求第 i 个元素的 Index 等于 i、三轴区间 Min 不大于 Max、级联数不超过 64，否则返回 ErrInvalidCascade 且不改动原级联；传入空切片表示没有级联。
2. SubmitCaster 要求键非空、三轴 Min 不大于 Max，否则返回 ErrInvalidCaster；把投影体三轴闭区间与每级级联三轴闭区间求交，第 i 位对应第 i 级，位图为 0 时返回 ErrNotCovered 且不登记。
3. 三个轴都按闭区间处理，投影体恰好贴在两级级联的公共边界上时两级都算覆盖，不能只判给一侧。
4. 同一个键重复登记时在原位置更新包围盒，不追加新条目；Unregister 删除后键不存在返回 ErrUnknownCaster，Cascades 返回当前级联副本。
5. Bindings 按级联号升序返回每级的键列表，级联内按键字典序去重；同一个投影体覆盖两级时要在两级各出现一次，按投影体全局只留一级会让远处那级丢影。
6. Plan 先按级联号、再按深度上界升序、最后按键字典序排列，DepthMax 取投影体深度区间的最大值；Plan 的顺序只由本级联号、深度上界和键决定。
7. SetBudget 的入参小于 0 返回 ErrInvalidBudget，0 表示不设上限，预算按级联分别计算。
8. 某级候选数超过预算时，先丢深度上界最大的那些，深度相同时按键字典序从小到大丢；Dropped 返回最近一次计划里被丢弃的键，去重后升序。
9. Invalidate 清空最近一次计划与丢弃列表，不动级联与投影体。
10. Stats 返回级联数、投影体数与绑定对数，每级每键算一对；级联范围被整体替换后，已有投影体的位图要按新范围重新计算。
11. Snapshot 输出 Version 为 1、级联、按登记顺序排列的投影体与预算；Restore 校验版本、级联顺序与区间、投影体键唯一且区间合法、预算非负，失败返回 ErrInvalidSnapshot 且不改动当前状态。

硬约束：登记、绑定计算与计划生成必须并发安全，统计不能在遍历中途读到半更新状态；快照恢复后重新生成的绑定与计划必须与恢复前一致；重复登记同一键只更新不追加，计数保持一对一。

以 go test ./... 全量通过为交付底线，用例保持原样，不得跳过，也不得对固定输入写死结果。交付物是一份归属核对表：每级级联的键列表、每个投影体的覆盖位图，以及预算收紧前后保留与丢弃的键。
