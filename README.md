播客平台的内容运营把同一期访谈上传到两家车机厂做验收，一家说人声太小，另一家说高潮段破音，后台响度报表却显示两边的节目都在目标附近。工程师把素材按十秒切块逐个对照，才发现安静段和间歇被算进了平均，响度被拉低后整体增益给多了；另一版为了压住爆音逐块削峰，结果积分的能量又被改坏。范围是 gsb/batch55-go-av-13 的 loudness_gate_normalizer.go，包名 task，核心类型 LoudnessGateNormalizer，负责逐块登记响度与真峰值、按两级门限求积分响度、给出目标增益并检查峰值上限。

配置由 LoudnessConfig 的五个字段给出：AbsoluteGateLUFS、RelativeOffsetLU、TargetLUFS、TruePeakLimitDBTP 与 MaxBlocks。登记一块用 AddBlock(lufs, truePeak float64) error，查询块数与副本用 BlockCount()、Blocks()。统计入口有 IntegratedLUFS() (float64, error)、RelativeGate() (float64, error)、TargetGainDB() (float64, error) 与 GainDB() (float64, error)，另用 PeakLimited() bool 标记本次是否因峰值受限。

需要落地的行为：
1. 绝对门限必须在 (-200, 0] 内，相对偏移必须为正且不超过 30，目标响度在 [-60, 0] 内，真峰值上限在 [-20, 0] 内，块上限为正；任何一项不合法时登记返回 ErrInvalidConfig。
2. 块响度或真峰值出现 NaN、无穷时返回 ErrInvalidBlock；块数达到 MaxBlocks 后再登记返回 ErrBlockLimit，两种拒绝都计入 Stats 的 Rejected。
3. 绝对门限只保留响度严格大于门限的块，静音块与低于门限的块先被剔除；全部块都被剔除时统计入口返回 ErrNoGatedBlocks。
4. 相对门限取已通过绝对门限各块能量均值的分贝值再减 RelativeOffsetLU，不能把已被绝对门限剔除的块重新算进均值。
5. 积分响度只对同时通过两级门限的块求能量均值再转分贝；单块输入时积分响度等于该块响度。
6. 目标增益等于 TargetLUFS 减积分响度，可以是正数也可以是负数；没有块或门限筛选后为空时返回错误而不是零值。
7. 真峰值取所有已登记块中的最大值；目标增益叠加后若超过 TruePeakLimitDBTP，最终增益整体下调到恰好顶住上限，PeakLimited 记为真。
8. 峰值受限时不得逐块限幅或改写块数据，积分响度必须仍等于未受限前的计算值，保证整段素材的相对结构不变。
9. SetTarget(target float64) error 与 SetTruePeakLimit(limit float64) error 校验范围后替换配置，后续统计立即按新值计算；越界返回 ErrInvalidConfig。
10. Blocks 返回副本，调用方改写不影响内部数据；Reset 清空块与计数，配置保持不变。
11. 快照带版本号 1、完整配置、块列表与计数；Restore 只接受版本号 1 且配置逐字段一致的快照，否则返回 ErrSnapshotMismatch，恢复后统计结果与恢复前一致。
12. 登记、统计、快照之间互斥；同一批块无论按什么顺序登记，能量均值的计算结果必须一致到浮点误差以内。

硬约束：门限参数与块上限是硬边界，超限只报错不做裁剪；快照跨重启延续；统计过程只读块数据，不做原地修改。

交付物是两级门限的筛选记录：绝对门限筛掉与相对门限补筛各有哪些块、最终积分响度与增益的数值，以及峰值受限后增益下调的幅度。
