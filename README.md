安全评审在复核一批 AppArmor 配置时发现，同一份策略里既写了 deny /etc/** 又写了 allow /etc/shadow，实测读 /etc/shadow 竟然通过；另一次是 allow /var/log/ 被当成了递归规则，/var/log/a/b 也被放行。两边的配置分别由不同小组维护，合并之后没人能说清最终生效的是哪一条。评审要求把 allow/deny 的裁决逻辑抽成可测模块，先把规则加载、路径匹配和过渡裁决讲清楚。范围是 gsb/batch55-go-sys-02 的 apparmor_path_policy.go，包名 task，核心类型 AppArmorPathPolicy，负责加载 profile、解析路径规则、按最具体匹配裁决访问请求、处理 ix/px/ux 过渡并维护冲突统计，错误统一用导出的 Err 变量表达。

公开接口：NewAppArmorPathPolicy(cfg PolicyConfig) *AppArmorPathPolicy；LoadProfile(name string) error；UnloadProfile(name string) error；IsLoaded(name string) bool；AppendRule(profile string, line string) error；Rules(profile string) int；Access(profile string, path string, perm byte) (Decision, error)；Profiles() int；Stats() PolicyStats；Snapshot() (PolicyState, error)；Restore(state PolicyState) error。PolicyConfig 只有 MaxRulesPerProfile，小于等于零时按 64 处理；规则行格式为 allow 或 deny 加路径模式、权限字母，后面可选 ix、ux 或 px -> 目标 profile。

需要落地的行为：
1. LoadProfile 空名返回 ErrInvalidInput，重复加载返回 ErrDuplicateProfile；UnloadProfile 对未知 profile 返回 ErrUnknownProfile；IsLoaded 与 Profiles 必须反映当前状态。
2. AppendRule 对未知 profile 返回 ErrUnknownProfile；动作只接受 allow 与 deny，路径模式必须以斜杠开头，权限字符只接受 r、w、x，不符返回 ErrRuleSyntax 且不写入规则表。
3. 过渡只允许出现在 allow 规则上，ix 与 ux 不接受目标 profile，px 支持 px 与 px -> 目标 两种写法，其余组合返回 ErrRuleSyntax；规则数达到 MaxRulesPerProfile 返回 ErrRuleLimit。
4. Access 对未加载 profile 返回 ErrUnknownProfile；path 为空或不是绝对路径、perm 不是 r、w、x 时返回 ErrInvalidInput。
5. 匹配语义固定为：单星号不跨斜杠也不匹配空段，双星号可跨任意层级；目录模式以斜杠结尾时只覆盖目录本身及其直接子项，只有双星号才递归到任意深度。
6. 多条 allow 命中同一路径与权限时取模式里字面字符最多的一条，字面数相同时取后追加的一条，Decision.RuleIndex 指向命中的规则。
7. deny 命中一律拒绝，即使有更具体的 allow 命中同一条路径，此时 Conflicts 加一；deny 与 allow 都不命中时 Reason 为 no_match，路径命中但权限不足时 Reason 为 missing_perm。
8. perm 为 x 且命中规则带 ix 时放行并保持当前 profile，Decision 的 Transition 为 ix、Target 为空串。
9. perm 为 x 且命中规则带 px 时要求目标 profile 已加载：缺目标或目标未加载按拒绝处理，Reason 为 missing_profile 并带回 Target；目标已加载则放行，Transition 为 px。
10. 带 ux 的执行请求放行且 Transition 为 ux；读写请求即使命中带过渡的规则也只按权限裁决，不返回过渡信息。
11. Stats 统计 profile 数、规则数、放行数、拒绝数、冲突数、过渡数与语法错误数；Snapshot 输出 profile 与规则表，Restore 只接受版本 1，其余返回 ErrInvalidInput。

硬约束：LoadProfile、UnloadProfile、AppendRule 与 Access 之间互斥，追加规则与并发查询必须读到完整的规则表，不能出现半条规则；profile、规则表、冲突与语法错误计数要能通过 Snapshot/Restore 跨重启延续；单 profile 的规则数受 MaxRulesPerProfile 硬限制；自查以 go test ./... 全量通过为准。

交付物是一份裁决对照表：deny 覆盖更具体 allow 的一条访问、目录尾斜杠与双星号在两层路径上的差别、px 目标缺失时的 Reason，以及 5 条规则加载后的 Conflicts 与 SyntaxErrors 数值。
