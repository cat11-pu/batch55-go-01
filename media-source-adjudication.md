# RTP SSRC 媒体源裁决记录（batch55-go-net-22）

实现文件：`rtp_ssrc_admission.go`（包 `task`，核心类型 `SsrcAdmission`）。
记录生成器：`artifacts/media_record_gen/main.go`，直接调用公开 API，所有关键结论均带断言；运行 `go run ./artifacts/media_record_gen` 输出 `MEDIA_SOURCE_RECORD_OK`。

统一使用默认配置：墓碑时长 `30s`、会话空闲超时 `60s`。时间基准 `t0=time.Unix(1700000000,0)`，对应 `2023-11-14T22:13:20Z` / `2023-11-15 06:13:20 CST`。下表时间均为 CST。

## 交付结论

| 交付问题 | 实测裁决 | 关键计数 / 结果 |
| --- | --- | --- |
| 端点正确但 SSRC 未登记 | `unknown_ssrc`，丢弃且不转发 | `Stats.UnknownSsrc = 1`；该包只落这一个分类，`Forwarded = 0` |
| 两个会话争用同一 SSRC | 后登记会话 `cam-outside-corridor` 整次失败 | `errors.Is(err, ErrSsrcInUse) = true`；原属主仍为 `cam-building-a`；原会话随后合法包 `forwarded`，累计 `Stats.Forwarded = 1` |
| 注销后第 29 秒迟到包 | `tombstoned`，按已回收会话丢弃 | `Tombstoned = 1`；不恢复会话、不允许复用 SSRC |
| 注销后第 31 秒迟到包 | 墓碑到期清理后判 `session_unknown` | `SessionUnknown = 1`；同刻新登记可使用原 SSRC |

## 时序与实测记录

### 1. 正确源端点 + 未登记 SSRC

先在 `06:13:20` 登记合法楼内通道：

```text
sessionID      = cam-building-a
endpoint       = 10.10.20.11:5004
SSRCs          = [0x11223344] (287454020)
payloadTypes   = [96]
LastSeen       = 2023-11-15 06:13:20 CST
```

`06:13:21` 到达一个源端点完全正确、但 SSRC 属于注入集合的包：

```text
RTPPacket{Endpoint: "10.10.20.11:5004", SSRC: 0x99887766, PayloadType: 96}
```

实际报告：

```text
RTPReport{
  Verdict:   "unknown_ssrc",
  Session:   "cam-building-a",
  Endpoint:  "10.10.20.11:5004",
  SSRC:      2575857510,
  Forwarded: false,
}
```

裁决顺序为“端点命中活动会话 → SSRC 必须在该会话集合 → 载荷类型必须命中”。因此不能因为源地址正确就放行；本次仅增加 `UnknownSsrc=1`，不刷新 `LastSeen`。

### 2. 两个会话争用同一 SSRC

`06:13:22`，第三方来源尝试登记同一只 SSRC：

```text
Bind(
  sessionID     = "cam-outside-corridor",
  endpoint      = "10.10.99.99:5004",
  ssrcs         = [0x11223344],
  payloadTypes  = [96],
  now           = 06:13:22,
)
```

实际错误（`errors.Is` 命中哨兵）：

```text
ssrc in use: ssrc 287454020 is owned by session "cam-building-a"
ErrSsrcInUse = "ssrc in use"
```

失败后账本状态保持不变：

```text
Owner(0x11223344)              = ("cam-building-a", true)
Lookup("cam-outside-corridor") = (Session{}, false)
Sessions()                     = ["cam-building-a"]
Stats.Binds                    = 1
Stats.BindRejected             = 1
```

`06:13:23` 原会话发送三项全部命中的包：

```text
RTPPacket{Endpoint: "10.10.20.11:5004", SSRC: 0x11223344, PayloadType: 96}
RTPReport.Verdict = "forwarded"
RTPReport.Forwarded = true
Stats.Forwarded = 1
Lookup("cam-building-a").LastSeen = 2023-11-15 06:13:23 CST
```

这证明冲突登记是整次原子失败：新会话不会覆盖 SSRC 归属，原会话的登记集合、转发能力和活跃时间更新均不受影响。

### 3. 注销后第 29 秒与第 31 秒对照

为避免空闲超时干扰，注销发生在 `06:23:20`（初始登记后 10 分钟，且原会话在 `06:13:23` 成功转发过）：

```text
Revoke("cam-building-a", 06:23:20) = nil
Tombstone.Session   = "cam-building-a"
Tombstone.Endpoint  = "10.10.20.11:5004"
Tombstone.SSRCs     = [0x11223344]
Tombstone.RevokedAt = 06:23:20 CST
Tombstone.ExpiresAt = 06:23:50 CST
```

两个迟到包使用与原会话完全相同的端点、SSRC 和载荷类型：

