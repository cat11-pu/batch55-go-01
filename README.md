灰度环境上新版播放页后，安全评审在浏览器控制台里抓到一条本该被拦下的内联脚本：策略里明明写着 script-src 'none'，页面却照常执行。追下去发现，页面渲染前的判断层把 'none' 当成普通源表达式丢进了列表，没命中就继续往 default-src 回落；同一批策略里，'self' 的判定和带目录的源表达式也都对不上预期。范围是 gsb/batch55-go-vuln-04 的 csp_source_evaluator.go，包名 task，核心类型 PolicyCheck，负责把一段 CSP 策略解析成指令表，按回落链给出每个资源类别的有效源列表，并对一次资源加载给出放行或拒绝的结论。

对外方法：NewPolicy(policy string, self Origin) (*PolicyCheck, error)；Effective(directive string) (string, []string, error)；Allow(kind Kind, resource, nonce string) (bool, error)；Directive(name string) []string；Directives() []string；Missing() []string；Update(policy string) error；Snapshot() (PolicyState, error)；Restore(state PolicyState) error；Stats() PolicyStats。Kind 有 Script、Style、Connect、Image 四种，String 返回 script、style、connect、image；Origin 是 Scheme、Host、Port 三元组。

要落地的行为：
1. NewPolicy 按分号切分指令，指令名统一小写，源列表按空白切分并保留原顺序；策略文本为空或没有任何有效指令返回 ErrInvalidPolicy。
2. 同名指令只认第一条，后面出现的整条丢弃；Directive 返回该指令自身的源列表，未定义返回 nil；Directives 返回已定义指令名并按字典序。
3. Effective 先看指令自身，没有再走 default-src，返回实际命中的指令名与源列表；两条都没有返回 ErrDirectiveMissing。
4. 有效源列表里出现 'none' 时直接拒绝，不再看 default-src。
5. scheme 形式的源（带冒号、不含斜杠）按协议整段匹配，https: 放行任意 https 主机。
6. host 源按主机比较，*.example.com 同时覆盖自身与任意子域，端口缺省按协议默认端口（https 443、http 80）对齐，:* 表示任意端口。
7. 'self' 只等于构造时传入的站点源，协议、主机、端口三项全等，同主机的其他协议、其他端口与任何子域都不算。
8. host 源带路径且以斜杠结尾时按目录边界前缀匹配，例如 https://cdn.example/js/ 放行 /js/app.js 却拒绝 /jsx/app.js；不带斜杠结尾时整段相等，路径比较区分大小写。
9. nonce 只有在有效源列表里出现 'nonce-...' 时逐值比较，其它情况下 nonce 参数一律忽略。
10. Allow 先解析资源地址，缺协议或主机的返回 ErrInvalidResource；裁决结论按（类别、资源、nonce）缓存，容量 256 条，超出后按插入顺序淘汰最早的一条，Stats 分别累计评估、命中、未命中、淘汰与拒绝。
11. Update 解析失败时保持原策略不动；成功时整体替换、版本加一并清空缓存。
12. Snapshot 返回版本 1、策略原文与站点源；Restore 只接受版本 1 且站点源一致的快照，否则返回 ErrStateMismatch；Missing 列出既无自身指令也无 default-src 的类别指令名并按字典序。

并发与一致性：Allow、Update、Snapshot 之间互斥，一次裁决读到的指令表必须来自同一时刻；缓存与计数在并发调用下不能出现半更新，命中、未命中与拒绝的累计之和要等于评估次数；策略与站点源要能通过快照跨重启延续，恢复后同一输入必须给出同一个结论。

自查以 go test ./... 的 15 条用例全部通过为准，不得修改或跳过用例、不得按固定输入写死结论；并发与快照恢复自行验证；只做本地实现，只依赖标准库。

交付物是一张四类资源的裁决矩阵：每类给出放行与拒绝各一条源表达式、回落命中的指令名，以及 300 次不同裁决之后的命中与淘汰计数。
