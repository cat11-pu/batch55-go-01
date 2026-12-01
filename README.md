直播转码集群的运维值班表上，最近一个月连着三起同源投诉：同一档节目在 44.1k 与 48k 两条下游链路上单独试听都正常，把按分钟切开的片段拼回去，接缝处有细碎的咔声，切得越碎越明显。抓回的输入样本核对过，单块内的输出点数与理论值一致，问题只出在块与块之间。范围是 gsb/batch55-go-av-01 的 rate_family_router.go，包名 task，核心类型 RateFamilyRouter，负责给一对源/目标采样率选出有理数转换路径，并按块推进输出样本数与相位余量。

公开接口：NewRateFamilyRouter(cfg RouterConfig) *RateFamilyRouter；Bases() []int；Limits() (maxHops, maxDen int)；Plan(fromRate, toRate int) (RoutePlan, error)；FamilySupported(fromRate, toRate int) bool；Select(fromRate, toRate int) (RoutePlan, error)；Advance(inSamples int) (BlockAdvance, error)；PhaseResidue() int；Totals() (inSamples, outSamples int)；CurrentPath() []RateHop；Reset() error；Snapshot() RouterSnapshot；Restore(snap RouterSnapshot) error；Stats() RouterStats。RouterConfig 带 Bases、MaxHops、MaxDenominator 三个字段；RateHop 的比值是 Num/Den；RoutePlan 额外给出 TotalNum/TotalDen。

需要落地的行为：
1. 构造时把 Bases 里的非正数与重复值剔掉，按升序保存；Bases 与 Limits 返回副本，调用方改返回值不影响实例。
2. Plan 对非正采样率返回 ErrInvalidRate；MaxHops 小于 1 或 MaxDenominator 小于 1 返回 ErrInvalidConfig；两者都计入 Stats 的 Rejected。
3. 单跳比值按最大公约数约分：48000 到 44100 是 147/160，44100 到 48000 是 160/147，TotalNum/TotalDen 与单跳一致。
4. 同族采样率——目标恰为源率的整数倍或整数分之一——必须选单跳整数倍路径，不得因为中间基率能缩小单步跨度就改走两跳。
5. 直连比值的分母超过 MaxDenominator 时允许经 Bases 走多跳，每跳各自约分；整数比值（分子或分母为 1）不受分母上限约束，其余跳的分母必须不超过上限。
6. 多跳候选里先比跳数，再比中间缓冲代价（各跳分子加分母之和），仍相同取基率数值更小的路径；选路结果写入 Stats 的 Plans。
7. Select 复用 Plan 的结果并把实例切到该路径，同时把相位余量与累计量清零，重复调用等于重开一次。
8. 每块推进：累计值等于余量加上本块输入样本数乘 TotalNum，输出样本数取累计值除以 TotalDen 的商，余量取余数；块边界落在跳内相位非零处时余量必须带入下一块参与首个输出样本的折算。
9. 遇到互质且约分后分母超过 MaxDenominator、经 Bases 也拼不出可行路径的源/目标对，Plan 返回 ErrRateFamilyUnsupported 且跳列表为空，不得退化为近似比值。
10. 没有选中路径时 Advance 返回 ErrNoActivePath；输入样本数非正返回 ErrInvalidBlock，且不推进累计量与块计数。
11. Advance 返回本块输入、输出、余量与累计值；Reset 清空路径与累计量；Snapshot 带版本号 1 与配置，Restore 只接受版本 1 且 Bases、MaxHops、MaxDenominator 完全一致的快照，否则返回 ErrSnapshotMismatch。

硬约束：Plan、Select、Advance、Snapshot 之间互斥，一次推进读到的路径与余量必须来自同一时刻；余量与累计量要能通过快照跨重启延续，恢复后继续推进的样本总数必须接上而不是从零开始；跳数上限与分母上限是容量边界，超限一律报错而不是截断。

交付物是一份换轨路径对照表：同族整数倍、经单一基率两跳、多基率择廉三种情形各一条路径及其每跳比值与总比值，再附上余量连续推进两块的累计输出数。
