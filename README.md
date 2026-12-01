身份中台把绑定表升级到第二版之后，客户成功团队先后收到两家子公司的反馈：同一个 GitHub 组织账号在两处都能登录；另有员工在解绑页面操作后，第二天连密码登录都进不去。范围是 gsb/batch55-go-auth-06 的 identity_link_graph.go，包名 task，核心类型 LinkGraph，负责维护本地账号与外部身份之间的绑定、解绑与回收。

实例按 LinkConfig 构造，检疫期时长、检疫表容量和取时函数都在配置里给；绑定走 Link(accountID, provider, subject string) error，解绑走 Unlink(accountID, provider, subject string) error，归属查询是 Owner(provider, subject string) (string, bool)，账号下的绑定清单用 ListLinks(accountID string) []Link 取。账号是否有本地口令由 SetPassword(accountID string, enabled bool) error 与 HasPassword(accountID string) bool 表达。QuarantineList() []QuarantineEntry 按解绑时间从早到晚给出仍在检疫期内的记录，IsQuarantined(provider, subject string) bool 判断单个标识。整体规模用 Count() int 与 Stats() GraphStats 汇总，Snapshot() GraphSnapshot 与 Restore(snap GraphSnapshot) error 负责跨重启延续。

需要落地的行为：
1. Link 先把账号、提供方、外部标识去首尾空白，提供方统一转小写，任一项为空返回 ErrInvalidInput，且不产生任何记录。
2. 同一账号重复绑定同一提供方与标识返回 ErrAlreadyLinked，绑定总数不变。
3. 外部标识已被其他账号占用时返回 ErrSubjectTaken，归属保持不变，并把这次拒绝计入统计。
4. Unlink 只允许绑定所属账号调用，未绑定的组合返回 ErrNotLinked。
5. 账号既没有本地口令，又只剩这一条外部绑定时，Unlink 返回 ErrLastCredential，绑定原样保留，账号仍可登录。
6. 解绑成功后标识进入检疫表，记录解绑时间与到期时间；检疫表按解绑时间排序，容量上限从配置读取，超出时丢弃最早的一条。
7. 检疫期内的标识不能被任何账号重新绑定，命中时返回 ErrQuarantined；检疫期时长为零表示不留检疫记录，解绑后可立即重新绑定。
8. 检疫期满的判断以配置的取时函数为准，到期时间不晚于当前时刻即视为期满，期满标识不再出现在 QuarantineList 里。
9. 两个账号几乎同时绑定同一标识时只能有一个成功，另一个返回 ErrSubjectTaken，任何时刻 Owner 只指向一个账号。
10. Stats 给出账号数、绑定总数、检疫中数量与被拒绝次数；账号数按拥有绑定或设置过本地口令的账号去重统计。
11. Snapshot 输出绑定、本地口令标记与检疫记录，Restore 只接受版本 1，重建后归属、检疫期与口令标记和快照一致，未知版本返回 ErrInvalidInput。

硬约束：绑定、解绑、归属查询与统计必须在同一把锁下完成，任意两次操作之间不允许出现同一标识挂两个账号的中间态；检疫记录的到期时间采用绝对时刻，重启恢复后仍能判断某标识是否处于检疫期；解绑要么整笔完成，要么完全不改状态。

自查用 go test ./...，全部用例必须通过，不得改测试、跳过或按固定输入写死；并发行为与重启恢复需要自行补验；只依赖标准库。

交付物是一张绑定归属清单：同一外部标识在两个账号间的争夺记录、解绑后标识进入与脱离检疫的时点，以及账号只剩最后一种登录方式时的拦截条目。
