# 偏差裁决单

## 1. 死区 10ms，连续 50 帧 8ms

配置：死区 10000us，单步上限 40000us，音频微调上限 20000us，锁定次数 100（本组不触发锁定）。

| 帧 | 偏差(us) | 动作 | 动作量(us) | 剩余量(us) | Locked |
|---:|---:|---|---:|---:|---|
| 0 | 8000 | none | 0 | 0 | false |
| 1 | 8000 | none | 0 | 0 | false |
| 2 | 8000 | none | 0 | 0 | false |
| 3 | 8000 | none | 0 | 0 | false |
| 4 | 8000 | none | 0 | 0 | false |
| 5 | 8000 | none | 0 | 0 | false |
| 6 | 8000 | none | 0 | 0 | false |
| 7 | 8000 | none | 0 | 0 | false |
| 8 | 8000 | none | 0 | 0 | false |
| 9 | 8000 | none | 0 | 0 | false |
| 10 | 8000 | none | 0 | 0 | false |
| 11 | 8000 | none | 0 | 0 | false |
| 12 | 8000 | none | 0 | 0 | false |
| 13 | 8000 | none | 0 | 0 | false |
| 14 | 8000 | none | 0 | 0 | false |
| 15 | 8000 | none | 0 | 0 | false |
| 16 | 8000 | none | 0 | 0 | false |
| 17 | 8000 | none | 0 | 0 | false |
| 18 | 8000 | none | 0 | 0 | false |
| 19 | 8000 | none | 0 | 0 | false |
| 20 | 8000 | none | 0 | 0 | false |
| 21 | 8000 | none | 0 | 0 | false |
| 22 | 8000 | none | 0 | 0 | false |
| 23 | 8000 | none | 0 | 0 | false |
| 24 | 8000 | none | 0 | 0 | false |
| 25 | 8000 | none | 0 | 0 | false |
| 26 | 8000 | none | 0 | 0 | false |
| 27 | 8000 | none | 0 | 0 | false |
| 28 | 8000 | none | 0 | 0 | false |
| 29 | 8000 | none | 0 | 0 | false |
| 30 | 8000 | none | 0 | 0 | false |
| 31 | 8000 | none | 0 | 0 | false |
| 32 | 8000 | none | 0 | 0 | false |
| 33 | 8000 | none | 0 | 0 | false |
| 34 | 8000 | none | 0 | 0 | false |
| 35 | 8000 | none | 0 | 0 | false |
| 36 | 8000 | none | 0 | 0 | false |
| 37 | 8000 | none | 0 | 0 | false |
| 38 | 8000 | none | 0 | 0 | false |
| 39 | 8000 | none | 0 | 0 | false |
| 40 | 8000 | none | 0 | 0 | false |
| 41 | 8000 | none | 0 | 0 | false |
| 42 | 8000 | none | 0 | 0 | false |
| 43 | 8000 | none | 0 | 0 | false |
| 44 | 8000 | none | 0 | 0 | false |
| 45 | 8000 | none | 0 | 0 | false |
| 46 | 8000 | none | 0 | 0 | false |
| 47 | 8000 | none | 0 | 0 | false |
| 48 | 8000 | none | 0 | 0 | false |
| 49 | 8000 | none | 0 | 0 | false |

结论：死区判定不带积分，50 帧同向 8ms 偏差全部为 none，动作量与剩余量始终为 0。

## 2. 120ms 偏差，单步上限 40ms

配置：死区 10000us，单步上限 40000us，音频微调上限 20000us，锁定次数 100（本组不触发锁定）。

| 帧 | 偏差(us) | 动作 | 动作量(us) | 剩余量(us) | Locked |
|---:|---:|---|---:|---:|---|
| 0 | 120000 | drop | 40000 | 80000 | false |
| 1 | 120000 | drop | 40000 | 40000 | false |
| 2 | 120000 | drop | 40000 | 0 | false |
| 3 | 120000 | none | 0 | 0 | false |

结论：四次上报的动作量为 **40000、40000、40000、0**；剩余量跨帧结转，未在首帧一次补齐。

## 3. 锁定生效前后各一帧

配置：死区 10000us，单步上限 40000us，音频微调上限 20000us，锁定次数 2，锁定帧数 2。

| 帧 | 偏差(us) | 动作 | 动作量(us) | 剩余量(us) | Locked | 说明 |
|---:|---:|---|---:|---:|---|---|
| 0 | 30000 | drop | 30000 | 0 | false | 同向纠正 1 |
| 1 | 60000 | drop | 30000 | 0 | false | 同向纠正 2，触发锁定 |
| 2 | 60000 | none | 0 | 0 | true | 锁定第 1 帧 |
| 3 | 60000 | none | 0 | 0 | true | 锁定第 2 帧 |

结论：锁定生效前最后一帧（帧 1）仍执行纠正且 `Locked=false`；生效后第一帧（帧 2）无动作且 `Locked=true`。

## 复核

- `go test ./...`
- `go test -race ./...`
- `go vet ./...`
