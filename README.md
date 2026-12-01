外包交来的等距屋顶在平板横屏上是完整的，切到手机竖屏后，相邻两块三角面之间多出一条一像素宽的亮缝，换一个镜头又变成暗线。范围是 gsb/batch55-go-gfx-01 的 edge_coverage_rasterizer.go，包名 task，核心类型 SpanCoverage，负责把顶点吸附、边函数判定与裁剪串成一条确定的覆盖输出链路。

构造走 NewSpanCoverage(cfg RasterConfig)，cfg 里的 SubpixelBits 为 0 或超出范围时按 4 处理，Scissor 只有在四个数构成非空矩形时才在构造时启用；逐像素查询用 Coverage(t Triangle) ([]Coverage, error) 和 Count(t Triangle) int，按块查询用 Rasterize(t Triangle, tile Tile) ([]Coverage, error)，块位图用 TileMask(t Triangle, tilesX, tilesY int) []uint64。

需要落地的行为：
1. 三个顶点先各自乘 2 的 bits 次方并取最接近的整数落到子像素网格，边函数只在整数网格上求值；SetSubpixel(bits int) 只接受 1 到 8，其它值返回 ErrInvalidSubpixel 且旧值不变，Subpixel 返回当前位数。
2. 吸附之后三个顶点的叉积面积为 0 的三角形直接丢弃：Coverage 返回空、Count 为 0、Stats 里 Discarded 加一、Triangles 不变；先求边函数再吸附、把吸附后才共线的三角形算出一个像素，是错的。
3. 面积为负时交换后两个顶点，同一个三角形按顺时针或逆时针传入必须得到完全相同的覆盖序列。
4. 像素中心取 (x+0.5, y+0.5) 对应的子像素定点，三个边函数都大于 0 判为覆盖；边函数等于 0 时按顶部左填充规则，只有边的终点 y 大于起点 y，或两点 y 相等且终点 x 小于起点 x 时才收。两个三角形共享一条竖直边时，这条边上的像素只能归其中一个，另一个必须让出。
5. 覆盖结果按 y 升序、同一行按 x 升序，不出现重复像素；同一输入重复调用结果逐项一致。
6. Rasterize 只输出 tile 内的像素，tile 的 X1 不大于 X0 或 Y1 不大于 Y0 时返回 ErrInvalidTile；实际遍历范围是 tile、裁剪框与三角形包围盒三者的交集。
7. SetScissor(x0, y0, x1, y1 int) 只接受 x1 大于 x0 且 y1 大于 y0，否则返回 ErrInvalidScissor 且原裁剪保持不变；ClearScissor 关闭裁剪，Scissor 同时返回矩形和启用标记。
8. 裁剪矩形与 tile 的交集为空，或裁剪后的范围与三角形包围盒的交集为空时，都返回空覆盖、Count 为 0，不能退回整个三角形或整个 tile。
9. TileMask 把像素按 8×8 切块，第 i 位对应行优先的第 i 块，块内至少一个覆盖像素就置位；tilesX 或 tilesY 非正返回 nil。
10. Stats 返回 Triangles、Pixels、Discarded 三项；Rasterize 与 Coverage 计入统计，Count 与 TileMask 只读不计数；Reset 只清空统计。
11. Snapshot 输出 Version 为 1、子像素位数、裁剪框、启用标记与统计副本；Restore 只接受 Version 1 与合法字段，失败返回 ErrInvalidSnapshot 且不改动当前状态。

硬约束：同一实例的配置读写与统计更新必须并发安全，多个 goroutine 同时查询不能互相污染暂存结果；快照恢复后继续查询的结果必须与恢复前一致；覆盖顺序只由顶点与配置决定，不受调用顺序影响。

自查以 go test ./... 全量通过为准，不得修改或跳过用例，也不得按固定输入返回硬编码值。交付物是一张覆盖核对表：示例三角形在三档子像素位数下的像素坐标序列、逐行像素数、三项统计计数，以及把顶点顺序颠倒后的序列比对。
