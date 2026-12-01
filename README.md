运营后台素材库里，一张上传图标在预览时弹出了告警脚本。文件里既没有 script 标签，也没有 on 开头的属性，问题藏在一个被 use 引用的 symbol 内部：其中一段 set 在运行时把某个属性改成了事件处理器。安全组把两棵树并排打印，发现净化组件只扫了原始树，引用内容根本没有展开，动画改写目标属性也没有判定，这是一条典型的 XSS 绕过链路。

范围是 gsb/batch55-go-vuln-03 的 svg_shadow_sanitizer.go，包名 task，核心类型 ShadowSanitizer。它接收已解析的 SVG 元素树，元素用 Element 表示名称、属性表与子节点；净化时先把 use 引用展开成影子树，再逐节点判定可执行向量，最终给出拒绝、清理后安全、原样安全三种处置。

NewShadowSanitizer(cfg SanitizerConfig) *ShadowSanitizer 建实例，cfg.MaxDepth 指定展开层数上限，小于等于零时按八层处理；Load(docID string, root *Element) error 装载文档，编号为空返回 ErrInvalidInput，根为空返回 ErrInvalidDocument，重复装载返回 ErrDuplicateDocument；Lookup(docID, id string) (*Element, error) 按 id 取元素，不存在返回 ErrIDNotFound。Expand(docID string) (*Element, error) 返回展开后的影子树，引用目标缺失返回 ErrMissingTarget。

需要落地的行为：
1. 展开只发生在渲染区：symbol 与 defs 子树原样保留，其中节点不在原地判定；use 被替换成 g，目标是 symbol 时克隆其子节点，其他目标整棵克隆，g 保留 id、x、y、transform 等属性。
2. 片段引用以 # 开头，目标必须是文档里存在的 id；找不到时 Expand 与 Sanitize 都返回 ErrMissingTarget，且不产生半份影子树。
3. 当前路径上已出现过的目标判环：移除这条 use，记下从进入环到回到目标 id 的完整路径，被移除的 use 不计入展开层数。
4. 展开层数上限由配置决定，默认八层；到达上限的 use 不再展开，报告里的 Truncated 置真，MaxDepth 记录实际到达的最深层。
5. href 与 xlink:href 同时出现时以 href 为准，另一条从节点剥除并记入 Inert，按剥离后的树判定，不能把被忽略地址当成生效引用。
6. 指向 http、https、// 或带文件名的地址一律按外部引用处理：剥掉引用属性，记一条 external-reference，不读取文档之外内容。
7. 脚本元素整节点移除并记 script-element；on 开头的属性逐个剥除并记 event-handler；foreignObject 整节点移除并记 foreign-object，这三种只要求清理后安全。
8. 生效引用上的 javascript: 与 data: 协议按可执行向量处理：剥掉属性并记 javascript-url 或 data-url，整份文档判为 Rejected。
9. set 与 animate 按 attributeName 归一后的目标属性判定：目标是 on 开头的事件处理器，或目标为 href 等 URL 属性且 to、values 带 javascript:、data: 时，移除动画节点并记 animation-target:<归一属性名>，整份文档判 Rejected；只扫静态属性的实现会把这类图判成安全。
10. 每个被处理节点给出一条动作，含节点路径、动作类型、目标名与原因；Actions(docID) 返回最近一次净化的动作，重复净化先清空再按同一输入重算。
11. Sanitize(docID string) (SanitizeReport, error) 汇总处置、动作、最大层数、环路径、截断标记、节点数与惰性属性；Sanitized(docID string) (*Element, error) 返回清理后的树；Disposition、CyclePath 与 Depth 给出报告里的对应字段。
12. Snapshot() (SanitizerState, error) 输出版本 1 的文档树、报告与计数；Restore 只接受版本 1，编号为空或重复、根为空都返回 ErrInvalidInput 且不改动现有状态；Stats() SanitizerStats 汇总装载、净化、处置、移除、剥离、环与截断次数。

硬约束：装载、展开、净化与快照共用一把锁，一次净化读到的文档树与 id 索引必须来自同一时刻；同一份文档重复净化要得到同一份影子树、同一批动作与同一个处置，动作不能跨文档串；文档树、报告与计数能通过快照跨重启延续，恢复失败不覆盖已装载文档；自查以 go test ./... 全量通过为准。

交付一份展开与处置对照：每份样例的 use 链、影子树最大层数、环路径、惰性属性清单，以及每个可执行向量命中的节点路径、动作原因与处置。
