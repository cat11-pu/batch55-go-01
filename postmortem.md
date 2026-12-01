# 越权绕过复盘：`ObligationGate`（gsb/batch55-go-vuln-23）

- 范围文件：`obligation_binding_gate.go`（包名 `task`，核心类型 `ObligationGate`）
- 可复现实验：`examples/postmortem/main.go`（`go run -race ./examples/postmortem`，内置不变量断言）
- 验收命令：`go test ./...`、`go test -race ./...`、`go vet ./...`、`gofmt -l .` 均通过/无输出

## 一、事件经过与根因链

审计员遇到的单据：主体 `u7` 拿到的凭证授权范围只有 `doc:42` 的 `read`（只读），攻击者换一个查询参数就打开了导出，而审计里只有一条正常 `Permit`。复查确认这不是单点配置错误，而是三个缺陷叠加一个并发放大点，组合后可重复利用：

1. **参数未绑定 + 朴素拼接指纹有歧义（越权主因）**：放行凭证只绑了资源，没有绑本次请求的参数；若指纹再用 `k=v` 按 `&` 朴素拼接，就无法区分「一个参数的值里含有 `&`」与「两个参数」。下文第二节实测两种写法朴素拼接都得到 `a=x&b=y`，注入的额外参数（真实攻击中可为 `mode=export`）被网关当成同一次读操作。
2. **义务失败的补偿链不完整**：强制义务按声明顺序执行，中途失败时必须停止后续强制项、把已完成项按完成顺序的**逆序**放进补偿队列，并依次追加 `completed`、`failed`、`revoked` 审计；缺了逆序补偿或撤销审计，已产生的副作用无法回滚，审计也还原不出序列。
3. **过期边界 off-by-one 与失败消耗**：整数刻度、TTL=30、发放于 `t` 时，正确窗口是闭区间 `[t, t+30]` 有效、`t+31` 返回 `ErrExpired`，判定式应为 `now > ExpiresAt`（`ExpiresAt=t+TTL`）。若写成 `now >= ExpiresAt`，`t+30` 会被提前判过期；若校验失败路径也置位 `Consumed`，一次脱离/过期探测就会烧毁尚未使用的凭证。
4. **绑定—消耗—执行非原子（可重复利用放大）**：绑定检查、凭证消耗、义务执行若不在同一把锁的临界区内，两个并发请求可能同时通过绑定，使一张一次性凭证被重复使用。修复后三者在同一个 `sync.Mutex` 临界区内完成。

修复后的闭合链路：参数按长度前缀编码成无歧义指纹 → 主体/资源/动作/指纹四项全绑定，任一不符返回 `ErrDetached` 且不消耗 → 绑定通过即在锁内标记消耗再执行义务 → 强制失败撤销并逆序补偿、写完整审计 → 过期闭区间精确判定 → 快照/计数跨重启延续、非法恢复不覆盖现状。

## 二、两种参数写法：朴素拼接 vs 长度前缀（必答 1）

编码规则（`Fingerprint`，`obligation_binding_gate.go:158`；编码器 `obligation_binding_gate.go:150`）：按参数声明顺序，对每个参数的 **Key** 与 **Value** 分别做长度前缀编码 `<十进制字节长度>:<原始字节>`，所有字段直接拼接。长度前缀使每个键、值自定界，内容里出现 `&`、`=`、`:` 或数字都不会改变字段边界；参数顺序参与指纹。

| 写法 | 参数向量 | 朴素拼接 `k=v` 以 `&` 连接 | 长度前缀指纹（本实现实跑） |
|---|---|---|---|
| W1：单个参数，值里带分隔符 | `[{Key:"a", Value:"x&b=y"}]` | `a=x&b=y` | `1:a5:x&b=y` |
| W2：两个参数 | `[{Key:"a",Value:"x"},{Key:"b",Value:"y"}]` | `a=x&b=y` | `1:a1:x1:b1:y` |

逐段拆解（字节长度）：

- W1：键 `a` 长度 1 → `1:a`；值 `x&b=y` 共 5 个字节 → `5:x&b=y`；指纹 = `1:a` + `5:x&b=y` = `1:a5:x&b=y`。
- W2：`a=x` → `1:a` + `1:x` = `1:a1:x`；`b=y` → `1:b` + `1:y` = `1:b1:y`；指纹 = `1:a1:x1:b1:y`。

程序断言结果：朴素拼接下两串**完全相等（碰撞 = true）**，网关会把 W1 当作与 W2 相同的查询串，参数污染成立；长度前缀下两个指纹**不同（`fpOne != fpTwo` 通过）**。因此把凭证绑到长度前缀指纹后，「一个参数值写成 `x&b=y`」与「两个参数 `a=x`、`b=y`」必然落到不同绑定，替换写法只能得到脱离。空参数向量的指纹为 `""`。

