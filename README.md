风控同事在账号黑名单里加了一条明显该拦的标签，线上却仍然放行：同一条标签用了全角字符，前缀条目按原文比较没命中；另一批标签折叠后长度暴涨，检查器先判命中再算预算，把超长标签算进了拦截统计。范围是 gsb/batch55-go-vuln-18 的 label_fold_audit.go，包名 task，核心类型 FoldAudit，负责按可配置的阶段顺序把账号标签逐级折叠，再对最终结果执行黑名单匹配。StageConfig 给阶段名与开关，FoldConfig 给展开上限与阶段顺序，DenyEntry 是模式加匹配类型，StageResult 记录单个阶段的输入输出。

构造走 NewFoldAudit(cfg FoldConfig) *FoldAudit；LoadDenylist(entries []DenyEntry) error 整体替换黑名单；Fold(label string) FoldTrace 执行流水线，Check(label string) (Verdict, error) 做匹配，Explain(label string) []StageResult 回放变化；SetStage(name string, enabled bool) error 与 StageOrder() []string 管开关；Snapshot() (FoldState, error) 与 Restore(s FoldState) error 负责延续，Stats() FoldStats 与 Reset() 管计数。

要落地的行为：
1. 构造时 Stages 为空使用默认顺序 marks、width、lower、skeleton 且全开；给了顺序就按给定顺序，未知阶段名忽略，重名只保留第一次；MaxExpanded 不大于零表示不限制。
2. Fold 逐阶段执行，停用的阶段跳过；FoldTrace 保留每个执行阶段的输入、输出与是否变化，Skeleton 是流水线最终结果。
3. marks 去掉组合记号范围 U+0300 到 U+036F，width 把全角 ASCII 折成半角并把表意空格折成普通空格，lower 做 Unicode 小写折叠，skeleton 按同形映射表把易混字符折成 ASCII 底形。
4. 折叠后的展开长度超过 MaxExpanded 时整条标签拒绝：Check 返回 ErrFoldBudget，Rejected 加一，Skeleton 一并留在 trace 里供排查，Hits 不增加。
5. Explain 只返回发生变化的阶段结果，按执行顺序排列；没有任何阶段变化时返回空列表，不返回整条流水线。
6. LoadDenylist 支持 exact、prefix、suffix 三种匹配，Kind 为空按 exact；未知 Kind 或空 Pattern 返回 ErrInvalidEntry 并保留原列表。
7. 黑名单只对最终结果执行；prefix 与 suffix 都按折叠后字节前缀与后缀比较，不拿原始标签比较。
8. 命中时 Verdict 给出命中条目、匹配类型、最终结果和最后发生变化的阶段名；没有阶段变化时阶段名字段为空。
9. Check 空标签返回 ErrEmptyLabel；命中只加 Hits，未命中也计 Checks；被预算拒绝计 Rejected 且不计命中。
10. SetStage 只接受已配置阶段名，未知返回 ErrUnknownStage；StageOrder 返回配置顺序，停用阶段也出现；关闭 lower 而保留同形映射时，纯 ASCII 大小写差异不算命中。
11. Snapshot 固定版本 1，保存 MaxExpanded、阶段开关与黑名单；Restore 版本不符返回 ErrStateMismatch，恢复后同一标签结论一致；Reset 只清空计数，不动配置与黑名单。

并发与一致性：SetStage、LoadDenylist、Check、Snapshot 之间互斥，一次检查读到的阶段开关与黑名单来自同一时刻；配置热更新要么整体生效要么整体不生效；快照与恢复要能在进程重启后延续同一套折叠配置。

自查以 go test ./... 的 15 条用例全部通过为准，不得修改或跳过用例、不得按固定输入写死结论；并发与快照恢复自行验证；只做本地实现，只依赖标准库。

交付物是一张折叠流水表：每条样例列出逐阶段输入输出、最终结果与命中的黑名单条目，另外给出被折叠预算拦下的那条样例的账目。
