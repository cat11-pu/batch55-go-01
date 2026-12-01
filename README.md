阴影边缘在斜射光下出现了整片漏光，近处墙面全亮、远处地面却有锯齿，同一个像素在相邻两帧的软硬程度还会跳动。美术把问题归到阴影贴图精度上，但把分辨率翻倍后漏光只是变细，边缘依旧随视角闪。范围是 gsb/batch55-go-gfx-17 的 pcf_kernel_rotator.go，包名 task，核心类型 PcfKernel，负责阴影比较里的固定采样盘旋转、斜率深度偏置与边界样本判定。

公开接口：NewPcfKernel(cfg PcfConfig) *PcfKernel；SetShadowMap(size int, depths []float64) error；Size() int；SetKernel(kernel []Vec2) error；KernelSize() int；RotateAt(x, y int) float64；DepthBias(nDotL float64) float64；SetBiasLimit(v float64) error；BiasLimit() float64；Sample(x, y, i int) (SampleInfo, error)；Visibility(x, y int, fragDepth, nDotL float64) (float64, error)；Stats() PcfStats；Reset()。

需要落地的行为：
1. 构造时 BiasLimit 为 0 或非法取 0.01，Kernel 为空时用内置十六点泊松盘，传入的采样集要拷贝一份，后续修改外部切片不影响实例。
2. SetKernel 接受 1 到 64 个偏移，每个分量的绝对值不超过 0.5 且不能为 NaN，违反返回 ErrInvalidKernel；成功替换后 KernelSize 立即反映新数量。
3. SetShadowMap 要求边长大于 0、深度切片长度正好是边长的平方、每个深度在 0 到 1 之间且有限，否则返回 ErrInvalidShadowMap；成功后 Size 返回新边长。
4. Sample 把采样盘偏移按像素旋转角绕原点旋转，uv 等于 (x+0.5)/边长 加旋转后的偏移；下标越界返回 ErrInvalidSample，未设置贴图返回 ErrNoShadowMap。
5. 旋转角由像素坐标的稳定哈希导出，落在 0 到 2π 之间；同一像素在同一贴图和同一采样集下重复查询角度不变，不允许按调用次数递增，也不允许帧间随机。
6. 采样 uv 落在 0 到 1 之外时 Inside 为 false，Depth 保留零值且不参与比较；uv 在范围内时按最近纹素取深度并置 Inside 为 true。
7. DepthBias 把入射角钳到 0 与 1 之间，按 0.0005 加 0.002 乘 tan(acos(nDotL)) 求偏置，再受 BiasLimit 钳制；掠射角不能得到超过上限的偏置。
8. SetBiasLimit 只接受大于 0 的有限值，0、负数、NaN 返回 ErrInvalidBiasLimit；BiasLimit 返回当前上限，默认 0.01。
9. Visibility 对采样盘逐点比较：片元深度减去偏置后不大于样本深度计为受光，大于样本深度计为遮挡。
10. 采样点落在贴图外时按受光计，不得钳到边缘再读深度，也不得当作深度 0 参与比较；这类样本计入 OffMap。
11. Visibility 返回受光样本数除以样本总数，结果在 0 到 1 之间；每次调用把 Queries 加一、样本总数累加进 Taps。
12. Reset 只清空 Queries、Taps、OffMap，不改采样盘、贴图与偏置上限；未设置贴图时 Visibility 与 Sample 返回 ErrNoShadowMap，片元深度或入射角为 NaN 时返回 ErrInvalidInput。

硬约束：采样集、贴图与偏置上限是共享配置，替换时必须整体生效，不能出现半新半旧的采样盘；同一像素在同一帧内重复查询必须同结果，遮挡判定只由坐标、深度与配置决定；贴图尺寸不匹配一律拒绝，避免越界读取。自查以 go test ./... 全量通过为准，不得修改或跳过用例，也不得按固定坐标返回硬编码可见度。

交付物是一张采样核对单：默认核的半径与样本数、三个入射角的偏置值，以及中心像素可见度的期望值。
