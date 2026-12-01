解包服务上线新版本后，安全组用一个很朴素的样例打穿了限制：上传路径里连续三层百分号编码，归一化只解一层就放行，文件最终落在允许根之外；另有一条 /etcetera/passwd 被当成 /etc 的子文件放了出去。两起都发生在同一个收敛函数上，前端解码次数与后端判断各算各的。

范围是 gsb/batch55-go-vuln-02 的 path_escape_normalizer.go，包名 task，核心类型 PathVerdict，负责把上传目录、静态资源根与解包入口拿到的原始路径收敛成可比较的绝对路径，再用段序列判断目标是否仍在允许根内。

构造入口是 NewNormalizer(cfg NormConfig) *PathVerdict，配置里 MaxDecodeRounds 默认 3、CacheSize 默认 512；Decode(raw string, maxRounds int) (string, error) 负责反复解百分号编码，Normalize(raw string) (string, error) 负责统一分隔符、拆段并消除点段。

需要落地的行为：
1. Decode 每一轮都对 %xx 做十六进制解码，最多 cfg.MaxDecodeRounds 轮；某一轮输出不再变化就立即返回，显式轮数大于配置时按配置封顶，小于 1 时用配置值。
2. 达到轮数上限后还有可解的 %xx 残留返回 ErrUnstableEncoding；转义不完整或不是两位十六进制返回 ErrInvalidEncoding。
3. Normalize 先解码再把反斜杠统一成斜杠；结果必须以斜杠开头，空串返回 ErrInvalidPath，相对路径返回 ErrNotAbsolute。
4. 拆段后丢弃空段与单个点段；两个点段弹出一段，栈空时留在根；三个点、带空格的两点段都不是点段，按普通段保留。
5. 归一结果没有尾随斜杠，根自身是单个斜杠；重复斜杠与中间的单点段被吸收。
6. Segments(p string) []string 按斜杠切出非空段，供调用方核对；Containment(root, p string) bool 用段序列前缀判断路径是否仍在根内。
7. SetRoots(roots []string) error 把每个根收敛后按字典序去重保存，空串或相对路径返回 ErrInvalidRoot，失败时保留原根表；Roots() []string 返回副本。
8. Decide(root, raw string) (Verdict, error) 要求 root 已登记，未登记返回 ErrUnknownRoot；返回 Escaped、Root、Normalized 与 Segments，目标等于根时 Escaped 为 false。
9. Decide 的缓存键是收敛后的根与原始串，容量取 CacheSize；SetRoots 与 Restore 之后缓存整体失效，并发调用看到的根表是同一份。
10. Snapshot() (PathState, error) 输出版本 1 的根表、轮数与缓存容量；Restore 只接受版本 1，根不是绝对路径返回 ErrInvalidInput 且不改动现有根表与缓存。
11. Stats() PathStats 汇总解码、归一、裁决、逃逸、拒绝与缓存命中未命中次数；被拒绝的调用要计入拒绝数。

硬约束：根表、缓存与计数共用一把锁，一次裁决看到的根表必须来自同一时刻；同一组根与原始串重复裁决要得到同一结论，根表始终按字典序排列；缓存容量到达上限后按写入顺序淘汰，不允许无限增长；根表与配置要能通过快照跨重启延续，恢复失败不得留下半套根；自查以 go test ./... 全量通过为准。

交付一份路径收敛比对手册：三层编码样例逐轮解码的中间串、点段收敛前后的段栈、根边界两侧的段序列前缀对照，以及根表重设前后缓存命中与逃逸计数的变化。
