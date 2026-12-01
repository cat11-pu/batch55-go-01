# 段编译核对单（batch55-go-gfx-07 · EarlyZSegment）

场景：手机帧抓帧中同一套场景仅调换绘制提交顺序，early-Z 命中率与深度预通道开关随之漂移；本单用一个同时覆盖同键合并、写开关分段、四类尾部原因与深度模拟的通道，核对 `early_z_state_compiler.go` 的编译结果。

- 模块：`gsb/batch55-go-gfx-07`，包名 `task`，核心类型 `EarlyZSegment`
- 复现命令：`go test ./...`（15 条用例全部 PASS）；`go run ./cmd/segment_checklist` 重新生成本单全部数值
- 场景配置：`SegmentConfig{MaxDraws: 0, ClearDepth: 1.00}`；`MaxDraws=0` 表示不限制条数，`ClearDepth=0` 按 1 处理（本场景显式给 1）

## 一、提交序列（Submit 序号即稳定排序的并列依据）

| 序号 | Draw ID | Depth | DepthTest | DepthWrite | DepthFunc | AlphaTest | Discard | Blend | 归类原因 | 角色 |
|---:|---|---:|:---:|:---:|---|:---:|:---:|:---:|---|---|
| 0 | `ew-far` | 0.80 | 是 | 是 | `less` | 否 | 否 | 否 | `ok` | 同键 K1（less+写）远端成员，提交序号 0 |
| 1 | `tail-alpha` | 0.20 | 是 | 是 | `less` | 是 | 否 | 否 | `alpha` | 尾部：alpha 测试开启 |
| 2 | `ew-nw-near` | 0.15 | 是 | 否 | `less` | 否 | 否 | 否 | `ok` | 同键 K2（less+写关）近端成员 |
| 3 | `ew-near` | 0.30 | 是 | 是 | `less` | 否 | 否 | 否 | `ok` | 同键 K1（less+写）近端成员 |
| 4 | `tail-blend` | 0.90 | 是 | 是 | `less` | 否 | 否 | 是 | `blend` | 尾部：混合开启 |
| 5 | `ew-nw-mid` | 0.45 | 是 | 否 | `less` | 否 | 否 | 否 | `ok` | 同键 K2（less+写关）中端成员 |
| 6 | `ew-mid` | 0.50 | 是 | 是 | `less` | 否 | 否 | 否 | `ok` | 同键 K1（less+写）中端成员 |
| 7 | `tail-notest` | 0.35 | 否 | 是 | `less` | 否 | 否 | 否 | `no-depth-test` | 尾部：关闭深度测试（仍写深度） |
| 8 | `tail-discard` | 0.60 | 是 | 是 | `less` | 否 | 是 | 否 | `alpha` | 尾部：discard 开启（归 alpha 原因） |
| 9 | `el-lequal` | 0.25 | 是 | 是 | `lequal` | 否 | 否 | 否 | `ok` | 独立键 K3（lequal+写） |

校验：空 ID / 深度越界或非有限 / 未知深度函数均返回 `ErrInvalidInput`；重复 ID 返回 `ErrDuplicateDraw`；超过 `MaxDraws` 返回 `ErrCapacityExceeded` 且被拒绘制不进入任何段。

## 二、同键合并段：成员与段内深度序

早段合格条件：`DepthTest=true` 且 `AlphaTest=false` 且 `Discard=false` 且 `Blend=false`。段键为 `(DepthFunc, DepthWrite)`；同键绘制即使被尾部绘制隔开（如 `ew-far`(序号0) 与 `ew-near`(序号3)、`ew-mid`(序号6) 之间夹着序号 1/4 的尾部），仍全局合并为同一段。

### 段 0：键 `{DepthFunc=less, DepthWrite=false}`，MinDepth=0.15

| 段内位置 | Draw ID | Depth | 提交序号 | 排序依据 |
|---:|---|---:|---:|---|
| 0 | `ew-nw-near` | 0.15 | 2 | 深度升序 |
| 1 | `ew-nw-mid` | 0.45 | 5 | 深度升序 |

