文件服务上线受控身份转换之后，值班同事遇到两组互相矛盾的记录：一个按 1000 到 1001 再到 1002 逐级降权的作业在第二步被拒，另一个把保存身份写成清单外号码的调用却完整通过。两组都调用同一套接口，配置里的父子条目也没有少。更麻烦的是，同一个账号在另一台机器上只做了一步转换，反而一路成功，说明问题不在清单本身。范围是 gsb/batch55-go-sys-20 的 safesetid_transition_allowlist.go，包名 task，核心类型 TransitionAllowlist，要把 uid 与 gid 两张允许清单分别落到每次转换上。

构造用 NewTransitionAllowlist(uid, gid Identity) (*TransitionAllowlist, error)，两个三元组是初始的真实、有效、保存身份；清单入口 LoadUID(pairs []IDPair) error 与 LoadGID(pairs []IDPair) error；加载状态用 UIDPolicyLoaded() bool 与 GIDPolicyLoaded() bool；转换入口 SetUID(target int) error、SetGID(target int) error、SetResUID(real, effective, saved int) error、SetResGID(real, effective, saved int) error 与 Exec(target int) error；查询当前身份用 Identities() (Identity, Identity)，计数用 Stats() TransitionStats，延续用 Snapshot() TransitionSnapshot 与 Restore(snap TransitionSnapshot) error。

逐条对齐的行为：
1. 构造时任一身份为负返回 ErrInvalidInput；清单项父子任一为负时整份清单不生效，已加载标记与旧清单都保持原样。
2. 未加载任何清单时，setuid、setgid、setresuid、setresgid 与执行后的身份继承全部放行。
3. 清单加载后进入受控状态：目标身份等于当前有效身份一律放行，其余必须命中父子条目。
4. SetUID 成功时真实、有效、保存三个身份一起写成目标值；SetGID 对 gid 三元组做同样处理。
5. SetResUID 的三个目标分别校验，任一不通过就整体返回 ErrDenied，三元组一个字段都不能改。
6. SetResGID 同样整体裁决，gid 清单与 uid 清单互不影响。
7. 连续转换时父项取上一次转换之后的有效身份，不回退到进程最早的真实身份。
8. Exec 的目标身份同样按 uid 清单裁决，成功时三个身份一起收敛到目标值。
9. 清单已加载但没有任何条目时，仍然处于受控状态，只放行目标等于当前身份的转换。
10. SetResUID 的保存身份不能跳过校验，它和真实、有效两个目标一样要有对应的父子条目。
11. 重复加载同一类清单是整体替换而不是追加；替换后旧条目立即失效。
12. 快照版本固定为 1，Restore 拒绝版本不符、身份为负或清单项为负的快照，返回 ErrInvalidInput 且不改动当前状态。

硬约束：每次转换的裁决与三元组写入是一个原子步骤，被拒的调用不得留下部分改动；两张清单、身份与计数要能通过版本 1 的快照跨重启延续；放行与拒绝各按调用次数计数，一次多点校验的 setresuid 只算一次。

自查以 go test ./... 全量通过为准。最后整理一张转换裁决表：每条清单项的父与子、两次连续转换后有效身份的取值、setresuid 三个目标各自的结论，以及空清单状态下一次自转换与一次跨身份转换的对照。
