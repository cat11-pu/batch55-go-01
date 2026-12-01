调色台切到新买的 LUT 之后，暗部大片出现色块，同一素材放到另一台机器上又一切正常。把两张表拆开对比才发现这张新表的节点间距不是等距的，坐标轴上有 0.25、0.6 这种非整刻度，而映射器一直按等距索引换算，暗部全被挤进第一个立方体。范围是 gsb/batch55-go-av-05 的 cube_lut_mapper.go，包名 task，核心类型 CubeLutMapper，负责装载三维查找表、按节点坐标定位立方体、逐帧求值，并支持运行时替换。

公开接口：NewCubeLutMapper(cfg LutConfig) *CubeLutMapper；Load(table LutTable) error；Swap(table LutTable) error；Commit() (int, error)；Evaluate(c RGB) (RGB, error)；EvaluateFrame(pixels []RGB) ([]RGB, error)；Node(r, g, b int) (RGB, error)；Current() LutInfo；Snapshot() LutSnapshot；Restore(snap LutSnapshot) error；Stats() LutStats；Reset() error。LutTable 带 Size、AxisR/AxisG/AxisB 三个节点坐标轴与按 r*Size*Size + g*Size + b 排列的 Nodes；LutConfig 只有 MaxSize 一个上限。

需要落地的行为：
1. 配置校验：MaxSize 小于 2 返回 ErrInvalidConfig；网格的 Size 不在 2 到 MaxSize 之间、三个轴长度不等于 Size、节点数不等于 Size 的立方、坐标起点不是 0 或终点不是 1、相邻坐标不严格递增，一律返回 ErrInvalidGrid。
2. 校验失败的装载与替换不得改动当前生效表，也不得留下暂存表。
3. Load 成功即生效并把表版本加一；Current 返回当前尺寸、版本与是否有暂存表。
4. Node 按下标返回网格节点颜色，任一维越界返回 ErrInvalidIndex，查询本身不改变任何计数；没有生效表时除 Load、Restore 之外的操作都返回 ErrNoTable。
5. Evaluate 在节点上必须精确返回该节点值；单元格内按四面体剖分插值，以三通道小数部分的大小关系在六个四面体里选一，权重由包围该点的四个节点决定。
6. 输入任一分量落在 [0,1] 之外时必须先钳制到边界立方体再插值，钳制后的结果要等于把同一输入裁到边界刻度上再求值的结果，不得返回零值，也不得按越界做线性外推。
7. 节点间距非等距时必须按实际节点坐标二分定位所在的立方体段与段内比例，不能按等距索引取整，暗部和亮部的分段权重都要对。
8. EvaluateFrame 整帧只使用同一张表，逐点结果与 Evaluate 一致；空帧返回空切片而不是报错。
9. Swap 只校验并暂存替换表，生效表保持不变；Commit 把暂存表原子切换成生效表并让版本加一，没有暂存表时返回 ErrNoPendingSwap。
10. Snapshot 带版本号 1 与配置，Restore 只接受版本 1 且 MaxSize 一致的快照，否则返回 ErrSnapshotMismatch；Reset 清空生效表、暂存表与计数；Stats 分别累计装载、暂存、提交、求值、样本与钳制次数。

硬约束：Load、Swap、Commit、EvaluateFrame、Snapshot 之间互斥，一帧求值期间生效表不得被替换，不能出现前半帧旧表后半帧新表；单轴节点数是硬上限，超过 MaxSize 直接拒绝；生效表与暂存表要能通过快照跨重启延续。

交付物是调色台切换前后的对照：三个网格节点的原始值、暗部一段输入的求值结果与所用四面体分支，以及替换表提交前后同一输入的两次输出。