### 段 1：键 `{DepthFunc=lequal, DepthWrite=true}`，MinDepth=0.25

| 段内位置 | Draw ID | Depth | 提交序号 | 排序依据 |
|---:|---|---:|---:|---|
| 0 | `el-lequal` | 0.25 | 9 | 深度升序 |

### 段 2：键 `{DepthFunc=less, DepthWrite=true}`，MinDepth=0.30

| 段内位置 | Draw ID | Depth | 提交序号 | 排序依据 |
|---:|---|---:|---:|---|
| 0 | `ew-near` | 0.30 | 3 | 深度升序 |
| 1 | `ew-mid` | 0.50 | 6 | 深度升序 |
| 2 | `ew-far` | 0.80 | 0 | 深度升序 |

段内顺序结论：K1（`less`+写）提交序为 `ew-far(0.80, #0)` → `ew-near(0.30, #3)` → `ew-mid(0.50, #6)`，编译后段内为 **`ew-near`(0.30) → `ew-mid`(0.50) → `ew-far`(0.80)**，按深度从小到大；不按 ID 或材质键。

## 三、写开关不同形成的两个段

`ew-nw-near`/`ew-nw-mid` 与 `ew-far`/`ew-near`/`ew-mid` 的测试函数同为 `less`，但 `DepthWrite` 分别为 `false` 与 `true`，段键不同，因此形成**两个独立段**：写关段测试照常参与、只是不更新深度缓冲，绝不能并入写深度段。

| 段序 | 段键 | 成员（段内序） | MinDepth | 该段最早提交序号 |
|---:|---|---|---:|---:|
| 0 | `{less, write=false}` | `ew-nw-near`(0.15) → `ew-nw-mid`(0.45) | 0.15 | 2 |
| 1 | `{lequal, write=true}` | `el-lequal`(0.25) | 0.25 | 9 |
| 2 | `{less, write=true}` | `ew-near`(0.30) → `ew-mid`(0.50) → `ew-far`(0.80) | 0.30 | 0 |

段间排序规则：先按段内最小深度升序；最小深度相同再按该段最早提交序号。本场景段序为 **S0 `{less,write=false}` MinDepth=0.15 → S1 `{lequal,write=true}` MinDepth=0.25 → S2 `{less,write=true}` MinDepth=0.30**；K1 虽含最早提交的 `ew-far`（序号 0），但其最小深度 0.30 更大，故排在最后。

## 四、尾部绘制的排列

所有不合格绘制统一追加在全部早段之后，保持彼此提交次序，不做深度排序，也绝不插回早段之间。

| 尾部位置 | 提交序号 | Draw ID | Depth | 原因 | 触发条件 |
|---:|---:|---|---:|---|---|
| 0 | 1 | `tail-alpha` | 0.20 | `alpha` | `alpha`：AlphaTest=true |
| 1 | 4 | `tail-blend` | 0.90 | `blend` | `blend`：Blend=true |
| 2 | 7 | `tail-notest` | 0.35 | `no-depth-test` | `no-depth-test`：DepthTest=false |
| 3 | 8 | `tail-discard` | 0.60 | `alpha` | `alpha`：Discard=true（原因枚举仅四值，discard 与 alpha test 同归片元丢弃类） |

尾部序列实测：`[tail-alpha, tail-blend, tail-notest, tail-discard]`；与提交序号 1 → 4 → 7 → 8 的相对次序完全一致。

## 五、Explain 归类与位置核对

`Segment` 为计划中的段下标（尾部固定 `-1`），`Position` 为段内/尾部的 0-based 位置，`Reason` 取 `ok`/`alpha`/`blend`/`no-depth-test`。

| Draw ID | Early | Segment | Position | Reason |
|---|:---:|---:|---:|---|
| `ew-far` | 是 | 2 | 2 | `ok` |
| `tail-alpha` | 否 | -1 | 0 | `alpha` |
| `ew-nw-near` | 是 | 0 | 0 | `ok` |
| `ew-near` | 是 | 2 | 0 | `ok` |
| `tail-blend` | 否 | -1 | 1 | `blend` |
| `ew-nw-mid` | 是 | 0 | 1 | `ok` |
| `ew-mid` | 是 | 2 | 1 | `ok` |
| `tail-notest` | 否 | -1 | 2 | `no-depth-test` |
| `tail-discard` | 否 | -1 | 3 | `alpha` |
| `el-lequal` | 是 | 1 | 0 | `ok` |

