批处理平台升级后出现一对矛盾现象：一个子进程退出后，父进程手里那个早已关闭的编号还能读到管道里的数据；另一个子进程在执行瞬间丢了日志句柄，审计日志缺口一直补不上。值守同学怀疑是继承规则和引用计数两套逻辑各算各的，需要把进程树、fd 表与打开文件描述的生命周期放到同一张账上。范围是 gsb/batch55-go-sys-12 的 exec_fd_inheritance.go，包名 task，核心类型 FdInheritanceGraph，错误用导出的 Err 变量区分。

需要落地 12 条行为：

1. AddProcess(spec ProcessSpec) 登记进程名与父进程；空名返回 ErrInvalidInput，重名返回 ErrProcessExists，父进程不存在返回 ErrUnknownProcess。
2. Fork(parent, child string) 复制父进程当时 fd 表中的全部条目，编号、描述与关闭标记原样带过去，每个描述引用数加一；父进程不存在返回 ErrUnknownProcess，子进程已存在返回 ErrProcessExists。
3. OpenFd(proc string, fd int, name string) (uint64, error) 新建一个打开文件描述并装到指定编号；编号小于等于零或名称为空返回 ErrInvalidInput，编号已被占用返回 ErrFDExists，进程不存在返回 ErrUnknownProcess。
4. CloseFd(proc string, fd int) 只释放当前进程这一份引用：引用计数减一，仍有别的进程持有同一描述时描述继续存活，ReadFd 在那一边仍然成功；编号不存在返回 ErrBadFD。
5. Dup2(proc string, from, to int) 把 to 改指向 from 的描述，旧的 to 引用释放，新引用加一，to 的关闭标记清零；from 与 to 相同按无操作处理，from 不存在返回 ErrBadFD。
6. MarkCloseOnExec(proc string, fd int) 打开条目的关闭标记，Lookup(proc, fd) 返回编号、描述与关闭标记；编号不存在返回 ErrBadFD。
7. Exec(proc string, policy ExecPolicy) (ExecResult, error) 在执行点按当时的 fd 表重算继承集合：编号落在 MinFD 到 MaxFD 之间且未标关闭的保留，其余关闭并从表里移除；MinFD 为负或 MaxFD 小于 MinFD 返回 ErrInvalidInput。
8. 继承裁剪不能沿用 fork 时算好的固定集合：fork 之后用 Dup2 换到允许编号的条目按新编号判定，换走后原编号关闭。
9. 未被策略放行却带进子进程的条目，也就是未标关闭且编号越界的那些，在执行时关闭并同时记入 ExecResult.Leaks 与 Stats().Leaks；标了关闭标记的条目正常关闭，不算泄漏。
10. ExecResult 的 Inherited、Closed、Leaks 都按编号升序返回，Inherited 里的条目保留原描述编号。
11. Exit(proc string) 只释放 (进程, 编号) 这一份引用，还有别的进程持有同一描述时描述继续存活；进程仍有子进程返回 ErrHasChildren，ProcessCount() 与 DescCount() 返回当前进程数与存活描述数。
12. ReadFd(proc string, fd int) (uint64, error) 返回描述编号，条目不存在或描述已销毁返回 ErrBadFD；DescriptionRefs(desc) 与 DescName(desc) 查询引用数与名称；Stats() 汇总 Opens、Closes、Forks、Dups、Execs、Leaks、Exits、DescsCreated、DescsDestroyed；Snapshot() (GraphState, error) 输出版本 1 的进程、描述与计数，Restore(state GraphState) 只接受版本 1，其余返回 ErrInvalidInput。

硬约束：fork、打开、关闭、重排、执行与退出在同一把锁下完成，描述引用计数必须原子更新，不能出现一边关闭一边读到的中间态；描述只在引用归零时销毁，任何按编号关闭都不能连带销毁别的进程还在用的描述；进程表、fd 表、描述与计数要能通过 Snapshot/Restore 跨重启延续。自查以 go test ./... 全量通过为准。

交付物是一份描述符继承核账单：父进程关闭 fd 后子进程的读取结果、fork 之后 dup2 重排得到的继承与关闭清单，以及两个子进程共享同一描述时其中一个退出后的引用数。

## 运行

```bash
go test ./... -count=1
```
