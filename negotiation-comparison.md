# TCP 选项协商一页对照（batch55-go-net-16）

实现：`tcp_option_negotiation.go`（包 `task`，核心 `OptionNegotiator`）。所有判定在同一把互斥锁内完成，`ApplyPeer` 一次性产出不可变 `Negotiated`，`Current` / `EffectiveMSS` / `EncodeScale` 只读这份产物。

## 1. MSS：取小 + 钳制后的生效值

规则：`MSS = clamp(min(对端 MSS, 出口 MTU-40), 536, 65495)`；对端不带 MSS（`MSS==0`）直接取 `536`，不用 MTU 推算顶替；`OutboundMTU==0` 时跳过 MTU 项，只按对端值钳制。该值只约束本端发送分片上限。

| 场景 | 对端 MSS | 出口 MTU | `min(peer, MTU-40)` | 生效 `EffectiveMSS` |
| --- | ---: | ---: | ---: | ---: |
| 标准 1500 链路（可见测试默认） | 1460 | 1500 | 1460 | **1460** |
| 小 MTU 专线（`TestApplyPeerNegotiatesMSSWithMTU`） | 1460 | 1400 | 1360 | **1360** |
| 对端通告过小（下限） | 100 | 1500 | 100 → 钳制 | **536** |
| 对端通告过大（上限） | 65535 | 70000 | 65535 → 钳制 | **65495** |
| 对端 SYN 不带 MSS | 0（缺失） | 1500 | 不走 MTU 项 | **536** |
| MTU 未配置 + 对端超大 | 70000 | 0 | 70000 → 钳制 | **65495** |

`Offer()` 里的 MSS 恒为 `cfg.LocalMSS`（本端接收能力），不参与上述收窄。

## 2. 窗口缩放：两侧移位组合

规则：双方都带 WScale（`SynOptions.HasWScale==true`；本地 `Offer` 恒携带 `cfg.LocalWScale`）才启用；生效移位 `min(本地, 对端)` 后封顶 `14`。任一侧缺失则 `ScaleEnabled=false`、移位归零，`EncodeScale` 原样返回窗口——**缺失不等于移位 0**；显式 `WScale=0 + HasWScale=true` 是合法移位 0（等价不缩放）。

| 本地移位 | 对端（携带? / shift） | 启用 | 生效 `WScale` | `EncodeScale(65535)` | `EncodeScale(1000)` |
| --- | --- | --- | ---: | ---: | ---: |
| 7 | 是 / 5（`TestApplyPeerSelectsSmallerWScale`） | 是 | **5** | **2047** | 31 |
| 7 | 是 / 7（`TestEncodeScaleShiftsAdvertisedWindow`） | 是 | **7** | **511** | **7** |
| 15 | 是 / 15（封顶测试） | 是 | min=15 → **14** | 3 | 0 |
| 7 | **否** / 0（缺失） | **否** | 0（关闭） | **65535 原样** | **1000 原样** |
| 7 | 是 / 0（显式零移位） | 是 | **0** | 65535 | 1000 |

## 3. 时间戳与 PAWS：回绕前后两次判定

规则：仅当 `cfg.TimestampWanted && peer.HasTimestamps` 双向声明时 `Timestamps=true`；单侧声明按关闭处理，`CheckTimestamp` 返回 `ErrTimestampsOff`（不计接收/拦截）。门禁用有符号差值 `int32(tsval-last) < 0` 判过期，天然正确处理 uint32 回绕；首值直接入账；相等接受；过期返回 `ErrTimestampStale` 且 `Verdict.Reason=="paws"`，最近有效值保持不变，`Rejected+1`；接受则 `Accepted+1` 并推进最近值。

