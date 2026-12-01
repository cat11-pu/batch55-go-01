安全基线把容器的默认动作从 ERRNO 改成 KILL 之后，灰度节点上出现两类互相矛盾的记录：一类是规则只声明了 64 位架构，来自 32 位兼容 ABI 的调用却被直接杀掉；另一类是同一调用同时命中 TRAP 和 ERRNO，最终返回了带错误码的 ERRNO，审批系统据此把一次本应留痕的陷阱当成了普通拒绝。范围是 gsb/batch55-go-sys-07 的 seccomp_action_merge.go，包名 task，核心类型 SeccompRuleSet，负责登记系统调用规则、按进程上下文匹配并合并出最强动作。

登记入口是 AddRule(rule SyscallRule)，匹配入口是 Match(proc ProcContext)；SeccompConfig 只有 DefaultAction 与 MaxRules，MaxRules 小于等于零时按 64 处理。SyscallRule 带 Arch、Bitness、Nr、Args、Action、Errno，Bitness 取 0、32、64 三种，0 表示两种 ABI 都适用；ProcContext 带 Arch、Bitness、Nr 和六个 64 位参数。

需要落地的行为：
1. AddRule 校验架构只接受 x86_64、x86、aarch64、arm 四种，其余返回 ErrInvalidArch；位数不在 0、32、64 之内、调用号为负或参数下标越界返回 ErrInvalidInput；动作未知返回 ErrInvalidAction。
2. Errno 动作必须带正的 errno，其余动作必须把 Errno 留零，否则返回 ErrInvalidInput；规则数达到 MaxRules 返回 ErrRuleLimit。
3. 动作优先级固定为 Allow 小于 Log、Log 小于 Errno、Errno 小于 Trap、Trap 小于 Kill，多个规则同时命中时取最强的那个。
4. Match 先做架构门控：规则集里只要存在与进程调用号相同、架构不同的规则，就直接返回 Kill，即使另一条同架构的 ERRNO 规则更具体、参数也匹配。
5. 32 位 ABI 下比较参数前先把高 32 位清零；Bitness 为 64 的规则不参与 32 位进程的匹配，Bitness 为 0 的规则两种 ABI 都参与。
6. 参数比较按位与掩码进行，多个 ArgRule 之间是并且关系，任何一条不满足就跳过该规则。
7. 命中的动作是 Errno 时结果带上该规则的错误码；命中的是 Trap、Kill、Log、Allow 时错误码为零。TRAP 与 ERRNO 同时命中时按优先级取 TRAP，结果不携带 errno。
8. 没有任何规则命中时返回默认动作；SetDefault 只接受 Allow、Log、Trap、Kill，传 Errno 返回 ErrInvalidInput，未知动作返回 ErrInvalidAction。
9. RemoveRule(arch, nr) 删除指定架构与调用号的规则并返回删除条数，架构非法返回 ErrInvalidArch；Rules 与 Count 返回当前规则视图。
10. Merge(other) 把另一份规则集并入当前规则集，完全相同的规则只保留一份，重复合并结果不变；合并后规则数超过上限返回 ErrRuleLimit。
11. Stats 汇总匹配次数与各类动作计数，架构门控单独计数。
12. Snapshot 输出版本 1 的规则、默认动作与计数，Restore 只接受版本 1，并重新校验每条规则。

硬约束：规则登记、删除、合并与匹配之间互斥，合并必须留下一致的规则视图，不能读到一半新一半旧的列表；规则、默认动作与计数要能通过 Snapshot/Restore 跨重启延续；规则上限与动作优先级都要硬校验；自查命令是 go test ./...，结果必须全过。

交付物是一份动作合并判定表：同一调用同时命中 ERRNO 与 KILL 时返回的动作和错误码、TRAP 与 ERRNO 同时命中时的最终动作、32 位进程参数 0x100000001 在掩码全开且比较值为 1 时的判定，以及一条 64 位架构规则遇到 32 位进程时的结果。
