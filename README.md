资源隔离改造上线后的第三周，压测组报了一个绕不过去的现象：业务容器组按八成 CPU 配额写入限制值，压测一开还是把宿主机跑到 load 三百，而根分组的 subtree_control 里根本没开 cpu。这套分组树是我们自己维护的，子分组启控制器时只查了全局控制器表，没有校验父分组是否委派过，等于把逐级授权废掉了。这次要把 gsb/batch55-go-sys-14 的 cgroup_delegation.go（包 task，核心类型 DelegationTree）整段重做，把授权、启用、进程归属和回收四件事理顺。树用 NewDelegationTree(controllers) 初始化，传入本机控制器表，根分组 / 恒存在，Groups 按字典序给出全部路径。

需要落地的行为：
1. CreateGroup(path, parent) 只在已有父分组下挂直接子分组：路径以 / 开头、不能有连续斜杠或结尾斜杠，且必须是 parent 的直接子路径，否则返回 ErrInvalidInput；父分组不存在返回 ErrNoSuchGroup，同名分组返回 ErrDuplicateGroup。
2. 父分组一旦已经直接挂载进程，再给它挂子分组返回 ErrBusyParent；这条规则防止同一个分组同时承担中间节点和进程载体的角色。
3. Delegate(path, controllers) 先把控制器逐个对照控制器表，遇到未知控制器整次调用返回 ErrInvalidController 且不改动任何状态；重复委派同一控制器按幂等处理，Delegated 返回按字典序排序的副本。
4. EnableController 对非根分组要求父分组的委派集合包含该控制器，否则返回 ErrNotDelegated；父分组事后补委派也不会让子分组自动启用。
5. 分组自身直接挂载了进程时，EnableController 返回 ErrHasProcesses；判断只看本分组的直接进程，子分组、孙分组里的进程不计入。
6. 根分组没有父级，启用控制器只受控制器表与直接进程两条约束；重复启用同一控制器幂等，Enabled 不出现重复项。
7. DisableController 只清本分组的启用记录，已经在下级分组启用的同名控制器保持原样，不做级联关闭。
8. AddProcess 要求进程标识非空，且同一进程在整棵树里只能出现一次，重复挂载返回 ErrProcessExists；分组已有子分组时返回 ErrInternalProcess。
9. MoveProcess(pid, from, to) 要求来源分组存在且持有该进程，否则返回 ErrNoSuchGroup 或 ErrUnknownProcess；目标同样不能有子分组，往中间分组迁入进程返回 ErrInternalProcess；来源与目标相同时按幂等处理。
10. RemoveProcess 只摘除挂在指定分组下的进程，进程不在该分组时返回 ErrUnknownProcess，不跨分组猜测。
11. Reclaim(path) 清空该分组及其全部后代的委派集合与启用集合，分组本身和进程归属保留，兄弟子树的授权与启用不受影响；根分组不允许回收，返回 ErrRootGroup。
12. Stats 汇总分组数、委派条目数、启用条目数与进程数；Snapshot 导出包含控制器表与每个分组三项集合的版本 1 快照，Restore 只接受版本 1，其余版本返回 ErrInvalidInput。

硬约束：所有读写共用一把锁，委派、启用、进程迁移之间必须能观察到一致状态，任何查询都看不到半更新的树；树结构、授权与进程归属要能通过版本 1 快照跨进程重启延续，恢复后 Delegated、Enabled、Processes 三个查询要互相对得上。

最后交一份委派链路核对表：每条分组路径的父级委派集合、本级启用集合、直接进程清单，以及 Reclaim 之后子树内被清空的控制器列表和仍然保留的分组数。
