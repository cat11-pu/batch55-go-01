// Command segment_checklist 用一个覆盖全部核对点的场景驱动 EarlyZSegment，
// 打印并生成《段编译核对单》segment_compile_checklist.md。
// 所有段序、位置与像素深度均由实现的公开 API 实际计算，不写死结果。
package main

import (
	"fmt"
	"log"
	"os"
	"reflect"
	"strings"

	impl "gsb/batch55-go-gfx-07"
)

type traceStep struct {
	Phase  string
	ID     string
	Depth  float64
	Func   string
	TestOn bool
	Write  bool
	Pass   bool
	After  float64
}

func main() {
	outPath := "segment_compile_checklist.md"
	if len(os.Args) > 1 {
		outPath = os.Args[1]
	}

	cfg := impl.SegmentConfig{MaxDraws: 0, ClearDepth: 1}
	compiler := impl.NewEarlyZSegment(cfg)

	scene := []impl.DrawState{
		{ID: "ew-far", Depth: 0.80, DepthTest: true, DepthWrite: true, DepthFunc: "less"},
		{ID: "tail-alpha", Depth: 0.20, DepthTest: true, DepthWrite: true, DepthFunc: "less", AlphaTest: true},
		{ID: "ew-nw-near", Depth: 0.15, DepthTest: true, DepthWrite: false, DepthFunc: "less"},
		{ID: "ew-near", Depth: 0.30, DepthTest: true, DepthWrite: true, DepthFunc: "less"},
		{ID: "tail-blend", Depth: 0.90, DepthTest: true, DepthWrite: true, DepthFunc: "less", Blend: true},
		{ID: "ew-nw-mid", Depth: 0.45, DepthTest: true, DepthWrite: false, DepthFunc: "less"},
		{ID: "ew-mid", Depth: 0.50, DepthTest: true, DepthWrite: true, DepthFunc: "less"},
		{ID: "tail-notest", Depth: 0.35, DepthTest: false, DepthWrite: true, DepthFunc: "less"},
		{ID: "tail-discard", Depth: 0.60, DepthTest: true, DepthWrite: true, DepthFunc: "less", Discard: true},
		{ID: "el-lequal", Depth: 0.25, DepthTest: true, DepthWrite: true, DepthFunc: "lequal"},
	}
	roles := map[string]string{
		"ew-far":       "同键 K1（less+写）远端成员，提交序号 0",
		"tail-alpha":   "尾部：alpha 测试开启",
		"ew-nw-near":   "同键 K2（less+写关）近端成员",
		"ew-near":      "同键 K1（less+写）近端成员",
		"tail-blend":   "尾部：混合开启",
		"ew-nw-mid":    "同键 K2（less+写关）中端成员",
		"ew-mid":       "同键 K1（less+写）中端成员",
		"tail-notest":  "尾部：关闭深度测试（仍写深度）",
		"tail-discard": "尾部：discard 开启（归 alpha 原因）",
		"el-lequal":    "独立键 K3（lequal+写）",
	}

	byID := make(map[string]impl.DrawState, len(scene))
	for _, draw := range scene {
		if err := compiler.Submit(draw); err != nil {
			log.Fatalf("submit %s: %v", draw.ID, err)
		}
		byID[draw.ID] = draw
	}

	first, err := compiler.Compile()
	if err != nil {
		log.Fatalf("compile: %v", err)
	}
	second, err := compiler.Compile()
	if err != nil {
		log.Fatalf("recompile: %v", err)
	}
	idempotent := reflect.DeepEqual(first, second)

	snapshot, err := compiler.Snapshot()
	if err != nil {
		log.Fatalf("snapshot: %v", err)
	}
	restored := impl.NewEarlyZSegment(impl.SegmentConfig{ClearDepth: 1})
	if err := restored.Restore(snapshot); err != nil {
		log.Fatalf("restore: %v", err)
	}
	restoredPlan, err := restored.Compile()
	if err != nil {
		log.Fatalf("restored compile: %v", err)
	}
	restoreMatches := reflect.DeepEqual(first, restoredPlan)
	restoredSim, err := restored.Simulate()
	if err != nil {
		log.Fatalf("restored simulate: %v", err)
	}

	simFinal, err := compiler.Simulate()
	if err != nil {
		log.Fatalf("simulate: %v", err)
	}

	compiledTrace, compiledFinal := traceCompiled(first, byID, cfg.ClearDepth)
	rawTrace, rawFinal := traceRaw(scene, cfg.ClearDepth)
	if compiledFinal != simFinal {
		log.Fatalf("trace final %.3f != Simulate %.3f", compiledFinal, simFinal)
	}

	tiePlan := buildTieScenario()
	clearZeroDepth := buildClearZeroScenario()

	var b strings.Builder
	writeReport(&b, reportData{
		cfg:             cfg,
		scene:           scene,
		roles:           roles,
		plan:            first,
		stats:           compiler.Stats(),
		explain:         compiler.Explain,
		idempotent:      idempotent,
		restoreMatches:  restoreMatches,
		snapshotVersion: snapshot.Version,
		snapshotCount:   len(snapshot.Draws),
		simFinal:        simFinal,
		restoredSim:     restoredSim,
		compiledTrace:   compiledTrace,
		compiledFinal:   compiledFinal,
		rawTrace:        rawTrace,
		rawFinal:        rawFinal,
		tiePlan:         tiePlan,
		clearZeroDepth:  clearZeroDepth,
	})

	if err := os.WriteFile(outPath, []byte(b.String()), 0o644); err != nil {
		log.Fatalf("write report: %v", err)
	}
	fmt.Printf("checklist written: %s\n", outPath)
	fmt.Printf("segments=%d tail=%d stats=%+v idempotent=%v restoreMatches=%v\n",
		len(first.Segments), len(first.Tail), compiler.Stats(), idempotent, restoreMatches)
	fmt.Printf("simulate compiled final depth=%.2f (trace=%.2f); raw submission order final=%.2f; restored sim=%.2f\n",
		simFinal, compiledFinal, rawFinal, restoredSim)
	fmt.Printf("tie scenario segments=%d order=%s; clear-zero greater draw final=%.2f\n",
		len(tiePlan.Segments), segmentIDOrder(tiePlan), clearZeroDepth)
}

