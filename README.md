城域网出口的 QUIC 加速节点上周被安全组拉了一次应急：一批客户端换网重连后，握手落到了策略早已停用的旧版本，抓包显示每个连接在发出 Initial 之后都收到一份版本协商报文，来源端口与 Initial 不一致，报文长度只有四十来字节，版本列表里还混着客户端从未提议过的编号。路径上的攻击者显然抢在真服务端之前注入伪造报文，把连接强行拉到弱版本，再借后续握手缺陷完成降级攻击。

范围是 gsb/batch55-go-net-14 的 quic_vn_downgrade_guard.go，包名 task，核心类型 VersionNegotiationGuard，负责把客户端提议的版本集合、版本下限、当前 Initial 的目标连接 ID 与来源四元组绑成一份协商账本，所有裁决都落在这本账上。

行为要求：
1. NewVersionNegotiationGuard(cfg VNConfig) 接收当前版本、下限、本地优先级与禁用版本；OpenConnection(peer, targetCID string, proposed []uint32) 要求来源与目标 CID 非空，提议集合非空且不含 0 与重复值，配置里的当前版本不能为 0，本地优先级为空或含重复值按参数错误拒绝，账本保持未打开。
2. 账本只允许打开一次，重复调用 OpenConnection 返回 ErrAlreadyOpen，已有来源、CID 与提议集合保持不变。
3. OnVersionNegotiation(peer string, packet []byte) 收包后先校验报文：总长不足 41 字节、首字节不是长头形式、版本字段非 0、CID 或 SCID 长度越界、版本列表不是 4 的整数倍，一律判为 Malformed 并整包丢弃。
4. 报文里的 DCID 必须与当前目标 CID 逐字节一致，否则判 WrongCID，不能先解析后面的版本列表再试探。
5. 报文来源必须与 Initial 的来源一致，否则判 WrongPeer，来源按原样字符串比较。
6. 认证通过或已经切换过一次版本之后再收到报文，分别判 Late 与 Replay，连接保持已选版本，也不再把列表内容当作可切换依据；MarkAuthenticated 在首个认证包通过后落地认证标记，重复调用保持幂等。
7. 版本列表里的 0、重复值、未在提议集合内、低于版本下限、命中禁用列表或等于当前版本的条目都不可用；可用集合为空判 NoCommon，连接不降级。
8. 选中规则只看本地优先级：按优先级列表顺序取第一个落在可用集合里的版本，列表顺序与版本号大小都不参与决策；优先级没有覆盖任何可用版本同样按 NoCommon 处理。
9. 裁决成功时把当前版本改为选中版本，返回的裁决为 Accepted，同时给出选中版本、当前版本与本次可用候选数量，切换计数只加一。
10. Stats 分别累计裁决数、Malformed、WrongCID、WrongPeer、NoCommon、Replay、Late 与切换次数，每次裁决只落一个丢弃分类。
11. Snapshot 导出来源、目标 CID、提议集合、各类策略与计数，版本号固定 1；Restore 只接受版本 1 且来源、目标 CID、提议集合、优先级齐全的状态，恢复后认证标记、提议集合、已选版本与切换标记都不回退。
12. CurrentVersion、TargetCID、Proposed、Authenticated、Switched 与 AllowedVersions 提供只读视图，AllowedVersions 返回提议集合中不低于下限且未被禁用的版本，按数值升序排列。

硬约束：OnVersionNegotiation、MarkAuthenticated 与 Restore 可能并发进入，版本切换只能在同一个临界区内完成，最多发生一次；账本经 Snapshot/Restore 跨进程重启延续后，认证标记与已选版本不得回退；每次丢弃都必须在同一把锁内落到唯一分类，不能同一份报文同时计入两个计数。

交付物是一份协商裁决记录：同源有效报文被接受后选中的版本与候选数、来源不符那次报文的分类计数、以及快照恢复后第二次有效报文仍然只发生一次切换的计数对照。
