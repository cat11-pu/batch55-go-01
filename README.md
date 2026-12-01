边界浏览器节点最近连续报出同源策略告警：用户访问 a.example.com 后，后续请求被持续送到 cdn.other.net 这类陌生主机，证书链却是合法的，排查发现页面响应里被塞进了 Alt-Svc 通告，客户端只按语法收下候选就改了下一跳。这是典型的候选注入劫持：攻击者控制中间设备往明文响应里插头，或者借不合规的 CDN 证明把流量引到自己的边缘节点，把会话 cookie 一起带走。现有实现只看通告语法，没区分响应是否可信，也没把跨主机候选隔离起来做证书与地址校验。

范围是 gsb/batch55-go-net-20 的 alt_svc_admission.go，包名 task，核心类型 AltSvcAdmission，负责把候选按同主机换端口与跨主机分两级：同主机可直接收下，跨主机先进入隔离区，只有证书同时覆盖原站与候选主机、解析地址又不落在敏感网段时才允许转正。

行为要求：
1. Apply(ctx ResponseContext, header string, now time.Time) 先解析上下文里的 origin，格式非法返回 ErrInvalidInput；响应来自明文、未认证或带 Via 时整条通告丢弃并返回 ErrUntrustedContext，不做任何缓存写入。
2. 通告按逗号分条、分号带参数解析，协议只接受 h3 与 h2，值必须是带引号的主机:端口；单条非法只计入忽略，整条一条都解析不出返回 ErrBadHeader。
3. ma 缺省取 86400 秒，超过 604800 按上限钳制，负数按 0 处理；任一条目 ma 为 0 时整条通告按清除处理，只清空该 origin 的候选，包括隔离区，同主机的其他 origin 不受影响。
4. 候选主机与 origin 主机相同则直接收下并刷新过期时间；主机不同则进入隔离区，报告与统计里分别计入接受与隔离。
5. 同一 origin、协议、主机与端口的候选重复通告时覆盖旧记录，不产生重复条目；新通告的跨主机候选重新进入隔离区。
6. SubmitProof(origin, host string, proof Proof, now time.Time) 只对已知候选生效，找不到候选返回 ErrUnknownCandidate，候选主机与 proof 里的主机不一致返回 ErrInvalidInput。
7. 证书 SAN 必须同时精确覆盖 origin 主机与候选主机，任一缺失返回 ErrProofRejected；解析地址为空、回环、私网、链路本地、组播或未指定地址同样拒绝。
8. 证明通过后该主机上的隔离候选全部转正并清零失败次数；隔离候选在转正之前永远不能被 Select 选中。
9. Select(origin string, now time.Time) 只在已转正且未过期的候选里选择，按过期时间最晚优先，时间相同按协议、主机、端口字典序；没有可用候选时返回原点地址并标记为未选中。
10. OnFailure(origin string, now time.Time) 处理一次连接失败：persist 为 0 的候选立即移除，persist 为 1 的候选最多扛一次失败，第二次失败同样移除。
11. Candidates、Quarantined、Origins 提供只读视图并按稳定顺序返回；过期候选在读取与选择前统一清理。
12. Snapshot 导出候选与计数，版本号固定 1；Restore 只接受版本 1 且 origin、协议、主机、端口合法的记录，恢复后隔离状态与过期时间不回退。

硬约束：Apply、SubmitProof、Select 与 OnFailure 可能并发进入，候选的隔离、转正、清除与过期清理必须在同一个临界区内完成，同一 origin 的候选不能被两个线程同时转正或清除；过期按传入时刻判定，到点即不再参与选择；快照恢复后隔离候选不得被误当成可选项。

交付物是一份候选准入记录：不可信上下文那次通告的拒绝计数、跨主机候选两次证明（缺一侧 SAN、补全后转正）前后的可选地址、以及同主机两个 origin 中一个被 ma=0 清除后另一个仍可选的候选数量对照。
