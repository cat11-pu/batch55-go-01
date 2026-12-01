视频转码服务迁入线程化子树之后，运维遇到三类现象：一条转码进程被整体挂进了只应放线程的节点，线程表里却找不到它；在一个线程化节点下新建普通子节点，操作显示成功，随后整棵子树的线程归属对不上；把线程化子树的根改回普通域时，界面直接报错，却没有指出还有哪些节点挡着。范围是 gsb/batch55-go-sys-23 的 threaded_cgroup_domain.go，包名 task，核心类型 ThreadedDomain，要把 domain、domain threaded 与 threaded 三种类型的格架和进程、线程归属分开判定。

建树用 NewThreadedDomain() *ThreadedDomain，Create(parentID string, typ NodeType) (string, error) 与 CreateThreaded(parentID string) (string, error)；改型用 SetType(nodeID string, typ NodeType) error；归属用 AttachProcess(nodeID string, pid int) error、AttachThread(nodeID string, pid, tid int) error 与 MigrateThread(targetID string, pid, tid int) error；查询用 EffectiveType(nodeID string) (NodeType, bool)、Node(nodeID string) (NodeInfo, bool)、Children(nodeID string) []string 与 Threads(nodeID string) []ThreadRef；校验与汇总用 ValidateSubtree(nodeID string) error 和 Stats() DomainStats；延续用 Snapshot() DomainSnapshot 与 Restore(snap DomainSnapshot) error。

行为按下面十二条落地：
1. 新树只有一个 domain 根节点；根节点改型返回 ErrRootImmutable；父节点不存在返回 ErrUnknownNode；类型值越界返回 ErrInvalidInput。
2. 普通 domain 节点下可以建 domain 与 domain threaded 子节点，直接建 threaded 子节点返回 ErrThreadedParent。
3. domain threaded 节点下三类子节点都能建；threaded 节点下只能建 threaded 子节点，建 domain 返回 ErrDomainUnderThreaded，建 domain threaded 返回 ErrThreadedParent。
4. CreateThreaded 只接受 domain threaded 或 threaded 父节点，其余父节点返回 ErrThreadedParent；新节点在 Node 查询里要带对父节点与类型。
5. AttachProcess 只接受正整数进程号，同一进程再次挂入其它节点时从原节点移走，全局只保留一处归属；threaded 节点返回 ErrThreadGranularity。
6. AttachThread 只对 threaded 节点有效，其它类型返回 ErrNotThreaded；同一条线程重复挂入按幂等处理，Threads 按进程号与线程号稳定排序。
7. MigrateThread 把已有线程记录迁到另一个 threaded 节点，原节点不再保留；记录不存在返回 ErrUnknownThread，迁到当前节点按幂等处理。
8. SetType 改成 domain threaded 时，节点自身与全部后代一起改成 threaded，这是一次原子改型；后代里有直属进程就返回 ErrProcessesAttached，所有节点类型保持原样。
9. SetType 改成 threaded 时，父节点必须是 domain threaded 或 threaded，节点与后代都不能有直属进程，否则整次失败且不留下半改的子树。
10. 节点从 domain threaded 改回 domain 时，只要子树里还有 threaded 后代就返回 ErrThreadedDescendant，节点类型保持不变，不能先改再回滚。
11. ValidateSubtree 要能查出 threaded 挂在错误父节点、threaded 节点带直属进程、threaded 下出现非 threaded 子节点三类问题；Stats 按类型统计节点数并汇总进程与线程总数。
12. 快照版本固定为 1，Restore 拒绝版本不符、根节点缺失或不是 domain、父节点不存在、threaded 挂在 domain 下、threaded 节点带进程的快照，返回 ErrInvalidInput 且不改动当前树。

硬约束：建树、改型、归属迁移与快照读写共用一把锁，整棵子树的改型要么全部生效要么一个节点都不动；节点类型只能沿 domain、domain threaded、threaded 的合法组合变化，threaded 子树不允许出现普通域后代；节点、进程、线程与计数要通过版本 1 的快照跨重启延续。

自查以 go test ./... 全量通过为准。最后交一份子树迁移核对单：每个节点的类型与父节点、整进程挂入被拒的记录、改型前后各节点的类型对照，以及快照恢复前后的进程与线程计数。
