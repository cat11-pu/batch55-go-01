会议室吊顶上的环形麦阵在正面发言时识别稳定，参会人一转到侧面，转写就开始丢词，工程把阵元间距改小后只是略有缓解。重新测量后发现，补偿一直按整样本对齐，侧面来的声音在小数样本上的偏移被四舍五入抹掉了；另外把长录音切成短块送进来时，块与块之间没有续上延迟线，边界处会出现一拍空白。范围是 gsb/batch55-go-av-15 的 mic_delay_aligner.go，包名 task，核心类型 MicDelayAligner，负责登记阵元坐标、按方位解算延迟、维护块间延迟线并对齐求和。

阵元用 AddMic(pos MicPosition) (int, error) 逐个登记并返回从 0 开始的通道下标，Mics() []MicPosition 查看坐标。指向由 SetSteer(azimuthDeg float64) error 设置，SteerDeg() 查询当前角度；单通道延迟用 DelayFor(channel int) (DelayInfo, error) 分解成整数与小数两部分。按块处理走 AlignBlock(block [][]float64) ([]float64, error)，权重用 SetWeights 与 Weights 维护，HistoryLen() int 查看延迟线尾部长度，Reset()、Snapshot()、Restore(snap AlignerSnapshot) error 负责复位与状态延续。

需要落地的行为：
1. 采样率、声速、通道上限、最大延迟样本数都必须为正，通道上限还要落在 1 到 32 之间；配置不合法时 AddMic、SetSteer、AlignBlock 一律返回 ErrInvalidConfig。
2. 阵元坐标须为有限数、横坐标不得为负；阵元数量达到 MaxChannels 后再登记返回 ErrChannelLimit；最大俯仰下延迟超过 MaxDelaySamples 时返回 ErrDelayOutOfRange。
3. 指向方位必须是有限数且落在正负九十度之间，否则返回 ErrInvalidSteer；没有设置指向时 DelayFor 与 AlignBlock 返回 ErrNotSteered。
4. 通道延迟等于阵元横坐标乘方位正弦、除以声速、再乘采样率；整数部分取向下取整，小数部分等于总延迟减整数部分，DelayFor 报告这三项并且通道越界返回 ErrInvalidChannel。
5. 对齐按下式计算：每个通道取输入序列在 n 减去该通道总延迟处的值；小数延迟必须用相邻两个样本线性插值，不能四舍五入成整数延迟，例如 3.4985 个样本的延迟应拆成前后两个样本的加权和。
6. 每个通道维护一条延迟线，块间保留最长延迟加一所需的尾部样本；块长大于最大延迟时用上一块的尾部续接，块长小于最大延迟时缺失的历史一律按零处理，不得读出未写入的旧样本。
7. AlignBlock 的通道数必须与已登记阵元数一致，各通道块长必须相等且为正，否则返回 ErrChannelMismatch；输入样本出现 NaN 或无穷时返回 ErrInvalidSample 且不推进延迟线。
8. 对齐结果长度与输入块长一致，按当前生效权重求和；未显式设置权重时各通道等权，权重之和不必归一化，但必须为正。
9. SetWeights 要求长度等于阵元数、每个权重都是有限非负数且总和为正，否则返回 ErrInvalidWeights；Weights 与 Mics 返回副本，调用方改写不影响实例。
10. 每次成功对齐累计 Stats 的 Blocks 与 Samples，各类拒绝计入 Rejected；HistoryLen 报告当前延迟线实际保留的样本数。
11. Reset 清空指向、权重、延迟线与计数，但保留已登记阵元；快照带版本号 1、完整配置、阵元、指向、权重、延迟线与计数。
12. Restore 只接受版本号 1 且配置逐字段一致的快照，否则返回 ErrSnapshotMismatch；恢复后继续处理下一块时，延迟线必须接着快照里的尾部样本而不是从空开始；登记、设向、对齐、快照之间互斥，一次对齐读到的方位、权重与延迟线必须来自同一时刻。

硬约束：阵元数量与最大延迟是硬上限，超限只报错不做裁剪；延迟线要能通过快照跨重启延续；同一时刻只允许一个写入者。

交付物是按方位解算的延迟清单：各阵元的整数与小数延迟、对齐后前若干样本的求和值，以及连续两块拼接处与一次性整段处理的逐样本差值。