查询不存在的 ID 返回 `ErrUnknownDraw`。

## 六、单像素深度复核：一次编译前后的最终像素深度

深度缓冲初值 `ClearDepth=1.00`。`Simulate()` 严格按**编译后顺序**（段序 + 段内深度序 + 尾部提交序）在单个像素上执行测试与写入；`never` 恒不通过、`always` 恒通过、测试未通过不写深度。

### 6.1 编译后（`Compile` 计划顺序，即分段提交顺序）逐步轨迹

| 步 | 执行来源 | Draw ID | 深度 | 函数 | 开测试 | 写深度 | 测试结果 | 写后深度 |
|---:|---|---|---:|---|:---:|:---:|---|---:|
| 1 | 段 0 · less/write=false | `ew-nw-near` | 0.15 | `less` | 是 | 否 | 通过 | 1.00 |
| 2 | 段 0 · less/write=false | `ew-nw-mid` | 0.45 | `less` | 是 | 否 | 通过 | 1.00 |
| 3 | 段 1 · lequal/write=true | `el-lequal` | 0.25 | `lequal` | 是 | 是 | 通过 | 0.25 |
| 4 | 段 2 · less/write=true | `ew-near` | 0.30 | `less` | 是 | 是 | 不通过 | 0.25 |
| 5 | 段 2 · less/write=true | `ew-mid` | 0.50 | `less` | 是 | 是 | 不通过 | 0.25 |
| 6 | 段 2 · less/write=true | `ew-far` | 0.80 | `less` | 是 | 是 | 不通过 | 0.25 |
| 7 | 尾部 | `tail-alpha` | 0.20 | `less` | 是 | 是 | 通过 | 0.20 |
| 8 | 尾部 | `tail-blend` | 0.90 | `less` | 是 | 是 | 不通过 | 0.20 |
| 9 | 尾部 | `tail-notest` | 0.35 | `less` | 否 | 是 | 通过 | 0.35 |
| 10 | 尾部 | `tail-discard` | 0.60 | `less` | 是 | 是 | 不通过 | 0.35 |

**编译后最终像素深度：`Simulate() = 0.35`**（轨迹末值一致；快照恢复实例 `Simulate() = 0.35`）。

关键落点：写关段 S0 两次测试都通过但不写缓冲，深度保持 1.00；S1 `el-lequal` 写入 0.25 后，S2 中 0.30/0.50/0.80 的 `less` 测试全部失败；尾部 `tail-alpha` 以 0.20 通过并写入 0.20，`tail-notest` 关闭测试直接以 0.35 写入，成为最终深度；`tail-blend`、`tail-discard` 随后测试失败不再改写。

### 6.2 编译前（原始 Submit 序列直接模拟，未分段重排）

| 步 | Draw ID | 深度 | 函数 | 测试结果 | 写深度 | 写后深度 |
|---:|---|---:|---|---|:---:|---:|
| 1 | `ew-far` | 0.80 | `less` | 通过 | 写入 | 0.80 |
| 2 | `tail-alpha` | 0.20 | `less` | 通过 | 写入 | 0.20 |
| 3 | `ew-nw-near` | 0.15 | `less` | 通过 | 不写 | 0.20 |
| 4 | `ew-near` | 0.30 | `less` | 不通过 | 写入 | 0.20 |
| 5 | `tail-blend` | 0.90 | `less` | 不通过 | 写入 | 0.20 |
| 6 | `ew-nw-mid` | 0.45 | `less` | 不通过 | 不写 | 0.20 |
| 7 | `ew-mid` | 0.50 | `less` | 不通过 | 写入 | 0.20 |
| 8 | `tail-notest` | 0.35 | `less` | 通过 | 写入 | 0.35 |
| 9 | `tail-discard` | 0.60 | `less` | 不通过 | 写入 | 0.35 |
| 10 | `el-lequal` | 0.25 | `lequal` | 通过 | 写入 | 0.25 |

