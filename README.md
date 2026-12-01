营销页改版后的第一个整点，边缘节点把 A 租户的优惠文案回给了 B 租户，回滚后同样的错配又在两个机房出现一次。事后核对发现缓存键只带了 accept-language，而会员标签实际还依赖 x-tenant 与 user-agent 两个请求头。范围是 gsb/batch55-go-vuln-19 的 cache_key_coverage.go，包名 task，核心类型 CacheCoverage，负责按缓存策略判定样本能否共享缓存、按键字段与响应 Vary 构造缓存键，并把响应实际依赖却没进键的请求字段逐条摊开。RequestMeta 带方法、路径、查询串与请求头，Exchange 再补状态码、响应头以及 DependsOn，后者记录处理该响应时读过的请求字段名。

登记键字段用 SetKeyFields([]string) error，样本经 AddExchange(Exchange) error 进入，单独算键走 KeyFor(RequestMeta) (string, error)，整体判定用 Assess(Exchange) (Assessment, error)，未键控字段由 UnkeyedInputs(Exchange) []string 给出，风险分由 RiskScore(Assessment) int 折算；Snapshot() (CoverageState, error) 与 Restore(CoverageState) error 负责跨进程延续，Reset() 与 Stats() CoverageStats 补齐清理和汇总。

要落地的行为：
1. 键字段名字先去两端空白再转小写，重复项只留一份并按字典序存放；空串或含非法字符的字段返回 ErrInvalidField，传空切片表示清空键字段。
2. AddExchange 先校验方法、路径非空且状态码大于零，缺一项返回 ErrInvalidRequest；样本数达到 MaxSamples（零值按 2048）后返回 ErrSampleLimit，已存样本不淘汰。
3. 可缓存性按固定顺序判定：未开启共享缓存返回 ErrSharedDisabled；方法不在白名单返回 ErrMethodNotAllowed；状态码不在可缓存集合返回 ErrStatusNotCacheable；响应 Cache-Control 含 private、private= 或 no-store 返回 ErrPrivateDirective。
4. 响应 Vary 的字段名去空白转小写后并入键字段参与构键；Vary 为星号时整条样本不可共享缓存，原因码 ErrVaryStar，且 UnkeyedInputs 返回空而不是把全部请求头当未键控项。
5. 响应只要带非空 Set-Cookie 就不可共享缓存并返回 ErrSetCookie，即使键字段里已经包含 cookie 也一样。
6. 方法白名单允许 POST 或 PATCH 时，响应仍必须带非空 Content-Location 才判可缓存，缺了返回 ErrMissingContentLocation，不能只凭方法放行。
7. 缓存键的规范形式是方法大写、空格、路径，查询串非空时追加问号与原文，再追加竖线与按字段名排序的 field=value 列表；请求头名大小写不敏感，同一个请求换一种 map 顺序必须得到同一个键。
8. 未键控差异取 DependsOn 中扣掉键字段、Vary 字段以及恒在键内的方法、路径、查询串之后剩下的名字，去重后按字典序返回；样本不可缓存时该项返回空。
9. 风险分按未键控字段累加：配置里登记为攻击者可控的字段每个计 3，其余每个计 1，总和封顶 10；不可缓存的评估风险固定为 0。
10. Assess 只做判定不追加样本；Stats 的样本数来自 AddExchange，键数为可缓存样本按完整键去重后的个数，另给出可缓存、不可缓存、最大风险与未键控样本数。
11. Snapshot 输出版本 1 的键字段与全部样本，Restore 只接受版本 1，其余返回 ErrStateMismatch，恢复后 KeyFor 与 Stats 必须与快照前一致。
12. Reset 清空样本与计数但保留键字段与策略配置；键字段集合为空时缓存键只剩方法与路径两段。

并发与容量：SetKeyFields、AddExchange、Assess、UnkeyedInputs、Snapshot 之间互斥，一次 Stats 读到的键字段与样本必须来自同一时刻；容量上限按样本条数硬性执行，超限只能拒绝，不能为了腾位置淘汰旧样本；快照与恢复要能把同一批样本与键字段原样带给下一个进程。

自查以 go test ./... 的 15 条用例全部通过为准，不得修改或跳过用例、不得按固定输入写死结论；并发与快照恢复自行验证；只做本地实现，只依赖标准库。

交付物是一张按缓存键分组的差异表：每个键下列出未进键却影响响应的请求字段、风险分与判定原因码，并给出被容量上限拒绝的样本序号。
