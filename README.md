集团把邮箱域名从三个扩到九个之后，联合登录的新用户有一半进错了身份提供方，另有几位同名员工被告知账号已存在，IT 只能把他们临时放进本地账号里。范围是 gsb/batch55-go-auth-10 的 realm_discovery_table.go，包名 task，核心类型 RealmTable，负责把登录邮箱路由到企业身份提供方，并在首次联合登录时决定是否建号。

路由表用 NewRealmTable(defaultEntityID string) *RealmTable 创建，默认实体在最末回落时使用。实体登记是 RegisterRealm(entityID, name string) error，查询用 Realm(entityID string) (RealmInfo, bool)；域名登记是 AddDomain(domain, entityID string) error，验证用 VerifyDomain(domain string) error，单条查询是 Domain(domain string) (DomainRoute, bool)。邮箱路由走 Route(email string) (RouteDecision, error)，首次建号走 Provision(email, subject string) (ProvisionResult, error)。本地账号由 AddLocalAccount(name string) error 预置，账号查询用 Lookup(account string) (AccountInfo, bool)，subject 归属用 Owner(subject string) (string, bool) 查，Accounts() []string 列出全部账号名。Stats() RealmStats、Snapshot() RealmSnapshot 与 Restore(snap RealmSnapshot) error 负责汇总与跨重启延续。

需要落地的行为：
1. 域名与邮箱域统一去首尾空白并转小写；邮箱取最后一个 @ 之后的域，缺 @、@ 在首位或末尾、域名不含点号都返回 ErrInvalidEmail。
2. AddDomain 的实体必须已经登记，否则返回 ErrUnknownRealm；同一域名重复登记返回 ErrDomainExists；新登记域名默认未验证。
3. VerifyDomain 把域名置为已验证，重复验证按幂等处理，未登记域名返回 ErrDomainNotFound。
4. Route 只在已验证域名里做后缀匹配，命中条件是邮箱域等于路由域名，或以点号接路由域名结尾。
5. a.b.example.com 同时匹配 example.com 与 b.example.com 时，最长后缀的 b.example.com 胜出。
6. 未验证的域名不参与最长后缀竞争，即使后缀更长也跳过；没有任何已验证域名命中时回落到默认实体，MatchedDomain 为空串。
7. RouteDecision 带上原邮箱、邮箱域、命中的路由域名与最终实体，成功路由计入统计。
8. Provision 先按邮箱路由，没有可用实体返回 ErrNoRoute；账号名取邮箱 @ 前的部分并转小写。
9. 外部 subject 已经归属其他账号时返回 ErrSubjectTaken，不新建账号，归属保持不变。
10. 首次联合建号遇到同名本地账号时返回 ErrAccountConflict，不把外部 subject 挂到既有账号上，也不留下半成品账号。
11. Accounts 按字典序返回账号名，Lookup 与 Owner 分别按账号名与 subject 查询；Stats 给出实体、域名、已验证、账号、路由、建号与冲突计数；Snapshot 按实体、域名、账号排序输出，Restore 只接受版本 1，未知版本返回 ErrInvalidInput。

硬约束：建号与 subject 绑定必须原子完成，冲突时账号表与归属表都不留痕；路由表按最长后缀稳定选择，同一输入重复调用结果一致；快照恢复后路由、验证状态与归属保持一致。

自查用 go test ./...，全部用例必须通过，不得改测试、跳过或按固定输入写死；并发建号与重启恢复需要自行补验；只依赖标准库。

交付物是一张路由与建号对照表：每个邮箱命中的域名后缀与实体、回落到默认实体的那些邮箱，以及首次建号被冲突拦下的账号名。
