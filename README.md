合规抽检翻出一份模块加载清单：机器上跑着一个来源不明的模块，签名却显示通过；另一台机器在密钥轮换当天，同一把 keyid 下还有一张正常的新证书，却连同被吊销的旧证书一起被拒了。再往下查，签名包声明的摘要算法和模块自带的头字段对不上，而加载器只看了头字段；更隐蔽的是，校验失败的模块虽然报了错，注册表里却已经多出一条半初始化的记录，而模块准入正是系统安全里最靠近内核的一道门。范围是 gsb/batch55-go-sys-19 的 module_sig_enforce.go，包名 task，核心类型 ModuleSigEnforce，负责把摘要算法绑定到签名包声明、按 keyid 与 serial 精确定位吊销条目，并保证强制模式下任何失败都不留痕迹。

入口是 NewModuleSigEnforce(cfg EnforceConfig) *ModuleSigEnforce，cfg.Mode 只接受 enforce 与 permissive，空值按 enforce 处理。密钥环用 AddCert(keyid string, serial int, algo string) error 与 Revoke(keyid string, serial int) error 维护，吊销表用 Revocations() []KeyRef 读出；加载用 Load(mod Module) error 与 Unload(name string) error，查看用 Registered() []string、RefCount(name string) int、Signer(name string) (KeyRef, bool)、Taint() []string、Mode() string、Stats() EnforceStats、Snapshot() EnforceSnapshot 与 Restore(EnforceSnapshot) error，另有 ComputeDigest(algo, content string) string 供核对。

需要落地的行为：
1. AddCert 的 keyid 不能为空、serial 必须为正、算法只接受 SHA256、SHA1、MD5，不符返回 ErrInvalidInput；同一 keyid 与 serial 重复登记返回 ErrDuplicateCert。
2. Revoke 对不在密钥环里的证书返回 ErrUnknownKey；重复吊销同一对是幂等的，吊销表里只保留一条。
3. ComputeDigest 按 SHA256、SHA1、MD5 返回小写十六进制摘要，不支持的算法返回空串。
4. Load 的模块名为空返回 ErrInvalidInput；同名模块已加载返回 ErrDuplicateModule。
5. 摘要算法取签名包声明的 SigAlgo，模块自带的 HeaderAlgo 只做一致性提示，不能用来选择算法；签名包里的算法不支持返回 ErrUnsupportedAlgo，摘要不符返回 ErrDigestMismatch。
6. 签名包里的 keyid 与 serial 必须在密钥环里存在，否则返回 ErrUnknownKey。
7. 吊销按 keyid 与 serial 精确匹配：只有这一对命中才返回 ErrRevoked，同一 keyid 下其他 serial 必须放行。
8. 强制模式下没有签名的模块返回 ErrNoSignature，不注册；宽松模式下允许加载，但要把 OUT_OF_TREE 记进污点位。
9. 强制模式下摘要不符、算法不支持、密钥未知或命中吊销，都必须全无残留：注册表里没有该名字、RefCount 为零、污点位不变。
10. 放行时 Signer 返回的 KeyRef 要带上 keyid、serial 与签名包声明的算法，便于和吊销表、审计记录对齐。
11. Unload 对未加载模块返回 ErrUnknownModule；卸载后 Registered 与 RefCount 同步归零；SetMode 只接受 enforce 与 permissive，其余返回 ErrInvalidInput。
12. Stats 汇总已加载数、被拒数、是否带污点与引用计数；Snapshot 输出版本号、模式、证书、吊销表、模块、污点与拒绝数，Restore 只接受版本 1。

硬约束：加载、吊销与密钥环读取共用一把锁，并发下不能出现吊销已经写入、加载却仍按旧状态放行；校验全部通过之前不许写注册表，任何中间失败都要当作没有发生过；污点位只增不减，快照恢复后 Signer、Registered 与 Taint 必须与导出时一致。

自查以 go test ./... 十五条全部通过为准，不得改测试、跳过或按固定输入写死；并发与快照恢复自行验证；只做本地实现，只用标准库。

交付物是一份签名裁决的取证摘录：头字段写 SHA1、签名包写 SHA256 的那个模块被放行后 Signer 返回的算法、改一字节后的错误码、吊销 (k7,2) 后 (k7,5) 与 (k7,2) 两次加载的分别结果，以及一次失败加载之后 Registered、RefCount 与 Taint 的三项读数。
