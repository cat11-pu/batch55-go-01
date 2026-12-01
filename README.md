客服转来的一张工单提到，有员工的指纹凭证在换手机后仍然能被旧设备通过验证，安全团队怀疑有人复制了认证器，要求服务端立即补上签名计数回退的处置。旧手机上报的计数长期停在一个值上，日志里却没有任何告警，认证器厂商确认这是典型的克隆迹象，要求所有回退都留痕。范围是 gsb/batch55-go-auth-02 的 signature_counter_sentry.go，包名 task，核心类型 CounterSentry，负责登记凭据、校验每次断言里的签名计数，并在发现回退时冻结凭据、留下可查的原因。

公开接口：NewCounterSentry(rpID string) *CounterSentry；Register(credentialID string, signCount uint32) error；Verify(a Assertion) error；Freeze(credentialID, reason string) error；Unfreeze(credentialID string) error；Status(credentialID string) (CredentialStatus, bool)；HighWater(credentialID string) (uint32, bool)；FreezeReason(credentialID string) string；FrozenCount() int；Snapshot() SentrySnapshot；Restore(snap SentrySnapshot) error；Remove(credentialID string) error。Assertion 带 CredentialID、RPID、SignCount、UserPresent、UserVerified；CredentialStatus 带 HighWater、Frozen、Reason、Asserts、LastUV。

需要落地的行为：
1. Register 在凭据标识为空时返回 ErrInvalidInput，重复登记返回 ErrCredentialExists；登记成功后 HighWater 等于传入的初始计数，Asserts 为 0，Frozen 为 false。
2. Verify 遇到未登记的凭据返回 ErrUnknownCredential；断言里的 RPID 与实例配置不一致时返回 ErrRPIDMismatch，且不推进水位、不计入成功次数。
3. 签名计数严格大于水位时校验成功，水位抬到新值，Asserts 加一，LastUV 记录本次断言里的 UV 标记；UV 只做记录，不作为本次放行的必要条件。
4. 计数等于非零水位时按回退处理，返回 ErrCounterRegressed 并冻结该凭据，原因写明计数未前进；同一凭据之后的正常登录也会被挡在门外，需要人工复核后再解冻。
5. 计数小于水位时同样返回 ErrCounterRegressed 并冻结该凭据，冻结后 Status 里的 Reason 不能为空。
6. 注册时初始计数为零的认证器，如果后续断言始终上报零，必须持续放行，不能判成回退。
7. 计数回退触发冻结后，即使下一次断言的计数更大也必须继续拒绝，冻结保持粘滞，只有人工解冻才恢复。
8. UserPresent 为 false 的断言返回 ErrUserPresenceRequired，水位不得推进，也不得把这次调用算进 Asserts。
9. Freeze 对未登记凭据返回 ErrUnknownCredential；FreezeReason 对未冻结凭据返回空串；Unfreeze 清掉冻结状态但保留水位与成功次数。
10. FrozenCount 返回当前冻结的凭据数量；Remove 删除凭据后 Status 查不到该标识，再次 Verify 返回 ErrUnknownCredential，已冻结的凭据被删除时冻结计数同步减一。
11. Snapshot 输出带版本号的深拷贝，包含水位、冻结标记、原因与成功次数；Restore 只接受版本 1 且 RPID 与实例一致，否则返回 ErrInvalidInput，恢复后各项状态与导出时一致。

硬约束：Verify、Freeze、Unfreeze 三者互斥，水位比较、冻结写入与成功计数要在同一个临界区完成，冻结结果对并发校验立即可见，不能出现只冻结了一半的中间状态；水位只允许单调前进，失败校验不得抬高水位；冻结状态与水位依靠快照跨重启延续。

实现完成后用 go test ./... 复核，全部用例要全绿且不得改动断言；并发校验与冻结后的恢复请自行补测。