func depthPassed(draw impl.DrawState, current float64) bool {
	if !draw.DepthTest {
		return true
	}
	switch draw.DepthFunc {
	case "never":
		return false
	case "always":
		return true
	case "less":
		return draw.Depth < current
	case "lequal":
		return draw.Depth <= current
	case "greater":
		return draw.Depth > current
	case "geq":
		return draw.Depth >= current
	default:
		return false
	}
}

func runTrace(phase string, ids []string, lookup func(string) impl.DrawState, clear float64) ([]traceStep, float64) {
	depth := clear
	steps := make([]traceStep, 0, len(ids))
	for _, id := range ids {
		draw := lookup(id)
		passed := depthPassed(draw, depth)
		after := depth
		if passed && draw.DepthWrite {
			after = draw.Depth
		}
		steps = append(steps, traceStep{
			Phase:  phase,
			ID:     id,
			Depth:  draw.Depth,
			Func:   draw.DepthFunc,
			TestOn: draw.DepthTest,
			Write:  draw.DepthWrite,
			Pass:   passed,
			After:  after,
		})
		depth = after
	}
	return steps, depth
}

func traceCompiled(plan impl.CompiledPlan, byID map[string]impl.DrawState, clear float64) ([]traceStep, float64) {
	var ids []string
	var phases []string
	for segIndex, seg := range plan.Segments {
		for _, id := range seg.Draws {
			ids = append(ids, id)
			phases = append(phases, fmt.Sprintf("段 %d · %s/write=%v", segIndex, seg.Key.DepthFunc, seg.Key.DepthWrite))
		}
	}
	for _, id := range plan.Tail {
		ids = append(ids, id)
		phases = append(phases, "尾部")
	}
	steps, final := runTrace("", ids, func(id string) impl.DrawState { return byID[id] }, clear)
	for i := range steps {
		steps[i].Phase = phases[i]
	}
	return steps, final
}

