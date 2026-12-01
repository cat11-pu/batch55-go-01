机房割接后，值班组遇到一件说不清的事：管理员在 /etc 下放了一份同名覆盖，重启后跑起来的却是发行版目录里的旧单元；另一台机器上，一个本该停掉的单元在重启后又自己回来了。追查发现，问题不在 unit 内容，而在名字到文件的解析：带连字符的实例名在磁盘上并非原样保存，搜索路径也不是把所有目录放在一起排序，mask 还分模板与单实例两种粒度。解析错一个文件，root 就会把以为停掉的单元跑起来，这条链路属于系统安全的执行面。

范围是 gsb/batch55-go-sys-01 的 unit_name_resolution.go，包名 task，核心类型 UnitNameResolution，负责维护搜索目录、登记单元文件与 mask、把请求名换成磁盘名、按目录优先级定位并给出解析记录与计数。

构造入口是 NewUnitNameResolution(cfg ResolveConfig) *UnitNameResolution，ResolveConfig 的 SearchDirs 为空时按 /etc/systemd/system、/run/systemd/system、/usr/lib/systemd/system 的顺序取默认值，MaxTrace 限制一次解析记录的候选条数。登记侧有 AddUnit(path) error、AddMask(path) error、RemoveFile(path) error；查询侧有 Resolve(request) (ResolvedUnit, error)、IsMasked(request) (bool, error)、Trace(request) ([]Candidate, error)；名字转换用 EncodeName 与 DecodeName，另配 Files() []string 与 Stats() ResolveStats 供事后对账。

需要落地的行为：
1. AddUnit 与 AddMask 只接受位于已配置搜索目录之下的绝对路径，空路径或目录外的路径返回 ErrInvalidInput；重复登记同一路径返回 ErrDuplicateFile；RemoveFile 对没登记过的路径返回 ErrUnknownFile。
2. EncodeName 保留字母数字与冒号、下划线、点号、@，把斜杠改写成短横，其余字节写成小写的 \xXX；磁盘名里真正的短横必须写成 \x2d，而请求名里的短横是字面量，两者不能混用。DecodeName 是它的逆操作，遇到不完整的 \x 序列返回 ErrEscapedName。
3. Resolve 对请求名只解析 \xXX 转义得到规范单元名，转义不合法返回 ErrEscapedName，空名返回 ErrInvalidInput。
4. 模板单元（含 @ 的名字）实例段为空时返回 ErrEmptyInstance，不能把模板本体当普通单元加载。
5. 每个目录里先查精确名再查模板名；同一个请求在 /etc 的模板命中和 /usr/lib 的精确实例命中之间，按目录顺序先到先得，只有同一目录内精确名才压过模板名。
6. Resolve 命中精确文件时 FromTemplate 为 false，命中模板时 FromTemplate 为 true 且 FilePath 指向模板文件；两种情况都要把请求名里的实例段填进 Instance。
7. 命中 mask 时返回 Masked 为 true 且不报错，Stats 记一次 MaskedHits；模板 mask 覆盖它名下的全部实例，单个实例的 mask 只覆盖该实例，先命中目录的 mask 不能被后面目录的真实文件顶替。
8. 所有目录都不命中返回 ErrNotFound，Stats 的 NotFound 加一；Trace 返回遍历过的候选（路径、编码名、是否精确、是否存在、是否 mask），到命中项为止。
9. Files 返回已登记路径的字典序切片；Stats 汇总 Files、Resolves、MaskedHits、NotFound、TemplateHits，重复 Resolve 不改变已登记文件表。
10. IsMasked 与 Resolve 共用同一套目录与模板顺序，未命中时返回错误而不是把 false 当作结论。
11. Trace 遇到未命中时返回已收集的候选并附 ErrNotFound，便于区分是目录里没有文件还是名字不合法。
12. 目录顺序按配置固定遍历，同名精确文件出现在多个目录时只认最靠前的一个；MaxTrace 超出时保留前面的部分。

硬约束：登记、解析、计数三段共用一把锁，同一请求在并发下不能看到半登记的文件表；重复解析是幂等的，MaskedHits 与 TemplateHits 只统计成功命中，错误路径不写计数；Files 的输出顺序稳定，供重启前后逐行对账。

自查以 go test ./... 十五条全部通过为准，不得改测试、跳过或按固定输入写死；并发与目录顺序自行验证；只做本地实现，只用标准库。

交付物是一份名字到文件的定位台账：请求 app@blue-prod.service 时磁盘上被要求的那一个文件名、/etc 模板与 /usr/lib 精确实例谁先被选中、模板 mask 盖住哪些实例，以及每条 Resolve 之后 Resolves、MaskedHits、NotFound 的累计值。
