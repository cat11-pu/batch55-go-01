审计同事在对账时发现同一台跳板机上的进程归属串了：父进程的登录标识在会话中途被特权工具改过一次，之后派生出来的子进程查出来跟着变成了新值，派生时刻的值反而没人保留。另一个问题是某些从未登录过的服务进程执行新程序后突然有了登录标识，取值正好等于它的有效用户号。

范围是 gsb/batch55-go-sys-26 的 loginuid_attribution.go，包名 task，核心类型 LoginAttribution，负责维护进程的登录标识与会话标识、记录写入来源与成功写入次数，并按派生、执行新程序、按会话汇总等动作保持归属一致。

公开接口：NewLoginAttribution() *LoginAttribution；Create(pid, parentPID, uid int) error；Fork(parentPID, childPID int) error；Exec(pid int) error；SetLoginuid(pid, value int, privileged bool) error；SetSession(pid, value int, privileged bool) error；Loginuid(pid int) (int, bool)；Session(pid int) (int, bool)；IsSet(pid int) bool；Info(pid int) (ProcInfo, bool)；RewriteCount(pid int) int；BySession(session int) []int；Stats() AttributionStats；Snapshot() AttributionSnapshot；Restore(snap AttributionSnapshot) error。ProcInfo 包含进程号、父进程号、用户号、两个标识的取值与设置标记、来源和成功写入次数。

需要落地的行为：
1. Create 校验进程号为正、用户号非负，父进程不为零时必须已登记；重复进程号返回 ErrDuplicateProcess，未知父进程返回 ErrUnknownProcess。
2. 新登记进程的登录标识与会话标识都处于未设置状态，Info 返回零值取值、空来源与零写入次数，Loginuid 与 Session 的第二个返回值均为 false。
3. SetLoginuid 遇到负值返回 ErrInvalidInput，未知进程返回 ErrUnknownProcess，被拒绝的调用不改变任何状态。
4. 登录标识未设置时允许进程自身写一次，来源记为 self，成功写入次数加一。
5. 登录标识已设置后只有审计控制能力可以改写，来源记为 audit 且次数加一；没有该能力时返回 ErrLoginuidLocked，取值与次数都保持不变。
6. Fork 复制派生时刻的登录标识、会话标识与用户号，子进程来源记为 inherit、写入次数清零；父进程之后的改写不影响子进程，子进程查询到的仍是派生时刻的值。
7. Exec 对已设置的进程不改变登录标识、会话标识、来源与写入次数，未知进程返回 ErrUnknownProcess。
8. 未设置的进程执行新程序后仍然未设置，不得用当前有效用户号填充，写入次数保持零。
9. 会话标识只在未设置时允许赋值并计一次成功写入；已设置后任何调用返回 ErrSessionLocked，失败不计入次数。
10. BySession 返回该会话下已设置会话标识的进程号并升序排列，未设置的进程不出现；未知进程的查询返回零值与 false。
11. Snapshot 输出版本 1 的进程表，Restore 只接受版本 1，否则返回 ErrInvalidInput；Stats 汇总进程数、已设置登录标识数、已设置会话标识数、成功写入总数与派生进程数。

硬约束：Create、Fork、Exec、SetLoginuid、SetSession 之间互斥，派生读到的父进程值必须来自同一时刻；写入次数只统计成功赋值，任何被拒绝的调用都不能改变取值、来源或计数；进程表与来源要能通过快照跨重启延续，自查以 go test ./... 全量通过为准。

核对报告需要包含归属链：父子进程各自的登录标识与会话标识、两次改写的来源与计数、执行新程序前后的取值对照，以及同会话进程清单。
