构件仓库的签名校验在上周的一次密钥换班后开始间歇性放行：换班当天签出的产物用旧密钥验签，有的通过、有的直接报未知密钥；安全组复测时把信封里的 alg 改低一档，反而全部通过。范围是 gsb/batch55-go-vuln-17 的 detached_signature_verifier.go，包名 task，核心类型 SignaturePolicy，负责按 kid 保存多代密钥、对同一份负载重算规范化摘要，并在重叠窗口内用对应代次验签。KeyMaterial 带 Secret、Algorithms、NotBefore 与 NotAfter，Envelope 带 Kid、Alg、Signature、Headers 与 SignedHeaders，Verdict 给结论，KeyEvent 与 KeyRecord 用于审计与快照。

密钥按 kid 交给 RegisterKey(kid string, k KeyMaterial) error，换班交给 Rotate(kid string, next KeyMaterial) error，退场交给 Retire(kid string) error；规范化走 Canonicalize(headers map[string]string, body []byte) ([]byte, error)，签发与校验分别是 Sign(kid string, headers map[string]string, signed []string, body []byte) (Envelope, error) 与 Verify(env Envelope, body []byte) (Verdict, error)，批量校验是 VerifyBatch(envs []Envelope, body []byte) ([]Verdict, error)；审计用 Audit() []KeyEvent，快照用 Snapshot() (PolicyState, error) 与 Restore(s PolicyState) error，Keys() 与 Stats() 补查询。

要落地的行为：
1. RegisterKey 校验 kid、Secret 与算法集合都非空，kid 重复返回 ErrKeyExists，NotBefore 晚于 NotAfter 返回 ErrInvalidWindow；每登记一个 kid 记一条 register 审计事件。
2. Rotate 对未登记 kid 返回 ErrUnknownKey，对已退场 kid 返回 ErrKeyRetired；新一代追加到代号末尾并成为活跃代，NotBefore 为零时取当前时间，审计记 rotate。
3. Retire 对未登记 kid 返回 ErrUnknownKey，重复退场返回 ErrKeyRetired；退场后该 kid 的任何验签返回 ErrKeyRetired 而不是 ErrUnknownKey，历史审计事件保留。
4. Canonicalize 把头名统一小写后按名升序，每个小写名只保留一个值，同名不同大小写按原始键名排序取第一个；逐行拼 name:value 并换行，最后追加 payload-sha256:摘要，末尾不带换行。
5. Sign 选当前时间窗内有效的代，alg 取该代算法集合的第一个，只对 signed_headers 列出的头做规范化并用该代 Secret 算 HMAC-SHA256 十六进制；没有有效代返回 ErrKeyExpired。
6. Verify 先查 kid 再判退场；对每一代位于生效窗口且允许信封 alg 的密钥逐一比对签名，命中哪一代就在 Verdict 里给出代号与算法。
7. 轮换后重叠窗口内旧代密钥仍可验签；信封 alg 不在旧代允许集合时返回 ErrAlgNotAllowed，不能只看签名能否对上。
8. signed_headers 顺序与大小写不同但集合相同时规范化字节必须一致，重复头名保留首个值；Verify 也按这个口径取头。
9. signed_headers 里列出的头在信封里缺失返回 ErrMissingHeader；签名比对不上返回 ErrSignatureMismatch；两者都不能当成通过。
10. 同一信封重复验签结论一致，审计里同一 kid 与同一签名只记一条 verify 事件，Stats 的事件数不重复增加。
11. VerifyBatch 空批次返回 ErrEmptyBatch；非空批次逐条给出 Verdict，失败项 Valid 为 false 且 Reason 非空，单条失败不中断整批。
12. Snapshot 固定版本 1，保存 kid、各代密钥、退场标志与活跃代号；Restore 只接受版本 1，否则 ErrStateMismatch，恢复后同一信封的验签结论与 Keys 的升序结果都要和快照前一致。

并发与快照：RegisterKey、Rotate、Retire、Verify、Snapshot 之间互斥，一次验签读到的密钥代与窗口必须来自同一时刻；审计事件只追加不覆盖；快照与恢复要能在进程重启后延续同一套 kid 与代次。

自查以 go test ./... 的 15 条用例全部通过为准，不得修改或跳过用例、不得按固定输入写死结论；并发与快照恢复自行验证；只做本地实现，只依赖标准库。

交付物是一张密钥代次表：每个 kid 给出各代生效窗口、允许算法与重叠区间，并用一次旧代验签与一次退场后验签的结果对照说明结论。
