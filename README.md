关卡边缘的护栏在相机静止时仍有细碎亮点，放大看是像素边缘一圈颜色偏亮，草地与天空交界处还会出现黑边。渲染组把抗锯齿从四采样切到八采样后，亮点没有消失，反而在角色轮廓外侧多了一圈发白的描边，阴影像素也整体偏灰。范围是 gsb/batch55-go-gfx-20 的 msaa_resolve_mixer.go，包名 task，核心类型 ResolveMix，负责按样本掩码与样本位置把每像素多个样本解析成单采样颜色。

公开接口：NewResolveMix(cfg ResolveConfig) *ResolveMix；SampleCount() int；SetSampleCount(n int) error；SRGB() bool；SetSRGB(on bool)；SetExtent(w, h int) error；SetBackground(c Color) error；Background() Color；WriteSample(x, y, i int, c Color) error；MaskOf(x, y int) (uint8, error)；SampleAt(x, y, i int) (Color, bool)；ResolvePixel(x, y int) (Color, error)；ResolveRect(x0, y0, x1, y1 int) ([]Color, error)；Clear()；Stats() ResolveStats。

需要落地的行为：
1. 构造时 SampleCount 为 0 或不在 1、2、4、8 之内取 4；SRGB 与 Background 按配置保存；宽高同时大于 0 才作为初始范围生效。
2. SetSampleCount 只接受 1、2、4、8，其它值返回 ErrInvalidSampleCount；切换成功后清空样本与掩码，保留像素范围与背景色。
3. SetExtent 要求宽高都大于 0 且不超过 8192，否则返回 ErrInvalidExtent；设置成功后清空样本缓冲，Stats 里的 Pixels 等于宽乘高。
4. SetBackground 要求三个分量都是有限值且在 0 到 1 之间，否则返回 ErrInvalidColor；Background 返回当前背景色。
5. WriteSample 先查坐标再查样本下标最后查颜色，越界返回 ErrOutOfBounds，下标大于等于当前样本数返回 ErrInvalidSample，颜色非法返回 ErrInvalidColor；成功写入置位对应掩码位。
6. 重复写同一个样本下标只覆盖颜色，掩码位保持为已置位，Samples 按成功写入的次数累加，不按不同下标去重。
7. MaskOf 返回该像素的样本掩码，没写过的像素返回 0；坐标越界返回 ErrOutOfBounds。
8. SampleAt 返回指定样本的颜色与是否已写入，未写入或下标越界时第二返回值为 false。
9. ResolvePixel 在掩码为 0 时返回背景色且 err 为 nil，BackgroundHits 加一；这条路径不能对覆盖数做除法，也不能返回黑色或 NaN。
10. 有覆盖时只对已置位样本求和并除以覆盖数，不能除以配置的样本总数；覆盖数为 1、2、3 时结果都要按实际覆盖数归一，重复解析同一像素不改变掩码与样本颜色。
11. 目标为 sRGB 时先把每个覆盖样本的分量解码到线性空间再求平均，输出时重新编码；目标为线性时直接在存储空间求平均，两种目标都不做逐样本舍入。
12. ResolveRect 按行优先解析左闭右开矩形，起点为负、终点越界或空矩形返回 ErrInvalidRect；Clear 清空样本、掩码与统计，保留像素范围、样本数与背景色。

硬约束：样本缓冲与掩码是同一份共享状态，WriteSample、SetExtent、SetSampleCount、Clear 与解析之间必须互斥，一次解析读到的掩码不能中途被改写；解析是只读操作，同一像素连续解析多次结果完全一致，掩码不被清空；覆盖率归一与 sRGB 运算空间是固定的口径，不能按像素位置或样本下标改变。自查以 go test ./... 全量通过为准，不得修改或跳过用例，也不得按固定坐标返回硬编码颜色。

交付物是解析核对表：四写满覆盖像素的输出颜色、掩码位图，以及重复解析两次的结果差值。
