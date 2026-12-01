合规整改清单里有一条关于敏感操作二次确认的意见，直指权限门槛没有分级，普通会话也能直接改结算账户。审计同事把最近三起越权操作都归到这条意见上，要求两周内改完。业务方要求把认证强度做成可配置的阶梯，再按操作逐条设下限和认证年龄，超龄或者强度不够时明确要求补充认证，而不是一刀切拒绝。范围是 gsb/batch55-go-auth-05 的 auth_context_ladder.go，包名 task，核心类型 ContextLadder，负责登记操作要求、绑定会话的认证上下文并给出裁决。

公开接口：NewContextLadder(levels []string, maxSkew time.Duration) *ContextLadder；DefineRequirement(operation string, spec RequirementSpec) error；BindContext(sessionID string, ctx SessionContext) error；Evaluate(sessionID, operation string, now time.Time) (Evaluation, error)；Revoke(sessionID string) error；RankOf(acr string) (int, bool)；FactorRank(method string) int；SessionContextOf(sessionID string) (SessionContext, bool)；RequirementFor(operation string) (RequirementSpec, bool)；Stats() LadderStats；Snapshot() LadderSnapshot；Restore(snap LadderSnapshot) error；Sessions() int。RequirementSpec 带 MinACR、MinFactor、MaxAge；SessionContext 带 ACR、AMR、AuthTime；Evaluation 带 SessionID、Operation、Decision、Reason。

需要落地的行为：
1. NewContextLadder 保存由弱到强的等级阶梯与允许的时钟偏移；RankOf 返回 acr 在阶梯里的序号，阶梯里没有的 acr 返回名次零和 false。
2. FactorRank 按 pwd 为 1、otp 为 2、face 为 2、hwk 为 3 折算因子强度，未知因子按 0 处理。
3. DefineRequirement 校验操作名、MinACR 必须在阶梯里、MinFactor 落在 0 到 3 之间、MaxAge 大于零，任一不符返回 ErrInvalidInput；重复定义返回 ErrDuplicateRequirement。
4. BindContext 在会话标识或 acr 为空时返回 ErrInvalidInput；同一会话重复绑定以最后一次为准，旧上下文整体替换；已撤销的会话再次绑定返回 ErrSessionRevoked，撤销状态不因重新绑定而解除。
5. Evaluate 对未定义的操作返回 ErrUnknownOperation，对从未绑定过的会话返回 ErrUnknownSession。
6. 会话已被撤销时 Evaluate 返回 DecisionDeny，Reason 写明会话已撤销，不返回错误，也不再参与后续裁决。
7. acr 名次达到下限、因子名次达到下限、认证时刻落在 MaxAge 以内且不在未来偏移之外时返回 DecisionAllow，Reason 为空串。
8. acr 名次不足或因子名次不足返回 DecisionStepUp，Reason 分别写明 acr 不足与因子不足。
9. 认证时刻超过 MaxAge 返回 DecisionStepUp，Reason 写明认证过期；auth_time 落在未来且超过允许偏移时判为无效上下文，同样要求补充认证而不是放行。
10. 阶梯表里没有的 acr 不能默认当成最高档，要落到最低档并给出补充认证；会话同时带多个 amr 时按其中最强因子参与名次计算，不按列表顺序取第一个。
11. Snapshot 输出版本号、阶梯表、操作要求与全部会话（含撤销标记），Restore 只接受版本 1 且阶梯与实例一致，恢复后同一会话与操作给出相同裁决，版本或阶梯不符返回 ErrInvalidInput。

硬约束：BindContext 与 Evaluate 互斥，会话上下文以最新一次绑定为准，裁决过程中读取的阶梯、要求与会话必须来自同一时刻；裁决只累加计数，不修改会话状态，重复评估同一输入必须得到相同结论；撤销状态与会话上下文要能通过快照跨重启延续。

完成后用 go test ./... 自查，全部用例通过即视为达标；并发绑定与快照恢复请自行补验。
