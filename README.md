第三方应用管理页上线两个月后，权限核对出现了两种互相矛盾的说法：应用方说用户已经同意过读写权限，用户侧却坚持只点过读取；客服按同意记录回复，客户却不认可，双方各自截图对不上。范围是 gsb/batch55-go-auth-08 的 consent_scope_ledger.go，包名 task，核心类型 ConsentLedger，负责记录与核对用户对客户端的 scope 同意。同一位用户在同一客户端只保留一条记录，不同客户端分开存放。

账本用 NewConsentLedger() *ConsentLedger 创建。授权走 Grant(user, client string, scopes []string) (GrantResult, error)，撤回单个 scope 用 RevokeScope(user, client, scope string) error，整体撤回用 RevokeAll(user, client string) error，核对用 Check(user, client string, scopes []string) ([]string, error)。查询侧包括 Granted(user, client string) []string、Record(user, client string) (ConsentRecord, bool)、Clients(user string) []string 与 Count(user string) int，整体规模用 Stats() ConsentStats 汇总。Snapshot() LedgerSnapshot 与 Restore(snap LedgerSnapshot) error 负责跨重启延续。

需要落地的行为：
1. Grant 把 scope 去首尾空白、转小写、去重后并入同一 user 与 client 的记录，返回本次真正新增的项与合并后的全集，两者都按字典序。
2. user 或 client 为空返回 ErrInvalidInput；scope 列表里出现空字符串也返回 ErrInvalidInput，不创建记录。
3. scope 列表整体为空按最小权限拒绝，返回 ErrEmptyScope，不能当成已同意全部，也不能留下空记录。
4. 重复授权已经存在的 scope 不新增，Added 为空切片，记录里的 scope 集合不变；授权调用次数按每次成功提交累计。
5. RevokeScope 只摘掉指定的单个 scope，同一客户端的其余 scope 保持有效，Check 只报被撤下的那一项。
6. 撤回不存在或从未授权过的 scope 返回 ErrNotGranted，记录保持原样。
7. 撤回之后再授权只并入本次请求的 scope，不会把此前被撤下的 scope 一起复原，历史同意集合不能成为并集来源。
8. RevokeAll 清掉整条记录，之后 Check 把所有请求项都当成缺失，Count 归零。
9. Check 返回缺失项并按字典序排列，结果与请求顺序无关；记录不存在时全部算缺失，已全部授权时返回空切片与 nil 错误。
10. Granted 按字典序返回当前有效的 scope，记录里没有该客户端时返回空切片；Clients 按字典序返回该用户名下的客户端，Count 给出该用户的记录条数。
11. Stats 统计用户数、记录数、scope 总数、授权调用次数与撤回次数；Snapshot 按用户与客户端排序输出全部记录，Restore 只接受版本 1，未知版本返回 ErrInvalidInput。

硬约束：同一 user 与 client 的授权和撤回必须串行化，以最后提交的一次为准，旧请求不能把撤回项复活；同一次授权请求要么整笔并入，要么完全不落记录；记录是唯一事实来源，Check 不得依赖历史快照；快照恢复后授权集合与撤回结果保持一致。

自查用 go test ./...，全部用例必须通过，不得改测试、跳过或按固定输入写死；并发授权与撤回、重启恢复需要自行补验；只依赖标准库。

交付物是 scope 变动的账目：一次授权的新增项、逐项撤回后剩余的授权集合，以及撤回之后再次授权的并集结果。
