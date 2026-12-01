一次单点登录的回归测试里，验签接口一路绿灯，业务接口却读到了攻击者塞进断言里的角色：签名只覆盖第一个 Assertion，资源服务按路径读的却是第二个同名兄弟。排障同学把原文和签名一起打印出来才发现，验签通过和业务读到的是两段不同的子树。

范围是 gsb/batch55-go-vuln-01 的 xml_signature_scope_auditor.go，包名 task，核心类型 SignatureScopeAudit，接收已经解析好的文档树，为每个签名引用建立可比较的子树边界，再把资源服务的每条读取路径映射回文档节点，给出覆盖结论与发现。

用 NewSignatureScopeAudit() *SignatureScopeAudit 建实例；Load(docID string, root *Element) error 装载文档，根为空返回 ErrInvalidDocument，编号为空返回 ErrInvalidInput，重复装载返回 ErrDuplicateDocument。Digest(docID string) (string, error) 返回按元素名、属性与子节点顺序算出的摘要，同一棵树重复装载摘要一致，编号不存在返回 ErrDocumentNotFound。

需要落地的行为：
1. LookupID(docID, id string) (*Element, error) 的索引同时接受 ID、xml:id 与 wsu:Id 三种属性，任一取值命中即可定位；同一取值出现两次返回 ErrAmbiguousID，不存在返回 ErrIDNotFound。
2. References(docID string) ([]Reference, error) 遍历文档里带 URI 属性的 Reference 元素，URI 为 #id 时解析到对应子树，空串表示引用整篇文档，http、https、// 或带文件名的地址一律标记 external 且 valid=false。
3. Transform 链先整体校验再决定有效性：enveloped-signature 与 c14n 是允许的组合，出现 XPath、Base64、XSLT 或无法识别的算法时整条引用 valid=false、reason 为 unsupported-transform，不得只执行认识的那部分。
4. 引用在 ID 缺失、取值歧义、外部地址或变换不受支持时各记一条发现：MissingReference、DuplicateID、ExternalReference、UnsupportedTransform，严重度分别为 high、high、medium、high。
5. Coverage(docID, path string) (Coverage, error) 把读取路径按元素名与同名序号定位到节点，属性节点不参与覆盖判定，路径不以斜杠开头或含空段返回 ErrInvalidPath。
6. 覆盖边界以引用解析出的子树为准：从读取节点向上回溯，最近一个落在已签子树里的祖先就是 SignedAncestor，找不到时 covered=false 且 SignedAncestor 为空；元素名相同不代表覆盖，同名兄弟必须靠序号区分。
7. 读取路径指向多个同名兄弟却没有给序号时返回 ErrAmbiguousPath，给了序号但超出范围返回 ErrPathNotFound，两种情况下审计照常出结论并记一条带 covered=false 的发现。
8. Audit(docID string, reads []string) (AuditReport, error) 汇总引用、逐条覆盖结论与发现；落在签名外的读取记 OutsideSignedScope、severity 为 critical、covered=false，并计入 Uncovered。
9. Audit 对同一文档重复调用时先清掉上一次的发现再按当前摘要和读取清单重算，发现按路径与代码排序，同一路径同一代码只保留一条。
10. Findings(docID string) []Finding 返回最近一次审计的发现，未审计的文档返回空；Resolve(docID, uri string) (*Element, error) 对整篇、片段与外部地址给出同样的裁决，外部地址返回 ErrExternalReference。
11. Snapshot() (AuditState, error) 输出版本 1 的文档树、摘要、审计缓存与计数；Restore 只接受版本 1，文档编号为空或重复、根为空、审计记录指向不存在的文档都返回 ErrInvalidInput 且不改动现有状态；Stats() AuditStats 汇总文档、引用、审计、读取、发现与拒绝次数。

硬约束：装载、引用解析、覆盖判定与审计缓存共用一把锁，一次审计看到的文档树与索引必须来自同一时刻；同一份文档与同一组读取路径重复审计要得到同一批发现和同一份摘要，发现不能跨文档串；文档树、索引与审计缓存要能通过快照跨重启延续，恢复失败不得覆盖当前已装载的文档；自查以 go test ./... 全量通过为准。

交付一份签名覆盖核对表：每条引用解析出的子树边界、三种 ID 属性的命中位置、同名兄弟读取路径逐级回溯到的祖先，以及重复审计前后的发现清单和文档摘要。
