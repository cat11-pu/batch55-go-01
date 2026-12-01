# setxid_barrier 线程凭证事务对照材料

任务范围：`setxid_barrier.go`（包名 `task`，核心类型 `SetxidBarrier`）。
本材料中的全部数字均由 `go run ./cmd/setxid_report` 实跑生成，生成器内置断言；
行为回归见 `scenarios/scenario_test.go`，公开测试见 `tests/test_setxid_barrier_test.go`。

约定凭证：

- 守护账号 `D = (UID=1000, GID=1000, Caps=0x3)`（构造 `NewSetxidBarrier(D)`，对之后登记的每条线程生效）。
- 业务账号目标 `B5 = (UID=1001, GID=1001, Caps=0x5)`。
- 能力集切换目标 `B1 = (UID=1001, GID=1001, Caps=0x1)`。

## 一、三线程切换前后的 UID / GID / Caps 三元组

场景：`t0` 为发起者，`t1`、`t2` 为已登记工作线程；`Begin("t0", B5)` 得到事务 `#1`，
广播待报到集合为 `[t1, t2]`（发起者 `t0` 在广播时排除，不进集合、不能替自己报到）；
`Ack("t1")`、`Ack("t2")` 后 `Commit("t0", 1)` 在同一把锁内一次写入所有当前线程。

| 线程 | 角色 | 切换前三元组 | 切换后三元组 |
| --- | --- | --- | --- |
| `t0` | 发起者 | `(1000, 1000, 0x3)` | `(1001, 1001, 0x5)` |
| `t1` | 报到线程 | `(1000, 1000, 0x3)` | `(1001, 1001, 0x5)` |
| `t2` | 报到线程 | `(1000, 1000, 0x3)` | `(1001, 1001, 0x5)` |

切换后 `State()`：`TxID=1, Status="committed", Initiator="t0", Target=B5, Pending=[] , Acked=[]`
（写入完成后两份名单清空，随后可发起事务 `#2`）。三条线程在提交前始终读到旧凭证，
提交时整表一次性赋值，不存在 UID/GID/Caps 各写一半的中间态。

## 二、挂起期新建线程的登记位置与所属集合

场景：三线程 `t0/t1/t2` 上发起事务 `#1`（目标 `B1`），挂起期间调用 `Spawn()`。

| 观察项 | 实测结果 |
| --- | --- |
| `Spawn()` 返回编号 | `spawn-1`（实例内唯一；编号格式不做外部契约，仅保证非空且唯一） |
| 登记后线程表 `Threads()` | `[t0, t1, t2, spawn-1]` |
| 新线程登记位置 | 第 `4` 条，位于登记表尾，登记顺序保留 |
| 新线程登记凭证 | `(1000, 1000, 0x3)`，即切换前旧凭证（挂起期间 `current` 尚未推进） |
| 本次待报到集合 `State().Pending` | `[t1, t2]` —— 不含 `spawn-1`，也不含发起者 `t0` |
| `Pending(1)` / `Pending(999)` | `[t1, t2]` / `[]`（编号不匹配返回空） |
| `Ack("spawn-1")` | `ErrNotPending`（挂起期新建线程不属于本次集合） |
| `Ack("t0")` | `ErrNotPending`（发起者被排除，不允许替自己报到） |
| `Ack("t1")` 后状态 | `Pending=[t2]`，`Acked=[t1]` |

该派生线程不参与本次报到，但 `Commit` 写入“所有当前线程”，因此事务最终提交时
`spawn-1` 与原三线程一起被写成目标 `B1=(1001,1001,0x1)`（见材料四快照 A 恢复后续跑结果）。

## 三、作废事务前后每条线程的凭证与事务状态

场景：`t0/t1/t2` 均为 `D`；`Begin("t0", B5)` 得事务 `#1`；`Ack("t1")` 后，
发起者 `t0` 在挂起期间 `Exit("t0")` —— 按契约发起者退出立即作废整次事务。

