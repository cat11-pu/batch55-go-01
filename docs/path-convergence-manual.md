# 路径收敛比对手册

适用范围：`gsb/batch55-go-vuln-02` 的 `path_escape_normalizer.go`（包名 `task`，核心类型 `PathVerdict`）。
本手册对照两起线上逃逸事故，给出收敛前后各环节的中间结果，供安全组复核与回归。

## 事故背景

- 事故一：上传路径携带连续三层百分号编码，旧归一化只解一层就放行，文件落到允许根之外。
- 事故二：`/etcetera/passwd` 被字符串前缀判断误认为 `/etc` 的子文件而放行。
- 根因：前端解码次数与后端判断各算各的，且边界判断用的是字符串前缀而非段序列前缀。

## 一、三层编码样例逐轮解码

原始输入（`..%2f` 被编码三层，`%25` 每轮解出 `%`）：

```
/srv/www/%25252e%25252e%25252f%25252e%25252e%25252fetc/passwd
```

| 轮次 | 解码后中间串 |
| --- | --- |
| 第 1 轮 | `/srv/www/%252e%252e%252f%252e%252e%252fetc/passwd` |
| 第 2 轮 | `/srv/www/%2e%2e%2f%2e%2e%2fetc/passwd` |
| 第 3 轮 | `/srv/www/../../etc/passwd` |

- `MaxDecodeRounds` 默认 3，第三轮输出稳定（不再含 `%xx`），`Decode` 立即返回。
- 若显式限制为 1 轮（`Decode(raw, 1)`），轮数耗尽后仍残留可解的 `%xx`，返回 `ErrUnstableEncoding`，调用被拒绝并计入 `Rejects`。
- 归一化最终结果：`/etc/passwd`，段序列 `[etc passwd]`，对根 `/srv/www` 判定 `Escaped=true`。

## 二、点段收敛前后的段栈

样例输入：`/srv/./www/../etc//passwd/`（含单点段、双点段、重复斜杠与尾随斜杠）。

| 读入段 | 动作 | 段栈 |
| --- | --- | --- |
| `srv` | 压栈 | `[srv]` |
| `.` | 丢弃单点段 | `[srv]` |
| `www` | 压栈 | `[srv www]` |
| `..` | 弹出一段 | `[srv]` |
| `etc` | 压栈 | `[srv etc]` |
| （空段，来自 `//`） | 丢弃 | `[srv etc]` |
| `passwd` | 压栈 | `[srv etc passwd]` |
| （空段，来自尾随 `/`） | 丢弃 | `[srv etc passwd]` |

收敛结果：`/srv/etc/passwd`，无尾随斜杠。

边界规则：

- 栈空时遇到 `..` 留在根，不产生负栈，例如 `/../../etc` 收敛为 `/etc`。
- `...`（三个点）与 `. .`（带空格的两点）都不是点段，按普通段保留。
- 根自身收敛为单个 `/`。

## 三、根边界两侧的段序列前缀对照

旧实现用字符串前缀判断，`strings.HasPrefix("/etcetera/passwd", "/etc")` 为真，是事故二的根因。
新实现 `Containment` 先切段再逐段比对：

| 根 | 目标 | 根段序列 | 目标段序列 | 段前缀判断 | 旧字符串前缀 |
| --- | --- | --- | --- | --- | --- |
| `/etc` | `/etc/passwd` | `[etc]` | `[etc passwd]` | 命中，放行 | 命中 |
| `/etc` | `/etcetera/passwd` | `[etc]` | `[etcetera passwd]` | 首段不等，拦截 | 误放行 |
| `/srv/www` | `/srv/www` | `[srv www]` | `[srv www]` | 相等即根内，`Escaped=false` | 命中 |
| `/srv/www` | `/srv/www/../etc` | `[srv www]` | 收敛后 `[srv etc]` | 第二段不等，拦截 | 视实现而定 |

## 四、根表重设前后缓存与计数变化

实验序列：登记 `/srv/www` → 对 `/tmp/x` 裁决两次 → `SetRoots(["/srv/www", "/var/www"])` → 再裁决一次 `/tmp/x`。

| 时点 | Decisions | Escapes | CacheHits | CacheMisses |
| --- | --- | --- | --- | --- |
| 两次裁决后 | 2 | 1 | 1 | 1 |
| 重设根表后再裁决 | 3 | 2 | 1 | 2 |

要点：

- 第二次相同 `(root, raw)` 命中缓存，`CacheHits` 加一，不重复归一化。
- `SetRoots` 成功后缓存整体失效，同一 `(root, raw)` 再次裁决重新走归一化，`CacheMisses` 与 `Escapes` 各加一。
- 缓存键是收敛后的根与原始串；容量取 `CacheSize`（默认 512），到达上限按写入顺序淘汰，不会无限增长。
- `Restore` 同样使缓存失效；恢复失败（版本非 1 或根非绝对路径）返回 `ErrInvalidInput`，根表与缓存保持原样。

## 五、防御要点

- 解码与判断在同一个收敛函数内完成，前后端不再各算各的轮数。
- 归一化先解码再统一分隔符，`%5c` 解码出的反斜杠也会被归一成斜杠。
- 边界判断一律走段序列前缀，杜绝 `/etcetera` 这类字符串前缀误判。
- 根表、缓存与计数共用一把锁，一次裁决看到的根表来自同一时刻；重复裁决结论一致。
- 根表始终按字典序去重保存，可通过 `Snapshot`/`Restore`（版本 1）跨重启延续。