| 到达时刻 (CST) | 距注销 | 相对于 `ExpiresAt=06:23:50` | 实际裁决 | 报告 Session | 计数变化 | 状态效果 |
| --- | ---: | --- | --- | --- | --- | --- |
| `2023-11-15 06:23:49` | `+29s` | 仍在有效期内 | **`tombstoned`** | `cam-building-a` | `Tombstoned +1` | 包丢弃；不重建会话；同 SSRC 新登记仍返回 `ErrSsrcInUse` |
| `2023-11-15 06:23:51` | `+31s` | 已过期 1 秒，读取路径统一清理 | **`session_unknown`** | `""` | `SessionUnknown +1` | 墓碑已删除；旧包不再按墓碑丢弃；SSRC 释放 |

边界判定采用 `now.Before(Tombstone.ExpiresAt)`：到达时刻等于截止时刻即视为到期并清理；题目要求的 29 秒/31 秒分别位于窗口内侧和外侧。

在 `06:23:51` 的清理完成后，立即执行对照登记：

```text
Bind("cam-building-a-r2", "10.10.20.11:5004", [0x11223344], [96], 06:23:51) = nil
Owner(0x11223344) = ("cam-building-a-r2", true)
```

这验证墓碑到期后，读取路径清理与写入路径归属释放均在同一把锁保护的账本状态上完成。

## 同一账本最终计数

生成器在上述完整时序末尾读取 `Stats()`：

```text
RTPStats{
  Binds:           2, // 初始合法登记 1 次；墓碑到期后的对照重登记 1 次
  BindRejected:    1, // 同 SSRC 争用失败
  Rtps:            4, // unknown_ssrc、原会话转发、29s 迟到、31s 迟到
  Forwarded:       1,
  UnknownSsrc:     1,
  PayloadRejected: 0,
  Tombstoned:      1,
  SessionUnknown:  1,
  Revokes:         1,
  Expired:         0,
}
```

每个到达包只落入一个分类：成功包同时累计 `Rtps` 与 `Forwarded`；丢弃包只增加对应的 `UnknownSsrc`、`PayloadRejected`、`Tombstoned` 或 `SessionUnknown`。

## 实现与验收对应

- 单一 `sync.Mutex` 串行化 `Bind`、`OnRTP`、`Revoke`、`Expire` 及所有视图；SSRC 活动归属检查、会话删除、墓碑追加和计数更新均在同一临界区完成，见 `rtp_ssrc_admission.go:139`、`rtp_ssrc_admission.go:197`、`rtp_ssrc_admission.go:226`、`rtp_ssrc_admission.go:320`。
- `Bind` 先完整校验并预检查会话号、端点、活动端点、活动 SSRC 与有效墓碑 SSRC，全部通过后才写入；失败不会产生部分登记，见 `rtp_ssrc_admission.go:139`。
- `OnRTP` 按“活动端点 → SSRC 集合 → 载荷类型集合”短路裁决，只有三项命中才更新 `LastSeen` 并转发，见 `rtp_ssrc_admission.go:226`。
- 墓碑按传入 `now` 判定，`OnRTP`、`Bind`、`Revoke`、`SetPayloadTypes`、`Expire` 和 `Tombstones` 都会统一清理到期记录，见 `rtp_ssrc_admission.go:512`。
- `Sessions` 按字典序返回；`Lookup`、`Owner`、`Stats`、`Snapshot` 和 `Tombstones` 返回拷贝或值，调用方无法改写内部账本，见 `rtp_ssrc_admission.go:274`、`rtp_ssrc_admission.go:354`、`rtp_ssrc_admission.go:376`、`rtp_ssrc_admission.go:396`。
- `Snapshot` 固定 `Version=1` 并深拷贝会话、墓碑和计数；`Restore` 仅接受版本 1，校验会话号、主机:端口、非零且不重复 SSRC、合法载荷类型及跨记录归属冲突，失败时不替换当前账本；恢复保留原始 `LastSeen` 与 `ExpiresAt`，见 `rtp_ssrc_admission.go:430`。

## 自查命令与结果

```bash
gofmt -l .
# 无输出

go vet ./...
# 通过

go test -count=1 ./...
# gsb/batch55-go-net-22:                          [no test files]
# gsb/batch55-go-net-22/artifacts/media_record_gen: [no test files]
# gsb/batch55-go-net-22/tests:                     ok

go test -race -count=1 ./...
# tests 包通过，无数据竞争

go run ./artifacts/media_record_gen
# MEDIA_SOURCE_RECORD_OK
```

额外边界与并发自检位于 `tests/rtp_ssrc_admission_edge_test.go`，覆盖 29/31 秒边界、恰好 60 秒空闲边界、丢弃包不续命、原子 SSRC 争用、端点冲突、载荷替换、快照恢复后墓碑阻断，以及 64 goroutine 争用同一 SSRC 和 8 worker 混合操作的 `-race` 冒烟。

## 事故结论

原实现只信任源端点，攻击者可用正确媒体端口混入未协商 SSRC，并在注销后利用迟到包延续旧通道。现在账本要求“端点 + SSRC + 载荷类型”三项同时命中；SSRC 在活动会话和墓碑冷却期内具有唯一占用；注销后 30 秒内迟到包一律 `tombstoned`，到期清理后才转为 `session_unknown` 并释放 SSRC。题目要求的三组裁决数值已由生成器实际运行确认。
