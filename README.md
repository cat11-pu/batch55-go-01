容器平台把一部分 cgroup 子树委派给业务侧之后，配额评审出现了两类互相矛盾的记录：一处是子组所有者把 memory.max 写成 max，节点内存随即被撑满；另一处是任务被搬到兄弟组之后，两个组的用量加起来比迁移前少了一大截，账面上凭空多出余量。委派不等于放权，子组所有者能直接写限额，服务必须替受保护的祖先守住上限，并且让迁移前后的用量对得上，否则系统安全的资源隔离边界只是一句口号。范围是 gsb/batch55-go-sys-10 的 delegated_limit_clamp.go，包名 task，核心类型 DelegatedLimitClamp，负责维护组树与受保护标记、裁决限额写入、计算有效上限，并记录任务迁移带来的用量变化。

入口是 NewDelegatedLimitClamp() *DelegatedLimitClamp，根组固定存在且不受限。建树用 AddGroup(path string, protected bool) error 与 SetProtected(path string, protected bool) error；限额用 WriteMemoryMax(path string, value string) error，value 为十进制字节数或 max；结果用 EffectiveMemory(path string) (uint64, bool, error) 与 Violations() int 读出；任务侧用 AddTask(taskID, group string, usage uint64) error、MoveTask(taskID, to string) error、Usage(group string) uint64 与 TaskGroup(taskID string) (string, bool)；另有 Groups() []string、Stats() ClampStats、Snapshot() ClampSnapshot 与 Restore(ClampSnapshot) error。

需要落地的行为：
1. 组的路径必须是以斜杠开头的绝对路径且不以斜杠结尾，父组不存在返回 ErrUnknownGroup，重复创建返回 ErrDuplicateGroup，根组不能重复创建。
2. WriteMemoryMax 的 value 只接受十进制字节数或 max，其余返回 ErrInvalidInput；未知组返回 ErrUnknownGroup。
3. 有效上限取祖先链（含自身）上受保护节点限额的最小值，未设限制的节点按正无穷跳过；只看直接父组或把各层相加都会高于真实上限。
4. 请求值高于受保护祖先的上限时返回 ErrLimitAboveAncestor 并把 Violations 加一，组状态保持原样；低于等于上限时照常写入。
5. 写 max 不是一律拒绝：链上没有受保护祖先时允许并记为正无穷；一旦存在受保护祖先必须返回 ErrLimitAboveAncestor 并记 violation，不能悄悄夹成祖先值再返回成功。
6. EffectiveMemory 返回上限、是否无限与错误三个值，全链都不受限时第二项为 true；未知组返回 ErrUnknownGroup。
7. AddTask 的组不存在返回 ErrUnknownGroup，任务标识为空返回 ErrInvalidInput，重复标识返回 ErrDuplicateTask；入组时把 usage 计入该组。
8. MoveTask 把任务迁到目标组，目标组用量等于自身已有量加上携带量；搬回原组时携带的是迁移后的记账额，既不清零也不回到迁出前的数。
9. 任务迁出后源组扣掉迁出前的记账额，扣到零为止，不出现负数；迁到同一组是幂等的，不改变任何计数。
10. Usage 对未知组返回零；TaskGroup 对未知任务返回 false；Groups 返回全部组路径的字典序切片。
11. Stats 汇总组数、任务数、拒绝次数与全部组用量之和；Snapshot 输出版本号与组、任务、拒绝次数，Restore 只接受版本 1，其余返回 ErrInvalidInput。

硬约束：建树、写入裁决、迁移记账共用一把锁，并发写入时 Violations 与组状态必须一一对应，不能出现计数加了而状态也变了的情况；迁移前后所有组的用量总和保持守恒，任何一次 MoveTask 都不允许让用量凭空减少；快照恢复后 EffectiveMemory、Groups 与 Violations 必须与导出时一致。

自查以 go test ./... 十五条全部通过为准，不得改测试、跳过或按固定输入写死；并发与快照恢复自行验证；只做本地实现，只用标准库。

交付物是一份委派子树的限额与用量对账：/a 受保护 1G 时 /a/b/c 请求 2G 得到的错误码与 Violations、链上没有受保护祖先时写 max 的返回值、任务从 /a/b/c 迁到 /a/b/d 再迁回后两个组的用量，以及恢复快照后 EffectiveMemory 的三个分量。
