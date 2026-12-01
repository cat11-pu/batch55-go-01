版本升级之后，同一份 XML 上传请求在两个集群上给出了不同的安全结论：一个集群拒绝，另一个照常解析并回读了外部文件。两个集群装的是同一份升级包，差异只来自各自目录里那份没写全的评审配置。查下来是评审工具只看显式写出来的开关，没表态的一律当作关闭，profile 里继承来的默认值被丢掉；整改建议也只按单项开关给，没有考虑组合放大。评审逻辑在 gsb/batch55-go-vuln-08 的 xxe_config_matrix.go，包名 task，核心类型 ParserConfig，要做三件事：把五个开关的三态取值解析成生效配置，查风险矩阵给出等级与命中原因，再求一份按代价排序的最小整改开关集。

对外方法：NewMatrix(defaults Profile) *ParserConfig；Resolve(cfg Config) (Config, error)；Risk(cfg Config) int；Assess(cfg Config) (RiskReport, error)；Remediate(cfg Config) ([]string, error)；Diff(a, b Config) []string；Explain(cfg Config) []string；Snapshot() (MatrixState, error)；Restore(state MatrixState) error；Stats() MatrixStats。Setting 取值为 Unset、ExplicitOn、ExplicitOff；Config 与 Profile 各自含 doctype、externalEntities、parameterEntities、xinclude、uriResolver 五项。

矩阵与整改的规则：
1. Resolve 逐项解析三态：ExplicitOn 与 ExplicitOff 原样保留，Unset 才继承 profile 的默认值；出现三态以外的取值返回 ErrInvalidInput。
2. 显式关闭必须覆盖 profile 里为真的默认值，不能被当成未设置。
3. 风险矩阵逐条累加：doctype 打开记 1；doctype 与 externalEntities 同时打开再记 2；externalEntities 与 parameterEntities 同时打开再记 2；xinclude 打开记 2；xinclude 与 uriResolver 同时打开再记 2；总和封顶 4。每一条都只看生效配置，与调用顺序、配置书写顺序无关。
4. xinclude 与 uriResolver 同时生效时等级直接到 4，只开 xinclude 只有 2。
5. Risk 对非法配置返回 -1，其余情况返回 0 到 4；Assess 对同一配置给出相同等级，并附带按字典序排列的命中原因与生效配置。
6. Explain 按开关名字典序输出五条「名字=on 或 off（来源）」，来源取 explicit 或 default。
7. Diff 先各自解析，再按开关名字典序列出生效值不同的项。
8. Remediate 只关不打开，先取开关个数最少、再取代价总和最小、代价相同取名字靠前的方案。
9. 单个开关的代价是：doctype、externalEntities、parameterEntities 为 1，uriResolver、xinclude 为 2。
10. 已经零风险时 Remediate 返回空列表；同一配置连续求值必须给出同一份序列，不能受遍历顺序影响。
11. Snapshot 输出版本 1 与 profile 副本；Restore 只接受版本 1，版本不符返回 ErrStateMismatch，恢复后同样的配置要得到同样的等级。
12. Stats 累计评审次数与整改次数，Assess 与 Risk 都计入评审。

不可变与可重复：profile 在评审期间不可变，Resolve、Risk、Assess 之间读到的默认表必须来自同一时刻；Risk 与 Assess 对同一配置的等级必须一致，Explain 与 Diff 不得改写任何状态；最小整改集要可重复，同一输入多次求值得到逐项相同的序列。

验证以 go test ./... 的 15 条用例全过为准，不得修改或跳过用例、不得按固定输入写死等级；并发与快照恢复自行验证；只做本地实现，只依赖标准库。

交付物是一张开关矩阵：五项开关各自的代价、三种组合的等级与命中原因，以及两个开关同时打开时整改清单首项的选择依据。
