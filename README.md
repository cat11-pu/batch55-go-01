联调阶段对端反馈，授权码在参数填错后换一次还能继续用，等于没有一次性，拿着旧码反复试就能撞出多个有效会话。两套客户端共用同一个授权服务，问题在灰度环境里被放大，客服已经收到登录异常的反馈。范围是 gsb/batch55-go-auth-04 的 authcode_pkce_vault.go，包名 task，核心类型 CodeVault，负责签发与兑换授权码、绑定 client 与回跳地址、校验 PKCE 校验值，并在任何一项绑定不符时让授权码整体作废。

公开接口：NewCodeVault(capacity int) *CodeVault；Issue(req AuthCodeRequest, now time.Time) (string, error)；Redeem(rr RedeemRequest, now time.Time) (Token, error)；Revoke(code string) error；Inspect(code string) (CodeInfo, bool)；S256Challenge(verifier string) string；Stats() VaultStats；Snapshot() VaultSnapshot；Restore(s VaultSnapshot) error；Count() int；PurgeExpired(now time.Time) int。AuthCodeRequest 带 ClientID、RedirectURI、Challenge、Method、Subject、TTL；RedeemRequest 带 Code、ClientID、RedirectURI、Verifier；Token 带 AccessToken、Subject、ClientID、IssuedAt、ExpiresAt；CodeInfo 带 client、回跳地址、方法、挑战值、状态与过期时刻。

需要落地的行为：
1. Issue 校验 client、回跳地址、校验值非空以及 TTL 大于零，缺项返回 ErrInvalidInput；Method 只接受 S256 与 plain，其它取值一律拒绝。
2. 授权码按 code-序号 生成，序号从 1 递增；签发成功记录过期时刻，Stats().Issued 加一；序号只增不减，重启恢复后从快照里的下一个序号继续。
3. 容量按当前保管的码数量计算，达到上限后新签发返回 ErrVaultFull，不做淘汰；过期码要先调用 PurgeExpired 才释放位置。
4. Redeem 找不到码返回 ErrCodeUnknown；码已过期返回 ErrCodeExpired，同时把码标记为报废。
5. client 不符返回 ErrClientMismatch 并报废该码；回跳地址不符返回 ErrRedirectMismatch 并报废该码，不能只回一个参数错误就放过。
6. 校验值不符返回 ErrVerifierMismatch 并报废该码，之后即使拿正确的校验值再来也会返回 ErrCodeBurned，报废原因要能通过 Inspect 查到。
7. 注册为 S256 的码必须用 S256Challenge(verifier) 与 challenge 比对；提交的 verifier 与 challenge 明文相等时按方法不符返回 ErrChallengeMethodMismatch 并报废，不能降级成明文比对。
8. 注册为 plain 的码直接用 verifier 与 challenge 明文比较，不符按 ErrVerifierMismatch 报废。
9. 兑换成功把码标记为已报废、Stats().Redeemed 加一，并返回带 Subject、ClientID、签发时刻与到期时刻的令牌，令牌有效期自兑换时刻起固定十分钟。
10. Revoke 主动报废一个未使用的码并返回 nil；码不存在返回 ErrCodeUnknown，已经报废返回 ErrCodeBurned；每个码只能兑换一次，成功后的报废状态对并发请求立即可见。
11. Snapshot 输出带版本号的深拷贝，包含下一个序号与全部码状态；Restore 只接受版本 1，恢复后 Count、Inspect 与 Stats 与导出时一致，版本不符返回 ErrInvalidInput。

硬约束：Redeem 与 Revoke 之间互斥，绑定校验、报废写入与令牌签发在同一临界区完成，失败尝试不能和成功兑换交错出两份令牌；每个码的状态只能从可用变成已报废，不提供反向恢复；容量上限对未清理的码持续生效，快照导出期间不允许出现半报废状态，恢复后码的过期时刻原样保留。

最终检查以 go test ./... 为准，全部用例都要通过；不得删改测试、跳过条目或按固定输入投机。
