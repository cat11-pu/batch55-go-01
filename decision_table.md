# AppArmor 路径策略裁决对照表（batch55-go-sys-02）

实现文件：`apparmor_path_policy.go`（包 `task`，核心类型 `AppArmorPathPolicy`）。
下表所有数值均由实现本身实际运行产生（`go test` 临时核验用例输出，核验后已删除临时测试），并通过 `go test ./...` 与 `go test -race ./...`。

## 一、裁决流水线（加载 → 解析 → 匹配 → 过渡 → 计数）

1. **加载**：`LoadProfile` 空名返回 `ErrInvalidInput`，重名返回 `ErrDuplicateProfile`；`UnloadProfile` 未知返回 `ErrUnknownProfile`。所有状态变更在同一把 `sync.Mutex` 临界区内完成，`IsLoaded`/`Profiles`/`Rules`/`Stats`/`Snapshot` 同样加锁，`Access` 全程持锁扫描，因此并发追加与查询永远读到完整规则表。
2. **解析**：`strings.Fields` 切词，行格式 `allow|deny <以 / 开头的模式> <r|w|x 字母串> [ix|ux|px [-> 目标]]`。动作非 allow/deny、模式不以 `/` 开头、权限含 `r/w/x` 以外字符、过渡组合非法（deny 带过渡、ix/ux 带目标、`px ->` 缺目标、`px 目标` 缺箭头等）一律 `ErrRuleSyntax`，不写入规则表并累加 `SyntaxErrors`。单 profile 规则数达到 `MaxRulesPerProfile`（`<=0` 归一为 64）返回 `ErrRuleLimit`，为硬上限。
3. **路径匹配（固定语义，按段比较）**：
   - 单星号 `*` 只在单个路径段内通配，不跨 `/`，且独占一段时不匹配空段（`/srv/*` 不命中 `/srv/a/b`、`/srv/`、`/srv//x`）。
   - 双星号 `**` 作为独立段可消费零到任意个完整段（`/etc/**` 命中 `/etc/shadow` 与 `/etc/a/b/c`）。
   - 以 `/` 结尾的目录模式只覆盖目录本身与恰好一层直接子项（`/var/log/` 命中 `/var/log`、`/var/log/a`，不命中 `/var/log/a/b`）；只有 `**` 递归到任意深度。
   - 多条 allow 同时命中同一路径与权限时，取模式中字面字符（非 `*` 的 rune）最多者；字面数相同取 `Index` 更大（后追加）者，`Decision.RuleIndex` 指向该规则。
4. **过渡裁决（仅 perm=x 且命中的是胜出 allow）**：`ix` → 放行、`Transition="ix"`、`Target=""`；`ux` → 放行、`Transition="ux"`；`px` 要求目标 profile 已加载，否则拒绝且 `Reason="missing_profile"` 并带回 `Target`，已加载则放行、`Transition="px"`。读写请求即使命中带过渡的规则也只按权限裁决，`Transition` 为空。
5. **优先级与 Reason**：任一权限匹配的 deny 命中即拒绝（`Reason="deny"`），即使有更具体的 allow 同时命中，`Conflicts` 加一；无任何规则模式命中 → `no_match`；模式命中但权限字母不含请求 perm → `missing_perm`；px 目标缺失/未加载 → `missing_profile`。每次 `Access` 落一个放行/拒绝计数，成功返回过渡时 `Transitions` 加一。
6. **持久化**：`Snapshot` 输出 `Version=1` 与深拷贝的 profile/规则表/计数；`Restore` 只接受版本 1（其余 `ErrInvalidInput` 且不改当前状态），恢复后 `Conflicts`、`SyntaxErrors` 等计数与规则表可跨“重启”延续。

## 二、裁决对照表（四项交付内容）

### 1. deny 覆盖更具体的 allow（读 `/etc/shadow`）

同一 `merged` profile 内按序加载：

| RuleIndex | 规则行 | 模式字面字符数 |
| --- | --- | --- |
| 0 | `allow /etc/shadow r` | 11（精确，更具体） |
| 1 | `deny /etc/** r` | 5（递归通配，更宽泛） |

请求 `Access("merged", "/etc/shadow", 'r')` 实际裁决：

```text
Decision{Allowed:false, Action:"deny", RuleIndex:1, Transition:"", Target:"", Reason:"deny"}
Stats: Conflicts = 1, Denies = 1
```

结论：deny 与具体度无关、一律胜出；两条规则同时命中同一路径与权限，记一次冲突。这正是评审事故中“`deny /etc/**`  vs `allow /etc/shadow` 读影子口令竟通过”的正确行为。

### 2. 目录尾斜杠 vs 双星号（两层路径差别）

用两个各自只含一条规则的隔离 profile 做端到端 `Access(..., 'r')`：