**编译前（提交序）最终像素深度：`0.25`**。与编译后的 `0.35` 不同：编译器把早段按深度/段键规范化后，写关段不污染缓冲、同键近远次序固定、尾部统一后置，最终由尾部无深度测试的 `tail-notest`(0.35) 落值。这正对应抓帧现象：提交顺序/分段状态不稳定时，early-Z 命中率与深度通道行为随之漂移；编译为纯函数段计划后，同一提交序列得到逐字段相同的段序与深度结果。

## 七、纯函数、幂等、快照与并列次序复核

- 连续两次 `Compile()` 结果 `reflect.DeepEqual`：**是**（编译不改变提交内容）。
- `Snapshot()` 版本号 = **1**，提交序列条数 = **10**；在全新实例上 `Restore` 后重新 `Compile`，与快照前计划逐字段相同：**是**。
- `Restore(SegmentState{Version: 2})` 返回 `ErrInvalidState`（由 `tests` 中 `TestSnapshotRestore` 覆盖）；版本一且内容合法才恢复。
- `Reset()` 后 `Count()==0`、`Stats()` 全零；新提交会使旧计划失效，`Plan()` 始终按当前序列重编译。
- 零初值归一：`SegmentConfig{ClearDepth: 0}` 下 `greater` 绘制深度 0.90 相对初值 1 不通过，`Simulate()` = **1.00**（证明零按一处理）。
- 并列次序微场景（同为 MinDepth=0.40）：提交 `z-tie-first`(#0)、`a-tie-second`(#1) 同为 `less+写`，再提交 `m-lequal-same-min`(#2) 为 `lequal+写`；编译段序为 `[z-tie-first < a-tie-second] -> [m-lequal-same-min]`——段内同深度按提交序号保留 `z-tie-first` 在 `a-tie-second` 前（不按 ID 字典序），段间 MinDepth 相同按最早序号，`less` 段(#0) 先于 `lequal` 段(#2)。

## 八、自查结果

命令 `go test ./...`（Go 1.23.4）：根包 `gsb/batch55-go-gfx-07` 无测试文件，`gsb/batch55-go-gfx-07/tests` 的 15 条用例全部 PASS；`go test -race ./...` 通过；`go vet ./...` 无告警；`gofmt -l` 无输出。

| # | 用例 | 结果 |
|---:|---|:---:|
| 1 | `TestSubmitRejectsEmptyID` | ✅ PASS |
| 2 | `TestSubmitRejectsDuplicateID` | ✅ PASS |
| 3 | `TestSubmitRejectsUnknownDepthFunc` | ✅ PASS |
| 4 | `TestSubmitRejectsDepthOutOfRange` | ✅ PASS |
| 5 | `TestSubmitEnforcesCapacity` | ✅ PASS |
| 6 | `TestCompileMergesSameKey` | ✅ PASS |
| 7 | `TestCompileSeparatesDifferentFuncs` | ✅ PASS |
| 8 | `TestCompileSortsByDepth` | ✅ PASS |
| 9 | `TestTailCollectsAlphaAndBlend` | ✅ PASS |
| 10 | `TestNoDepthTestGoesTail` | ✅ PASS |
| 11 | `TestSimulateWritesNearerDepth` | ✅ PASS |
| 12 | `TestSimulateRespectsDepthFunc` | ✅ PASS |
| 13 | `TestExplainAlphaDraw` | ✅ PASS |
| 14 | `TestCompileIdempotentAndInvalidatedBySubmit` | ✅ PASS |
| 15 | `TestSnapshotRestore` | ✅ PASS |

硬约束落实：`Submit/Compile/Plan/Tail/Explain/Simulate/Reset/Stats/Snapshot/Restore` 全部经同一把 `sync.Mutex` 串行；编译在锁内从提交序列纯函数式重建计划，编译期间提交无法改动序列；快照恢复后重编译的段序与尾部次序与快照前一致。
