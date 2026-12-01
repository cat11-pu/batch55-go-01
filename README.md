邮件网关对外开放的 25 端口上月被外部当成中继跳板：一批境外地址在十分钟内用不同会话塞进大量外部域收件人，退信和投诉同时涌来，审计日志里发件人域与认证身份完全对不上，还有地址带着百分号源路由绕过域检查。这是一次典型的开放中继滥用，攻击者试图借网关信誉投递钓鱼邮件，排查确认现有实现只要看到 AUTH 成功就放行任意发件域，也没把反复试探的来源跨会话累计。

范围是 gsb/batch55-go-net-15 的 smtp_relay_guard.go，包名 task，核心类型 SmtpRelayGuard，把 EHLO、AUTH、MAIL、RCPT 串成会话状态链：本地域收件人直接投递，外部域收件人要同时满足来源授权与发件域归属，反复试探的来源会被隔离。

行为要求：
1. NewSmtpRelayGuard(cfg RelayConfig) 接收本地投递域、中继白名单、认证身份的委托域、单事务收件人上限与探测窗口；Greet(source, helo string, now time.Time) 要求来源与 EHLO 名称都非空，来源仍在隔离期时返回 ErrSourceQuarantined 且不建立会话，会话号在实例内单调递增。
2. Hello(session, helo string) 处理重复 EHLO：同名调用不改状态也不重复计数，名称变化时清空当前事务，回到问候或已认证阶段。
3. Auth(session, identity string) 只接受本地域身份，身份格式非法或域不在本地投递域返回 ErrInvalidInput；同一身份重复认证幂等，换身份返回 ErrBadSequence。
4. MailFrom(session, sender string) 在事务进行中可重复调用，每次都会清空上一轮收件人并开启新事务；空反向路径允许出现，但要按后面的中继规则裁决。
5. 地址里出现多个 @、百分号、感叹号、尖括号、逗号或空白按 ErrInvalidAddress 拒绝，源路由地址在 MAIL 阶段就拦下。
6. RcptTo(session, recipient string, now time.Time) 必须在 MAIL 之后调用，否则返回 ErrBadSequence；单事务收件人达到上限后新的收件人返回 ErrTooManyRecipients，会话与已有收件人保持不动。
7. 本地域收件人直接投递，不要求认证；外部域收件人只有在来源命中中继白名单，或已认证身份拥有发件域时才放行。
8. 认证只提供中继资格，发件域仍须等于认证身份域或落在其委托列表内，认证后伪造其他域在 MAIL 阶段返回 ErrSenderNotOwned，并累计发件人拒绝计数。
9. 空反向路径只允许本地投递或白名单中继，认证身份不能替空发件人取得外部域中继资格。
10. 外部域收件人被拒时返回 ErrRelayDenied，会话保持在事务阶段可以继续尝试；拒绝按来源跨会话累计，窗口内达到次数上限后隔离一段时间，隔离只拦新会话。
11. Reset(session string) 清空发件人与收件人并保留认证身份，Close(session string) 之后所有命令返回 ErrNoSession。
12. SessionInfo、SourceState(source string, now time.Time)、IsLocalDomain、AllowedRelay 与 Stats 提供查询；Snapshot 导出会话、来源探测记录、会话号与计数，版本号固定 1，Restore 只接受版本 1 的快照，恢复后会话阶段、认证身份与来源隔离状态都不能丢失。

硬约束：多个会话的 Greet、RcptTo 与 Reset 可能并发进入，同一来源的探测累计与隔离判定必须原子完成，同一封邮件不能被两个裁决线程同时放行；探测窗口按传入时刻裁剪，窗口外的拒绝不参与隔离，隔离到期后新会话自动放行；快照恢复后已建立的会话继续按逐封规则处理。

交付物是一份中继裁决清单：未认证来源投递本地收件人与外部收件人的两次结论、认证身份伪造发件域在 MAIL 阶段的拒绝计数、以及同一来源三个会话触发隔离后新会话被拒而旧会话仍可继续裁决的来源状态对照。