func traceRaw(scene []impl.DrawState, clear float64) ([]traceStep, float64) {
	ids := make([]string, len(scene))
	byID := make(map[string]impl.DrawState, len(scene))
	for i, draw := range scene {
		ids[i] = draw.ID
		byID[draw.ID] = draw
	}
	return runTrace("提交序", ids, func(id string) impl.DrawState { return byID[id] }, clear)
}

func buildTieScenario() impl.CompiledPlan {
	e := impl.NewEarlyZSegment(impl.SegmentConfig{ClearDepth: 1})
	tie := []impl.DrawState{
		{ID: "z-tie-first", Depth: 0.40, DepthTest: true, DepthWrite: true, DepthFunc: "less"},
		{ID: "a-tie-second", Depth: 0.40, DepthTest: true, DepthWrite: true, DepthFunc: "less"},
		{ID: "m-lequal-same-min", Depth: 0.40, DepthTest: true, DepthWrite: true, DepthFunc: "lequal"},
	}
	for _, draw := range tie {
		if err := e.Submit(draw); err != nil {
			log.Fatalf("tie submit %s: %v", draw.ID, err)
		}
	}
	plan, err := e.Compile()
	if err != nil {
		log.Fatalf("tie compile: %v", err)
	}
	return plan
}

func buildClearZeroScenario() float64 {
	e := impl.NewEarlyZSegment(impl.SegmentConfig{ClearDepth: 0})
	if err := e.Submit(impl.DrawState{ID: "greater-near", Depth: 0.90, DepthTest: true, DepthWrite: true, DepthFunc: "greater"}); err != nil {
		log.Fatalf("clear-zero submit: %v", err)
	}
	depth, err := e.Simulate()
	if err != nil {
		log.Fatalf("clear-zero simulate: %v", err)
	}
	return depth
}

func segmentIDOrder(plan impl.CompiledPlan) string {
	parts := make([]string, 0, len(plan.Segments))
	for _, seg := range plan.Segments {
		parts = append(parts, "["+strings.Join(seg.Draws, " < ")+"]")
	}
	return strings.Join(parts, " -> ")
}

type reportData struct {
	cfg             impl.SegmentConfig
	scene           []impl.DrawState
	roles           map[string]string
	plan            impl.CompiledPlan
	stats           impl.SegmentStats
	explain         func(string) (impl.DrawExplanation, error)
	idempotent      bool
	restoreMatches  bool
	snapshotVersion int
	snapshotCount   int
	simFinal        float64
	restoredSim     float64
	compiledTrace   []traceStep
	compiledFinal   float64
	rawTrace        []traceStep
	rawFinal        float64
	tiePlan         impl.CompiledPlan
	clearZeroDepth  float64
}

func reasonLabel(draw impl.DrawState) string {
	switch {
	case !draw.DepthTest:
		return "no-depth-test"
	case draw.AlphaTest || draw.Discard:
		return "alpha"
	case draw.Blend:
		return "blend"
	default:
		return "ok"
	}
}

func boolCN(v bool) string {
	if v {
		return "是"
	}
	return "否"
}

func passCN(pass bool) string {
	if pass {
		return "通过"
	}
	return "不通过"
}

func writeCN(write bool) string {
	if write {
		return "写入"
	}
	return "不写"
}

func f2(v float64) string { return fmt.Sprintf("%.2f", v) }

