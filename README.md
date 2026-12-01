安全策略迁移到新平台后，登录会话的级别标签被判得乱七八糟：s1-s2 的进程访问 s0-s3 的对象本该判不可比，平台却给出被支配的结论，放行了一批不该放行的读取；另一边带类别集合的标签全被当成同一级，只要敏感级别相同就判相等。范围是 gsb/batch55-go-sys-17 的 selinux_mls_range.go（包 task，核心类型 MlsRangeResolver），要把敏感级别顺序、类别位图与区间转换规则重新串起来。构造用 NewMlsRangeResolver(levels, maxCats)，级别表从低到高排列，Levels 按同样顺序返回副本。

需要落地的行为：
1. NewMlsRangeResolver 对空级别表、重复级别、空级别名与非正类别上限返回 ErrInvalidInput，合法配置才能参与后续解析。
2. Parse(label) 接受 sL、sL-sH、sL:c0,c1 与 sL-sH:c0,c1.c3 四类写法：单级别时类别同时作用于低端与高端，区间不带点时类别只作用于高端，带点时分号左边是低端类别、右边是高端类别。
3. Parse 遇到未知级别返回 ErrUnknownLevel，类别编号达到或超过 maxCats 返回 ErrUnknownCategory，缺级别、反序区间、空类别段返回 ErrInvalidRange。
4. 类别集合在解析后按升序去重；UnionCategories、IntersectCategories、DiffCategories 也按同样口径输出升序去重结果。
5. Compare(a, b) 先看低端级别，再看高端级别：只有两端都不低于对方才判 dom，两端都不高于对方才判 domby，两端都相同再比较类别集合，其余情况一律 incomp。
6. 两端级别都相同时，低端类别集合与高端类别集合都要是对方的超集才判 dom；两个集合完全相等判 eq；集合交错、各自有对方没有的类别时判 incomp。
7. 区间只有单侧占优时判 incomp：低端更高但高端更低，或者低端更低但高端更高，都不能算支配，也不能退化成 domby。
8. Covers(outer, inner) 按区间包含判定：outer 的低端不高于 inner 的低端、高端不低于 inner 的高端才返回 true；未知级别与非法标签照常报错。
9. AddRule(sourceType, targetType, class, range) 校验三个键字段非空，区间要能解析；同一个源类型、目标类型与对象类只有最新注册的规则生效，Rule 返回最新版本，RuleHistory 按注册顺序返回全部版本。
10. Resolve(sourceType, targetType, class, processRange, requestRange) 在规则区间同时覆盖进程源区间与请求区间时返回规则区间与 true；只覆盖请求区间、只覆盖进程区间或规则不存在都返回 false，区间解析失败按对应错误返回。
11. Stats 汇总级别数、类别上限、比较次数、解析次数与规则键数；Snapshot 导出级别表与全部规则版本，版本固定为 1，Restore 只接受版本 1，级别表或规则区间非法时返回错误且不改变当前状态。

硬约束：解析器与规则表的所有读写共用一把锁，比较与解析在规则注册前后都必须看到同一份级别表；规则历史与快照要能跨进程重启延续，恢复后 Compare 与 Resolve 的结果与恢复前一致。

最后给一张区间判定表：每一对比较对象的低端、高端、低端类别、高端类别与结论，外加每条转换规则在进程区间与请求区间上的覆盖结果和最终是否命中。
