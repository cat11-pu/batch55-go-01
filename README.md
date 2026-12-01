性能组在手机上抓帧时发现，同一套场景只调换了绘制提交顺序，GPU 时间差了将近一倍；帧分析里 early-Z 命中率忽高忽低，深度预通道时而整段打开时而完全关掉。渲染组把问题归到深度状态没有正确编译成提交分段，模块在 gsb/batch55-go-gfx-07 的 early_z_state_compiler.go，包名 task，核心类型 EarlyZSegment，把一个渲染通道里的绘制整理成有序的段计划。

描述一个绘制用 DrawState：绘制 ID、深度值、是否开深度测试、是否写深度、深度测试函数、是否带 alpha 测试、是否带 discard、是否开混合。编译器的调用顺序是：先 NewEarlyZSegment(cfg SegmentConfig) *EarlyZSegment 建立实例，再用 Submit(draw DrawState) error 逐条提交、Count() int 取条数；随后用 Compile() (CompiledPlan, error) 得到计划，Plan() CompiledPlan、Tail() []string、Explain(id string) (DrawExplanation, error) 查询；最后用 Simulate() (float64, error)、Reset()、Stats() SegmentStats、Snapshot() (SegmentState, error)、Restore(st SegmentState) error 做复核与状态保存。

需要落地的行为：
1. 构造保存容量上限 MaxDraws 与深度缓冲初值 ClearDepth；容量不大于零表示不限制条数，初值为零时按一处理。
2. Submit 校验 ID 非空、深度落在零到一、测试函数属于 less、lequal、greater、geq、never、always；空 ID、越界深度与非有限深度、未知函数都返回 ErrInvalidInput。
3. 重复 ID 返回 ErrDuplicateDraw；提交条数超过容量返回 ErrCapacityExceeded，被拒绝的绘制不进入任何段。
4. 深度测试打开、不带 discard 与 alpha 测试、不开混合的绘制才算早段合格；其余绘制一律进尾部，包括没有深度测试的绘制。
5. 早段合格绘制按测试函数与写开关组成段键，键相同合并为一段；中间夹着尾部绘制也不断开同键的合并。
6. 深度写关闭但测试开启的绘制仍是早段合格，只是不更新深度缓冲；它按写开关单独成段，不能并进写深度的那一段。
7. 段内按深度从小到大排序，深度相同的按提交序号稳定排列；段与段之间按段内最小深度升序，最小深度相同按该段最早的提交序号，不按绘制 ID 或材质键重排。
8. 尾部绘制统一追加在所有早段之后，保持彼此提交次序，绝不插回早段之间；尾部绘制不做深度排序。
9. Simulate 按编译后的顺序在单个像素上执行测试与写入并返回最终深度；never 永不通过，always 恒通过，测试未通过的绘制不写深度。
10. Explain 返回该绘制是否早段、所在段序号、归类原因以及它在段内或尾部的位置；原因取 ok、alpha、blend、no-depth-test 四值之一。
11. Compile 可以重复调用且结果一致，不改变提交内容；新提交让旧计划失效，Plan 需要重新编译；Snapshot 存版本号与提交序列，Restore 只接受版本一，版本不符返回 ErrInvalidState。

硬约束：提交与编译在同一把锁下串行，编译过程中不允许提交改动序列；计划必须是提交序列的纯函数，同一序列反复编译得到逐字段相同的段与顺序；快照恢复后重新编译要得到与快照前相同的段序与尾部次序。

自查以 go test ./... 的 15 条用例全部通过为准，不得改动或跳过用例，也不得按固定输入写死。

交付物是一份段编译核对单：同键合并段的成员与段内深度序、写开关不同形成的两个段、尾部绘制的排列，以及一次编译前后的最终像素深度。