| 线程 | 作废前凭证 | 作废前状态归属 | 作废后凭证 | 作废后状态 |
| --- | --- | --- | --- | --- |
| `t0` | `(1000, 1000, 0x3)` | 事务 `#1` 发起者（不在待报到集合） | 已删除：`Credentials("t0")` 返回 `(Cred{}, false)`，`Threads()` 不含 | 退出触发作废 |
| `t1` | `(1000, 1000, 0x3)` | 已报到（`Acked=[t1]`） | `(1000, 1000, 0x3)` 保持旧值，未被提前改写 | 线程存活，事务已 aborted |
| `t2` | `(1000, 1000, 0x3)` | 待报到（`Pending=[t2]`） | `(1000, 1000, 0x3)` 保持旧值 | 线程存活，事务已 aborted |

事务状态对照：

| 时点 | `State()` |
| --- | --- |
| 作废前 | `TxID=1, Status="pending", Initiator="t0", Target=B5=(1001,1001,0x5), Pending=[t2], Acked=[t1]` |
| 作废后 | `TxID=1, Status="aborted", Initiator="t0", Target=B5, Pending=[t2], Acked=[t1]` |

作废后 `Commit("t0", 1)` 返回 `ErrAborted`；`Ack("t2")` 返回 `ErrNoTransaction`；
`Stats()` 为 `Begins=1, Acks=1, Exits=1, Commits=0, Aborts=1, Rejects=1, Threads=2`。
等价路径（未报到的 `t2` 退出同样作废；已报到的 `t1` 随后退出不影响事务）由
`scenarios/scenario_test.go` 覆盖。

## 四、两份快照恢复后的线程表与下一事务编号

快照 A 取自材料二的挂起中途（已 `Ack(t1)`、含挂起期派生 `spawn-1`）；
快照 B 取自材料三的作废之后（发起者 `t0` 已退出）。两份快照均为 `Version=1`，
分别 `Restore` 到全新 `NewSetxidBarrier(Cred{})` 实例。

| 快照 | 导出时机 | `Version` | `Snap.Cred` | `NextTx` | 恢复后线程表（编号: 凭证三元组） | 恢复后 `State()` |
| --- | --- | --- | --- | --- | --- |
| A | 事务 `#1` 挂起，`Acked=[t1]`，`Pending=[t2]` | `1` | `D=(1000,1000,0x3)` | `2` | `[t0:D, t1:D, t2:D, spawn-1:D]`，顺序与登记一致 | `TxID=1, Status="pending", Pending=[t2], Acked=[t1]` |
| B | 事务 `#1` 已 aborted，`t0` 退出 | `1` | `D=(1000,1000,0x3)` | `2` | `[t1:D, t2:D]`（`t0` 已随退出删除） | `TxID=1, Status="aborted", Initiator="t0", Pending=[t2], Acked=[t1]` |

跨重启延续验证：

- 快照 A 恢复后，在新实例上 `Ack("t2")` + `Commit("t0", 1)` 成功，`t0/t1/t2/spawn-1`
  全部写入 `B1=(1001,1001,0x1)` —— 挂起事务、报到进度与线程表完整延续。
- 快照 B 恢复后 `Snapshot().NextTx == 2`；以 `t1` 发起下一次事务返回编号 `2`，
  编号序列跨重启连续，且恢复出的 `aborted` 结果保留到下一次 `Begin`。
- 非法快照（版本非 1、线程编号重复/为空、名单引用不存在线程、状态未知）一律返回
  `ErrInvalidInput`，且校验在局部状态上完成、全部通过后才整体替换，失败时原实例
  线程表、事务与 `NextTx` 原样可用（见 `TestRestoreValidationFailureIsAtomic`）。

## 实现与自查

- 唯一实现文件：`setxid_barrier.go`（包 `task`）。所有公开方法共用一把 `sync.Mutex`，
  方法内不回调其它公开方法；对外返回的切片/快照均为深拷贝，调用方改写不影响实例。
- 错误分类、计数口径（成功调用计入 `Begins/Acks/Spawns/Exits/Commits/Aborts`，
  每次被拒绝的调用计入 `Rejects`，`Threads` 为当前存活数）与 `README.md` 契约逐条对应。
- 自查命令与结果：

```bash
go test ./... -count=1          # tests 15/15、scenarios 14/14 全部 PASS
go test -race ./... -count=1    # 竞态检测全部 PASS（含并发 Spawn/读压力用例）
go vet ./...                    # 无告警
gofmt -l .                      # 无输出
go run ./cmd/setxid_report      # 重新生成本材料的全部实测数字并通过内置断言
```
