域控审计报表里出现了一条不该存在的委派路径：一个只被授权访问文件服务的账号，最终拿到了一张指向数据库服务的票据，链路里还夹着一次二次委派，报表里同一条链路上留着两条不同主体的委派记录，时间只差几秒。范围是 gsb/batch55-go-auth-15 的 constrained_delegation_gate.go，包名 task，核心类型 DelegationTargets，负责登记服务与其可委派目标、校验票据的可转发标志，再为目标签发委派票据并留下审计。准入要按字节比对目标、检查票据是否可转发，并限制链深，任何一项不满足都必须在签发前拦住。

公开接口：NewDelegationTargets(cfg DelegationConfig) *DelegationTargets；RegisterService(spn string, targets []string) error；UnregisterService(spn string) error；Targets(spn string) ([]string, bool)；Services() []string；Delegate(req DelegationRequest) (DelegationResult, error)；AuditLog() []AuditEntry；Stats() DelegationStats；Count() int；Snapshot() DelegationSnapshot；Restore(snap DelegationSnapshot) error。

需要落地的行为：
1. RegisterService 校验服务主体名称：必须是一段服务名加斜杠再加主机名，格式不符返回 ErrInvalidSPN。
2. 目标列表为空或含空串返回 ErrInvalidInput；列表内完全相同的重复项在登记时按首次出现顺序去重。
3. 服务重复登记返回 ErrServiceExists；Targets 返回列表副本，Services 按字节升序，Count 给出服务数量。
4. Delegate 要求服务已登记且请求主体非空，否则分别返回 ErrServiceUnknown 与 ErrInvalidInput。
5. 目标必须与白名单条目逐字节相等，大小写不同不视为同一服务，不相等返回 ErrTargetNotAllowed。
6. 票据必须带可转发标志，标志为假返回 ErrTicketNotForwardable，并且不签发任何委派票据。
7. 已经处于委派链上的票据不得再次委派，链深超过一跳返回 ErrDelegationDepth，并在审计里记录链深为二。
8. 通过后签发委派票据，结果含票据标识、服务、目标、主体与链深，链深固定为一。
9. 每次委派无论放行还是拒绝都写一条审计，记录服务、目标、主体、是否放行、原因与链深，审计条目里的链深取自入站票据的深度加一。
10. 审计日志按时间顺序保留最近的若干条，超过容量时丢弃最早的记录，容量由构造参数给出。
11. UnregisterService 注销服务，之后对该服务的委派按未知服务拒绝；Snapshot 导出服务表与审计，Restore 只接受版本 1 并保留链深记录。

硬约束：RegisterService、UnregisterService 与 Delegate 之间互斥，一次委派读到的白名单必须是同一时刻的完整列表；同一张票据的委派结果必须可复现，链深在并发请求下不能互相覆盖；被拒绝的请求不能产生任何票据编号，审计与计数必须与返回值一致；服务表与审计日志要能通过快照跨重启延续，恢复后容量裁剪仍按同一口径执行；自查以 go test ./... 全量通过为准。

委派审计摘录请包含：大小写不同的目标被拒的条目、不可转发票据的拒绝码，以及链深为二的审计行内容。
