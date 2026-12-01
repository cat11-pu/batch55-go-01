合作伙伴的门户对接在下午三点集中失败，门户日志里只有一行 artifact 解析失败，看不出问题出在类型码、端点编号还是应答配对；客服把失败样本按来源分了三组，仍然对不上是哪一段出了问题。范围是 gsb/batch55-go-auth-09 的 saml_artifact_router.go，包名 task，核心类型 ArtifactRoute，负责把身份提供方返回的 artifact 解码、按来源标识选端点、发起解析并核对应答。

路由器用 NewArtifactRoute() *ArtifactRoute 创建，实体登记走 RegisterIdP(cfg IdPConfig) error，来源反查是 Resolve(sourceID string) (IdPConfig, bool)，解码是 Decode(artifact string) (Artifact, error)，路由主流程是 Route(fetch Fetcher, artifact, requestID string) (RouteResult, error)，其中 Fetcher 由调用方注入，签名是 func(endpoint string) (ResolutionResponse, error)。配对核对单独暴露为 BindResponse(resp ResolutionResponse, requestID string) error，失败明细用 Failures() []FailureRecord 取，统计用 Stats() RouteStats，Snapshot() RouteSnapshot 与 Restore(snap RouteSnapshot) error 负责跨重启延续。

需要落地的行为：
1. artifact 是 88 个十六进制字符，前 4 位 TypeCode、接着 4 位 EndpointIndex、再 40 位 SourceID、最后 40 位 MessageHandle；十六进制大小写不敏感，解码输出的 SourceID 与 MessageHandle 统一小写。
2. TypeCode 只接受 0x0004，0x0002 一类旧式取值返回 ErrUnsupportedType；字符数不是 88 返回 ErrArtifactLength；含非十六进制字符返回 ErrArtifactEncoding。
3. RegisterIdP 要求实体标识非空、SourceID 恰好 40 个十六进制字符、端点列表至少一项，否则返回 ErrInvalidInput；同一 SourceID 重复登记返回 ErrSourceIDTaken。
4. Resolve 按 SourceID 反查实体与有序端点列表，返回的端点顺序与登记时一致，未登记返回 false。
5. EndpointIndex 按 2 字节大端解释，大于等于该实体的端点数量时返回 ErrEndpointIndex，不得回退 0 号端点，也不得钳到末位。
6. Route 先解码再按 SourceID 选实体，从 EndpointIndex 指向的端点开始解析；解码失败直接中止，不进入端点尝试；成功时结果带上实体、端点地址、端点序号与响应正文。
7. 端点返回超时或 5xx 属于可重试失败，只允许换到下一个端点重试一次，两个端点都失败时返回最后一次的错误。
8. 解析响应的 InResponseTo 必须等于本次发起请求的 ID，不等返回 ErrResponseMismatch，属于致命失败，不再换端点，也不重试当前端点。
9. 每次端点尝试失败都留下一条记录，包含实体、端点、序号与失败分类，顺序与尝试顺序一致。
10. Stats 给出已登记实体数、成功路由数、失败记录数与致命失败数；Snapshot 输出实体表、失败记录与统计，Restore 只接受版本 1，未知版本返回 ErrInvalidInput。

硬约束：登记、解码、路由与统计共用一把锁，实体表与失败记录在并发路由下保持一致，单次 Route 的尝试顺序固定，不许并发改写在途尝试的记录；失败记录与统计要能通过快照跨重启延续；同一 SourceID 只能登记一次，登记与反查之间不允许出现半条实体。

自查用 go test ./...，全部用例必须通过，不得改测试、跳过或按固定输入写死；并发路由与重启恢复需要自行补验；只依赖标准库。

交付物是一份 artifact 解析记录：四段拆出的取值、按 SourceID 选中的实体与端点序号，以及每个端点尝试的失败分类与配对结论。
