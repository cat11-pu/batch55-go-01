运维把一套按需启动的服务从单服务模式切到每连接一个实例之后，监控里出现两种异常：配额只有二的单元在第三条连接时拒绝得很慢，fd 曲线还多出一个尖峰；另一台仍是单服务模式的机器则从第二条连接起全部被拒，日志里写的是名额已满。范围是 gsb/batch55-go-sys-22 的 socket_activation_admission.go，包名 task，核心类型 SocketAdmission，要把监听路径校验、两种接受模式和连接上限分开处理。

创建走 NewSocketAdmission(cfg UnitConfig, paths map[string]PathMeta) *SocketAdmission，cfg 带监听路径、目录、Accept 开关、最大连接数、socket 与目录权限、属主；paths 是当前已存在的路径元数据。建立监听用 Start() error，接入用 Accept(peer string) (string, error)，实例释放用 CloseInstance(id string) error，单服务模式取排队用 TakeQueued() (string, bool)；观测面有 OpenFDs() int、ActiveInstances() []Instance、Queued() int、Rejected() int、Listener() (string, bool)、Unit() UnitConfig 与 Stats() SocketStats；延续用 Snapshot() SocketSnapshot 与 Restore(snap SocketSnapshot) error。

需要做到的行为：
1. 监听路径为空或最大连接数为负时 Start 返回 ErrInvalidInput；重复 Start 返回 ErrAlreadyStarted，描述符与实例都不变。
2. 目录路径已存在但不是目录返回 ErrPathNotDirectory；监听路径已存在但实际是目录返回 ErrPathIsDirectory；两种失败都不得建立监听。
3. 监听路径或目录已存在且属主与单元配置不一致时返回 ErrPathOwnedByOther，原路径保留，不能被删除或覆盖后重建。
4. 路径属主与权限在建单元时固定，Unit 返回配置副本，调用方改动副本不能影响运行中的单元；要换路径只能重建整个单元。
5. Accept 在监听建立之前调用返回 ErrNotStarted，空 peer 返回 ErrInvalidInput，两者都不产生实例或排队记录。
6. Accept=yes 时每条连接派生一个实例并占用一个名额，实例带自己的描述符标识，OpenFDs 等于监听描述符加活动实例数。
7. 活动实例数达到最大连接数时，新连接立即返回 ErrTooManyConnections 并计入拒绝数，不新增实例也不新增描述符；名额释放后可以继续接入。
8. CloseInstance 只对 Accept=yes 的实例有效，未知标识返回 ErrUnknownInstance，关闭后名额与描述符同步回收，活动实例保持接受顺序。
9. Accept=no 时所有连接交给同一个服务，只累计排队与放行计数，最大连接数不生效，OpenFDs 始终只有监听描述符。
10. 单服务模式的 TakeQueued 按先来先服务取出一条连接，取空返回 false；CloseInstance 在该模式下返回 ErrWrongMode。
11. 快照版本固定为 1，保存单元配置、监听描述符、实例顺序、队列与计数；Restore 拒绝版本不符、配置缺监听路径、计数为负或实例与顺序对不上的快照，返回 ErrInvalidInput 且不改动现有状态。

硬约束：Start、Accept、CloseInstance、TakeQueued 与快照读写共用一把锁，名额判断与实例写入必须原子完成；容量上限只在每连接一个实例的模式下生效，拒绝发生在任何描述符创建之前；实例表、队列与计数要通过版本 1 的快照跨重启延续。

自查以 go test ./... 全量通过为准。最后交一份连接准入账本：每条连接落到的实例、拒绝发生时的名额与描述符数、排队取出的顺序，以及快照恢复前后的实例与计数对照。
