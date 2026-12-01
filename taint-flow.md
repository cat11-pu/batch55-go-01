# 污点流向图：`TemplateTaint`（gsb/batch55-go-vuln-07）

审计里的两个现象指向同一条根因：用户输入的污点必须**跟着值传播**（拼接、格式化、切片都不丢标签），
同时必须**分清出口**——污点进入「模板源码」要拒绝并记流；作为「变量绑定」只是数据，应当放行。

下图由 `examples/taintflow/main.go` 用真实实现运行生成，记录数字与本文件表格一致；
复现命令：`go run ./examples/taintflow`。

## 流向图

```mermaid
flowchart TD
    subgraph SRC["来源层：Source(id, value) 去空白 id 作标签，Count=1"]
        U1["u1 = {{7*7}}<br/>Label=u1 · Count=1<br/>（预览区花括号表达式）"]
        U2["u2 = xx{{7*7}}yy<br/>Label=u2 · Count=1<br/>（被规整/切片的同一条输入）"]
        U3["u3 = Alice<br/>Label=u3 · Count=1<br/>（合法变量数据）"]
        K0["Constant(...)<br/>Label 为空 · Count=0<br/>干净值只看标签不看内容"]
    end

    U1 --> P1["Concat(Constant(「preview: 」), u1)<br/>值 = preview: {{7*7}}<br/>Label=u1 · Count=1"]
    U1 --> P4["Concat(u1, Constant(「||」), u1)<br/>值 = {{7*7}}||{{7*7}}<br/>Label=u1 · Count=2<br/>同一标签 Count 相加"]
    U2 --> P2["Slice(u2, 2, 9) 字节区间<br/>值 = {{7*7}}<br/>Label=u2 · Count=1<br/>子串保留原标签与计数"]
    U2 --> P2B["Slice(u2, 0, 2)<br/>值 = xx（内容看似无害）<br/>Label=u2 · Count=1<br/>不按值是否等于原文判断"]
    U3 --> BIND["Bind(page, name, u3)<br/>仅累计 Stats.Binds<br/>不产生任何 Flow"]
    K0 --> CTPL["Compile(page, Constant(「Hello {{.name}}」))<br/>Label 为空 → 直接成功"]

    P1 -->|"出口 A：污点拼进模板源码"| RJ1["Compile(preview)<br/>返回 ErrTaintedTemplateSource<br/>登记 Flow{preview, u1, 1}"]
    P2 -->|"出口 A：切片后的子串仍是模板源"| RJ2["Compile(preview-slice)<br/>拒绝<br/>登记 Flow{preview-slice, u2, 1}"]
    P2B -->|"出口 A：无害子串带标签"| RJ3["Compile(benign-prefix)<br/>拒绝（旧的按值检查会漏）<br/>登记 Flow{benign-prefix, u2, 1}"]
    P4 -->|"出口 A：同一 id 两次拼进同一模板"| RJ4["Compile(render)<br/>拒绝<br/>登记 Flow{render, u1, Occurrences=2}"]
    BIND --> EXITB["出口 B：变量绑定 = 合法渲染数据<br/>无 Flow、不拦截"]
    CTPL --> OK["Compile 成功 · Report 为空"]

    RJ1 --> LEDGER["污点表 flows：以 (Template,ID) 为键<br/>同对只留一条，Occurrences 累加<br/>Report 按 ID 增序 → Template 增序"]
    RJ2 --> LEDGER
    RJ3 --> LEDGER
    RJ4 --> LEDGER

    LEDGER --> SNAP["Snapshot Version=1 / JSON<br/>跨重启 Restore 后顺序与内容不变<br/>Version≠1 → ErrStateMismatch"]
```

## 运行得到的流转记录

`go run ./examples/taintflow` 在主场景结束时的 `Report()`（排序后）：

| # | Template | ID | Occurrences | 路径说明 |
|---|----------|----|-------------|----------|
| 1 | `preview` | `u1` | 1 | `u1` 拼常量前缀 `preview: ` 后作为模板源编译，拒绝 |
| 2 | `render` | `u1` | **2** | 同一 `u1` 值两次拼进同一源（`Concat(u1,"||",u1)`，Count 1+1=2），一次编译按 Count 累加 |
| 3 | `benign-prefix` | `u2` | 1 | `u2` 切出的无害前缀 `xx` 仍带 `u2` 标签，编译被拒 |
| 4 | `preview-slice` | `u2` | 1 | `u2` 按字节区间 `[2,9)` 切出 `{{7*7}}`，标签/计数原样保留，编译被拒 |
| — | `page` | `u3` | 无记录 | `Bind("page","name",u3)` 只计数；`Compile("page", Constant("Hello {{.name}}"))` 成功 |

