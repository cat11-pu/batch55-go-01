TLS 终结网关的月报里有一条很难解释的条目：某条长连接在客户端毫无察觉的情况下，被塞进了一段攻击者选定的明文前缀，后端却把它当成同一个会话里的请求。复盘发现攻击者先与后端完成握手，再诱导客户端在同一连接上重协商，两段流量因此共享了同一条会话；这是重协商前缀注入与三握手攻击的入口。范围是 gsb/batch55-go-net-09 的 reneg_prefix_gate.go，包名 task，核心类型 RenegPrefixGate，按 RFC 5746 把上一次握手的 verify_data 绑进当前重协商，拒绝任何长度或内容不符的绑定。

网关的第一段流程从 BeginInitial(hello HelloInfo) error 开始，HelloInfo 里用 HasRenegotiationInfo、HasSCSV 与 RenegotiationInfo 三个字段描述首握手 ClientHello 的重协商相关部分；握手收尾调用 CompleteInitial(clientFin, serverFin FinishedInfo) error，把两端 Finished 的 verify_data 存成本地绑定。之后每次重协商先 BeginReneg(hello HelloInfo) error 校验客户端带来的旧绑定，再 CompleteReneg(clientFin, serverFin FinishedInfo) ([]byte, error) 收尾并取回服务端要回带的内容。RenegCount() int 与 Stats() RenegStats 供值班核对，快照由 Snapshot 与 Restore 承担，Reset 清空网关。配置里的重协商上限、最小间隔毫秒数与时钟函数都在 RenegConfig 中给出。

需要落地的行为：
1. 重协商上限非正或最小间隔为负时，构造返回 ErrInvalidConfig。
2. 首握手 ClientHello 既没有 renegotiation_info 也没有 TLS_EMPTY_RENEGOTIATION_INFO_SCSV 时返回 ErrRenegUnsupported，连接不得继续。
3. 首握手的 renegotiation_info 必须为空；携带非空内容返回 ErrRenegMismatch。
4. 首握手完成时保存客户端与服务端两段 verify_data 的副本，InitialHandshakes 计数加一。
5. 重复登记或重复完成首握手返回 ErrAlreadyInitialized；没有登记就完成返回 ErrNotInitialized。
6. 重协商 ClientHello 必须携带 renegotiation_info，缺失时返回 ErrRenegMissingExtension，不能按旧式重协商放行。
7. 重协商携带的 verify_data 长度与内容必须与本地保存的客户端 Finished 逐字节一致，长度不同或任一字节不同都返回 ErrRenegMismatch。
8. 重协商收尾时服务端回带的绑定由旧客户端与旧服务端两段 verify_data 依次拼接，成功后本地绑定替换为本次的两段新值。
9. 单连接重协商次数达到上限后再发起返回 ErrRenegLimit，同时累加 LimitExceeded 与 Aborted，计数不因成功而清零。
10. 两次重协商间隔低于最小毫秒数时返回 ErrRenegTooFrequent，并累加 TooFrequent 与 Aborted。
11. Snapshot 带版本号与两段绑定、计数、上次重协商时间及进行中标志，Restore 遇到未知版本返回 ErrSnapshotVersion 且保持原状态；Reset 清空绑定与全部计数。

硬约束：首握手、重协商开始与收尾的顺序由状态机守住，乱序调用只能报错，不能写出半成品绑定；快照恢复整体替换两段 verify_data 与计数，失败时旧状态仍可继续；计数器跨重协商累加，任何成功路径都不得把它清零。

交付物是一份重协商绑定的核对表：首握手缺扩展、重协商缺扩展、长度不符三组输入的拒绝码与累计异常数，服务端回带两段绑定的拼接结果，以及三次受保护重协商之后的计数器取值。
