客服后台的一个工号被临时提权之后，审计发现这次修改走的是普通更新入口，请求体里带着 role 字段，接口没有拒绝；同一批请求里还夹着几个实体上根本不存在的字段，接口只报了第一个就返回，剩下的字段到底写没写进去没人说得清。范围是 gsb/batch55-go-vuln-12 的 mass_assign_whitelist.go，包名 task，核心类型 FieldGrant，负责在请求体映射到实体之前按创建与更新两套字段路径白名单做校验，并把未知字段与只读字段分类汇总。

调用侧用 NewGrant(policy) 载入两套路径与只读清单；Check(mode, fields) 返回 Reject 与聚合错误；Assignable、ReadOnly、Unknown 是三个单点查询；Register 在运行期补登记；Paths(mode) 取排序后的清单；Snapshot、Restore 与 Stats 负责迁移与计数。

需要落地的行为：
1. Policy 的 Create 与 Update 各是一套路径清单，ReadOnly 只对更新模式生效：同一路径可以在创建里可写、在更新里只读。
2. 路径按段精确比较，逐段相等才算命中，登记路径必须完整落到段边界上，不允许拿字符串前缀去猜。
3. 带下标的路径归并到集合前缀：登记 profile.tags 之后 profile.tags.0 视为命中，紧跟在登记路径后的第一段必须是纯数字。
4. Register 校验模式与路径，空路径、含星号或方括号的路径、连续点的路径都返回 ErrInvalidInput；同一路径重复登记以最后一条为准。
5. Check 一次返回 Reject，Unknown 与 ReadOnly 各自按输入顺序去重；两类同时出现返回 ErrAggregate，只有未知返回 ErrUnknownField，只有只读返回 ErrFieldReadOnly。
6. Assignable(mode, path) 只回答该路径在模式里有没有登记，不区分是否只读；模式非法返回 false。
7. Unknown 返回两种模式都没有登记的字段，重复输入只出现一次。
8. Paths(mode) 返回排序后的登记清单；ReadOnly(path) 返回该路径在更新模式下的只读结论，未登记的路径返回 false。
9. 快照版本固定为 1，包含两套登记表与校验、拒绝计数；Restore 遇到其他版本返回 ErrInvalidInput。
10. Stats 汇总两套清单条数、校验次数与拒绝次数。
11. 一次校验内的所有判定要读到同一份登记表；并发登记与校验不得出现半份清单。

硬约束：白名单的读取必须是一次性的一致视图，登记与校验不能交错到同一次检查里；重复登记同一路径与重复提交同一字段都要幂等；登记表与计数要能通过快照跨重启延续，恢复完成前的查询一律拿旧表作答，自查以 go test ./... 全量通过为准。

交付物是一份按模式的放行对照：同一路径在创建与更新下的两种结论、下标路径归并前后的判定，以及未知与只读同时出现时两类清单的完整内容。
