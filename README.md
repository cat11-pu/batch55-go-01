短视频剪辑群里连续几天在传同一个问题：两个原本各自正常的滤镜一旦串在同一条时间线段上，预览窗立刻变黑，单独回放任一个却毫发无损。研发复现后确认，两个滤镜的像素格式并不一致，此前一直靠调用方自己保证，自由拖拽上线后这个前提失效了；同时用户把预览分辨率从 720p 调到 1080p，整条链被重新创建，播放卡了两秒。范围是 gsb/batch55-go-av-11 的 filter_chain_planner.go，包名 task，核心类型 FilterChainPlanner，负责登记滤镜、把一条链描述编译成执行序列、在格式断点处补转换节点，以及尺寸变化时只重建受影响的子链。

登记与查询：RegisterFilter(spec FilterSpec) error 接受滤镜标识、输入输出格式与初始宽高；UpdateFilter(spec FilterSpec) error 用于修改已登记项；UnregisterFilter(id string) error 删除；Filters() []FilterSpec 返回当前清单。编译入口 Compile(ids []string) (ChainPlan, error) 按给定顺序产出带实例标识的节点序列，ChainLength(ids []string) (int, error) 只算长度不落地，CurrentPlan() (ChainPlan, bool) 取最近一次结果。

需要落地的行为：
1. 滤镜标识为空、输入或输出格式为空、宽高为负时拒绝登记并返回 ErrInvalidSpec；重复标识返回 ErrDuplicateFilter；登记数量超过 MaxFilters 返回 ErrFilterLimit，三种情况都计入 Stats 的 Rejected。
2. 宽高登记为 0 时取配置里的默认尺寸，Dimensions 查询返回实际生效值；Filters 与 Config 返回副本，调用方改写不影响实例内部状态。
3. Compile 遇到空链返回 ErrEmptyChain；遇到未登记标识返回 ErrUnknownFilter；实际节点数超过 MaxChainNodes 返回 ErrChainTooLong，且不覆盖上一次成功结果。
4. 相邻两个滤镜输出与输入格式不一致时，必须在两者之间插入一个转换节点，节点类型为 converter，转换节点的输入取前一个输出、输出取后一个输入，并计入链长。
5. 链描述按顺序执行，输出的节点位置从 0 连续递增，滤镜节点的 FilterID 保留原标识；每次成功编译递增 Revision 并刷新 Stats 的 Compiles。
6. 每次编译从头分配实例标识，同一链重复编译得到的新标识必须严格大于上一轮的最大值；快照恢复后继续分配，不得回到旧值重排。
7. Resize(filterID string, width, height int) (RebuildResult, error) 校验尺寸为正、当前存在已编译链且该滤镜在链内；只重建该滤镜节点及其后续受尺寸影响的转换节点，其余节点沿用原实例标识，链长与节点顺序不变。
8. 尺寸变化后 Revision 递增，RebuildResult 带出被重建的滤镜标识与完整节点列表；未编译时调用 Resize 返回 ErrNoPlan，滤镜不在链内返回 ErrNotInChain，宽高非正返回 ErrInvalidSize。
9. Reset 清空当前链但保留登记表，之后可以重新编译；快照带版本号 1、配置、登记表、当前链与下一个待分配标识。
10. Restore 只接受版本 1 且 MaxFilters、MaxChainNodes、默认宽高三项与当前实例完全一致的快照，否则返回 ErrSnapshotMismatch；恢复后登记表与当前链必须与快照逐项相等。
11. 登记、编译、重建、快照之间互斥，任何一次节点列表读取都来自同一时刻；标识分配器是单调计数，不允许因并发编译出现重号。
12. 节点数上限同时约束滤镜数量与实际插入转换节点后的总节点数，超限只报错不做裁剪。

硬约束：编译与重建在锁内完成，读接口返回副本；快照恢复要延续标识分配；上限是硬边界，超限只报错不做裁剪。

交付物是链编译对照：两种格式连续一致与一处格式断点各自的链长和节点序列，单节点尺寸变更前后的实例标识快照，以及一次快照恢复后继续编译拿到的首个实例标识。
