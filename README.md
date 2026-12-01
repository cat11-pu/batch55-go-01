NAS 机房里第一批只会说 RADIUS 的接入设备刚完成割接，认证日志里就出现了口令正确却被拒的工单，还有同一台设备反复收到两个不同挑战的回执。范围是 gsb/batch55-go-auth-01 的 radius_access_gate.go，包名 task，核心类型 RadiusAccessGate，负责校验 Access-Request 的报文鉴权、还原 User-Password，并管理 Access-Challenge 的 State 生命周期。

报文按 20 字节头加属性排列：Code、Identifier、Length 为大端两字节、Request Authenticator 十六字节；属性是 Type、Length、Value 三段，Length 含类型与长度两字节。用到的属性编号：1 为 User-Name，2 为 User-Password，18 为 Reply-Message，24 为 State，79 为 EAP-Message，80 为 Message-Authenticator（值固定十六字节）。响应认证符按 Code、Identifier、Length、Request Authenticator、属性、secret 依次拼接后做 MD5 写在响应头的第十六到三十二字节。

公开接口：NewRadiusAccessGate(cfg GateConfig) *RadiusAccessGate；RegisterUser(userName, password string, requireChallenge bool) error；User(userName string) (UserInfo, bool)；RemoveUser(userName string) error；ParseRequest(packet []byte) (RequestInfo, error)；Authenticate(packet []byte) (GateResult, error)；Explain(packet []byte) (GateExplanation, error)；Stats() GateStats；ActiveStates() int；Snapshot() GateSnapshot；Restore(snap GateSnapshot) error。

需要落地的行为：
1. NewRadiusAccessGate 保存共享密钥；RegisterUser 登记用户名、口令与是否需要挑战，空值返回 ErrInvalidInput，重复返回 ErrDuplicateUser；RemoveUser 删除账户，不存在返回 ErrUnknownUser。
2. ParseRequest 校验报文结构与长度，Length 必须等于实际字节数、属性长度不得越界，返回 Identifier、User-Name、State 以及是否带口令、EAP、Message-Authenticator；结构不符返回 ErrMalformedPacket。
3. User-Password 的隐藏是链式 MD5，第一块密钥是 MD5(secret 加 Request Authenticator)，之后每块用上一块的密文作密钥；密文长度必须是 16 的倍数且不超过 128，末尾补零要去掉，长度不合法返回 ErrMalformedPassword。
4. Message-Authenticator 存在时，把该属性值本身置零后对整个报文做 HMAC-MD5，再与属性值比对，不符返回 ErrBadMessageAuthenticator。
5. 报文带 EAP-Message 但没有 Message-Authenticator 时整包拒绝，返回 ErrMissingMessageAuthenticator；两者都不带的普通口令请求不做报文签名校验。
6. 缺少 User-Password 返回 ErrMissingPassword，缺少 User-Name 返回 ErrMissingUserName；口令解码失败停在口令段，不进入状态判断。
7. 用户不存在或口令不符返回 Access-Reject（Code 3），不返回错误；这两种拒绝不改变任何状态，也不消耗 State。
8. 需要挑战的用户在无 State 的请求上返回 Access-Challenge（Code 11），携带 Reply-Message 与 State，State 形如 S1、S2 依次递增，并绑定该次请求的用户。
9. 带 State 的请求先查 State：不存在返回 ErrUnknownState，已消费返回 ErrStateReplayed，与请求用户不一致返回 ErrStateUserMismatch；校验通过返回 Access-Accept 并把 State 标记为已消费。
10. 同一 Identifier 与 Request Authenticator 的重传直接返回上一次缓存的响应字节，Cached 为 true，不新建也不消费 State；缓存只保留在进程内，不进入快照。
11. Explain 做一次不改状态的重放，返回停下的阶段（packet、authenticator、password、state、ok）、原因以及是否会触发挑战；Snapshot 输出版本号、账户、State 与计数，Restore 只接受版本 1，否则返回 ErrInvalidInput。

硬约束：Authenticate 之间互斥，State 查询、消费与重传缓存的读取写入必须在同一个临界区完成，同一 State 并发提交只能成功一次；重传只认 Identifier 与 Request Authenticator 这一对键，键相同必须逐字节复现响应；账户、State 与计数要能通过快照跨重启延续，自查以 go test ./... 全量通过为准。

交付物是三类请求的判据清单：链式口令还原的相邻块、Message-Authenticator 置零后的 HMAC 值，以及 State 首次与重传两条响应的逐字节比对结果。
