文件完整性度量上线后，安全组在抽样复核时发现两类矛盾：一类文件在密钥轮换刚开始时就被判失效，另一类文件在受保护属性清单扩容后仍然带着旧标记通过校验。负责校验的同学还注意到，密钥尚未加载的机器上，同一个文件被反复判成失效，计数一路涨，实际上根本无法判断。

范围是 gsb/batch55-go-sys-27 的 evm_xattr_guard.go，包名 task，核心类型 EvmXattrGuard，负责维护密钥状态与受保护属性名清单、对文件的受保护属性计算 HMAC、按密钥代际给出四种判定，并在清单变化后要求重新标记。

公开接口：NewEvmXattrGuard() *EvmXattrGuard；LoadKey(key []byte) error；BeginRotation(next []byte) error；EndRotation() error；KeyState() string；SetProtected(names []string) error；Protected() []string；Mark(path string, attrs map[string][]byte) (string, error)；SetAttrs(path string, attrs map[string][]byte) error；Verify(path string) (string, error)；Remove(path string) error；Files() []string；Stats() GuardStats；Snapshot() GuardSnapshot；Restore(snap GuardSnapshot) error。

需要落地的行为：
1. SetProtected 对属性名去空白、去重并排序，空清单或空白名返回 ErrInvalidInput；Protected 返回副本，调用方改动不影响内部清单。
2. LoadKey 空材料返回 ErrInvalidInput；未加载时可以加载；已加载再加载返回 ErrKeyLoaded，轮换进行中返回 ErrRotationActive。
3. KeyState 只返回 unloaded、loaded、rotating 三种取值之一，新实例初始为 unloaded。
4. Mark 路径为空返回 ErrInvalidInput，密钥未加载返回 ErrNoKey；按受保护属性名排序后拼接名字、零字节、值与零字节计算 HMAC-SHA256，保存全部属性与十六进制摘要，重复标记覆盖旧记录。
5. Verify 在密钥未加载时只能返回 unknown 并把 unknown 计数加一，不得判成失效，也不允许借这次调用写入任何新标记。
6. Verify 遇到没有标记的文件返回 unprotected；摘要与当前密钥和清单一致返回 valid；不一致返回 invalid，三类判定分别计数。
7. BeginRotation 需要已加载的密钥，空材料返回 ErrInvalidInput，轮换中再次开始返回 ErrRotationActive；轮换期间 Mark 使用新密钥签名。
8. 轮换期间新旧两代密钥的签名都能验过并计 valid；轮换结束后旧密钥签名立即失效，同一文件返回 invalid。
9. EndRotation 只在轮换中可用，否则返回 ErrNoRotation；结束后丢弃旧密钥，状态回到 loaded。
10. 受保护清单新增条目后，未重新标记的文件必须返回 invalid，不能沿用旧摘要判 valid；重新标记之后恢复 valid。
11. SetAttrs 只替换属性集合、不重算摘要，未知标记返回 ErrUnknownMark；Remove 路径为空返回 ErrInvalidInput，删除后 Verify 返回 unprotected；Files 升序返回，Stats 汇总四类判定、标记数与轮换数。
12. Snapshot 输出版本 1 的状态、清单、当前与旧密钥以及全部标记，Restore 只接受版本 1 与合法状态，否则返回 ErrInvalidInput。

硬约束：Mark、SetAttrs、Verify、BeginRotation、EndRotation 之间互斥，一次校验读到的密钥代际、清单与属性集合必须来自同一时刻；判定计数只统计实际发生的校验，Restore 之后计数从零开始；密钥材料、清单与摘要要能通过快照跨重启延续，自查以 go test ./... 全量通过为准。

把密钥代际与清单变更的判定表整理出来：valid、invalid、unknown、unprotected 四类各自的计数，轮换开始与结束前后同一文件的结论，以及清单扩容与重新标记前后摘要的变化。
