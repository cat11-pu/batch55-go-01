季度供应链对账会上，两份材料给出了相反的结论：报表说某个运行时组件已被签署覆盖，可同一份组件坐标在另一份证明里写的是另一个摘要，同事把它当成两次独立签署累加；上游证明顺带列出的几个版本还被清单原样收了进去。范围是 gsb/batch55-go-vuln-20 的 sbom_signature_coverage.go，包名 task，核心类型 SbomCoverage，负责登记受信发行人、接收已验签证明，并把证明的 subject 与 SBOM 组件逐条对成 covered、conflict、unsigned 三种状态。Component 是名字、版本与 64 位十六进制摘要，Attestation 带编号、发行人、证明类型与若干 subject，密码学验签由上游完成，这里只认已验签的结果。

登记发行人的接口是 AddRoot(TrustRoot) error，替换清单用 SetSBOM(SbomDocument) error，提交证明走 Submit(Attestation) (SubmitResult, error)，Coverage() []ComponentCoverage 给出全量结论，未覆盖名单与多出名单分别由 Uncovered() []string 和 Extras() []string 返回，单点查询用 Explain(string) (ComponentCoverage, error)；Snapshot() (CoverageState, error) 与 Restore(CoverageState) error 负责跨进程延续，Stats() CoverageStats 汇总覆盖与拒绝数。

要落地的行为：
1. AddRoot 先去掉发行人两端空白，空发行人或不带任何证明类型返回 ErrInvalidRoot；证明类型去空白转小写、去重后按字典序保存，重复登记同一发行人返回 ErrRootExists。
2. SetSBOM 要求每个组件的名字与版本非空、摘要恰好是 64 位小写十六进制，任一不满足返回 ErrInvalidComponent；同名同版本重复出现且摘要相同只保留一份，摘要不同返回 ErrSbomConflict。
3. SetSBOM 整体替换：新清单校验失败时旧清单与覆盖结论保持不变，成功时旧清单丢弃。
4. Submit 要求证明编号非空，否则返回 ErrInvalidAttestation；编号一旦提交过，不论当时接受还是拒绝，再次提交同一编号都返回 ErrDuplicateAttestation，覆盖结论与各计数不变。
5. 证明的发行人必须在已登记集合内，否则整份证明作废并返回 ErrUnknownIssuer；证明类型必须落在该发行人的允许集合内，否则返回 ErrPredicateNotAllowed，累计拒绝数加一，且这份证明的任何 subject 都不参与覆盖。
6. 证明至少要带一个 subject，每个 subject 的名字、版本、摘要都要通过组件校验，否则整份证明返回 ErrInvalidSubject 并计入拒绝。
7. 组件匹配只认名字与版本同时精确相等；证明里多出的名字或版本只记入 Extras，不扩充组件表，也不参与冲突判定。
8. 单组件结论的算法：取全部已接受证明中与它名字、版本都相等的 subject 摘要集合，集合为空判 unsigned；集合里的摘要只要有一个与 SBOM 摘要不同，或集合本身包含多个不同摘要，就判 conflict 且不计入 covered；全部等于 SBOM 摘要才判 covered。
9. Uncovered 返回 conflict 与 unsigned 两类组件的 purl（名字加 at 加版本）并排序；Extras 返回证明里多出清单的 purl，去重后按字典序排列。
10. Explain 接受 purl 并返回对应结论，清单里没有该坐标时返回 ErrUnknownComponent。
11. 已接受证明数达到 MaxAttestations（零值按 4096）后，新证明返回 ErrAttestationLimit 并计入拒绝；容量按已接受条数计算，被拒绝的证明不占名额。
12. Snapshot 输出版本 1 的组件清单、已接受证明、已见编号与累计拒绝数；Restore 只接受版本 1，其余返回 ErrStateMismatch，恢复后 Coverage 与 Stats 必须与快照前一致。

并发与一致性：AddRoot、SetSBOM、Submit、Coverage、Stats、Snapshot 之间互斥，一次 Coverage 读到的清单与证明集合必须来自同一时刻；重复编号的判定要在并发提交下也只放行一次；快照要能把已见编号一起带走，恢复后同一编号仍然不能被当作新证明重新计入。

自查以 go test ./... 的 15 条用例全部通过为准，不得修改或跳过用例、不得按固定输入写死结论；并发与快照恢复自行验证；只做本地实现，只依赖标准库。

交付物是一份按 purl 排序的覆盖对账表：每个组件标注 covered、conflict 或 unsigned，并附上证明里多出的 purl 与累计拒绝数。
