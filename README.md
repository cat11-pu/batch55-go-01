子应用上线第三周，安全组在两张工单里看到互相矛盾的结论：只读父授权下的只读申请被拦，父授权补了写入之后，早已发出的子委托却没申请就多了写入。范围是 gsb/batch55-go-vuln-21 的 scope_delegation_ceiling.go，包名 task，核心类型 ScopeCeiling，维护一棵带作用域上限的委托树：客户端先登记能力上限，根授权从上限里签发，子委托只能从父节点当前作用域下放，每个节点创建时把可用上限抄成快照。作用域写成 service:action，动作只有 read、write、admin 与星号，星号在登记与签发时展开。

客户端登记用 RegisterClient(string, []string) error，根授权用 GrantRoot(clientID, subject string, scopes []string) (string, error)，下放子委托用 Delegate(parentID, childClient, subject string, scopes []string, mayDelegate bool) (string, error)，补授用 StepUp(grantID string, additions, evidence []string) error；当前作用域由 Scopes(string) ([]string, error) 返回，判定用 Check(grantID, required string) error，撤销用 Revoke(string) int，Snapshot() (CeilingState, error)、Restore(CeilingState) error 与 Stats() CeilingStats 负责延续和汇总。

要落地的行为：
1. RegisterClient 的客户端编号去空白后不得为空，否则 ErrInvalidClient；上限列表不能为空，任一项不是合法 service:action 或动作不在 read、write、admin、星号内返回 ErrInvalidScope；重复登记返回 ErrClientExists。
2. 作用域去空白转小写，星号在内部展开成 read、write、admin 三项保存；返回列表按字典序排列，重复项只留一份。
3. 动作单向蕴含：同服务下 write 覆盖 read、admin 覆盖 write 与 read，read 不覆盖 write；星号等价于该服务三个动作全部持有。
4. GrantRoot 要求主体与作用域列表非空，客户端未登记返回 ErrUnknownClient，申请超出客户端上限返回 ErrScopeEscalation；根节点上限快照等于客户端完整上限。
5. Delegate 先确认父节点存在，不存在 ErrUnknownGrant，已撤销 ErrGrantRevoked；父节点不允许下放返回 ErrDelegationDenied；子客户端未登记 ErrUnknownClient，主体为空 ErrInvalidSubject。
6. 子委托申请必须同时被父节点当前作用域与子客户端上限蕴含，否则 ErrScopeEscalation；子节点上限快照取父节点上限与子客户端上限的交集，创建后不再随父节点变化。
7. 祖先后续 StepUp 只改自己，已发出的子委托不会被自动放大；子节点要新增作用域必须自己再走 StepUp，且新增项要落在它创建时的上限快照内，超出返回 ErrCeilingExceeded。
8. StepUp 的 additions 与 evidence 都要规范化展开，additions 为空或含非法作用域返回 ErrInvalidScope；证据必须逐项覆盖每个新增项，任一项没覆盖就整次返回 ErrUpgradeUncovered，不产生部分生效。
9. 已持有的作用域不能当证据：additions 里已由当前作用域蕴含的项直接跳过，其余项仍要由 evidence 覆盖，不能靠当前持有集合补足。
10. Scopes 对已撤销节点返回 ErrGrantRevoked，否则返回按字典序排好的具体动作；Check 先展开 required，再逐项确认被当前作用域蕴含，缺一项 ErrScopeDenied，节点已撤销同样 ErrGrantRevoked。
11. Revoke 撤销节点与全部后代，返回本次真正从有效变为撤销的节点数，重复撤销返回零；Stats 给出客户端数、委托总数、有效数、撤销数与实际生效的补授次数。
12. 委托总数达到 MaxGrants（零值按 1024）后，新根授权与子委托都返回 ErrGrantLimit；Snapshot 输出版本 1 的客户端表、委托记录、序号与计数，Restore 只接受版本 1，其余返回 ErrStateMismatch。

并发与容量：上述入口互斥，一次 Snapshot 取到的作用域与撤销状态要来自同一时刻；补授与撤销并发时，已撤销节点不得再接受新增；容量按委托总数硬性拒绝，恢复后编号序列继续递增。

自查以 go test ./... 的 15 条用例全部通过为准，不得修改或跳过用例、不得按固定输入写死结论；并发与快照恢复自行验证；只做本地实现，只依赖标准库。

交付物是一张按委托编号排列的上限对照表：每行写出主体、父节点、当前作用域、创建时上限，以及每次补授的新增项与证据是否覆盖的结论。
