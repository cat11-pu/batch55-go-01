录音棚把三张不同声卡录的素材导入同一工程后，静音段莫名多出一层极轻的底噪，导出时还能听到周期性咔嗒，素材切得越碎越明显。工程师逐段比对，发现底噪的根子在整型与浮点采样格式互转时的满度系数，咔嗒则来自量化补偿每换一块就从头开始。范围是 gsb/batch55-go-av-14 的 sample_format_transcoder.go，包名 task，核心类型 SampleFormatTranscoder，负责在平面与交错布局、16 位整型与 32 位浮点之间按块转换采样，并维持确定的量化补偿序列。

转换前先调用 Declare(src, dst FormatSpec) error 声明源与目标；两块转换分别是 ConvertInt16(in []int16) ([]float32, error) 与 ConvertToInt16(in []float32) ([]int16, error)。配套方法有 SourceFormat()、TargetFormat() 查询已声明格式，RemainingSamples() int 查询凑不齐一帧的残留样本，DitherState() uint16 读取补偿序列状态，Reset() error 复位，Snapshot() 与 Restore(snap TranscoderSnapshot) error 负责状态延续。配置只有 Dither、MaxChannels、MaxBlockSamples 三项。

需要落地的行为：
1. 源与目标的通道数必须一致、为正且不超过 MaxChannels，否则 Declare 返回 ErrInvalidChannels；通道不符、零通道与超限都要拒绝并计入 Stats 的 Rejected。
2. 只支持 int16 到 float32、float32 到 int16 两个方向；同类型互转、int32 参与的方向、非法布局值一律返回 ErrInvalidFormat。
3. 重复声明完全相同的源与目标必须幂等，只算一次声明；已有声明后再声明不同格式返回 ErrFormatConflict；没有声明时两个转换方法返回 ErrNoFormat，调错方向返回 ErrFormatMismatch。
4. 16 位整型转浮点按 1/32768 的对称满度映射，0 映射为 0，16384 映射为 0.5，32767 映射为略小于 1 的值；负满度 -32768 必须恰好映射为 -1.0，不能按 1/32767 放大到 -1 以下。
5. 浮点转 16 位整型按乘 32768 后取最近整数，超出 [-1,1] 的输入分别钳到 32767 与 -32768；钳制只作用于输出值，不改变补偿序列。
6. 量化补偿由 16 位移位寄存器按固定多项式生成，幅度不超过半个最低有效位；同一绝对样本位置的补偿值只由序列状态决定，与块怎么切无关。
7. 补偿序列必须跨块续接：先转一整段与拆成多块分别转，逐样本输出必须完全相等；块大小变化不能让序列回到起点，重复声明相同格式也不能重置序列。
8. 平面布局按通道连续存放，交错布局按帧交错存放；转换时先按源布局拆帧，再按目标布局装帧，帧序与通道序都不允许颠倒。
9. 输入样本数不是通道数整数倍时，凑不足一帧的尾部样本暂存到下一次调用开头，RemainingSamples 报告暂存数量；单次输入超过 MaxBlockSamples 返回 ErrBlockTooLarge。
10. 空输入不推进计数也不报错；有效转换按帧累计 Stats 的 Blocks 与 Samples，被拒绝的声明与超限输入计入 Rejected。
11. Reset 清空格式声明、暂存样本、补偿序列与计数，配置保持不变；再次使用必须重新声明。
12. 快照带版本号 1、完整配置、源目标格式、补偿序列状态、暂存样本与计数；Restore 只接受版本 1 且 Dither、MaxChannels、MaxBlockSamples 逐字段一致的快照，否则返回 ErrSnapshotMismatch；声明、转换、快照之间互斥，查询与快照里的切片都返回副本。

硬约束：通道数与单块样本数是硬上限，超限只报错不做裁剪；补偿序列要能通过快照跨重启延续；同一声明重复提交保持幂等。

请交一份格式转换对账：平面与交错两种布局下的样本序、整型与浮点边界值的映射结果，以及把同一段样本切成不同块长后逐样本比对的差异计数。