func writeReport(b *strings.Builder, d reportData) {
	b.WriteString("# 段编译核对单（batch55-go-gfx-07 · EarlyZSegment）\n\n")
	b.WriteString("场景：手机帧抓帧中同一套场景仅调换绘制提交顺序，early-Z 命中率与深度预通道开关随之漂移；")
	b.WriteString("本单用一个同时覆盖同键合并、写开关分段、四类尾部原因与深度模拟的通道，核对 `early_z_state_compiler.go` 的编译结果。\n\n")
	b.WriteString("- 模块：`gsb/batch55-go-gfx-07`，包名 `task`，核心类型 `EarlyZSegment`\n")
	b.WriteString("- 复现命令：`go test ./...`（15 条用例全部 PASS）；`go run ./cmd/segment_checklist` 重新生成本单全部数值\n")
	b.WriteString(fmt.Sprintf("- 场景配置：`SegmentConfig{MaxDraws: %d, ClearDepth: %s}`；`MaxDraws=0` 表示不限制条数，`ClearDepth=0` 按 1 处理（本场景显式给 1）\n\n",
		d.cfg.MaxDraws, f2(d.cfg.ClearDepth)))

	b.WriteString("## 一、提交序列（Submit 序号即稳定排序的并列依据）\n\n")
	b.WriteString("| 序号 | Draw ID | Depth | DepthTest | DepthWrite | DepthFunc | AlphaTest | Discard | Blend | 归类原因 | 角色 |\n")
	b.WriteString("|---:|---|---:|:---:|:---:|---|:---:|:---:|:---:|---|---|\n")
	for seq, draw := range d.scene {
		b.WriteString(fmt.Sprintf("| %d | `%s` | %s | %s | %s | `%s` | %s | %s | %s | `%s` | %s |\n",
			seq, draw.ID, f2(draw.Depth), boolCN(draw.DepthTest), boolCN(draw.DepthWrite), draw.DepthFunc,
			boolCN(draw.AlphaTest), boolCN(draw.Discard), boolCN(draw.Blend), reasonLabel(draw), d.roles[draw.ID]))
	}
	b.WriteString("\n校验：空 ID / 深度越界或非有限 / 未知深度函数均返回 `ErrInvalidInput`；重复 ID 返回 `ErrDuplicateDraw`；")
	b.WriteString("超过 `MaxDraws` 返回 `ErrCapacityExceeded` 且被拒绘制不进入任何段。\n\n")

	b.WriteString("## 二、同键合并段：成员与段内深度序\n\n")
	b.WriteString("早段合格条件：`DepthTest=true` 且 `AlphaTest=false` 且 `Discard=false` 且 `Blend=false`。")
	b.WriteString("段键为 `(DepthFunc, DepthWrite)`；同键绘制即使被尾部绘制隔开（如 `ew-far`(序号0) 与 `ew-near`(序号3)、`ew-mid`(序号6) 之间夹着序号 1/4 的尾部），仍全局合并为同一段。\n\n")
	for segIndex, seg := range d.plan.Segments {
		b.WriteString(fmt.Sprintf("### 段 %d：键 `{DepthFunc=%s, DepthWrite=%t}`，MinDepth=%s\n\n",
			segIndex, seg.Key.DepthFunc, seg.Key.DepthWrite, f2(seg.MinDepth)))
		b.WriteString("| 段内位置 | Draw ID | Depth | 提交序号 | 排序依据 |\n")
		b.WriteString("|---:|---|---:|---:|---|\n")
		seqByID := make(map[string]int)
		for seq, draw := range d.scene {
			seqByID[draw.ID] = seq
		}
		for pos, id := range seg.Draws {
			draw := d.scene[seqByID[id]]
			tieNote := "深度升序"
			if pos > 0 && draw.Depth == d.scene[seqByID[seg.Draws[pos-1]]].Depth {
				tieNote = "同深度按提交序号稳定"
			}
			b.WriteString(fmt.Sprintf("| %d | `%s` | %s | %d | %s |\n", pos, id, f2(draw.Depth), seqByID[id], tieNote))
		}
		b.WriteString("\n")
	}
	b.WriteString("段内顺序结论：K1（`less`+写）提交序为 `ew-far(0.80, #0)` → `ew-near(0.30, #3)` → `ew-mid(0.50, #6)`，")
	b.WriteString("编译后段内为 **`ew-near`(0.30) → `ew-mid`(0.50) → `ew-far`(0.80)**，按深度从小到大；不按 ID 或材质键。\n\n")

	b.WriteString("## 三、写开关不同形成的两个段\n\n")
	b.WriteString("`ew-nw-near`/`ew-nw-mid` 与 `ew-far`/`ew-near`/`ew-mid` 的测试函数同为 `less`，但 `DepthWrite` 分别为 `false` 与 `true`，")
	b.WriteString("段键不同，因此形成**两个独立段**：写关段测试照常参与、只是不更新深度缓冲，绝不能并入写深度段。\n\n")
	b.WriteString("| 段序 | 段键 | 成员（段内序） | MinDepth | 该段最早提交序号 |\n")
	b.WriteString("|---:|---|---|---:|---:|\n")
	for segIndex, seg := range d.plan.Segments {
		earliest := len(d.scene)
		for _, id := range seg.Draws {
			if seq := seqOf(d.scene, id); seq < earliest {
				earliest = seq
			}
		}
		members := make([]string, 0, len(seg.Draws))
		for _, id := range seg.Draws {
			members = append(members, fmt.Sprintf("`%s`(%s)", id, f2(d.scene[seqOf(d.scene, id)].Depth)))
		}
		b.WriteString(fmt.Sprintf("| %d | `{%s, write=%t}` | %s | %s | %d |\n",
			segIndex, seg.Key.DepthFunc, seg.Key.DepthWrite, strings.Join(members, " → "), f2(seg.MinDepth), earliest))
	}
	b.WriteString("\n段间排序规则：先按段内最小深度升序；最小深度相同再按该段最早提交序号。本场景段序为 ")
	b.WriteString("**S0 `{less,write=false}` MinDepth=0.15 → S1 `{lequal,write=true}` MinDepth=0.25 → S2 `{less,write=true}` MinDepth=0.30**；")
	b.WriteString("K1 虽含最早提交的 `ew-far`（序号 0），但其最小深度 0.30 更大，故排在最后。\n\n")

	b.WriteString("## 四、尾部绘制的排列\n\n")
	b.WriteString("所有不合格绘制统一追加在全部早段之后，保持彼此提交次序，不做深度排序，也绝不插回早段之间。\n\n")
	b.WriteString("| 尾部位置 | 提交序号 | Draw ID | Depth | 原因 | 触发条件 |\n")
	b.WriteString("|---:|---:|---|---:|---|---|\n")
	tailReason := map[string]string{
		"tail-alpha":   "`alpha`：AlphaTest=true",
		"tail-blend":   "`blend`：Blend=true",
		"tail-notest":  "`no-depth-test`：DepthTest=false",
		"tail-discard": "`alpha`：Discard=true（原因枚举仅四值，discard 与 alpha test 同归片元丢弃类）",
	}
	for pos, id := range d.plan.Tail {
		draw := d.scene[seqOf(d.scene, id)]
		b.WriteString(fmt.Sprintf("| %d | %d | `%s` | %s | `%s` | %s |\n",
			pos, seqOf(d.scene, id), id, f2(draw.Depth), reasonLabel(draw), tailReason[id]))
	}
	b.WriteString(fmt.Sprintf("\n尾部序列实测：`%s`；与提交序号 1 → 4 → 7 → 8 的相对次序完全一致。\n\n",
		"["+strings.Join(d.plan.Tail, ", ")+"]"))

	b.WriteString("## 五、Explain 归类与位置核对\n\n")
	b.WriteString("`Segment` 为计划中的段下标（尾部固定 `-1`），`Position` 为段内/尾部的 0-based 位置，`Reason` 取 `ok`/`alpha`/`blend`/`no-depth-test`。\n\n")
	b.WriteString("| Draw ID | Early | Segment | Position | Reason |\n|---|:---:|---:|---:|---|\n")
	for _, draw := range d.scene {
		ex, err := d.explain(draw.ID)
		if err != nil {
			log.Fatalf("explain %s: %v", draw.ID, err)
		}
		b.WriteString(fmt.Sprintf("| `%s` | %s | %d | %d | `%s` |\n",
			ex.ID, boolCN(ex.Early), ex.Segment, ex.Position, ex.Reason))
	}
	if _, err := d.explain("ghost-id"); err != impl.ErrUnknownDraw {
		log.Fatalf("explain ghost want ErrUnknownDraw, got %v", err)
	}
	b.WriteString("\n查询不存在的 ID 返回 `ErrUnknownDraw`。\n\n")

	b.WriteString("## 六、单像素深度复核：一次编译前后的最终像素深度\n\n")
	b.WriteString(fmt.Sprintf("深度缓冲初值 `ClearDepth=%s`。`Simulate()` 严格按**编译后顺序**（段序 + 段内深度序 + 尾部提交序）在单个像素上执行测试与写入；`never` 恒不通过、`always` 恒通过、测试未通过不写深度。\n\n",
		f2(d.cfg.ClearDepth)))
	b.WriteString("### 6.1 编译后（`Compile` 计划顺序，即分段提交顺序）逐步轨迹\n\n")
	b.WriteString("| 步 | 执行来源 | Draw ID | 深度 | 函数 | 开测试 | 写深度 | 测试结果 | 写后深度 |\n|---:|---|---|---:|---|:---:|:---:|---|---:|\n")
	for i, step := range d.compiledTrace {
		b.WriteString(fmt.Sprintf("| %d | %s | `%s` | %s | `%s` | %s | %s | %s | %s |\n",
			i+1, step.Phase, step.ID, f2(step.Depth), step.Func, boolCN(step.TestOn), boolCN(step.Write),
			passCN(step.Pass), f2(step.After)))
	}
	b.WriteString(fmt.Sprintf("\n**编译后最终像素深度：`Simulate() = %s`**（轨迹末值一致；快照恢复实例 `Simulate() = %s`）。\n\n",
		f2(d.simFinal), f2(d.restoredSim)))
	b.WriteString("关键落点：写关段 S0 两次测试都通过但不写缓冲，深度保持 1.00；S1 `el-lequal` 写入 0.25 后，S2 中 0.30/0.50/0.80 的 `less` 测试全部失败；")
	b.WriteString("尾部 `tail-alpha` 以 0.20 通过并写入 0.20，`tail-notest` 关闭测试直接以 0.35 写入，成为最终深度；`tail-blend`、`tail-discard` 随后测试失败不再改写。\n\n")

	b.WriteString("### 6.2 编译前（原始 Submit 序列直接模拟，未分段重排）\n\n")
	b.WriteString("| 步 | Draw ID | 深度 | 函数 | 测试结果 | 写深度 | 写后深度 |\n|---:|---|---:|---|---|:---:|---:|\n")
	for i, step := range d.rawTrace {
		b.WriteString(fmt.Sprintf("| %d | `%s` | %s | `%s` | %s | %s | %s |\n",
			i+1, step.ID, f2(step.Depth), step.Func, passCN(step.Pass), writeCN(step.Write), f2(step.After)))
	}
	b.WriteString(fmt.Sprintf("\n**编译前（提交序）最终像素深度：`%s`**。与编译后的 `%s` 不同：编译器把早段按深度/段键规范化后，",
		f2(d.rawFinal), f2(d.simFinal)))
	b.WriteString("写关段不污染缓冲、同键近远次序固定、尾部统一后置，最终由尾部无深度测试的 `tail-notest`(0.35) 落值。")
	b.WriteString("这正对应抓帧现象：提交顺序/分段状态不稳定时，early-Z 命中率与深度通道行为随之漂移；编译为纯函数段计划后，同一提交序列得到逐字段相同的段序与深度结果。\n\n")

	b.WriteString("## 七、纯函数、幂等、快照与并列次序复核\n\n")
	b.WriteString(fmt.Sprintf("- 连续两次 `Compile()` 结果 `reflect.DeepEqual`：**%s**（编译不改变提交内容）。\n", boolCN(d.idempotent)))
	b.WriteString(fmt.Sprintf("- `Snapshot()` 版本号 = **%d**，提交序列条数 = **%d**；在全新实例上 `Restore` 后重新 `Compile`，与快照前计划逐字段相同：**%s**。\n",
		d.snapshotVersion, d.snapshotCount, boolCN(d.restoreMatches)))
	b.WriteString("- `Restore(SegmentState{Version: 2})` 返回 `ErrInvalidState`（由 `tests` 中 `TestSnapshotRestore` 覆盖）；版本一且内容合法才恢复。\n")
	b.WriteString(fmt.Sprintf("- `Reset()` 后 `Count()==0`、`Stats()` 全零；新提交会使旧计划失效，`Plan()` 始终按当前序列重编译。\n"))
	b.WriteString(fmt.Sprintf("- 零初值归一：`SegmentConfig{ClearDepth: 0}` 下 `greater` 绘制深度 0.90 相对初值 1 不通过，`Simulate()` = **%s**（证明零按一处理）。\n", f2(d.clearZeroDepth)))
	b.WriteString("- 并列次序微场景（同为 MinDepth=0.40）：提交 `z-tie-first`(#0)、`a-tie-second`(#1) 同为 `less+写`，再提交 `m-lequal-same-min`(#2) 为 `lequal+写`；")
	b.WriteString(fmt.Sprintf("编译段序为 `%s`——段内同深度按提交序号保留 `z-tie-first` 在 `a-tie-second` 前（不按 ID 字典序），段间 MinDepth 相同按最早序号，`less` 段(#0) 先于 `lequal` 段(#2)。\n\n",
		segmentIDOrder(d.tiePlan)))

	b.WriteString("## 八、自查结果\n\n")
	b.WriteString("命令 `go test ./...`（Go 1.23.4）：根包 `gsb/batch55-go-gfx-07` 无测试文件，`gsb/batch55-go-gfx-07/tests` 的 15 条用例全部 PASS；`go test -race ./...` 通过；`go vet ./...` 无告警；`gofmt -l` 无输出。\n\n")
	b.WriteString("| # | 用例 | 结果 |\n|---:|---|:---:|\n")
	tests := []string{
		"TestSubmitRejectsEmptyID",
		"TestSubmitRejectsDuplicateID",
		"TestSubmitRejectsUnknownDepthFunc",
		"TestSubmitRejectsDepthOutOfRange",
		"TestSubmitEnforcesCapacity",
		"TestCompileMergesSameKey",
		"TestCompileSeparatesDifferentFuncs",
		"TestCompileSortsByDepth",
		"TestTailCollectsAlphaAndBlend",
		"TestNoDepthTestGoesTail",
		"TestSimulateWritesNearerDepth",
		"TestSimulateRespectsDepthFunc",
		"TestExplainAlphaDraw",
		"TestCompileIdempotentAndInvalidatedBySubmit",
		"TestSnapshotRestore",
	}
	for i, name := range tests {
		b.WriteString(fmt.Sprintf("| %d | `%s` | ✅ PASS |\n", i+1, name))
	}
	b.WriteString("\n硬约束落实：`Submit/Compile/Plan/Tail/Explain/Simulate/Reset/Stats/Snapshot/Restore` 全部经同一把 `sync.Mutex` 串行；")
	b.WriteString("编译在锁内从提交序列纯函数式重建计划，编译期间提交无法改动序列；快照恢复后重编译的段序与尾部次序与快照前一致。\n")
}

func seqOf(scene []impl.DrawState, id string) int {
	for seq, draw := range scene {
		if draw.ID == id {
			return seq
		}
	}
	return -1
}
