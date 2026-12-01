站点部署脚本在上线窗口里对 /srv 做了一次递归绑定，回滚时卸载副挂载点下的 data 目录，结果源端 /srv/data 也跟着消失；值班同学判断卸载事件被反向带回了上游。另一处问题出现在只读镜像上，标记为 unbindable 的 /proc 仍然收到同组挂载事件，进程看到了一份本不该出现的目录。范围是 gsb/batch55-go-sys-04 的 mount_propagation_peer.go，包名 task，核心类型 PropagationPeerTable，负责维护挂载点树、peer group 与 master 关系，以及挂载、卸载事件沿组传播的路径。

建表入口是 NewPropagationPeerTable(cfg PeerTableConfig)，用 AddMount(spec MountSpec) 登记挂载点；PeerTableConfig 只有 MaxPoints，小于等于零时按 64 处理。MountSpec 带 ID、Name、ParentID、Type、MasterID，根挂载的 Name 必须以斜杠开头且不能只有一个斜杠，子挂载的 Name 不能为空也不能带斜杠。

需要落地的行为：
1. AddMount 只接受 private、shared、slave、unbindable 四种 Type，其余返回 ErrInvalidType；ID 为零或 Name 不合法返回 ErrInvalidInput；ID 重复或路径重复返回 ErrMountExists；父挂载不存在返回 ErrNoMount；挂载点数量达到 MaxPoints 返回 ErrMountLimit。
2. shared 挂载登记时分配新的 peer group；slave 必须带已存在且属于某个组的 MasterID，否则返回 ErrMasterInvalid，并沿用 master 的组；private 与 unbindable 的 MasterID 必须为零，组号为零。
3. Attach(req AttachRequest) 在挂载点上记录一次具名挂载事件，MountID 为零、Name 为空或带斜杠返回 ErrInvalidInput，挂载点不存在返回 ErrNoMount，返回收到传播的挂载点 ID 升序列表。
4. unbindable 挂载点不接收也不传播挂载事件，Attach 直接返回 ErrUnbindable；对它做 Bind 或 RecursiveBind 同样拒绝。
5. shared 组内的挂载事件传播给同组其他成员，并沿 slave 关系继续向下游；slave 只接收来自 master 组的事件。
6. slave 挂载点自己发起的挂载事件不向 master 所在组回传，只继续传给下游 slave，master 侧不新增任何记录。
7. 传播不能回到事件源，事件源只保留自己的一份记录；同一 MountID 的重复事件只生效一次，第二次返回 ErrDuplicateEvent 且不产生新条目。
8. Detach(req DetachRequest) 把 MountID 从事件源和所有接收者上移除并返回受影响的挂载点，该 ID 不在挂载点上时返回 ErrNotAttached。
9. Bind(sourceID, newID, parentID, name) 把单个挂载点复制到新父挂载下，副本继承源的类型与 peer group，不复制子树；新 ID 已存在或路径重复返回 ErrMountExists。
10. RecursiveBind 连同整棵子树一起复制，复制出的每个挂载点都按 shared 归入同一个 peer group：源属于某个组就沿用，否则新建一组；子挂载不能留在原来的组里。
11. SetType(id, propType) 修改传播类型，改成 slave 时必须有合法 master，否则返回 ErrMasterInvalid；改成 private 或 unbindable 时退出 peer group。
12. Lookup、PeerGroup、Members(group)、Children(id) 分别返回挂载点信息、所属组、组内成员与挂载点上的 MountID；Events 统计成功的挂载与卸载事件；Snapshot 输出版本 1 的挂载表，Restore 只接受版本 1，其余返回 ErrInvalidInput。

硬约束：登记、事件、复制与查询之间互斥，组表与挂载表必须一起更新，不能出现传播到一半的中间态；整张表要能通过 Snapshot/Restore 跨重启延续，组号与事件计数一并恢复；挂载点上限与路径唯一性都要硬校验；自查以 go test ./... 全量通过为准。

交付物是一份传播路径核对表：一次 shared 组内挂载在源与各 peer 上留下的条目数、一次 unbindable 挂载点被拒的错误码、一次 slave 发起挂载后 master 侧的新增条目数，以及一次递归 bind 后整棵子树落在哪个组。
