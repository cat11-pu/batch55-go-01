美术在调一张夜景时发现，把曝光从 1 推到 2 之后，屋檐高光反而先亮后暗，同一张图在批量导出和单张预览里还不是一个结果。排查时发现导出脚本先查曲线再乘曝光，单张预览走的却是另一条路径；两条路径对负分量的处理也不一致，海报上的灯带边缘因此出现了反向的暗边。范围是 gsb/batch55-go-gfx-16 的 tonemap_curve_eval.go，包名 task，核心类型 ToneCurve，负责把曝光、三段映射曲线和配置快照串成一条稳定的颜色处理链。

公开接口：NewToneCurve(cfg CurveConfig) *ToneCurve；SetOperator(name string) error；Operator() string；SetExposure(e float64) error；Exposure() float64；SetWhitePoint(w float64) error；WhitePoint() float64；Map(r, g, b float64) (Vec3, error)；MapBatch(in []Vec3) ([]Vec3, error)；IsMonotonic(samples int) bool；Stats() CurveStats；Reset()；Snapshot() CurveSnapshot；Restore(s CurveSnapshot) error。

曲线口径：k=0.25，白点 W 大于 1，D=W-k，S=D*(0.75-k)/(D-(0.75-k))，T=W/2。输入 x 小于等于 k 时输出 x；k 到 W 之间输出 k+(x-k)/(1+(x-k)/S)；超过 W 输出 0.75+0.25*(x-W)/((x-W)+T)。每个通道先乘曝光再代入上面的分段公式，结果误差不超过 1e-9。

需要落地的行为：
1. 构造时 Operator 为空取 filmic，Exposure 为 0 取 1，WhitePoint 为 0 取 4；构造本身不做拒绝，非法值留给对应的 setter。
2. SetOperator 只接受 filmic，其它名字返回 ErrUnknownOperator，当前算子与统计都保持不变。
3. SetExposure 只接受大于 0 的有限值，0、负数、NaN 与无穷都返回 ErrInvalidExposure，失败时不改动原曝光。
4. SetWhitePoint 只接受大于 1 的有限值，小于等于 1 或非有限返回 ErrInvalidWhitePoint。
5. Map 对三个通道独立求值并返回 Vec3；任一分量为 NaN 时返回 ErrNaNInput，Rejected 加一，本次三个通道都不计入 Mapped。
6. Map 对负分量先钳到 0，再参与曝光与曲线计算；钳制发生时 Clamped 按被钳的通道数累加，输出不保留负号，也不产生负零。
7. Map 成功一次 Mapped 加一；MapBatch 按元素个数累加 Mapped，批量中任一元素为 NaN 时整批拒绝并返回 ErrNaNInput，同批其它元素不产生部分结果。
8. MapBatch 为空时返回长度 0 的非 nil 切片与 nil 错误，不改变 Mapped、Clamped 与 Rejected。
9. IsMonotonic(samples) 在 0 到 4 倍白点的闭区间里等距取样，samples 小于 2 时返回 false，否则按相邻输出不递减判断，比较允许 1e-12 的误差。
10. Snapshot 输出 Version 为 1 的配置快照，只含算子、曝光与白点；Restore 只接受 Version 1、合法算子与合法曝光白点，否则返回 ErrInvalidSnapshot，失败时原配置与统计都不清零；Reset 只清空 Mapped、Clamped、Rejected 三项统计，不动算子、曝光与白点。

硬约束：配置写入与映射读取必须并发安全，SetExposure 与 SetWhitePoint 不能在 Map 读取配置的中途生效，MapBatch 处理一批时也不能被新的配置更新打断；Map 与 MapBatch 对同一输入必须给出相同输出，同一配置下重复映射同一输入结果不变，统计按调用次数只增不减；快照恢复后继续映射的结果必须与恢复前一致，恢复出来的 WhitePoint 必须能直接参与下一轮求值。

自查以 go test ./... 全量通过为准，不得修改或跳过用例，也不得按固定输入返回硬编码值。交付物是一份映射核对表：暗部、膝点、白点三个关键输入的输出值，以及同一输入连续两次映射的差值。