| 请求路径 | `allow /var/log/ r`（尾斜杠目录模式） | `allow /var/log/** r`（双星号递归） |
| --- | --- | --- |
| `/var/log`（目录本身） | 放行，`Reason=allow`，RuleIndex=0 | 放行，`Reason=allow`，RuleIndex=0（`**` 零层） |
| `/var/log/a`（一层直接子项） | 放行，`Reason=allow`，RuleIndex=0 | 放行，`Reason=allow`，RuleIndex=0 |
| `/var/log/a/b`（两层路径） | **拒绝，`Reason=no_match`**（尾斜杠不递归） | **放行，`Reason=allow`**，RuleIndex=0 |
| `/var/log/a/b/c`（三层路径） | **拒绝，`Reason=no_match`** | **放行，`Reason=allow`** |

在合并的 5 规则 profile 中，`/var/log/a` 同时命中 idx2 `/var/log/` 与 idx3 `/var/log/**`（字面分均为 9，平局），按“同字面数取后追加”胜出者为 idx3；`/var/log/a/b` 仅 idx3 命中，RuleIndex=3 放行。这复现并修正了“`allow /var/log/` 被当成递归规则”的事故。

### 3. px 目标缺失时的 Reason

| 规则行 | 目标状态 | `Access(..., path, 'x')` 裁决 |
| --- | --- | --- |
| `allow /usr/bin/tool x px -> ghost` | `ghost` 未加载 | `Allowed=false, RuleIndex=0, Reason="missing_profile", Target="ghost"` |
| `allow /usr/bin/bare x px`（裸 px） | 无目标 | `Allowed=false, Reason="missing_profile", Target=""` |
| `allow /usr/bin/ok x px -> kid` | `kid` 已加载 | `Allowed=true, Reason="allow", Transition="px", Target="kid"`，`Transitions` +1 |
| `allow /bin/okpx x px -> child`，随后 `UnloadProfile("child")` | 目标运行期被卸载 | `Allowed=false, Reason="missing_profile", Target="child"` |

ix/ux 对照：`allow /bin/foo x ix` → `Allowed=true, Transition="ix", Target=""`；`allow /bin/bar x ux` → `Transition="ux"`；`allow /bin/baz rwx ux` 对 `r`/`w` 请求只返回 `Allowed=true` 且 `Transition=""`，对 `x` 才返回 `ux`。

### 4. 5 条规则加载后的 Conflicts 与 SyntaxErrors

评审合并批次恰好加载以下 5 条规则到 `merged`（另加载空的 `child` 作为 px 目标）：

```text
0  allow /etc/shadow r
1  deny /etc/** r
2  allow /var/log/ r
3  allow /var/log/** r
4  allow /usr/bin/audit x px -> child
```

依次执行：`/etc/shadow` r（场景1 冲突拒绝）、`/var/log/a` r（allow idx3）、`/var/log/a/b` r（allow idx3）、`/usr/bin/audit` x（px→child 放行）。随后 `Stats()` 实际输出：

```text
Profiles=2  Rules=5  Allows=3  Denies=1  Conflicts=1  Transitions=1  SyntaxErrors=0
```

**即：5 条规则全部合法加载后，`Conflicts = 1`，`SyntaxErrors = 0`。**

对照批次（仓库自带语法测试中的 5 条非法行，逐条 `AppendRule`）：

```text
permit /etc r                 # 动作非法
allow etc r                   # 模式不以 / 开头
allow /etc q                  # 权限字符非法
deny /etc r ix                # deny 不允许过渡
allow /etc r px ->            # px -> 缺目标
```

结果：5 条全部返回 `ErrRuleSyntax`、规则表 `Rules=0`、`Stats().SyntaxErrors = 5`、`Conflicts = 0`。

## 三、自查结果

- `gofmt -l .`：无输出（格式干净）。
- `go vet ./...`：通过。
- `go build ./...`：通过，仅使用标准库，`go.mod` 无新增依赖。
- `go test ./... -count=1`：`tests` 包 15 条用例全部 `PASS`（覆盖加载/去重、语法、上限、精确/glob 匹配、no_match/missing_perm、deny、最具体与平局、ix/px、快照往返与版本校验）。
- `go test ./... -race -count=1`：根包与 `tests` 包均 `ok`；另用临时并发核验（8 写协程各追加 200 条 + 4 读协程持续 `Access/Stats/Snapshot`）在 `-race` 下无数据竞争，追加后规则数精确等于 1600，无半条规则。
- 快照延续核验：制造 `Conflicts=1、SyntaxErrors=1、Allows=1、Denies=1、Rules=3` 后 `Snapshot → 新策略 Restore`，计数与规则表完整恢复，恢复后再裁决冲突使 `Conflicts` 续增为 2；篡改快照/恢复入参均不影响策略内部状态（深拷贝）；版本 `0/2/99/-1` 均返回 `ErrInvalidInput` 且不改状态。
