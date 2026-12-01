CI 流水线换了一版镜像之后，签发出去的临时凭证寿命从一刻钟变成了一小时，安全团队抽查时发现这批凭证全部超出了策略允许的上限；更早之前还有一条写成半截通配的 subject 模式，定义的时候居然没有被拦住。这些凭证由外部工作负载身份换取，签发侧只认 issuer、audience 与 subject 三段，任何一段放宽都会让别的仓库借道拿到凭证。范围是 gsb/batch55-go-auth-12 的 workload_trust_policy.go，包名 task，核心类型 TrustPolicy，负责按 issuer 索引工作负载身份策略、对请求做逐项匹配，并在通过后签发不超过策略上限的短时凭证。

公开接口：NewTrustPolicy(cfg TrustConfig) *TrustPolicy；Define(spec PolicySpec) (string, error)；Disable(id string) error；Enable(id string) error；Policy(id string) (PolicyInfo, bool)；PoliciesFor(issuer string) []PolicyInfo；Evaluate(req IdentityRequest) (Decision, error)；Count() int；Stats() TrustStats；Snapshot() TrustSnapshot；Restore(snap TrustSnapshot) error。策略由 issuer、audience、subject 模式、寿命上限与附加声明组成，subject 采用 scheme:path 的分段写法。

需要落地的行为：
1. Define 校验 issuer、audience、subject 模式与寿命上限，前三项为空或上限不为正返回 ErrInvalidInput；标识重复返回 ErrPolicyExists；标识为空时按 policy-序号 自动生成。
2. subject 模式按冒号拆出 scheme，再按斜杠拆段；通配符只能出现在最后一段且必须整段是星号，段内出现星号或星号不在末段都返回 ErrPatternInvalid。
3. 求值时 issuer 与 audience 逐字匹配，subject 按段匹配，星号段匹配任意一个非空段，段数不一致视为不命中。
4. 策略附带的声明条件必须全部在请求里出现且取值相同，缺键或值不同都不算命中。
5. 没有任何策略命中返回 ErrNoPolicy；禁用的策略立即不参与求值，PoliciesFor 也不再列出。
6. 多条策略同时命中时取寿命上限最短的那条，上限相同按标识升序取第一条，结果与定义顺序无关。
7. 请求寿命超过命中策略的上限时按上限截短签发，返回的寿命与到期时间都取截短后的值。
8. 请求寿命超过实例的绝对上限时返回 ErrTTLExceeded，绝对上限为 0 表示不设限。
9. 通过后返回 Decision，含命中的策略标识、主体、受众、寿命、签发时间、到期时间与互不相同的凭证串。
10. Policy 返回含禁用标记的只读视图，Disable 与 Enable 对未知标识返回 ErrPolicyUnknown；Count 给出策略数量。
11. Stats 给出求值数、签发数与拒绝数；Snapshot 导出策略表与序号，Restore 只接受版本 1，否则返回 ErrInvalidInput。

硬约束：Define、Disable、Enable 与 Evaluate 之间互斥，一次求值读到的策略集合必须来自同一时刻；命中策略的挑选必须可复现，同样的请求与同样的策略集合每次得到同一个策略标识；策略表要能通过快照跨重启延续，恢复后禁用状态与条件取值都不能丢；自查以 go test ./... 全量通过为准。

把策略求值的对照清单整理出来：段内通配被拒的定义样例、请求寿命被截短前后的数值对照，以及三条策略同时命中时最终选中的策略标识与寿命。
