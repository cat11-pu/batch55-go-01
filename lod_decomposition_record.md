# LOD 分解记录（lod_level_blender）

- 模块：`gsb/batch55-go-gfx-10`（`lod_level_blender.go`，包 `task`，核心类型 `LodBlend`）
- 基准配置：`LodConfig{BaseWidth: 10, BaseHeight: 6, MaxLevel: 3, Bias: 0}`
- 坐标约定：UV 分量 ∈ [0,1]；第 k 层尺寸 = `(BaseWidth >> k, BaseHeight >> k)`，移位后小于 1 按 1；纹素坐标 `Texel = UV * 该层尺寸 - 0.5`（纹素中心基准）
- 分解顺序：`有效 LOD = lod + Bias`（偏置只加一次）→ 钳制到 `[0, MaxLevel]` → `Level = floor(有效 LOD)`，`frac = 有效 LOD - Level` → 权重对 `[1-frac, frac]`（低层、高层）

## 记录一：带小数的分解（层号与权重对）

输入：`Resolve(lod = 1.5, uv = UV{U: 0.5, V: 0.5})`

| 项 | 值 |
| --- | --- |
| 有效 LOD（加偏置后） | 1.5（未触发钳制） |
| 层号 `Level` | **1**（`floor(1.5)`） |
| 小数部分 `frac` | 0.5 |
| 权重对 `Weights`（低层 Level1，高层 Level2） | **`[0.5, 0.5]`** |
| 下一层 `NextLevel` | **2** |
| `Clamped` | false |
| 本层纹素坐标 `Texel`（Level1，尺寸 5×3） | **`UV{U: 2.0, V: 1.0}`**（`0.5*5-0.5`，`0.5*3-0.5`） |
| 下一层纹素坐标 `NextTexel`（Level2，尺寸 2×1） | `UV{U: 0.5, V: 0.0}`（`0.5*2-0.5`，`0.5*1-0.5`） |

旁证：`Weights(2.25) = [0.75, 0.25]`（Level 2），`Weights(2.8) = [0.2, 0.8]`（Level 2）；所有抽样权重对之和在浮点容差内恒为 1。

## 记录二：钳到末级（层号与下一层取值）

输入：`Resolve(lod = 5.0, uv = UV{U: 0.5, V: 0.5})`（`MaxLevel = 3`）

| 项 | 值 |
| --- | --- |
| 有效 LOD | 5.0 → 超出最大层号，钳制为 3 |
| `Clamped` | **true** |
| 层号 `Level` | **3（末级）** |
| 小数部分 | 0（钳制落点恰为 `MaxLevel`） |
| 权重对 | **`[1.0, 0.0]`**（收成只采一层） |
| 下一层 `NextLevel` | **3**（等于层号，不再取不存在的 Level 4） |
| `Texel` / `NextTexel`（Level3 尺寸 `10>>3=1`、`6>>3=0→1`，即 1×1） | `UV{U: 0.0, V: 0.0}` / `UV{U: 0.0, V: 0.0}` |

向下钳制对照：`Resolve(-1, uv)` → `Level = 0`、`NextLevel = 0`、`Clamped = true`、权重 `[1,0]`；恰好落在边界 `Resolve(3.0, uv)` 与 `Resolve(0.0, uv)` 时 `Clamped = false`（未发生钳制），同样收成单层。

## 记录三：两层尺寸不同时同一 UV 的两个纹素坐标

同一 `uv = UV{U: 0.5, V: 0.5}`，按各层自己的宽高换算：

| 层 | 该层尺寸 | 纹素坐标 `TexelCoord` |
| --- | --- | --- |
| Level 0 | 10 × 6 | **`UV{U: 4.5, V: 2.5}`** |
| Level 1 | 5 × 3 | **`UV{U: 2.0, V: 1.0}`** |
| Level 2（链参考） | 2 × 1 | `UV{U: 0.5, V: 0.0}` |
| Level 3（链参考） | 1 × 1 | `UV{U: 0.0, V: 0.0}` |

两个要求的坐标即 **Level 0 的 `(4.5, 2.5)` 与 Level 1 的 `(2.0, 1.0)`**。

## 基础贴图换尺寸的对照（偏色带移位根因）

把基础贴图从 10×6 换成同比例（5:3）的 20×12，同一 `uv=(0.5,0.5)`：

| 配置 | Level 0 尺寸 / 坐标 | Level 1 尺寸 / 坐标 |
| --- | --- | --- |
| 旧基础 10×6 | 10×6 → `(4.5, 2.5)` | 5×3 → `(2.0, 1.0)` |
| 新基础 20×12 | 20×12 → `(9.5, 5.5)` | 10×6 → `(4.5, 2.5)` |

若分解/采样错误地用基础层尺寸套所有层，Level 1 会算成 `uv*(10,6)-0.5 = (4.5, 2.5)`，而正确值是按 Level 1 自身 5×3 得到的 `(2.0, 1.0)`；换用 20×12 基础后这个错位坐标又整体挪动——权重数字（只依赖 LOD 与偏置）保持不变，与“权重没错、偏色带跟着尺寸挪位置”的现象完全吻合。修复后 `Resolve` 的 `Texel` 与 `NextTexel` 分别用本层、下一层自己的 `LevelSize` 计算，且与层号、权重来自同一次分解。

## 实现与自查

- 全部行为落在 `lod_level_blender.go`：配置校验（宽高 ≤ 0、`MaxLevel < 0`、偏置非有限 → 查询入口 `ErrInvalidConfig`）；LOD/UV 校验（`NaN/±Inf` → `ErrInvalidInput`，UV 分量越界或 NaN → `ErrInvalidUV`）；层号越界 → `ErrInvalidLevel`；快照仅接受 `Version == 1` 且内容合法，否则 `ErrInvalidState`。
- 并发：`sync.RWMutex` 保护配置与计数；`Resolve`/`Reset`/`SetBias`/`SetMaxLevel`/`Restore` 持写锁，`Weights`/`LevelSize`/`TexelCoord`/`Stats`/`Snapshot`/`Levels` 持读锁；分解只使用局部快照与局部变量，查询间不共享中间状态，调整与查询互斥。
- 计数：仅成功的 `Resolve` 累计 `Stats.Resolves`，钳制结果累计 `Stats.Clamped`；`Reset` 是唯一清零入口，`Restore` 不动计数。
- 自查命令与结果：

```bash
go test ./...            # 15/15 用例全部 PASS（gsb/batch55-go-gfx-10/tests）
go test -race ./... -count=3
go vet ./...
gofmt -l .               # 无输出
```

记录中的数值由本地临时驱动程序通过公开 API `NewLodBlend/Resolve/TexelCoord/LevelSize` 实跑打印得到，未按用例输入写死；另以 32 goroutine × 200 次混合查询/调整的 `-race` 压力、重复查询逐字段 `reflect.DeepEqual`、快照恢复前后 `LodSample` 全字段相等做了补验。
