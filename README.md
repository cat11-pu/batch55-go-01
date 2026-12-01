母版交付前的最后一轮 QC 里，同一段素材被两台播放器读出了两种亮度，而元数据文件逐字节相同，分歧只出在时间轴上的覆盖关系。复看时间线才发现，两条声明在同一个镜头内叠了一段，按不同读取顺序会得到不同结果；另有一条声明跨过了场景切换，把下一个镜头的峰值一起带偏。范围是 gsb/batch55-go-av-12 的 tone_meta_ledger.go，包名 task，核心类型 ToneMetaLedger，负责保存静态母版元数据、场景边界与动态声明，并对任意帧给出唯一生效值。

时间轴先由 Configure(master ToneMaster, totalFrames int) error 建立，母版包含峰值与平均亮度两项；场景边界用 RegisterScene(start int) error 逐个登记，Scenes() []int 与 SceneAt(frame int) (start, end int, err error) 用于核对；每条声明交给 Declare(decl ToneDecl) (int, error)，返回从 1 开始的编号，Declarations() []ToneDecl 按登记顺序列出。逐帧查询走 Effective(frame int) (ToneFrame, error)，整条时间轴的汇总走 IntervalTable() ([]ToneInterval, error)。

需要落地的行为：
1. 母版峰值与平均亮度必须为正、平均亮度不得超过峰值、时间轴长度必须为正，否则 Configure 返回 ErrInvalidMaster；未配置时 Declare、Effective、RegisterScene、IntervalTable 一律返回 ErrNotConfigured。
2. Master 返回母版并带是否已配置的标记，TotalFrames 返回总帧数；配置成功后场景列表固定以 0 开头。
3. RegisterScene 只接受大于 0 且小于总帧数、并且严格大于上一个边界的起始帧，否则返回 ErrInvalidScene；场景数量上限 64，超出返回 ErrSceneLimit。
4. 声明的起始帧必须落在 [0, 总帧数)，峰值与平均亮度必须为正，否则返回 ErrInvalidDecl；每次拒绝都计入 Stats 的 Rejected。
5. 没有任何声明覆盖的帧返回静态母版，来源字段为 master；Frame 字段回填查询帧号。
6. 声明的有效范围止于起点所在场景的最后一帧，不延续到下一个场景；下一个场景没有新声明时即使该声明没有写结束帧，也必须回到静态母版。
7. 同一帧有多条声明时取起点最晚的一条；起点相同取后登记者。它在本场景内一直有效到场景结束，不能按登记顺序或先到先得取首条。
8. 生效峰值取声明峰值与母版峰值的较小者；生效平均亮度再取声明平均值与生效峰值的较小者；钳制只改数值，来源仍记原声明，不得改记为 master。
9. 帧号为负或不小于总帧数时返回 ErrFrameOutOfRange；只有通过边界检查的查询才计入 Stats 的 Queries。
10. IntervalTable 输出半开区间表，必须无缝覆盖 [0, 总帧数)：首段从 0 开始、末段止于总帧数、相邻段首尾相接；相邻帧生效值与来源都相同的区间合并为一段。
11. Reset 清空全部声明并把声明编号重置为 1，但保留母版与场景；快照带版本号 1、母版、总帧数、场景、声明与计数。
12. Restore 只接受版本号 1 且母版、时间轴、场景列表自洽的快照，否则返回 ErrSnapshotMismatch；恢复后的查询结果必须与恢复前逐帧一致。

硬约束：登记、查询、快照之间互斥，SceneAt、Scenes、Declarations 返回副本；声明编号在单次时间轴内单调递增；场景数量是硬上限。

交付物是逐帧生效对照与区间拼接结果：两个场景交界前后的生效峰值与平均亮度、重叠声明的接管帧号，以及钳制生效时来源字段仍指向哪条声明。