对应 `Stats()`：`{Sources: 3, Binds: 1, Compiles: 5, Rejections: 4}`
（5 次编译中 4 次带标签被拒，1 次常量模板成功）。

### 三个必答样例

- **三个来源各自的传播路径**：`u1` 经 `Concat` 进入 `preview`/`render`；`u2` 经 `Slice` 进入
  `preview-slice` 与 `benign-prefix`；`u3` 经 `Bind` 进入合法变量出口 `page`，全程不产生 Flow。
- **一次切片后仍被拒绝**：`Slice(u2, 2, 9)` 把 `xx{{7*7}}yy` 切成 `{{7*7}}`，
  返回值仍是 `Label="u2", Count=1`；`Compile("preview-slice", sub)` 返回
  `ErrTaintedTemplateSource` 并记下 `Flow{preview-slice, u2, 1}`。即使切出的是内容无害的 `xx`，
  只要标签还在就一样拒绝——判断只依赖标签，不依赖值的内容或与原文的相似度。
- **同一 id 两次拼进同一模板的次数**：`Concat(u1, Constant("||"), u1)` 合并后
  `Label="u1", Count=2`；`Compile("render", merged)` 一次登记
  `Flow{Template:"render", ID:"u1", Occurrences:2}`。同一份双拼输入再重复编译两次，
  每次再累加 `Count=2`，最终 `render/u1` 的 `Occurrences=6`，拒绝结论始终是
  `ErrTaintedTemplateSource`，累计过程确定可复现。

## 出口与规则落点

- **传播**：`Source` 以 `strings.TrimSpace(id)` 为标签、`Count=1`，空标签报 `ErrInvalidInput`；
  `Constant` 标签为空、`Count=0`。`Concat`/`Sprintf` 顺序拼装 `Value`，标签取最左侧非空标签，
  同标签 `Count` 相加；`Sprintf` 对 `strings.TrimSpace(format)==""` 报 `ErrInvalidInput`。
  `Slice` 校验 `0 <= from <= to <= len(Value)`（字节长度），越界报 `ErrInvalidInput`，
  子串原样复制 `Label` 与 `Count`。
- **出口分流**：`Bind` 校验 `tplID`/`name` 非空后只增加 `Stats.Binds`，不写污点表；
  `Compile` 对 `Label==""` 的源直接成功且不记 Flow；对带标签源增加 `Compiles`/`Rejections`，
  返回 `ErrTaintedTemplateSource`，并按 `(Template, Label)` 累加 `Occurrences`
  （累加值为携带的 `Count`），同一对永远只有一条 Flow。
- **排序与上限**：`Report`/`Snapshot` 均按 `ID` 升序、`Template` 升序返回副本；
  `MaxFlows>0` 时污点表至多保留该数量的新 `(模板,id)` 对，超限的新流不登记，
  但编译依旧拒绝、`Rejections` 照常累计；已存在的对不受上限影响、继续累加。
- **快照与重建**：`Snapshot` 输出 `Version:1` 与排序后的 Flow；`Restore` 只接受 `Version==1`
  且每条记录字段完整的快照，版本不符返回 `ErrStateMismatch`，恢复后整体替换污点表。
  示例经 JSON 序列化/反序列化模拟跨重启，新追踪器 `Restore` 后 `Report()` 与原表
  `reflect.DeepEqual` 一致。
- **并发**：单一 `sync.Mutex` 保护 `flows` 与 `stats`，`Compile` 的「判定 + 登记」在同一临界区，
  一次编译看到的污点表来自同一时刻；`Report`/`Snapshot`/`Restore`/`Stats` 均加锁并返回副本。

## 自查结果

- `go test ./... -count=1`：官方 15 条用例全部 `PASS`（未修改、跳过任何既有测试）。
- `go test ./... -race -count=3`：全部通过，无数据竞争。
- 额外自验（临时测试，验证后已移除）覆盖：切片边界与标签保留、混合标签取最左、
  同标签 Count 合并、重复编译累计（2×3=6）、`MaxFlows` 封顶与既有对累加、
  Bind 出口与统计、快照版本错误/字段缺失/JSON 跨重启/恢复替换、
  8 goroutine × 200 轮 Source/Concat/Sprintf/Slice/Bind/Compile/Report/Snapshot/Stats
  外加并发 Snapshot/Restore，`-race -count=20` 压测通过，计数器精确为 1600/1600/1600/1600。
- `go vet ./...` 与 `gofmt -l` 无告警；`go build ./...` 通过；仅依赖 Go 标准库。

## 复现方式

```bash
go test ./... -count=1          # 15 条官方用例
go test ./... -race             # 竞态检测
go run ./examples/taintflow     # 生成上图的完整流向记录
```
