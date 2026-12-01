发布脚本把一条提交信息原样拼进命令行后，构建机在提交之后多跑了一条命令，产物目录被清空。值班同学把那条提交信息抓出来一看，里面只有一个分号和一条删除命令，却足够让整条流水线偏离原意。事后看，脚本确实只在白名单里放行了少数可执行文件，但可执行名是拿原始字符串查表的，参数也是整串拼接后交给 shell 的，两处都留了口子。代码在 gsb/batch55-go-vuln-06 的 argv_command_screen.go，包名 task，核心类型 ArgvScreen，管的是在进程启动之前用 argv 数组和白名单闭集裁决一条命令能不能跑，并在参数里出现 shell 元字符时整体拒绝、给出出问题的参数下标。

对外方法：NewScreen(p Policy) *ArgvScreen；Check(argv []string) (Verdict, error)；Normalize(exe string) (string, error)；Allowed(exe string) bool；NeedsShell(argv []string) bool；RegisterCommand(name string, spec Spec) error；Limits() (maxArgs, maxLen int)；Snapshot() (ScreenState, error)；Restore(state ScreenState) error；Stats() ScreenStats。Verdict 带 Normalized 与 Index 两个字段；Policy 带 MaxArgs 与 MaxArgLen；Spec 带单条命令自己的 MaxArgs。

裁决规则：
1. Normalize 去掉首尾空白后按最后一个斜杠取 basename，空串、含 NUL、以斜杠结尾、只剩点或双点都返回 ErrInvalidInput。
2. RegisterCommand 拒绝空名、带斜杠、带空白或带元字符的命令名，单条命令的 MaxArgs 为负返回 ErrInvalidInput，同名重复登记返回 ErrDuplicateCommand。
3. Limits 在策略里上限为正时用它，否则回落到默认的 32 个参数与 1024 字节。
4. Check 先把可执行名归一再去白名单闭集里查，查不到返回 ErrCommandNotAllowed，Verdict.Normalized 仍然是归一后的名字，./sh、/bin/sh 与 sh 走同一个键。
5. 可执行名本身带元字符时返回 ErrShellMetachar，Index 为 0。
6. 参数个数超过生效上限返回 ErrArgQuota，Index 指向第一个超出的参数位置；单条命令登记了 MaxArgs 时以它为准。
7. 单个参数长度超过上限返回 ErrArgQuota，Index 指向该参数位置；长度检查先于元字符检查。
8. 参数里出现分号、&、竖线、美元符、反引号、换行或回车时整体拒绝并返回 ErrShellMetachar，Index 指向第一个命中的参数，一概不做转义放行，也不允许把元字符替换成安全字符后继续执行。
9. 白名单是闭集，env、xargs、find 这类间接执行者没有登记就一律拒绝，不因为不在黑名单而放行。
10. NeedsShell 只在元素含空白、引号、反斜杠、元字符或通配符时返回真，纯安全字符的 argv 返回假。
11. Snapshot 输出版本 1 与按命令名排序的记录；Restore 只接受版本 1，版本不符返回 ErrStateMismatch；Stats 分别累计裁决、放行与拒绝次数。

并发与顺序：Check 读注册表时要与 RegisterCommand、Restore 互斥，不能看到半更新的集合；每次裁决的计数必须整次加一，不能重复计入；白名单要能通过快照跨重启延续，恢复后的裁决结果与恢复前一致。

自测以 go test ./... 的 15 条用例全过为准，不得修改、跳过或按固定输入写死；并发登记与快照恢复自行验证；只做本地实现，只依赖标准库。

交付物是一份拒绝样本清单：basename 归一后的查表结论、五条带元字符的参数各自命中的下标，以及 env 与 xargs 两条间接执行请求的拒绝理由。