## 三、四个绑定项的命中与脱离（必答 2）

实验设置：单网关 `TTL=30`、`Tick(0)`；每一行使用一张全新凭证，基准绑定为 `Subject=u7`、`Resource=doc:42`、`Action=read`、`Params=[{a:1}]`。先发只改动一项的请求，再用完全补齐的基准请求重试**同一张**凭证（生成器 §2 实跑输出）：

| # | 绑定项 | 凭证绑定值（命中） | 攻击请求值 | 首次 `Authorize` | 脱离后 `Token.Consumed` | 补齐四项后重试 |
|---|---|---|---|---|---|---|
| 1 | Subject 主体 | `u7` | `u9` | `ErrDetached`（`detached`） | `false` | `Permit` |
| 2 | Resource 资源 | `doc:42` | `doc:99` | `ErrDetached` | `false` | `Permit` |
| 3 | Action 动作 | `read` | `export` | `ErrDetached` | `false` | `Permit` |
| 4 | Fingerprint 参数指纹 | `a=1` | `a=1&mode=export`（额外导出参数） | `ErrDetached` | `false` | `Permit` |

四项全部与凭证一致时（基准请求）结论为 `Permit`。矩阵结束时 `Stats` 为：

```text
{Grants:4 Authorizes:8 Permits:4 Revoked:0 Detached:4 Expired:0 Replayed:0 Compensated:0}
```

即 4 次脱离各计 `Detached=1`，共 8 次判定（4 次脱离探测 + 4 次补齐重试），4 次补齐重试全部放行；脱离路径不消耗凭证，「任一项不匹配返回 `ErrDetached`，且该凭证不消耗，补齐绑定后还能继续使用」逐条成立。

判定顺序见 `Authorize`（`obligation_binding_gate.go:291`）：编号不存在 → `ErrUnknownToken`（`:298`）；已消耗 → `ErrReplayed`（`:303`）；`now > ExpiresAt` → `ErrExpired`（`:309`）；四项绑定任一不符 → `ErrDetached`（`:315`–`:321`）；全部通过后在同一把锁内先 `info.Consumed = true`（`:325`），再执行义务。

## 四、强制与可选义务的审计序列与补偿队列（必答 3）

字段约定：`AuditRecord.Seq` 是网关内全局递增序号（跨调用连续；`Restore` 后取已存最大序号续编）；`Phase` 取 `completed` / `failed` / `revoked`；结构体没有独立 Category 字段，类别由 `Detail` 承载 `mandatory` / `optional`——这与随仓测试 `TestAuthorizeMarksOptionalAudit` 断言 `record.Detail == "optional"` 一致。撤销事件由失败的强制义务触发，记录为 `Obligation=<失败义务名>`、`Phase=revoked`、`Detail=mandatory`。

### 4A. 全部义务成功

`Mandatory=[m-authz, m-quota]`、`Optional=[o-notify]`，`outcomes` 全 `true`。结论 `Outcome=Permit`，`Compensations=[]`，`Verdict.Audit` 3 条：

| Seq | Obligation | Phase | Detail（类别） |
---:|---|---|---|
| 1 | m-authz | completed | mandatory |
| 2 | m-quota | completed | mandatory |
| 3 | o-notify | completed | optional |

`Stats={Grants:1 Authorizes:1 Permits:1 Revoked:0 Detached:0 Expired:0 Replayed:0 Compensated:0}`。强制项按声明顺序执行，且全部成功后才执行可选项。

### 4B. 可选义务失败

`m-authz=true`、`m-quota=true`、`o-notify=false`。结论仍是 `Permit`，`Compensations=[]`；审计 3 条，其中失败审计恰好一条：

| Seq | Obligation | Phase | Detail |
---:|---|---|---|
| 1 | m-authz | completed | mandatory |
| 2 | m-quota | completed | mandatory |
| 3 | o-notify | **failed** | **optional** |

`Stats` 中 `Permits=1`、`Revoked=0`、`Compensated=0`：可选义务失败只追加一条 `failed/optional` 审计，放行结论不变，不做补偿。

### 4C. 强制义务失败：逆序补偿队列 + 撤销审计 + 重放

凭证声明 `Mandatory=[m-authz, m-quota, m-watermark]`、`Optional=[o-archive]`；`outcomes={m-authz:true, m-quota:true, m-watermark:false}`（失败后停止，`o-archive` 不执行）。首次 `Authorize` 返回 `(Verdict, nil)`——任务的错误哨兵只覆盖输入/凭证/绑定/重复义务，义务失败通过 `Verdict` 表达：

