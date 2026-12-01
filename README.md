周一的登出对账会上，运维摊开两份记录：IdP 说已经推了登出，接入层说这些用户还在线，而且出问题的会话大多是在登出之后才建立的，日志里连一条墓碑都查不到。范围是 gsb/batch55-go-auth-03 的 logout_arrival_index.go，包名 task，核心类型 LogoutArrival，负责接收后通道登出令牌，先落墓碑再扫会话，并在建会话时用墓碑决定初始状态。

公开接口：NewLogoutArrival(retention time.Duration) *LogoutArrival；RegisterIssuer(issuer string, now time.Time) error；Issuer(issuer string) (IssuerInfo, bool)；Apply(token LogoutToken, now time.Time) (ApplyResult, error)；StartSession(sessionID, issuer, sid, subject string, now time.Time) error；SessionState(sessionID string) (SessionStatus, bool)；Tombstone(key string) (TombstoneInfo, bool)；Prune(now time.Time) int；Audit() []AuditEntry；Stats() ArrivalStats；Snapshot() ArrivalSnapshot；Restore(snap ArrivalSnapshot) error；Sessions() int。LogoutToken 带 Issuer、JTI、SID、Sub、IssuedAt；ApplyResult 带 Applied、Replayed、RevokedSessions、Tombstones；SessionStatus 的 State 只有 active 与 revoked 两种。

需要落地的行为：
1. NewLogoutArrival 保存墓碑保留窗口，窗口不大于零时按 24 小时处理；RegisterIssuer 登记发行方，空值返回 ErrInvalidInput，重复返回 ErrDuplicateIssuer；Issuer 返回登记时刻。
2. Apply 校验令牌：发行方未登记返回 ErrUnknownIssuer；jti 为空或 sid 与 sub 同时为空返回 ErrInvalidInput；校验失败不落墓碑也不写审计。
3. 墓碑键固定为小写前缀加冒号再加标识符原文，即 sid:<sid> 与 sub:<sub>，标识符不转大小写；带 sid 时一定写 sid 键，sub 非空时同时写 sub 键，sid 缺失才只写 sub 键。同一键再次落地保留最早记录时刻，只把命中次数加一。
4. 登出先于会话到达时，即使当下没有匹配会话也必须返回 Applied=true 并落墓碑；之后用命中的 sid 建会话，直接得到 revoked 状态并返回 ErrSessionLoggedOut。
5. StartSession 在建会话前先查 sid 键，再查 sub 键，sid 命中优先判撤销；两个键都没有命中才建 active 会话，命中记录要能通过 Tombstone 查到。
6. 会话标识重复返回 ErrSessionExists，发行方未登记返回 ErrUnknownIssuer，会话标识、发行方、sid、sub 任一为空返回 ErrInvalidInput。
7. sid 优先于 sub 的撤销扫描：令牌带 sid 时只把该 sid 的活跃会话改为 revoked，同主体的其他会话保持 active；只有 sid 缺失时才按 sub 把该主体的活跃会话全部撤销。
8. jti 幂等：同一发行方的同一 jti 第二次 Apply 返回 Applied=false、Replayed=true，不改写墓碑记录时刻，审计只保留第一次那条。
9. Apply 返回本次真正从活跃转为撤销的会话数量，已撤销的会话不重复计数；审计条目记录 jti、sid、sub、落下的墓碑键与撤销数量。
10. Prune 按保留窗口清理墓碑并返回数量，窗口内或记录时刻晚于当前时间的墓碑保持不变。
11. Snapshot 输出版本号、保留窗口、发行方、会话、墓碑、已见 jti 与审计；Restore 只接受版本 1 且保留窗口一致，恢复后 SessionState、Tombstone、Audit 与导出时一致，否则返回 ErrInvalidInput。

硬约束：Apply 与 StartSession 互斥，落墓碑与建会话必须在同一个临界区完成，清理也不能在墓碑写入与建会话之间留下空档；同一 jti 只生效一次，墓碑记录时刻不被重复推送改写；sid 与 sub 的优先级在并发下也不能倒置，自查以 go test ./... 全量通过为准。

交付物是墓碑与审计的对账清单：sid 键与 sub 键各一条、同一 jti 的两次返回、后到会话的 revoked 状态，以及一次 Prune 前后墓碑数量的变化。
