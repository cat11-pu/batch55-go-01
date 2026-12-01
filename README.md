季度权限复核开始前，审计组在角色继承图上卡住了一个说不清的组合：一名只挂了开发角色的新同事，却出现在仓库保护分支的可写名单里；继续追查时，两个父角色的授权又被合并错了，同一权限在报表里出现了两次。范围是 gsb/batch55-go-vuln-14 的 rbac_matrix_auditor.go，包名 task，核心类型 RoleMatrix，负责维护角色继承关系、把直接授权与直接拒绝合成为主体的有效权限，并汇总只靠继承拿到的权限组合。Perm 是资源名加动作名，Subject 带显示名与直接角色列表。

登记角色用 AddRole(name string, inherits []string) error，授权与拒绝分别是 Grant(role, resource, action string) error 和 Deny(role, resource, action string) error；主体查询走 Effective(subject Subject) ([]Perm, error)，只看继承来源用 Inherited(subject Subject) []Perm；Conflicts() []Conflict 给复核清单，Snapshot() (MatrixState, error) 与 Restore(state MatrixState) error 负责跨进程延续，Stats() MatrixStats 给规模，Roles() []string 与 HasRole(name string) bool 补齐角色表查询。

要落地的行为：
1. AddRole 先去掉名字两端空白，空名字或任一继承项为空白返回 ErrInvalidRole；同一个角色再次显式登记返回 ErrRoleExists。
2. 继承项可以指向尚未显式登记的角色名，这类名字按空角色占位，等它自己的 AddRole 到来时补齐继承关系，之前挂在占位角色上的授权保留。
3. Grant 与 Deny 只接受已出现的角色名，没出现过的返回 ErrUnknownRole；资源或动作为空返回 ErrInvalidPerm；同一角色重复授予同一权限点只保留一份，Stats 里的计数不增加。
4. Effective 对主体的每个直接角色求继承闭包，把闭包内全部授权并集，再按拒绝规则裁剪，结果按资源名升序、资源相同再按动作名升序返回；主体的任一直接角色不存在时返回 ErrUnknownRole。
5. 拒绝沿继承向下传播：父角色配置的拒绝覆盖子角色乃至孙角色的授权，而子角色的拒绝不会回溯影响父角色；同一个角色内既有授予又有拒绝时拒绝胜出。
6. 继承闭包里出现环时，Effective 返回可被 errors.Is 判为 ErrCycle 的错误，错误里的 CycleError 带上环上角色名并按字典序排列，不能陷入无限递归。
7. Inherited 只保留闭包内祖先角色授予、且没有被闭包内拒绝抵消的权限，同一权限点经两条不同继承路径抵达也只算一条，去重后按同样顺序返回；主体的直接角色没有祖先时返回空切片。
8. Conflicts 汇总调用过 Effective 且名字非空的主体，给出其有效权限里不属于任一直接角色授权的那些权限点，按主体名、资源名、动作名三级升序。
9. Snapshot 输出版本 1 的角色表，角色按名字升序，每个角色的继承列表保持登记顺序、授权与拒绝分别按权限点排序；Restore 只接受版本 1，其余返回 ErrStateMismatch，恢复后 Effective 结果必须与快照前一致。
10. Stats 的角色数包含占位角色，授权数与拒绝数按角色内去重后的条目累加；Roles 返回全部角色名的升序列表，HasRole 对占位角色也返回真。

并发与一致性：AddRole、Grant、Deny、Effective、Snapshot 之间互斥，一次 Effective 读到的角色表和权限集合必须来自同一时刻；并发给同一角色授予不同权限点时，最终 Effective 必须看到全部权限，Stats 的授权数要等于实际条目数；快照与恢复要能在进程重启后延续同一套继承关系。

自查以 go test ./... 的 15 条用例全部通过为准，不得修改或跳过用例、不得按固定输入写死结论；并发与快照恢复自行验证；只做本地实现，只依赖标准库。

交付物是一张按主体分组的越权组合清单：每个主体给出仅靠继承获得的资源与动作，标出这些权限来自哪个父角色，并附上继承链上出现环时环上的角色名。
