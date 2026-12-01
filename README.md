远景地表在相机推进时先糊后清，边缘还挂着一圈半像素宽的偏色带；把基础贴图从十乘六换成同比例的另一尺寸，偏色带跟着挪了位置，权重数字却看着没错。采样组把问题定位到 LOD 分解这一步，模块在 gsb/batch55-go-gfx-10 的 lod_level_blender.go，包名 task，核心类型 LodBlend，负责把连续 LOD 分解成层号、权重对与逐层纹素坐标。

坐标用 UV 表示；配置 LodConfig 带基础层宽高、最大层号与偏置。构造是 NewLodBlend(cfg LodConfig) *LodBlend，调整用 SetBias(bias float64) error 与 SetMaxLevel(level int) error；查询用 Resolve(lod float64, uv UV) (LodSample, error)、Weights(lod float64) ([2]float64, error)、LevelSize(level int) (int, int, error)、TexelCoord(level int, uv UV) (UV, error)、Levels() int；收尾用 Reset()、Stats() LodStats、Snapshot() (LodState, error)、Restore(st LodState) error。

需要落地的行为：
1. 构造保存基础宽高、最大层号与偏置；宽高不大于零、最大层号为负、偏置不是有限值时，查询入口返回 ErrInvalidConfig。
2. 连续 LOD 先加偏置得到有效 LOD，再钳制到零到最大层号；偏置只在分解之前加一次，不能先分解再给权重补偏置。
3. 层号取有效 LOD 的向下取整，小数部分成为高层权重；Weights 返回低层权重与高层权重组成的有序对，两者之和恒为一。
4. 有效 LOD 被钳到最大层号或小数部分为零时，权重对收成一与零，只采一层，NextLevel 等于层号，不再取不存在的下一层。
5. 第 k 层的宽高是基础宽高右移 k 位，移位后小于一的按一算；层号超出零到最大层号返回 ErrInvalidLevel。
6. 纹素坐标按每层自己的宽高换算，并以纹素中心为基准：坐标等于 uv 乘该层宽高再减零点五，不能拿基础层尺寸套到所有层。
7. SetBias 拒绝 NaN 与正负无穷，SetMaxLevel 拒绝负数，成功调整后后续查询按新配置生效。
8. Resolve 返回的层号、权重对、本层纹素坐标与下一层纹素坐标必须来自同一次分解；同一 LOD 与同一 uv 重复查询结果逐字段相同。
9. LOD 为 NaN 或正负无穷返回 ErrInvalidInput；uv 任一分量不在零到一之间返回 ErrInvalidUV。
10. 被钳制的查询在结果里标记 Clamped，Stats 分别累计查询次数与被钳制次数，Reset 是唯一清零入口。
11. Snapshot 保存版本号、基础尺寸、最大层号与偏置，Restore 只接受版本一，版本不符返回 ErrInvalidState。

硬约束：Resolve 与 Weights 是只读查询，同一实例上的并发查询不得互相看到中间状态；SetBias 与 SetMaxLevel 与查询互斥，调整完成后的第一次查询必须使用新配置；快照恢复后的查询结果与快照前逐字段一致。

自查以 go test ./... 的 15 条用例全部通过为准，不得改动或跳过用例，也不得按固定输入写死。

交付物是一份 LOD 分解记录：一次带小数的分解给出的层号与权重对、一次钳到末级的层号与下一层取值，以及两层尺寸不同时同一 uv 的两个纹素坐标。
