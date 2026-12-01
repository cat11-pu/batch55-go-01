堡垒机机房的审计代理最近复盘了一段很短的中间人窗口：攻击者把客户端 KEXINIT 里的扩展算法列表整段截掉再转发，双方照样握手成功，服务端随后把攻击者注入的报文当成认证后的数据。这类前缀截断不破坏加密，只靠剥掉协商能力标志让两端降级。范围是 gsb/batch55-go-net-08 的 kex_strict_gate.go，包名 task，核心类型 StrictKexGate，负责记录双方 KEXINIT、判定 strict 模式、处理 NEWKEYS 与猜测包，并把对端确实不支持与扩展被截断后伪造分开记账。

调用方先交 ClientInit(init KexInit) error 与 ServerInit(init KexInit) error，把两侧的扩展列表、算法列表、FirstKexPacketFollows 与 GuessedKex 交给协商器；随后 Negotiate() (NegotiatedKex, error) 返回选中的算法、是否严格以及原因码。握手推进由 OnNewKeys() (uint32, error) 与 AcceptPacket(kind PacketKind) error 承担，前者处理 NEWKEYS 并返回新的发送序号，后者接收 guess、kex、ext-info、other 四类报文。序列号一侧可读 SendSequence() uint32 与 RecvSequence() uint32，需要推进时用 NextSendSequence() uint32；检测到异常重交换走 Reexchange(client KexInit) error。审计留档依赖 Stats() KexStats、Snapshot 与 Restore，Reset 供测试完成后复位。

需要落地的行为：
1. 服务端允许的算法列表为空时构造返回 ErrInvalidConfig。
2. 同一侧重复提交 KEXINIT 返回 ErrDuplicateKexInit，不能静默覆盖第一次内容。
3. 少一侧 KEXINIT 就协商返回 ErrIncompleteKexInit；双方算法没有交集返回 ErrNoCommonKex。
4. 算法选择按客户端给出的顺序，取第一个同时存在于服务端允许列表中的名字。
5. 只有双方 KEXINIT 都声明 strict 扩展才启用严格模式；任意一侧缺少时按不支持回退，结果里给出 peer-unsupported 原因码。
6. 已进入严格模式后，重交换的客户端 KEXINIT 若丢掉 strict 扩展，返回 ErrExtensionTampered 并累加篡改计数，不能当成普通的对端不支持。
7. 严格模式下第一个 NEWKEYS 完成时把收发序列号一起归零；非严格模式只推进状态，不重置序列号。
8. 尚未协商就收到 NEWKEYS 返回 ErrNotNegotiated；没有开始新的密钥交换却再次收到 NEWKEYS 返回 ErrUnexpectedNewKeys。
9. 严格模式下 KEX_EXT_INFO 必须紧跟 NEWKEYS 且只出现一次，位置不对或重复出现返回 ErrExtInfoMisplaced。
10. 客户端声明 FirstKexPacketFollows 后，猜测算法与实际选中的算法不符时把猜测包静默丢弃，不把它计入有效握手报文；没有声明却收到猜测包返回 ErrUnexpectedGuessPacket。
11. AcceptPacket 每接受一个报文就让发送序号加一，NextSendSequence 返回自增前的值，便于核对 NEWKEYS 之后第一包是否为零。
12. Snapshot 带版本号与双方 KEXINIT、协商结果、序列号与扩展状态，Restore 遇到未知版本返回 ErrSnapshotVersion 且保持原状态；Reset 清空全部协商痕迹与计数。

硬约束：协商、NEWKEYS、重交换的先后顺序由状态机守住，乱序调用必须报错而不是写入半成品状态；快照恢复整体替换双方 KEXINIT 与序列号，失败时旧状态仍可继续；所有读写在同一把锁内完成，并发查询不能看到撕裂的序号。

交付物是一份 strict 协商的审计账：单方声明、双方声明与扩展被截断三组输入的判定和原因码，NEWKEYS 前后发送序号的变化，以及一次猜测算法不符时被丢弃的报文记录。
