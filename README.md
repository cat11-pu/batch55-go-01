一次机房断电演练后，加密卷的解锁顺序成了争议焦点：把卷表原样交给启动脚本，有的卷先解、有的后解，靠底层设备互相引用的两个卷谁也没起来；还有一台机器在密钥文件与 keyscript 同时填写的条目上直接卡住，维护人员分不清该用哪一个。启动窗口只有几十秒，任何一条含混的记录都会把整排卷拖住。

范围是 gsb/batch55-go-sys-30 的 crypttab_unlock_plan.go，包名 task，核心类型 CrypttabPlan，负责校验卷表、裁决密钥来源、按底层设备的引用关系排出解锁计划，并在失败时决定哪些后续卷跳过。条目用 Entry 表达，字段是卷名、底层设备、密钥文件、keyscript 与原始选项串。

NewCrypttabPlan() *CrypttabPlan 建空表；Add(entry Entry) error 登记一条，卷名或设备为空返回 ErrInvalidEntry，卷名重复返回 ErrDuplicateVolume；Load(entries []Entry) error 整体替换，任何一条结构不合法就整批不落地；Entries() []Entry 交回按登记顺序排列的记录副本。

需要落地的行为：
1. Validate() error 逐条解析选项：名称统一转小写，luks、discard、nofail、readonly 是不带值的开关，header 必须带非空值，keyfile-size 与 keyfile-offset 必须是整数。
2. 未知选项返回 ErrUnknownOption，同一选项出现两次返回 ErrDuplicateOption，开关带值或数值为空返回 ErrInvalidOption。
3. keyfile-size 必须大于 0，keyfile-offset 不能为负；这两个选项只能和密钥文件一起出现，单独出现返回 ErrInvalidOption。
4. 密钥来源三态由 ResolveKey(name string) (KeySource, error) 给出：只填密钥文件是 keyfile，只填 keyscript 是 keyscript，两者都没填是 prompt；KeySource 记录种类、路径、大小与偏移，卷名不存在返回 ErrUnknownVolume。
5. 密钥文件与 keyscript 同时出现时整条拒绝，返回 ErrKeySourceConflict，不得择一使用，也不得进入计划。
6. 底层设备写成 /dev/mapper/<卷名> 且该卷名在表内时建立一条依赖边；指向表外的名字不建立依赖，普通块设备也不建立依赖。
7. Plan() (UnlockPlan, error) 按依赖做拓扑排序，被依赖的卷排在前面；同一时刻有多个可选卷时按登记顺序取，保证重复构建得到同一顺序。
8. 依赖成环，包括卷引用自身，返回 ErrCycle 且整张表不给计划；已登记的条目保持原样，修正引用后可以重新构建。
9. PlanStep 带卷名、底层设备、直接依赖、密钥来源与规范化后的选项表；Validate 失败时不产生任何步骤。
10. Execute(simulate func(PlanStep) error) (RunResult, error) 按计划顺序调用解锁回调；带 nofail 的卷失败时只把本卷标为 failed，依赖它的卷标为 skipped，无关卷照常继续。
11. 不带 nofail 的卷失败时整次执行中止并返回 ErrUnlockFailed，剩余卷全部标为 skipped；RunResult 给出顺序、逐卷状态与三类计数。
12. Restore(state PlanState) error 只接受版本 1，条目名重复或结构不合法返回 ErrInvalidInput，失败时卷表保持原样；Stats() PlanStats 汇总登记、拒绝、构建、成环、执行、解锁、失败与跳过次数。

硬约束：卷表与构建过程在同一把锁下，Execute 开始前读到的是同一份计划；同一条记录重复登记必须被拒绝，Plan 可以反复调用且顺序稳定；整表校验是原子的，任何一条不合法都不留半张表；快照恢复要能跨重启还原卷名、设备、密钥来源与选项，恢复失败不得覆盖现有卷表；自查以 go test ./... 全量通过为准。

交付一份解锁计划核对表：每个卷的密钥来源裁决结果、依赖边与最终顺序、三条失败传播路径上的逐卷状态，以及两次快照恢复后的卷表与选项串。
