关卡加载到第四张地图时，碰撞查询偶尔漏掉贴墙的箱子；同一批箱子换个导入顺序重导，树高和节点数又跟着变，组长怀疑树的形状跟加载顺序有关。范围是 gsb/batch55-go-gfx-05 的 sah_bvh_builder.go，包名 task，核心类型 BvhTree，负责包围盒构建、表面积启发式分裂、查询与快照。

Build(boxes []Aabb) error 重建整棵树，Query(box Aabb) ([]int, error) 与 Traverse(box Aabb) (TraverseStats, error) 负责命中与遍历计数；NodeCount() int、Depth() int、RootBox() (Aabb, bool) 与 SplitAxis(node int) int 用来核对树形，LeafCapacity() int 与 MaxDepth() int 读取生效配置。

需要落地的行为：
1. NewBvhTree(cfg BvhConfig) 里 LeafCapacity 小于等于 0 取 4，MaxDepth 小于等于 0 取 16；LeafCapacity 与 MaxDepth 返回生效值。
2. Build 先逐个校验包围盒三轴 Min 不大于 Max 且不是 NaN 或无穷，否则返回 ErrInvalidBox 且不改动已有的树；每次成功构建累加 Builds。
3. 每层对 X、Y、Z 三个轴分别按质心排序，枚举相邻切分点，用左右子树表面积加权代价，即左表面积乘左图元数加右表面积乘右图元数，取最小者；代价完全并列时按 X 到 Y 到 Z 的轴序、再按切分位置从小到大取第一个。
4. 图元数不超过 LeafCapacity 的节点必须是叶；深度从 1 开始计数，达到 MaxDepth 的那一层也必须是叶，即使代价函数仍显示可以继续分裂。
5. 排序的并列规则依次是质心、六元包围盒字典序、原始下标，保证同一批几何重复构建得到相同的节点数、树高与根分裂轴。
6. 节点 0 是根；内部节点保存左右子节点下标与分裂轴，叶节点保存图元顺序数组的起始位置与数量；SplitAxis 对叶节点或越界下标返回 -1。
7. NodeCount 返回节点数，Depth 返回树高，RootBox 返回根包围盒，空树时第二个返回值为 false。
8. Query 返回与查询盒闭区间相交的图元下标，升序且不重复；查询盒非法返回 ErrInvalidBox，未构建返回 ErrNotBuilt，空结果返回非 nil 的空切片。
9. Traverse 返回 VisitedNodes、TestedPrimitives、Hits，只统计与查询盒相交的节点与被测试过的叶内图元。
10. 空图元集合构建出空树：NodeCount 为 0、Depth 为 0、RootBox 不存在、Query 返回空、Traverse 三项计数全为 0，不产生根节点。
11. Snapshot 输出 Version 为 1、配置、节点数组、图元顺序与包围盒副本；Restore 校验版本、容量与深度为正、顺序长度与图元数一致、下标不重复且不越界、节点区间有效，失败返回 ErrInvalidSnapshot；Stats 返回 Builds、Queries、Nodes。

硬约束：构建与查询共用一把锁，查询不能读到构建中途的节点数组；快照恢复后继续查询的结果必须与恢复前一致；相同图元集合无论导入顺序如何，构建出的节点数与树高必须相同。

go test ./... 全部通过才算完成，用例不能改、不能跳过，也不能围绕固定输入写死返回值。交付物是一份构建核对表：节点总数、树高、根包围盒、根节点分裂轴，以及八个图元重复构建两次的逐项比对。
