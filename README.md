有声书棚的审听室最近退回了一版成品：整章由二十多个小片段拼成，每个接缝处都有一声轻脆的咔哒，安静段落尤其明显。制作把单段由三秒拉长到八秒后，咔哒变少却没有消失，说明问题不在素材本身，而在接缝的排布。范围是 gsb/batch55-go-av-06 的 clip_splice_buffer.go，包名 task，拼接器类型 ClipSpliceBuffer。

它的入口按数据流顺序分成三层：NewClipSpliceBuffer(cfg SpliceConfig) 接收 Capacity、PreRoll 与 Curve；Append(samples []float64) 把片段压入队列，Pull(n int) 取走样本，Available、PendingClips、ConsumedClips 报告队列状态；SetPreRoll、SetCurve 调整后续接缝，Snapshot、Restore、Stats、Reset 负责搬迁与复位。Curve 只接受 CurveEqualPower 与 CurveSqrtRamp 两种取值。

需要落地的行为：
1. 配置校验：Capacity 不大于零、PreRoll 小于零或大于 Capacity、Curve 取值未知，一律返回 ErrInvalidConfig；追加空片段返回 ErrInvalidClip；Pull 的长度不大于零返回 ErrInvalidRequest。
2. 接缝必须在预卷深度处开始交叠，而不是等前块播完：两块各 480 个样本、PreRoll 为 240 时，可输出总数是 720 而不是 960，头 240 个样本与前块的前 240 个完全一致。
3. 交叠区里前块的最后 240 个样本与后块的头 240 个样本逐点混合；前块耗尽后，后块从第 240 个样本继续输出，整段尾部必须逐点等于后块的第 240 至 479 个样本。
4. 交叠区的两路增益必须满足平方和恒为一：等功率曲线用余弦与正弦，开方斜坡曲线用 1 减比例的平方根与比例的平方根，两种曲线都不允许退化成线性斜坡。
5. 前块真正可用的样本少于预卷深度时，交叠长度必须收缩为实际可用长度，前块只剩 100 个样本、PreRoll 为 240 时，100 加 480 的流只能输出 480 个样本，不得读取尚未就绪的样本，也不得补零凑满预卷。
6. 切换曲线只影响之后的接缝，已经排好的交叠沿用排定时的曲线；未知曲线返回 ErrInvalidCurve，且不改变当前曲线。
7. 修改 PreRoll 只影响之后追加产生的接缝；取值小于零或大于 Capacity 返回 ErrInvalidRequest，并且保持原值。
8. 容量按尚未输出的样本数计算，交叠只算一次；追加后会超限时返回 ErrCapacityExceeded，队列、位置与计数都不变，被拒绝的空片段单独计入拒绝计数。
9. Pull 必须一次返回恰好 n 个样本；可输出不足时返回 ErrUnderrun 且不消费任何样本；每条被消费完的片段让已消费片段数加一，交叠样本总数按实际交叠长度累计。
10. 快照带版本号 1、配置、曲线、队列、当前位置与计数；Restore 只接受版本 1 且 Capacity、PreRoll 一致的快照，否则返回 ErrSnapshotMismatch，恢复后继续 Pull 得到的样本序列必须与不中断时逐点相同。
11. Append、Pull、Snapshot、Restore 之间互斥，取样本期间队列不得被改写；Reset 清空队列、位置与计数并把曲线恢复为配置值，重置后可以继续追加。

硬约束：追加与取值并发时只能看到完整片段，不能出现半段样本；未输出样本数是硬上限，超限必须原样拒绝；队列、位置、曲线与计数要能通过快照跨进程延续，恢复后不得重复或丢失样本。

交付物是一份接缝试听记录：正常 480/480 拼接的头 240 个样本、交叠第 220 个样本的两路增益与平方和、以及前块只剩 100 样本时整段输出的总样本数。
