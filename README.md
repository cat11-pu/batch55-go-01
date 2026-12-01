运营配置页的预览区在输入一串花括号表达式后直接渲染出了计算结果，事后确认是用户输入被拼进了模板源码。审计报告里还记着另一件事：同一条输入被规整成子串后，检查就认不出来了；变量绑定的合法渲染也被误拦过。两个现象摆在同一处逻辑面前，说明污点既要跟着值走，也要分清出口。这回要动的是 gsb/batch55-go-vuln-07 的 taint_template_source.go，包名 task，核心类型 TemplateTaint，它承担给每个用户来源打污点标签、沿拼接与格式化与切片传播、最后只在污点进入模板源码时拒绝、作为变量绑定则放行的职责。

对外方法：NewTracker(cfg TaintConfig) *TemplateTaint；Source(id, value string) (Tainted, error)；Constant(v string) Tainted；Concat(parts ...Tainted) Tainted；Sprintf(format string, args ...Tainted) (Tainted, error)；Slice(value Tainted, from, to int) (Tainted, error)；Bind(tplID, name string, v Tainted) error；Compile(tplID string, src Tainted) error；Report() []Flow；Snapshot() (TaintState, error)；Restore(state TaintState) error；Stats() TaintStats。Tainted 由 Value、Label、Count 组成，Label 为空表示常量；Flow 记录模板、污点 id 与累计次数。

传播与出口的规则：
1. Source 的 id 去掉首尾空白后作为标签，空标签返回 ErrInvalidInput；返回值的 Count 为 1。
2. Constant 返回 Label 为空、Count 为 0 的干净值，判断干净与否只看标签，不看内容。
3. Concat 按顺序拼接全部 Value，标签取最左侧的非空标签，同一标签的 Count 相加；全部是常量时结果干净。
4. Sprintf 把每个参数的 Value 按格式串拼装，标签合并规则与 Concat 一致，格式串去掉空白后为空返回 ErrInvalidInput。
5. Slice 的区间必须满足 0 ≤ from ≤ to ≤ 字节长度，越界返回 ErrInvalidInput；子串要保留原标签与计数，不能按值是否还与原文相等来判断。
6. Bind 要求模板标识与变量名都非空，否则返回 ErrInvalidInput；绑定只累计计数，不产生污点流。
7. Compile 遇到带标签的模板源返回 ErrTaintedTemplateSource，并把（模板、标签）这一对的次数累加；同一对只保留一条 Flow，次数相加。
8. 同一污点 id 进入不同模板时各记一条 Flow，两条的编号相同、模板不同。
9. Bind 过的污点在合法渲染里只是数据，Compile 常量模板源必须成功且不产生任何 Flow。
10. Report 先按污点 id 增序、再按模板名增序输出；TaintConfig 的 MaxFlows 为正时污点表最多保留这么多条，超出的新流不登记但仍拒绝编译。
11. Snapshot 输出版本 1 与当前流转记录；Restore 只接受版本 1、字段完整的快照，版本不符返回 ErrStateMismatch；Stats 分别累计来源、绑定、编译与拒绝次数。

并发与重建：Source、Concat、Compile、Bind 之间互斥，一次编译看到的污点表必须来自同一时刻；同一份输入重复编译要得到同样的拒绝结论与同样的累计次数；污点表要能通过快照跨重启延续，恢复后 Report 的顺序与内容不变。

自查标准是 go test ./... 的 15 条用例全部通过，不得修改、跳过或按固定输入写死；并发与快照恢复自行验证；只做本地实现，只依赖标准库。

交付物是一张污点流向图：三个来源各自的传播路径、一次切片后仍被拒绝的样例，以及同一 id 两次拼进同一模板之后的次数记录。
