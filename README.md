内核热补丁窗口里，值班同事按依赖顺序加载一组模块，补丁模块进去了，它依赖的 fs 模块却被一条历史 blacklist 挡住，机器停在半加载状态，只能逐个模块手工补加载，回滚窗口被拖长；同一次操作里，别名 nvme 改写后落在一个已经下线的名字上，另一台机器给 loop 配了 install 处理脚本，加载请求却仍被报成普通 blacklist。范围是 gsb/batch55-go-sys-09 的 modprobe_alias_policy.go，包名 task，核心类型 ModuleLoadPolicy，规则表与判定都收在这一个类型里，拒绝原因用导出的 Err 变量区分。

需要落地 11 条行为：

1. AddModule(spec ModuleSpec) 登记模块名、依赖列表与签名标记；名字为空或依赖里出现空字符串返回 ErrInvalidInput，重复登记返回 ErrDuplicateRule，依赖允许指向尚未登记的模块。
2. AddAlias(rule AliasRule) 登记 From 到 To 的改写，ResolveAlias(name) (string, bool) 返回改写后的名字和是否发生改写；From 或 To 为空、From 等于 To 返回 ErrInvalidInput，重复 From 返回 ErrDuplicateRule。
3. 别名改写只展开一层：改写得到的新名字即使本身还是另一条别名的 From，也不再继续展开；LoadPlan 的 Resolved 记录这一层改写后的名字，Aliased 标记是否改写，Stats().AliasRewrites 每次改写加一。
4. AddBlacklist(rule BlacklistRule) 与 AddInstall(rule InstallRule) 分别登记直接请求的两种处置，Blacklisted(name) (string, bool) 返回原因、Install(name) (InstallRule, bool) 返回命令与原因；空名或空原因返回 ErrInvalidInput，重复登记返回 ErrDuplicateRule。
5. 直接请求同时命中 install 与 blacklist 时按 install 分支返回 ErrInstallOverride 并带上 install 声明的原因，不能退化成通用的 ErrBlacklisted；只有 install 单独存在时同样走这个分支，Stats().InstallHits 加一。
6. blacklist 只拦直接请求，依赖链上被依赖的模块照常进入加载计划；直接请求命中 blacklist 返回 ErrBlacklisted，Stats().BlacklistHits 加一。
7. Load(name) (LoadPlan, error) 裁决一次请求：Requested 是原请求、Resolved 是改写后的名字、LoadOrder 是依赖优先的模块序列；空请求返回 ErrInvalidInput，直接模块未登记返回 ErrUnknownModule 并让 Stats().UnknownModules 加一。
8. 依赖按后序展开，A 依赖 B、B 依赖 C 时 LoadOrder 为 C、B、A；同一模块经多条路径到达时只出现一次，Stats().DependencyLoads 按实际进入序列的模块数累计。
9. 依赖关系成环返回 ErrDependencyCycle，不产生加载计划，Stats().CycleRejects 加一。
10. PolicyConfig 的 ForceSignature 为真时，未签名模块返回 ErrUntrustedModule，直接模块与依赖链上的模块都要校验，Stats().SignatureRejects 加一。
11. ModuleCount() 返回已登记模块数；Stats() 汇总 Requests、AliasRewrites、BlacklistHits、InstallHits、SignatureRejects、DependencyLoads、UnknownModules、CycleRejects 八项计数；Snapshot() (PolicyState, error) 输出版本 1 的规则表，Restore(state PolicyState) 只接受版本 1，其余返回 ErrInvalidInput。

硬约束：登记、裁决与统计在同一把锁下完成，并发请求不能读到半更新的规则表；模块、别名、blacklist、install 与全部计数要能通过 Snapshot/Restore 跨重启延续；同一请求重复裁决必须得到相同的 LoadOrder。自查以 go test ./... 全量通过为准。

交付物是一份模块加载判定记录：一个被 blacklist 拦下的直接请求、一个走别名改写的请求、一条依赖链的 LoadOrder，以及 install 分支与 blacklist 分支各自的命中次数。

## 运行

```bash
go test ./... -count=1
```
