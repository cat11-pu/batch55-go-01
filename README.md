值班室贴着一张 sudo 排障单：同一位运维在 tty1 完成认证后切到另一个终端，命令仍然免密通过；另一位在免认证名单里的账号每操作一次，缓存里就多出一条记录，过期时刻还被往后推；还有一台机器上密码连续输错两次，第三次校验返回的是凭据缺失，而不是限流提示，运维只能先把这台机器上的 sudo 调用逐个改成显式指定终端。范围是 gsb/batch55-go-sys-11 的 sudo_timestamp_cache.go，包名 task，核心类型 SudoTimestampCache，按用户与终端维护带过期时刻的提权凭据和失败负缓存，拒绝原因用导出的 Err 变量区分。

需要落地 11 条行为：

1. NewSudoTimestampCache(cfg SudoConfig) 的 Timeout 是凭据有效期，MaxFailures 与 Lockout 控制失败限流，两者小于等于零时分别按 3 次与 5 分钟处理。
2. SetNoAuth(users ...string) 把账号加入免认证名单，IsNoAuth(user) 查询结果；任一账号为空返回 ErrInvalidInput，名单不做部分写入。
3. Grant(user, tty string, now time.Time) 在认证成功后发放凭据，过期时刻为 now 加 Timeout；用户或终端为空返回 ErrInvalidInput，重复发放刷新同一个 (user, tty) 的过期时刻。
4. 凭据严格绑定 (user, tty)：同一用户在另一个终端上没有凭据，不能共享；Check(user, tty, now) 找不到对应条目返回 ErrNoCredential，Misses 加一。
5. Timeout 为 0 表示每次都要认证，Grant 返回 ErrCacheDisabled 且不写任何条目，Check 始终返回 ErrNoCredential。
6. 免认证账号 Check 直接放行且不产生凭据，也不刷新已有凭据的过期时刻；免认证账号的 Grant 返回 ErrNotRequired，不占凭据数。
7. Check 命中且 now 早于过期时刻返回 nil 并让 Hits 加一；now 到达或超过过期时刻删除条目、Expired 与 Misses 各加一，返回 ErrExpired。
8. Fail(user, tty, now) 记录一次失败并删除该终端上的已有凭据，Revoked 加一；连续失败达到 MaxFailures 后进入 Lockout 窗口，Lockouts 加一，LockedOut(user, tty, now) 在窗口内为真、窗口结束即恢复。
9. 负缓存命中时 Check 返回 ErrRateLimited，而不是 ErrNoCredential；限流判定先于凭据查找，重复校验不再消耗尝试次数。
10. Revoke(user, tty) 删除指定终端的凭据，不存在返回 ErrNoCredential；PurgeExpired(now) 清理全部过期条目并返回清理数量，Expired 按条累加；Credentials() 返回当前凭据数，Expiry(user, tty) 返回过期时刻。
11. Stats() 汇总 Grants、Checks、Hits、Misses、Failures、Lockouts、RateLimited、NoAuthPasses、Revoked、Expired 十项计数；Snapshot() (SudoState, error) 输出版本 1 的凭据、免认证名单、负缓存与计数，Restore(state SudoState) 只接受版本 1，其余返回 ErrInvalidInput。

硬约束：发放、校验、失败记录与清理在同一把锁下完成，并发校验不能看到半写入的凭据或负缓存；负缓存只在 Lockout 窗口内生效，窗口结束后必须能重新认证；凭据、免认证名单、失败计数与统计要能通过 Snapshot/Restore 跨重启延续。自查以 go test ./... 全量通过为准。

交付物是一份提权凭据核对单：tty1 与 tty2 各自的校验结果、免认证账号前后过期时刻的对比，以及一次失败后连续两次校验的错误码与限流计数。

## 运行

```bash
go test ./... -count=1
```
