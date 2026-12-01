移植到新主机的第一版渲染里，贴近相机的三角面偶尔整块消失，贴着屏幕边缘的三角面又被拉成一条横跨画面的长条；同一份场景资产换回旧机器一切正常。图形组确认问题出在齐次空间裁剪，代码落在 gsb/batch55-go-gfx-08 的 homogeneous_clip_polygon.go，包名 task，核心类型 ClipPolygon，负责把带属性和颜色的三角形裁成凸多边形环并插值属性。

顶点结构是 Vertex：四维齐次坐标 Pos，二维贴图坐标 UV，四通道颜色 Color。构造用 NewClipPolygon(cfg ClipConfig) *ClipPolygon，深度范围由 SetDepthRange(min, max float64) error 切换；裁剪主路径是 ClipTriangle(a, b, c Vertex) (Ring, error) 与 ClipRing(ring []Vertex) (Ring, error)，属性查询是 AttributeAt(ring []Vertex, edge int, t float64) (Vertex, error)，几何判读是 WindingOf(ring []Vertex) (int, error)、VertexCount(ring []Vertex) int、MaxRingVertices(input int) int，收尾用 Reset() 与 Stats() ClipStats。

需要落地的行为：
1. 构造保存深度范围，未显式给出时按负一到一处理；SetDepthRange 只接受负一到一和零到一这两组，其余返回 ErrInvalidDepthRange。
2. 裁剪平面按近、远、左、右、下、上固定顺序处理；近平面判据是 z 不小于最小深度乘 w，远平面是 z 不大于最大深度乘 w，左右上下分别是 w 加减 x、w 加减 y 不小于零。
3. 每条被裁掉的边按两端平面函数值求参数，新顶点的位置、UV 与颜色按同一参数线性插值，参数始终落在零到一之间。
4. 深度范围切到零到一之后，近平面判据是 z 不小于零，不再沿用 z 不小于负 w 的旧阈值。
5. 任一端点 w 不大于零表示它落在相机后方，平面函数与插值参数都必须按 w 推导，不能只比较 z 或把 w 当常数。
6. ClipTriangle 输入三个点重合或投影后面积为零时返回 ErrDegenerate；ClipRing 少于三个顶点返回 ErrTooFewVertices。
7. 输出环保持输入绕序，不因裁剪反向；WindingOf 用 x 除以 w、y 除以 w 后的带符号面积判定，逆时针返回一、顺时针返回负一，w 为零返回 ErrDegenerate。
8. 输出顶点数上限是输入顶点数加六，超出上限的部分按平面处理顺序丢弃，丢弃后仍保持原有绕序。
9. AttributeAt 在第 edge 条边上按参数 t 插值，t 不在零到一或边号越界返回 ErrInvalidParameter；VertexCount 返回环的真实长度，空环为零。
10. Reset 清空累计；Stats 返回三角形裁剪次数、环裁剪次数、最大输出顶点数与丢弃顶点数。

硬约束：同一实例的深度范围切换与裁剪互斥，裁剪期间不允许配置被改；同一输入与同一配置连续裁剪两次必须得到逐字段相同的环；统计计数只增不减，Reset 是唯一的清零入口；深度范围切换不回滚已经累计的计数。

自查以 go test ./... 的 15 条用例全部通过为准，不得改动或跳过用例，也不得按固定输入写死。

交付物是一份裁剪账目：近平面一次裁剪后的环长与交点属性值、绕序判定结果，以及两次裁剪的统计计数。