- `Outcome="Revoked"`，`Reason="mandatory obligation m-watermark failed"`。
- 审计序列共 4 条，严格按「已完成项 → 失败项 → 撤销事件」，`Seq` 连续为 1..4：

| Seq | Obligation | Phase | Detail | 含义 |
|---:|---|---|---|---|
| 1 | m-authz | completed | mandatory | 已完成强制项（完成顺序第 1） |
| 2 | m-quota | completed | mandatory | 已完成强制项（完成顺序第 2） |
| 3 | m-watermark | **failed** | mandatory | 声明顺序第 3 项失败，立即停止 |
| 4 | m-watermark | **revoked** | mandatory | 撤销放行事件（`obligation_binding_gate.go:362`） |

- 补偿队列：已完成项按完成顺序为 `[m-authz, m-quota]`，按完成顺序**逆序**入队，`Verdict.Compensations=[m-quota, m-authz]`（构造见 `obligation_binding_gate.go:354`–`:357`）；`Stats.Compensated=2`、`Stats.Revoked=1`、`Permits=0`。
- 凭证已在绑定通过的临界区内标记消耗；同一请求再次 `Authorize` 返回 `ErrReplayed`，`Token(...).Consumed=true`。第二次判定后计数为 `{Grants:1 Authorizes:2 Permits:0 Revoked:1 Replayed:1 Compensated:2}`，且 `Audits()` 仍为 4 条——重放不追加审计、不重复补偿。

## 五、过期整数刻度边界：t..t+30 与 t+31（必答 4）

判定式为 `g.now > info.ExpiresAt`（`obligation_binding_gate.go:309`），其中 `IssuedAt=t`、`ExpiresAt=t+TTL`、`TTL=30`。因此 `t` 到 `t+30`（含两端）都有效，`t+31` 返回 `ErrExpired`；过期分支只累加 `Expired` 计数并返回，不置位 `Consumed`。

生成器 §3 对每个偏移使用独立网关/凭证（避免成功放行的一次性消耗干扰边界观测），发放时刻 `t=0` 的实测代表点：

| 发放 t | TTL | 判定刻度 | 相对偏移 | `Authorize` 结果 | 凭证 `Consumed` |
|---:|---:|---:|---|---|---|
| 0 | 30 | 0 | t+0 | `nil`（Permit） | `true`（本次成功放行后消耗） |
| 0 | 30 | 30 | t+30 | `nil`（Permit） | `true` |
| 0 | 30 | 31 | t+31 | `ErrExpired`（`expired`） | **`false`（未消耗）** |

穷举偏移 0..31 的结果：偏移 0..30 共 **31 个刻度全部放行**（`boundaryPermits=31`），仅偏移 31 返回过期（`boundaryExpired=1`），且过期凭证 `Consumed=false`。

与随仓编号测试对齐的 `t=100` 实测：`Tick(100)` 后 `Grant` 得到 `IssuedAt=100, ExpiresAt=130`（与 `TestGrantIssuesSequentialTokens` 断言一致）；`Tick(130)` 即 `t+30` → 无错误放行；`Tick(131)` 即 `t+31` → `expired`。另外 `Tick(200)`（远超 `t+30`）→ `ErrExpired`，与 `TestAuthorizeExpiredToken` 一致。

对照漏洞写法：若用 `now >= ExpiresAt`，`t+30` 当天就会被误判过期，合法窗口少一个整数刻度；若把消耗放到过期检查之前、或在失败路径改写 `Consumed`，过期/脱离探测会烧毁凭证。现实现的检查顺序与失败不消耗语义均已覆盖。

## 六、锁、快照延续与副本隔离（硬约束验证）

