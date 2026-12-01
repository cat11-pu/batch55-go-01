权限中台的审计员遇到一单很难解释的越权：同一个人拿到的授权范围只有只读，换个查询参数就打开了导出，审计里却只有一条正常放行。复查发现放行凭证只绑了资源，没有绑这次请求的参数，网关把导出当成同一次读操作放了过去；另外义务失败的补偿和凭证过期边界也各有一处漏洞，攻击面合在一起就是可重复利用的越权。

范围是 gsb/batch55-go-vuln-23 的 obligation_binding_gate.go，包名 task，核心类型 ObligationGate。它发放一次性放行凭证，把主体、资源、动作与参数指纹一起绑住，校验通过后按强制与可选两类义务执行，失败时按规则撤销或只记审计。

NewObligationGate(cfg GateConfig) (*ObligationGate, error) 建网关，cfg.TTL 是有效期，小于等于零返回 ErrInvalidInput；Tick(now int64) error 设置逻辑刻度，负数返回 ErrInvalidTick；Now() int64 返回当前刻度。Grant(req GrantRequest) (string, error) 发放凭证，Authorize(token string, req PermitRequest, outcomes map[string]bool) (Verdict, error) 校验并执行义务。

需要落地的行为：
1. Grant 要求主体、资源、动作都非空，参数键非空且同一请求内不重复，否则返回 ErrInvalidInput；凭证编号按 tk-1、tk-2 递增。
2. 参数指纹对每个键和值分别做长度前缀编码再拼接，不能简单拼成 a=x&b=y：单个参数 a 的值写成 x&b=y 与两个参数 a=x、b=y 必须得到不同指纹。
3. 凭证绑定主体、资源、动作与参数指纹四项，任一项不匹配返回 ErrDetached，且该凭证不消耗，补齐绑定后还能继续使用。
4. 凭证一次性：成功放行后标记已用，再次使用返回 ErrReplayed；编号不存在返回 ErrUnknownToken。
5. 过期按整数刻度判定：发放时刻为 t、有效期为 30 时，t 到 t+30 都有效，t+31 返回 ErrExpired；过期与重放都不消耗尚未使用的凭证。
6. 义务名在强制与可选之间不能重复，空名返回 ErrInvalidInput，重复返回 ErrDuplicateObligation；强制项按声明顺序执行。
7. 强制义务全部成功后才执行可选义务；可选义务失败只追加一条失败审计，放行结论仍是 Permit，不做补偿。
8. 强制义务失败时撤销放行，把已经完成的强制项按完成顺序的逆序放进补偿队列，并追加撤销审计；审计依次记录已完成项、失败项与撤销事件。
9. 审计记录带全局序号、义务名、阶段与类别，阶段区分 completed、failed、revoked，类别区分 mandatory 与 optional；Audits 返回全部记录。
10. Token 返回绑定信息，Tokens 返回发放顺序；读接口返回副本，调用方改动切片不能影响网关内部状态。
11. Snapshot() (GateState, error) 输出版本 1 的当前刻度、凭证、审计与计数；Restore 只接受版本 1，编号为空或重复、主体资源动作为空、过期早于发放、义务名重复、审计阶段为空都返回 ErrInvalidInput 且不改动现有状态；Stats() GateStats 汇总发放、判定、放行、撤销、脱离、过期、重放与补偿次数。

硬约束：发放、校验、义务执行与快照共用一把锁，绑定检查、消耗凭证与执行义务必须在同一次加锁内完成，不能出现两个请求同时通过绑定；同一张凭证的判定结果只取决于当前刻度与绑定内容，重复读取不改变状态；凭证、审计与计数要能通过快照跨重启延续，恢复失败不得覆盖当前状态；自查以 go test ./... 全量通过为准。

交付一份越权绕过复盘：两种参数写法在朴素拼接与长度前缀下的指纹、四个绑定项的命中与脱离结果、强制与可选义务的审计序列与补偿队列，以及 t 到 t+30 与 t+31 的过期结论。
