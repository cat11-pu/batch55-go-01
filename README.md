海外节点升级到支持 TLS 1.3 的网关之后，运维在同一份客户端报价上看到两种互斥的结果：同一台探测机连续两次握手，一次落在 1.3，一次退回 1.2，套件和 ALPN 也跟着变；安全组复核时还发现，退回 1.2 的那几次握手没有任何降级提示，事后无法判断是真的协商还是被中间设备压下来的。范围是 gsb/batch55-go-net-01 的 handshake_policy_negotiator.go，包名 task，核心类型 NegotiationPolicy，按服务端策略表处理版本、套件与 ALPN 的选择，并把降级哨兵校验单独拆出来。

构造时传入 PolicyConfig，包含允许版本、是否强制降级哨兵与无 ALPN 交集时是否回落；后续用 AllowVersion(v uint16) error 增补版本，用 SetCipherOrder(v uint16, suites []uint16) error 写入某个版本的套件优先表，用 SetALPN(protocols []string) error 设定服务端 ALPN 优先表。一次协商走 Negotiate(hello ClientHello) (Selection, error)，hello 里带客户端支持版本、套件报价顺序、ALPN 列表与随机数尾部字节；降级校验由 CheckDowngrade(hello ClientHello, sel Selection) error 单独完成。Explain(hello) []RejectReason 要能逐项说明客户端报价里哪些版本、套件和协议被拒，Snapshot 与 Restore 负责策略表跨重启，Stats 给出协商、失败、降级拒绝与 ALPN 回落四类计数，Reset 只清计数不动策略表。

需要落地的行为：
1. 版本取双方支持集合里的最高值，与客户端报价顺序无关；交集为空返回 ErrNoCommonVersion，且不产生任何选择结果。
2. 选定版本后，套件只在该版本的优先表里挑，客户端报了但服务端没登记的一律不算。
3. 套件选择以服务端优先表为准，客户端把某个套件排在前面不改变最终取值。
4. 同一版本下没有任何共同套件返回 ErrNoCommonCipher，统计里的失败数加一。
5. ALPN 按服务端优先表在客户端列表里找第一个命中的协议。
6. 服务端 ALPN 与客户端没有交集时，策略允许回落就按无 ALPN 继续，Selection 的 ALPN 为空且不报错；策略不允许回落才返回 ErrALPNNotNegotiated。
7. 客户端最高支持版本高于实际协商版本时，hello 随机数尾部必须带降级哨兵；缺少哨兵返回 ErrDowngradeSentinel，不能悄悄按低版本放行。
8. 客户端最高版本等于协商版本时不做哨兵要求，随机数尾部是任意字节都返回 nil。
9. SetCipherOrder 针对未启用版本返回 ErrUnknownVersion；SetALPN 收到重复协议返回 ErrDuplicateALPN 且不覆盖原列表。
10. AllowVersion 只接受 0x0301 到 0x0304，越界返回 ErrInvalidVersion；重复登记同一版本按幂等处理。
11. Explain 只读，不改变统计，也不写回策略表；每个被拒项要带类别与取值。
12. Snapshot 带版本号，Restore 遇到未知版本返回 ErrSnapshotVersion，并且当前策略表保持原样，不能出现改了一半的状态。

硬约束：策略表热更新必须整体替换，Restore 失败时旧表仍可用；同一份 hello 在策略不变时连续协商两次结果要逐字段一致；降级拒绝与 ALPN 回落各自计数，不能混入失败数。

自查以 go test ./... 全量通过为准，不得改动断言、跳过条目或按固定输入写死；并发协商与快照恢复请自行补验。

交付物是一份协商裁决摘录：三组客户端报价各自选中的版本、套件与 ALPN，一次缺哨兵的拒绝记录，以及一份 Explain 输出里被拒版本与被拒套件的条目清单。