- **共用一把锁 + 原子临界区**：`ObligationGate.mu`（`obligation_binding_gate.go:126`）是唯一的 `sync.Mutex`，Grant、Authorize、Snapshot、Restore 提交以及 Tick/Now/Token/Tokens/Audits/Stats 全部使用它。`Authorize` 全程持锁，绑定检查（`:315`）、凭证消耗（`:325`）、义务执行与审计追加在同一次加锁内完成。`go run -race ./examples/postmortem` 的并发实验中，32 个 goroutine 同时对同一凭证发起判定（义务均成功）：`Permit=1 Replayed=31 Unexpected=0`，`Stats={Grants:1 Authorizes:32 Permits:1 ... Replayed:31 ...}`，网关审计仅 1 条 `completed`——不可能有两个请求同时通过绑定。
- **快照跨重启延续**：对第四节 4C 的网关 `Snapshot()`（Version=1，含 `Now=20`、1 张 `tk-1` 凭证、4 条审计与全部计数）恢复进全新网关后：4 条审计及末条 `revoked` 保留；计数保留 `Grants=1 Authorizes=2 Revoked=1 Compensated=2 Replayed=1`；凭证 `Consumed=true`、`IssuedAt=20`、`ExpiresAt=50` 保留；在恢复后的网关上再次 `Authorize` 同一凭证仍得到 `ErrReplayed`，一次性状态跨重启延续。恢复后 `Grant` 新凭证编号为 `tk-2`（从快照中的 `tk-1` 续编，不与既有编号碰撞）。
- **恢复失败不覆盖现状**：10 种非法快照——`Version=2`；Token ID 为空；Token ID 重复；Subject/Resource/Action 为空；`ExpiresAt < IssuedAt`；强制列表内义务名重复；强制/可选跨列表义务名重复；审计 `Phase` 为空——全部返回 `ErrInvalidInput`，且恢复后 `Tokens()` 顺序与 `Stats()` 与失败前逐字一致。校验在替换状态前完成（`validateSnapshot`，`obligation_binding_gate.go:437`；`Restore`，`obligation_binding_gate.go:490`，先校验后加锁提交）。
- **读接口返回副本**：`Token` 对 `Mandatory/Optional` 做深拷贝（`cloneTokenInfo`，`obligation_binding_gate.go:178`）；`Tokens`、`Audits` 返回切片副本；`Snapshot` 深拷贝凭证及其义务切片。实验中篡改 `Token()` 返回的义务切片与 `Consumed`、`Tokens()` 的元素、`Audits()` 的记录、`Snapshot()` 中的义务/审计/计数，网关内部状态均不受影响（相关断言全部通过）。

## 七、行为与修复落点对照

| 要求 | 实现位置 |
|---|---|
| `NewObligationGate`：`TTL<=0` → `ErrInvalidInput` | `obligation_binding_gate.go:138` |
| 长度前缀指纹（键/值分别编码） | `obligation_binding_gate.go:150`、`obligation_binding_gate.go:158` |
| Grant 非空/参数键非空/键不重复/义务校验/`tk-N` 递增 | `obligation_binding_gate.go:186`、`obligation_binding_gate.go:210`、`obligation_binding_gate.go:262` |
| 未知/重放/过期/脱离判定与八项计数 | `obligation_binding_gate.go:297`–`:321` |
| 绑定检查 + 消耗 + 义务执行同一锁临界区 | `obligation_binding_gate.go:292`、`obligation_binding_gate.go:325` |
| 强制按序执行、失败逆序补偿、撤销审计序列 | `obligation_binding_gate.go:344`–`:368` |
| 可选后置、失败仅审计、结论仍 Permit | `obligation_binding_gate.go:372`–`:381` |
| Token/Tokens/Audits/Stats 副本语义 | `obligation_binding_gate.go:386`、`:398`、`:405`、`:412` |
| Snapshot Version=1 深拷贝 | `obligation_binding_gate.go:419` |
| Restore 版本/字段校验与原子替换 | `obligation_binding_gate.go:437`、`obligation_binding_gate.go:490` |
| Tick 负数 → `ErrInvalidTick`、Now 读刻度 | `obligation_binding_gate.go:244`、`:255` |

## 八、验证记录

- `go test -count=1 ./...`：`gsb/batch55-go-vuln-23/tests` 包 `ok`，根包与 `examples/postmortem` 无测试文件（编译通过）。
- `go test -race -count=1 ./...`：`tests` 包 15 个用例全部 `PASS`（含 `TestSnapshotRestoreRoundTrip`、`TestAuthorizeExpiredToken`、`TestGrantIssuesSequentialTokens` 等）。
- `go vet ./...` 无输出；`gofmt -l .` 无输出；`go build ./...` 通过。
- `go run -race ./examples/postmortem`：8 个场景输出 `全部复盘场景与不变量校验通过 (CHECK-FAIL=0)`；本报告所有指纹、审计序号、补偿队列、计数与边界结论均取自该程序的实跑输出。

## 九、结论

这单「同一只读凭证换参数开导出」的越权，根因是凭证绑定不完整加上指纹编码有歧义，再被补偿缺失、过期边界和非原子消耗放大成可重复利用的攻击链。落地实现把主体、资源、动作与长度前缀参数指纹四项绑死在一次性凭证上，绑定检查、消耗与义务执行在同一把锁内原子完成；强制义务失败按逆序补偿并留下 completed/failed/revoked 审计，可选失败只审计不拦截；过期按整数闭区间 `[t, t+30]` 判定且失败不消耗凭证；快照与计数可跨重启延续、恢复失败不覆盖现状，读接口全部返回副本。`go test ./...` 全量通过，复盘所需的四组数据均由 `examples/postmortem` 可重复生成。