| 到达 TSval | 相对最近值的有符号差 | 判定 | 错误 / Reason | 最近值变化 |
| --- | ---: | --- | --- | --- |
| 首段 `1000` | 无最近值 | 接受（首值入账） | — | → `1000` |
| 旧段 `900`（`TestCheckTimestampRejectsOlderValue`） | `900-1000 = -100` | **过期拦截** | `ErrTimestampStale` / `paws` | 保持 `1000` |
| 回绕前 `0xFFFFFFF0`（last=`0xFFFFFFE0`） | `+16` | 接受 | — | → `0xFFFFFFF0` |
| **回绕后 `5`**（last=`0xFFFFFFF0`，题目要求点） | `uint32(5-0xFFFFFFF0)=0x15=21`，`int32` 为 **+21** | **视为更新，接受**（不再误判乱序） | — | → `5` |
| 回绕后迟到的 `0xFFFFFFF0`（last=`5`） | `int32(0xFFFFFFF0-5) = -21` | **过期拦截** | `ErrTimestampStale` / `paws` | 保持 `5` |
| 相等 `1000`（`TestCheckTimestampAcceptsEqualValue`） | `0` | 接受（重复段） | — | 不变 |

计数只落在接收侧 `Accepted/Rejected`，过期判定绝不回改协商结果。`Snapshot` 导出 `LastTSval/HaveTSval/LastSeen` 与全部计数，`Restore` 后从上次位置继续（可见 `TestSnapshotRestoreKeepsPawsState`：恢复后 `999` 仍被拒，统计延续为 accepted=1/rejected=1）。

## 4. SACK：两个方向各自放行

SACK 是单向声明、按方向独立生效；`Negotiated.SackOut = 对端 SACKPermitted`（本端可外发），`Negotiated.SackIn = 本端 SACKRequested`（本端可收）。`EnableSack` 是运行时放行开关，初始均为 `false`，`SackDirections()` 返回 `(out, in)`，两方向互不牵连。

| 方向 | 语义 | 放行前置条件（按校验顺序） | 不满足时 | 典型结果 |
| --- | --- | --- | --- | --- |
| `dir=0` | 本端外发 SACK 区块 | ① 对端 SYN 声明 `SACKPermitted`；② 时间戳双向已启用 | ① 不满足 → `ErrSackNotOffered`；② 不满足 → `ErrTimestampsRequired` | 对端声明 SACK 但时间戳仅本地一侧：`EnableSack(0)` 得 `ErrTimestampsRequired`，`SackDirections()=(false, ...)`；时间戳齐备后成功 → `out=true` |
| `dir=1` | 本端接收对端 SACK 区块 | 仅需本端配置 `SACKRequested=true`（`Offer.SACKPermitted` 已声明） | 本端未声明 → `ErrSackNotOffered`；与时间戳、对端声明无关 | 默认配置（本地声明 SACK）：`EnableSack(1)` 成功 → `in=true`；此时 `out` 仍可为 `false` |
| 其它 `dir`（-1、2、3…） | — | — | `ErrInvalidInput` | 不置位任何方向、不计成功次数 |

## 生命周期与持久化约束

- 顺序：`Offer()` 每次调用 `Offers+1` 并置 `offered`；未 Offer 就 `ApplyPeer` → `ErrHandshakeOrder` 且 `Applies` 不增。
- 一次性：`ApplyPeer` 成功后 `applied=true`、`Applies+1`；重复调用返回 `ErrAlreadyApplied` 且返回同一份 `Negotiated`，计数与结果不变。
- 不可变：协商产物在连接生命周期内不再变化；`EnableSack` 只改运行时方向位，不改 `Current()`。
- 快照：`Snapshot()` 版本恒为 `1`，导出 `Config/Negotiated/Applied/LastTSval/HaveTSval/LastSeen/SackOut/SackIn/Offers/Applies/Accepted/Rejected/SackEnables`；`Restore` 仅接受 `Version==1` 且 `Config` 与当前实例逐字段一致的快照（否则返回 `ErrSnapshotVersion` / `ErrSnapshotConfig` 且不改动实例），恢复后 PAWS、计数、SACK 方向均延续。
- 并发：单把 `sync.Mutex` 覆盖全部公开方法，状态先构造后替换，`go test -race` 下 8 goroutine 并发压测无竞争、无半更新。

**对事故现象的对应**：两端各报 MSS/窗口移位 → 现在按取小+钳制与 `min` 移位+封顶 14 收敛，`EncodeScale` 用同一移位编码；时间戳回绕被朴素 `u32` 大小比较误杀 → 改为有符号差值，`0xFFFFFFF0→5` 正常接受、真正迟到的旧段以 `paws` 拦截计数；SACK 按方向声明与独立开关放行，避免跨方向/跨条件误放行。
