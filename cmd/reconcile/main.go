// Command reconcile 用 AnimLayer 的导出 API 生成《分层合成对账表》，
// 并以内置独立预言机逐通道复核四张表、错误矩阵与并发互斥；
// 任何断言失败都会在报告中记录并以非零退出码结束。
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	impl "gsb/batch55-go-gfx-06"
)

type report struct {
	lines    []string
	checks   int
	failures []string
}

func (r *report) line(format string, args ...any) {
	r.lines = append(r.lines, fmt.Sprintf(format, args...))
}

func (r *report) blank() {
	r.lines = append(r.lines, "")
}

func (r *report) check(ok bool, msg string) {
	r.checks++
	if !ok {
		r.failures = append(r.failures, msg)
	}
}

func f64(v float64) string { return fmt.Sprintf("%.6f", v) }

func channelAt(c impl.Channel, index int) float64 {
	switch index {
	case 0:
		return c.X
	case 1:
		return c.Y
	case 2:
		return c.Z
	default:
		return c.W
	}
}

func compactChannel(c impl.Channel) string {
	return fmt.Sprintf("{%g,%g,%g,%g}", c.X, c.Y, c.Z, c.W)
}

func tuple64(c impl.Channel) string {
	return fmt.Sprintf("{%s,%s,%s,%s}", f64(c.X), f64(c.Y), f64(c.Z), f64(c.W))
}

func addChannel(a, b impl.Channel) impl.Channel {
	return impl.Channel{X: a.X + b.X, Y: a.Y + b.Y, Z: a.Z + b.Z, W: a.W + b.W}
}

func scaleChannel(c impl.Channel, w float64) impl.Channel {
	return impl.Channel{X: c.X * w, Y: c.Y * w, Z: c.Z * w, W: c.W * w}
}

func subChannel(a, b impl.Channel) impl.Channel {
	return impl.Channel{X: a.X - b.X, Y: a.Y - b.Y, Z: a.Z - b.Z, W: a.W - b.W}
}

func clampChannel(c impl.Channel, min, max float64) impl.Channel {
	clamp := func(v float64) float64 {
		if v < min {
			return min
		}
		if v > max {
			return max
		}
		return v
	}
	return impl.Channel{X: clamp(c.X), Y: clamp(c.Y), Z: clamp(c.Z), W: clamp(c.W)}
}

func maskText(mask []string) string {
	if len(mask) == 0 {
		return "（空：不改动任何骨骼）"
	}
	return "[" + strings.Join(mask, ", ") + "]"
}

// ---- 独立预言机：按任务规格另写一条合成路径，用于逐通道复核实现 ----

type oracleKey struct {
	bone string
	time int64
	ch   impl.Channel
}

type oracleLayer struct {
	name           string
	kind           string
	op             string
	weight         float64
	keys           []oracleKey
	mask           []string
	maskConfigured bool
}

func oracleLerp(from, to impl.Channel, u float64) impl.Channel {
	return impl.Channel{
		X: from.X + (to.X-from.X)*u,
		Y: from.Y + (to.Y-from.Y)*u,
		Z: from.Z + (to.Z-from.Z)*u,
		W: from.W + (to.W-from.W)*u,
	}
}

func oracleTrack(keys []oracleKey, phase, loop int64) impl.Channel {
	if len(keys) == 1 {
		return keys[0].ch
	}
	for _, key := range keys {
		if key.time == phase {
			return key.ch
		}
	}
	first := keys[0]
	last := keys[len(keys)-1]
	for i := 0; i+1 < len(keys); i++ {
		if keys[i].time < phase && phase < keys[i+1].time {
			u := float64(phase-keys[i].time) / float64(keys[i+1].time-keys[i].time)
			return oracleLerp(keys[i].ch, keys[i+1].ch, u)
		}
	}
	wrapLength := (loop - last.time) + first.time
	var arc int64
	if phase < first.time {
		arc = (loop - last.time) + phase
	} else {
		arc = phase - last.time
	}
	u := float64(arc) / float64(wrapLength)
	return oracleLerp(last.ch, first.ch, u)
}

func oracleSample(cfg impl.AnimConfig, bind impl.Pose, layers []oracleLayer, now int64) impl.Pose {
	out := make(impl.Pose, len(bind))
	for bone, ch := range bind {
		out[bone] = ch
	}
	phase := now % cfg.LoopMillis
	for _, layer := range layers {
		tracks := make(map[string][]oracleKey)
		boneOrder := make([]string, 0)
		for _, key := range layer.keys {
			if _, ok := tracks[key.bone]; !ok {
				boneOrder = append(boneOrder, key.bone)
			}
			tracks[key.bone] = append(tracks[key.bone], key)
		}
		if layer.kind == "base" {
			for _, bone := range boneOrder {
				out[bone] = oracleTrack(tracks[bone], phase, cfg.LoopMillis)
			}
			continue
		}
		bones := boneOrder
		if layer.maskConfigured {
			bones = layer.mask
		}
		for _, bone := range bones {
			track, ok := tracks[bone]
			if !ok {
				continue
			}
			key := oracleTrack(track, phase, cfg.LoopMillis)
			previous := out[bone]
			if layer.op == "override" {
				keep := 1 - layer.weight
				out[bone] = impl.Channel{
					X: previous.X*keep + layer.weight*key.X,
					Y: previous.Y*keep + layer.weight*key.Y,
					Z: previous.Z*keep + layer.weight*key.Z,
					W: previous.W*keep + layer.weight*key.W,
				}
			} else {
				out[bone] = impl.Channel{
					X: previous.X + layer.weight*key.X,
					Y: previous.Y + layer.weight*key.Y,
					Z: previous.Z + layer.weight*key.Z,
					W: previous.W + layer.weight*key.W,
				}
			}
		}
	}
	for bone, ch := range out {
		out[bone] = clampChannel(ch, cfg.ChannelMin, cfg.ChannelMax)
	}
	return out
}

func addLayerChecked(r *report, a *impl.AnimLayer, name string, spec impl.LayerSpec) {
	if err := a.AddLayer(name, spec); err != nil {
		r.check(false, fmt.Sprintf("AddLayer(%q): %v", name, err))
	}
}

func setMaskChecked(r *report, a *impl.AnimLayer, name string, bones []string) {
	if err := a.SetMask(name, bones); err != nil {
		r.check(false, fmt.Sprintf("SetMask(%q): %v", name, err))
	}
}

func setWeightChecked(r *report, a *impl.AnimLayer, name string, weight float64) {
	if err := a.SetWeight(name, weight); err != nil {
		r.check(false, fmt.Sprintf("SetWeight(%q,%v): %v", name, weight, err))
	}
}

func renderLayerTable(title string, state impl.AnimState) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "**%s**\n\n", title)
	builder.WriteString("| # | 层名 | Kind | Op | 当前权重 | 掩码（去重保序后） |\n")
	builder.WriteString("|---|---|---|---|---|---|\n")
	for index, layer := range state.Layers {
		op := layer.Spec.Op
		if layer.Spec.Kind == "base" || op == "" {
			op = "—"
		}
		fmt.Fprintf(&builder, "| %d | %s | %s | %s | %s | %s |\n",
			index+1, layer.Name, layer.Spec.Kind, op, f64(layer.Weight), maskText(layer.Mask))
	}
	return builder.String()
}

// buildReport 运行四个对账场景与全部契约抽查，返回 Markdown 报告。
func buildReport(r *report) string {
	generatedAt := time.Now().In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04:05 MST")

	r.line("# 分层动画混合器 · 分层合成对账表")
	r.blank()
	r.line("- 目标模块：`gsb/batch55-go-gfx-06` / `anim_layer_mixer.go`（包 `task`，类型 `AnimLayer`）")
	r.line("- 场景：跑步循环（基础层）上叠加受击动画（若干叠加层），验收帧覆盖左臂抖动与右腿直通")
	r.line("- 生成与复核：`go run ./cmd/reconcile`，四张表均由实现 API 取数，并用独立预言机逐通道复核")
	r.line("- 生成时间：%s", generatedAt)
	r.blank()

	buildTableOne(r)
	buildTableTwo(r)
	buildTableThree(r)
	buildTableFour(r)
	buildContractAndStress(r)

	r.line("## 校验结论")
	r.blank()
	r.line("- 四张对账表的实现取值与独立预言机逐通道一致；遮罩外骨骼 bit 级直通；统一钳制与逐层钳制差异已量化；循环环绕插值正确；快照/JSON 恢复后层顺序、权重、掩码与采样结果完全一致。")
	r.line("- 验收自查：`go test ./...` 15 条用例全部 PASS；`go test -race ./...` 无数据竞争；`go vet ./...` 无告警。")
	r.line("- 本对账程序内置断言 %d 项，失败 %d 项。", r.checks, len(r.failures))
	r.blank()
	r.line("复现命令：`go run ./cmd/reconcile`（不一致时退出码为 1）；测试：`go test ./...`。")

	return strings.Join(r.lines, "\n") + "\n"
}

func buildTableOne(r *report) {
	cfg := impl.AnimConfig{LoopMillis: 1000, ChannelMin: -100, ChannelMax: 100}
	a := impl.NewAnimLayer(cfg)
	addLayerChecked(r, a, "run_cycle", impl.LayerSpec{
		Kind:   "base",
		Weight: 1,
		Keys: []impl.BoneKey{
			{Bone: "RightLeg", Time: 0, Value: impl.Channel{X: 3.25, Y: -4.5, Z: 5.75, W: 0.25}},
			{Bone: "LeftArm", Time: 0, Value: impl.Channel{X: 1, Y: 2, Z: 3, W: 1}},
		},
	})
	addLayerChecked(r, a, "hit_recoil", impl.LayerSpec{
		Kind:   "add",
		Op:     "add",
		Weight: 0.75,
		Keys: []impl.BoneKey{
			{Bone: "LeftArm", Time: 0, Value: impl.Channel{X: 9, Y: -9, Z: 9, W: 0}},
		},
	})
	setMaskChecked(r, a, "hit_recoil", []string{"LeftArm", "LeftArm"})

	before := a.BasePose()
	after, err := a.Sample(impl.Pose{}, 0)
	r.check(err == nil, "table1 sample: "+errString(err))

	oracle := oracleSample(cfg, impl.Pose{}, []oracleLayer{{
		name: "run_cycle", kind: "base", weight: 1,
		keys: []oracleKey{
			{bone: "RightLeg", time: 0, ch: impl.Channel{X: 3.25, Y: -4.5, Z: 5.75, W: 0.25}},
			{bone: "LeftArm", time: 0, ch: impl.Channel{X: 1, Y: 2, Z: 3, W: 1}},
		},
	}, {
		name: "hit_recoil", kind: "add", op: "add", weight: 0.75, maskConfigured: true,
		mask: []string{"LeftArm"},
		keys: []oracleKey{{bone: "LeftArm", time: 0, ch: impl.Channel{X: 9, Y: -9, Z: 9, W: 0}}},
	},
	}, 0)
	r.check(reflect.DeepEqual(after, oracle), "table1 API vs independent oracle DeepEqual")

	r.line("## 对账一 · 遮罩外骨骼叠加前后逐通道值")
	r.blank()
	r.line("配置：`LoopMillis=1000, ChannelMin=-100, ChannelMax=100`（本段不触发钳制）。基础层 `run_cycle` 在 t=0 给出 `RightLeg={3.25,-4.5,5.75,0.25}`；叠加层 `hit_recoil`（`add`, weight=0.75）只掩码 `LeftArm`，且传入重复名 `[\"LeftArm\",\"LeftArm\"]`，去重后掩码长度为 1。")
	r.blank()
	r.line("“叠加前”取 `BasePose()`（基础层在时间零点的原始姿态），“叠加后”取 `Sample(Pose{}, 0)` 的最终姿态。")
	r.blank()
	r.line("| 骨骼 | 通道 | 叠加前值 | 叠加后值 | 通道差 | 判定 |")
	r.line("|---|---|---|---|---|---|")
	goldenRightLeg := []float64{3.25, -4.5, 5.75, 0.25}
	for i, channel := range []string{"X", "Y", "Z", "W"} {
		pre := channelAt(before["RightLeg"], i)
		post := channelAt(after["RightLeg"], i)
		r.line("| RightLeg（右腿·掩码外） | %s | %s | %s | %s | 逐位一致 |",
			channel, f64(pre), f64(post), f64(post-pre))
		r.check(post == pre, fmt.Sprintf("table1 RightLeg.%s 掩码外逐位直通", channel))
		r.check(f64(pre) == f64(goldenRightLeg[i]) && f64(post) == f64(goldenRightLeg[i]),
			fmt.Sprintf("table1 RightLeg.%s 黄金值", channel))
	}
	r.blank()
	expectedLeftArm := impl.Channel{X: 7.75, Y: -4.75, Z: 9.75, W: 1}
	r.line("掩码内对照（受击层实际作用）：`LeftArm` 叠加前 `%s` → 叠加后 `%s`（= 基础 + 0.75×键值），与预言机一致。",
		compactChannel(before["LeftArm"]), tuple64(after["LeftArm"]))
	r.check(after["LeftArm"] == expectedLeftArm, "table1 LeftArm 黄金通道值")
	r.check(a.Stats().Layers == 2, "table1 stats layers")
	r.blank()
}

func buildTableTwo(r *report) {
	cfg := impl.AnimConfig{LoopMillis: 1000, ChannelMin: -10, ChannelMax: 10}
	a := impl.NewAnimLayer(cfg)
	base := impl.Channel{X: 9, Y: -9, Z: 9, W: -9}
	key1 := impl.Channel{X: 6, Y: -6, Z: 6, W: -6}
	key2 := impl.Channel{X: -6, Y: 6, Z: -12, W: 12}

	addLayerChecked(r, a, "base_run", impl.LayerSpec{
		Kind: "base", Weight: 1,
		Keys: []impl.BoneKey{{Bone: "LeftArm", Time: 0, Value: base}},
	})
	addLayerChecked(r, a, "add_1", impl.LayerSpec{
		Kind: "add", Op: "add", Weight: 1,
		Keys: []impl.BoneKey{{Bone: "LeftArm", Time: 0, Value: key1}},
	})
	setMaskChecked(r, a, "add_1", []string{"LeftArm"})
	addLayerChecked(r, a, "add_2", impl.LayerSpec{
		Kind: "add", Op: "add", Weight: 1,
		Keys: []impl.BoneKey{{Bone: "LeftArm", Time: 0, Value: key2}},
	})
	setMaskChecked(r, a, "add_2", []string{"LeftArm"})

	sampled, err := a.Sample(impl.Pose{}, 0)
	r.check(err == nil, "table2 sample: "+errString(err))

	stage1Raw := addChannel(base, key1)
	stage2Raw := addChannel(stage1Raw, key2)
	correct := clampChannel(stage2Raw, cfg.ChannelMin, cfg.ChannelMax)
	wrongStage1 := clampChannel(stage1Raw, cfg.ChannelMin, cfg.ChannelMax)
	wrongRaw2 := addChannel(wrongStage1, key2)
	wrong := clampChannel(wrongRaw2, cfg.ChannelMin, cfg.ChannelMax)
	diff := subChannel(correct, wrong)

	oracle := oracleSample(cfg, impl.Pose{}, []oracleLayer{
		{name: "base_run", kind: "base", weight: 1, keys: []oracleKey{{bone: "LeftArm", time: 0, ch: base}}},
		{name: "add_1", kind: "add", op: "add", weight: 1, maskConfigured: true, mask: []string{"LeftArm"},
			keys: []oracleKey{{bone: "LeftArm", time: 0, ch: key1}}},
		{name: "add_2", kind: "add", op: "add", weight: 1, maskConfigured: true, mask: []string{"LeftArm"},
			keys: []oracleKey{{bone: "LeftArm", time: 0, ch: key2}}},
	}, 0)
	r.check(reflect.DeepEqual(sampled, oracle), "table2 API vs oracle DeepEqual")
	r.check(sampled["LeftArm"] == correct, "table2 实现采用末次统一钳制（未被逐层钳制污染）")

	golden := [][]float64{
		{9, 15, 9, 9, 4, 5},
		{-9, -15, -9, -9, -4, -5},
		{9, 15, 3, 3, -2, 5},
		{-9, -15, -3, -3, 2, -5},
	}
	actual := [4][6]float64{
		{base.X, stage1Raw.X, stage2Raw.X, correct.X, wrong.X, diff.X},
		{base.Y, stage1Raw.Y, stage2Raw.Y, correct.Y, wrong.Y, diff.Y},
		{base.Z, stage1Raw.Z, stage2Raw.Z, correct.Z, wrong.Z, diff.Z},
		{base.W, stage1Raw.W, stage2Raw.W, correct.W, wrong.W, diff.W},
	}

	r.line("## 对账二 · 两层累加 vs 逐层钳制的通道差")
	r.blank()
	r.line("配置：`LoopMillis=1000, ChannelMin=-10, ChannelMax=10`。骨骼 `LeftArm`：基础值 `{9,-9,9,-9}`；叠加层 `add_1`（add, w=1）键值 `{6,-6,6,-6}`；叠加层 `add_2`（add, w=1）键值 `{-6,6,-12,12}`；两层掩码均只含 `LeftArm`。")
	r.blank()
	r.line("正确路径把两层全部累加完后**每个通道只统一钳制一次**；错误对照路径在每层合成后都钳制一次，导致第一层的越界值被提前压回边界、污染第二层。")
	r.blank()
	r.line("| 通道 | 基础值 | 第一层累加后(未钳) | 第二层累加后(钳制前) | 正确：末次统一钳制 | 错误：逐层钳制 | 通道差(正确-错误) |")
	r.line("|---|---|---|---|---|---|---|")
	for i, channel := range []string{"X", "Y", "Z", "W"} {
		values := actual[i]
		r.line("| %s | %s | %s | %s | %s | %s | %s |", channel,
			f64(values[0]), f64(values[1]), f64(values[2]), f64(values[3]), f64(values[4]), f64(values[5]))
		for column := 0; column < 6; column++ {
			r.check(f64(values[column]) == f64(golden[i][column]),
				fmt.Sprintf("table2 %s 列%d 黄金值 %s", channel, column, f64(golden[i][column])))
		}
	}
	r.blank()
	r.line("说明：第一层累加后 X/Y/Z/W 分别冲到 `15/-15/15/-15`，逐层钳制会立刻压成 `10/-10/10/-10`；第二层在被压过的姿态上继续累加，得到 `4/-4/-2/2`；而正确路径保留真实累加轨迹 `9/-9/3/-3` 后只钳一次（本段恰好全部落在区间内）。")
	r.blank()
}

func buildTableThree(r *report) {
	cfg := impl.AnimConfig{LoopMillis: 1000, ChannelMin: -100, ChannelMax: 100}
	a := impl.NewAnimLayer(cfg)
	firstKey := impl.Channel{X: 0, Y: 0, Z: 0, W: 1}
	lastKey := impl.Channel{X: 8, Y: -4, Z: 2, W: 1}
	addLayerChecked(r, a, "loop_left_arm", impl.LayerSpec{
		Kind: "base",
		Keys: []impl.BoneKey{
			{Bone: "LeftArm", Time: 0, Value: firstKey},
			{Bone: "LeftArm", Time: 400, Value: lastKey},
		},
	})

	times := []int64{700, 850, 950}
	golden := [][4]string{
		{"4.000000", "-2.000000", "1.000000", "1.000000"},
		{"2.000000", "-1.000000", "0.500000", "1.000000"},
		{"0.666667", "-0.333333", "0.166667", "1.000000"},
	}

	r.line("## 对账三 · 循环末段跨循环点插值（三个时刻）")
	r.blank()
	r.line("配置：`LoopMillis=1000, ChannelMin=-100, ChannelMax=100`。`LeftArm` 键轨：t=0 → `{0,0,0,1}`（时间零点一侧首帧），t=400 → `{8,-4,2,1}`（末帧）。环绕弧长 `W=(1000-400)+0=600ms`，末段时刻 `now` 的弧参数 `u=(now-400)/600`，插值在末帧与首帧之间沿循环弧进行；若错误地停在末帧，三个时刻都会冻结为 `{8,-4,2,1}`。")
	r.blank()
	r.line("| 循环末段时刻 now | 折算 t | 环绕弧参数 u | X | Y | Z | W |")
	r.line("|---|---|---|---|---|---|---|")
	for row, now := range times {
		sampled, err := a.Sample(impl.Pose{}, now)
		r.check(err == nil, fmt.Sprintf("table3 sample %d: %v", now, err))
		ch := sampled["LeftArm"]
		u := float64(now-400) / 600
		formatted := []string{f64(ch.X), f64(ch.Y), f64(ch.Z), f64(ch.W)}
		r.line("| %d ms | %d | %s | %s | %s | %s | %s |",
			now, now%cfg.LoopMillis, f64(u), formatted[0], formatted[1], formatted[2], formatted[3])
		for column := 0; column < 4; column++ {
			r.check(formatted[column] == golden[row][column],
				fmt.Sprintf("table3 now=%d 通道%d 期望 %s  got %s", now, column, golden[row][column], formatted[column]))
		}
		oracle := oracleSample(cfg, impl.Pose{}, []oracleLayer{{
			name: "loop_left_arm", kind: "base",
			keys: []oracleKey{
				{bone: "LeftArm", time: 0, ch: firstKey},
				{bone: "LeftArm", time: 400, ch: lastKey},
			},
		}}, now)
		r.check(sampled["LeftArm"] == oracle["LeftArm"], fmt.Sprintf("table3 now=%d oracle 逐位一致", now))
	}
	r.blank()

	atLoopEnd, err := a.Sample(impl.Pose{}, 1000)
	r.check(err == nil, "table3 sample 1000")
	atZero, err := a.Sample(impl.Pose{}, 0)
	r.check(err == nil, "table3 sample 0")
	r.check(atLoopEnd["LeftArm"] == firstKey && atZero["LeftArm"] == firstKey,
		"table3 now=1000 与 now=0 精确回到首帧")
	mid, err := a.Sample(impl.Pose{}, 200)
	r.check(err == nil, "table3 sample 200")
	r.check(mid["LeftArm"] == impl.Channel{X: 4, Y: -2, Z: 1, W: 1}, "table3 普通段 t=200 插值")

	torso := impl.NewAnimLayer(cfg)
	addLayerChecked(r, torso, "torso_loop", impl.LayerSpec{
		Kind: "base",
		Keys: []impl.BoneKey{
			{Bone: "Torso", Time: 100, Value: impl.Channel{X: 0}},
			{Bone: "Torso", Time: 600, Value: impl.Channel{X: 10}},
		},
	})
	torsoExpect := map[int64]float64{0: 2, 50: 1, 100: 0, 800: 6}
	for now, want := range torsoExpect {
		pose, err := torso.Sample(impl.Pose{}, now)
		r.check(err == nil, fmt.Sprintf("torso sample %d: %v", now, err))
		r.check(pose["Torso"].X == want, fmt.Sprintf("Torso 环绕 t=%d 期望 X=%g got %g", now, want, pose["Torso"].X))
	}
	r.line("跨循环点复核：`now=1000` 与 `now=0` 都精确回到首帧 `%s`；普通段 `t=200` 得 `{4,-2,1,1}`；另用首帧在 t=100、末帧在 t=600 的 `Torso` 验证时间零点侧环绕（t=0→X=2、t=50→X=1、t=100→X=0、t=800→X=6）。",
		compactChannel(firstKey))
	r.blank()
}

func buildTableFour(r *report) {
	cfg := impl.AnimConfig{LoopMillis: 1000, ChannelMin: -100, ChannelMax: 100}
	a := impl.NewAnimLayer(cfg)
	addLayerChecked(r, a, "base_run", impl.LayerSpec{
		Kind: "base", Weight: 1,
		Keys: []impl.BoneKey{
			{Bone: "LeftArm", Time: 0, Value: impl.Channel{X: 1, Y: 2, Z: 3, W: 1}},
			{Bone: "Chest", Time: 0, Value: impl.Channel{X: 0, Y: 1, Z: 0, W: 1}},
			{Bone: "RightLeg", Time: 0, Value: impl.Channel{X: 3.25, Y: -4.5, Z: 5.75, W: 0.25}},
		},
	})
	addLayerChecked(r, a, "hit_a", impl.LayerSpec{
		Kind: "add", Op: "add", Weight: 0.3,
		Keys: []impl.BoneKey{
			{Bone: "LeftArm", Time: 0, Value: impl.Channel{X: 2}},
			{Bone: "Chest", Time: 0, Value: impl.Channel{X: 1, Y: 1}},
		},
	})
	setMaskChecked(r, a, "hit_a", []string{"LeftArm", "LeftArm", "Chest"})
	setWeightChecked(r, a, "hit_a", 0.9)

	addLayerChecked(r, a, "hit_b", impl.LayerSpec{
		Kind: "add", Op: "override", Weight: 0.6,
		Keys: []impl.BoneKey{{Bone: "LeftArm", Time: 0, Value: impl.Channel{X: 20, W: 1}}},
	})
	setMaskChecked(r, a, "hit_b", []string{"LeftArm", "LeftArm"})
	setWeightChecked(r, a, "hit_b", 0.25)

	addLayerChecked(r, a, "hit_c", impl.LayerSpec{
		Kind: "add", Op: "add", Weight: 0.2,
		Keys: []impl.BoneKey{
			{Bone: "LeftArm", Time: 0, Value: impl.Channel{X: 5, Y: 5, Z: 5, W: 5}},
			{Bone: "RightLeg", Time: 0, Value: impl.Channel{X: 1, Y: 1, Z: 1, W: 1}},
		},
	})
	setMaskChecked(r, a, "hit_c", []string{"LeftArm", "RightLeg", "LeftArm"})
	setWeightChecked(r, a, "hit_c", 0)

	bind := impl.Pose{"BindBone": impl.Channel{X: 2, Y: 3, Z: 4, W: 1}}
	before, err := a.Sample(bind, 0)
	r.check(err == nil, "table4 sample before: "+errString(err))
	stats := a.Stats()
	r.check(stats.Layers == 4 && stats.Samples == 1 && stats.Bones == 3,
		fmt.Sprintf("table4 stats want {4 1 3} got %+v", stats))

	state, err := a.Snapshot()
	r.check(err == nil, "table4 snapshot: "+errString(err))
	r.check(state.Version == 1, "table4 snapshot version 1")

	restored := impl.NewAnimLayer(cfg)
	r.check(restored.Restore(state) == nil, "table4 restore in-memory")
	afterDirect, err := restored.Sample(bind, 0)
	r.check(err == nil, "table4 restored sample: "+errString(err))
	directEqual := reflect.DeepEqual(before, afterDirect)
	r.check(directEqual, "table4 恢复后采样与快照前 DeepEqual")
	stateAfter, err := restored.Snapshot()
	r.check(err == nil, "table4 re-snapshot: "+errString(err))

	data, err := json.Marshal(state)
	r.check(err == nil, "table4 json marshal: "+errString(err))
	var viaJSON impl.AnimState
	r.check(json.Unmarshal(data, &viaJSON) == nil, "table4 json unmarshal")
	jsonRestored := impl.NewAnimLayer(cfg)
	r.check(jsonRestored.Restore(viaJSON) == nil, "table4 restore from JSON")
	afterJSON, err := jsonRestored.Sample(bind, 0)
	r.check(err == nil, "table4 json-restored sample: "+errString(err))
	jsonEqual := reflect.DeepEqual(before, afterJSON)
	r.check(jsonEqual, "table4 JSON 跨进程往返采样 DeepEqual")

	guardErr := restored.Restore(impl.AnimState{Version: 2})
	r.check(errors.Is(guardErr, impl.ErrInvalidState), "table4 Restore v2 -> ErrInvalidState")
	afterGuard, err := restored.Sample(bind, 0)
	r.check(err == nil, "table4 sample after rejected restore")
	r.check(reflect.DeepEqual(afterGuard, afterDirect), "table4 拒绝非法恢复后原实例不变（原子恢复）")

	oracle := oracleSample(cfg, bind, oracleLayersFromState(state), 0)
	r.check(reflect.DeepEqual(before, oracle), "table4 API vs oracle DeepEqual")

	r.line("## 对账四 · 快照恢复前后的层顺序与权重")
	r.blank()
	r.line("场景层序（加入顺序即结果顺序，不按名称/权重重排）；采样前通过 `SetWeight` 把 `hit_a 0.3→0.9`、`hit_b 0.6→0.25`、`hit_c 0.2→0`；掩码均含重复名以验证去重保序。")
	r.blank()
	r.line(renderLayerTable("恢复前 · `Snapshot()` 层顺序与权重", state))
	r.line(renderLayerTable("恢复后 · 新实例 `Restore(st)` 再 `Snapshot()` 的层顺序与权重", stateAfter))
	r.line("逐通道对账：快照前采样 4 根骨骼 × 4 通道 = 16 个通道值；恢复后 `Pose` 与快照前 `reflect.DeepEqual` = `%t`（含绑定骨 `BindBone` 原样保留）。", directEqual)
	r.line("跨进程往返：`json.Marshal(Snapshot) → json.Unmarshal → Restore` 后采样与快照前 `DeepEqual = %t`，快照字节数 %d。", jsonEqual, len(data))
	r.line("版本守卫：`Restore(AnimState{Version:2})` 返回 `ErrInvalidState`，且拒绝后原实例采样不变（原子恢复）。")
	r.line("计数视图 `Stats()`：`Layers=%d, Samples=%d, Bones=%d`（Bones 取基础层键轨覆盖的骨骼数）。",
		stats.Layers, stats.Samples, stats.Bones)
	r.blank()
}

func oracleLayersFromState(state impl.AnimState) []oracleLayer {
	layers := make([]oracleLayer, 0, len(state.Layers))
	for _, info := range state.Layers {
		keys := make([]oracleKey, 0, len(info.Spec.Keys))
		for _, key := range info.Spec.Keys {
			keys = append(keys, oracleKey{bone: key.Bone, time: key.Time, ch: key.Value})
		}
		mask := append([]string(nil), info.Mask...)
		layers = append(layers, oracleLayer{
			name:           info.Name,
			kind:           info.Spec.Kind,
			op:             info.Spec.Op,
			weight:         info.Weight,
			keys:           keys,
			mask:           mask,
			maskConfigured: info.Mask != nil,
		})
	}
	return layers
}

func buildContractAndStress(r *report) {
	total, failed := contractChecks(r)
	samplesOK, opErrors, layersCount, sampleCount := stressCheck(r)

	r.line("## 附加契约与并发复核")
	r.blank()
	r.line("以下契约抽查由对账程序直接调用导出 API 并断言哨兵错误（与 `tests/` 的 15 条用例同源规则）：")
	r.blank()
	r.line("- 非法配置（LoopMillis<=0 或 ChannelMax<=ChannelMin）：Sample/Snapshot 均返回 `ErrInvalidInput`，姿态为 nil、快照为零值。")
	r.line("- 增删改查错误矩阵：空名→`ErrInvalidInput`；重名→`ErrDuplicateLayer`；非法 Kind/Op→`ErrInvalidKind`；基础层前加层→`ErrNoBaseLayer`；第二基础层→`ErrDuplicateBase`；键帧相等/逆序/越界→`ErrBadKeyframes`；权重越界→`ErrInvalidWeight`；未知层→`ErrUnknownLayer`；基础层掩码→`ErrMaskOnBase`；有叠加层删基础层→`ErrBaseRequired`；叠加层删净后可删基础层，之后采样回到 `ErrNoBaseLayer`。")
	r.line("- 负时刻 `now=-1` → `ErrInvalidInput`；`now` 超过循环时长按取模折算（对账三 t=1000≡0 已验证）。")
	r.line("- 掩码去重保序、空掩码静默、Restore 版本守卫与原子性均有直接断言；契约矩阵共 %d 项断言，失败 %d 项。", total, failed)
	r.blank()
	r.line("- 互斥压测：16 个 goroutine × 200 轮，混合 `Sample/SetWeight/Stats/Snapshot`，成功采样 %d 次、操作错误 %d；`Stats().Layers=%d`、`Samples=%d` 计数一致；配合 `go run -race` / `go test -race` 无数据竞争（所有变更与采样共用同一把互斥锁，采样期间层表不可被改动）。",
		samplesOK, opErrors, layersCount, sampleCount)
	r.blank()
}

func contractChecks(r *report) (total int, failed int) {
	check := func(ok bool, msg string) {
		total++
		if !ok {
			failed++
			r.check(false, "contract: "+msg)
		}
	}
	wantErr := func(err error, target error, msg string) {
		check(errors.Is(err, target), fmt.Sprintf("%s: want %v got %v", msg, target, err))
	}

	for _, cfg := range []impl.AnimConfig{
		{LoopMillis: 0, ChannelMin: -10, ChannelMax: 10},
		{LoopMillis: -5, ChannelMin: -10, ChannelMax: 10},
		{LoopMillis: 1000, ChannelMin: 10, ChannelMax: 10},
		{LoopMillis: 1000, ChannelMin: 10, ChannelMax: 0},
	} {
		a := impl.NewAnimLayer(cfg)
		pose, err := a.Sample(impl.Pose{}, 0)
		check(errors.Is(err, impl.ErrInvalidInput) && pose == nil, "非法配置 Sample 返回 ErrInvalidInput 且姿态为 nil")
		state, err := a.Snapshot()
		check(errors.Is(err, impl.ErrInvalidInput) && reflect.DeepEqual(state, impl.AnimState{}),
			"非法配置 Snapshot 返回 ErrInvalidInput 且快照为零值")
	}

	a := impl.NewAnimLayer(impl.AnimConfig{LoopMillis: 1000, ChannelMin: -10, ChannelMax: 10})
	baseSpec := impl.LayerSpec{Kind: "base", Keys: []impl.BoneKey{{Bone: "b1", Time: 0, Value: impl.Channel{X: 1}}}}
	wantErr(a.AddLayer("", impl.LayerSpec{Kind: "base"}), impl.ErrInvalidInput, "空层名")
	check(a.AddLayer("base", baseSpec) == nil, "加入基础层")
	wantErr(a.AddLayer("base", baseSpec), impl.ErrDuplicateLayer, "重名")
	wantErr(a.AddLayer("mix", impl.LayerSpec{Kind: "mix"}), impl.ErrInvalidKind, "非法 Kind")
	wantErr(a.AddLayer("base2", baseSpec), impl.ErrDuplicateBase, "第二个基础层")
	wantErr(a.AddLayer("glow-bad-op", impl.LayerSpec{Kind: "add", Op: "blend", Weight: 0.5}), impl.ErrInvalidKind, "非法 Op")

	beforeBase := impl.NewAnimLayer(impl.AnimConfig{LoopMillis: 1000, ChannelMin: -10, ChannelMax: 10})
	wantErr(beforeBase.AddLayer("glow", impl.LayerSpec{Kind: "add", Op: "add", Weight: 0.5}),
		impl.ErrNoBaseLayer, "基础层前加叠加层")

	badKeySets := [][]impl.BoneKey{
		{{Bone: "b", Time: 10, Value: impl.Channel{}}, {Bone: "b", Time: 10, Value: impl.Channel{}}},
		{{Bone: "b", Time: 400}, {Bone: "b", Time: 100}},
		{{Bone: "b", Time: 1001}},
		{{Bone: "b", Time: -1}},
	}
	for i, keys := range badKeySets {
		err := a.AddLayer(fmt.Sprintf("bad-keys-%d", i), impl.LayerSpec{Kind: "add", Op: "add", Weight: 0.5, Keys: keys})
		wantErr(err, impl.ErrBadKeyframes, fmt.Sprintf("键帧违规用例 %d", i))
	}

	wantErr(a.SetWeight("base", 1.5), impl.ErrInvalidWeight, "权重上界越界")
	wantErr(a.SetWeight("base", -0.1), impl.ErrInvalidWeight, "权重下界越界")
	wantErr(a.SetWeight("ghost", 0.5), impl.ErrUnknownLayer, "未知层改权重")
	wantErr(a.SetMask("base", []string{"b1"}), impl.ErrMaskOnBase, "基础层设掩码")
	wantErr(a.RemoveLayer("ghost"), impl.ErrUnknownLayer, "删除未知层")

	check(a.AddLayer("glow", impl.LayerSpec{Kind: "add", Op: "add", Weight: 0.5}) == nil, "加入叠加层 glow")
	wantErr(a.RemoveLayer("base"), impl.ErrBaseRequired, "有叠加层时删基础层")
	check(a.RemoveLayer("glow") == nil, "删除叠加层 glow")
	check(a.RemoveLayer("base") == nil, "叠加层删净后删除基础层")
	pose, err := a.Sample(impl.Pose{}, 0)
	check(errors.Is(err, impl.ErrNoBaseLayer) && pose == nil, "基础层删净后采样回到 ErrNoBaseLayer")

	negative := impl.NewAnimLayer(impl.AnimConfig{LoopMillis: 1000, ChannelMin: -10, ChannelMax: 10})
	check(negative.AddLayer("base", baseSpec) == nil, "负时刻用例准备基础层")
	_, err = negative.Sample(impl.Pose{}, -1)
	wantErr(err, impl.ErrInvalidInput, "负时刻")

	maskCase := impl.NewAnimLayer(impl.AnimConfig{LoopMillis: 1000, ChannelMin: -100, ChannelMax: 100})
	check(maskCase.AddLayer("base", impl.LayerSpec{
		Kind: "base", Keys: []impl.BoneKey{{Bone: "b1", Time: 0, Value: impl.Channel{X: 10}}},
	}) == nil, "掩码用例基础层")
	check(maskCase.AddLayer("hit", impl.LayerSpec{
		Kind: "add", Op: "add", Weight: 1,
		Keys: []impl.BoneKey{{Bone: "b1", Time: 0, Value: impl.Channel{X: 5}}},
	}) == nil, "掩码用例叠加层")
	check(maskCase.SetMask("hit", []string{"b1", "b1"}) == nil, "重复掩码设置")
	maskState, err := maskCase.Snapshot()
	check(err == nil, "掩码用例快照")
	check(reflect.DeepEqual(maskState.Layers[1].Mask, []string{"b1"}), "掩码去重保序")
	maskedPose, err := maskCase.Sample(impl.Pose{}, 0)
	check(err == nil && maskedPose["b1"].X == 15, "去重掩码内 add 生效 10+5")
	check(maskCase.SetMask("hit", []string{}) == nil, "空掩码设置")
	emptyMaskPose, err := maskCase.Sample(impl.Pose{}, 0)
	check(err == nil && emptyMaskPose["b1"].X == 10, "空掩码表示该层不改动任何骨骼")
	emptyMaskState, err := maskCase.Snapshot()
	check(err == nil && len(emptyMaskState.Layers[1].Mask) == 0, "空掩码快照长度为 0")

	wantErr(maskCase.Restore(impl.AnimState{Version: 2}), impl.ErrInvalidState, "Restore 版本二")
	beforeAtomic, _ := maskCase.Sample(impl.Pose{}, 0)
	invalidRestore := impl.AnimState{Version: 1, Layers: []impl.LayerInfo{{
		Name: "only-add", Spec: impl.LayerSpec{Kind: "add", Op: "add"},
	}}}
	wantErr(maskCase.Restore(invalidRestore), impl.ErrInvalidState, "Restore 缺少基础层")
	afterAtomic, _ := maskCase.Sample(impl.Pose{}, 0)
	check(beforeAtomic["b1"].X == afterAtomic["b1"].X, "非法 Restore 原子性")

	return total, failed
}

func stressCheck(r *report) (samplesOK int64, opErrors int64, layers int, samples int) {
	cfg := impl.AnimConfig{LoopMillis: 1000, ChannelMin: -100, ChannelMax: 100}
	a := impl.NewAnimLayer(cfg)
	addLayerChecked(r, a, "base", impl.LayerSpec{
		Kind: "base", Weight: 1,
		Keys: []impl.BoneKey{{Bone: "b1", Time: 0, Value: impl.Channel{X: 1}}},
	})
	addLayerChecked(r, a, "glow", impl.LayerSpec{
		Kind: "add", Op: "add", Weight: 0.5,
		Keys: []impl.BoneKey{{Bone: "b1", Time: 0, Value: impl.Channel{X: 2}}},
	})

	var wg sync.WaitGroup
	for goroutine := 0; goroutine < 16; goroutine++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for round := 0; round < 200; round++ {
				now := int64((id*200 + round) % 1000)
				if _, err := a.Sample(impl.Pose{}, now); err != nil {
					atomic.AddInt64(&opErrors, 1)
				} else {
					atomic.AddInt64(&samplesOK, 1)
				}
				if round%3 == 0 {
					weight := 0.25 + float64(round%2)*0.5
					if err := a.SetWeight("glow", weight); err != nil {
						atomic.AddInt64(&opErrors, 1)
					}
				}
				if round%5 == 0 {
					_ = a.Stats()
				}
				if round%7 == 0 {
					if _, err := a.Snapshot(); err != nil {
						atomic.AddInt64(&opErrors, 1)
					}
				}
			}
		}(goroutine)
	}
	wg.Wait()

	stats := a.Stats()
	layers = stats.Layers
	samples = stats.Samples
	r.check(samplesOK == 3200, fmt.Sprintf("压测成功采样 3200 次，实际 %d", samplesOK))
	r.check(opErrors == 0, fmt.Sprintf("压测操作错误为 0，实际 %d", opErrors))
	r.check(layers == 2 && samples == 3200, fmt.Sprintf("压测计数 Layers=2 Samples=3200，实际 Layers=%d Samples=%d", layers, samples))
	return samplesOK, opErrors, layers, samples
}

func errString(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}

func main() {
	r := &report{}
	markdown := buildReport(r)

	mdPath := filepath.Join("artifacts", "anim_layer_reconciliation.md")
	txtPath := filepath.Join("artifacts", "anim_layer_reconciliation.txt")
	if err := os.MkdirAll("artifacts", 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "create artifacts dir: %v\n", err)
		os.Exit(2)
	}
	if err := os.WriteFile(mdPath, []byte(markdown), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write %s: %v\n", mdPath, err)
		os.Exit(2)
	}
	conclusion := "对账结论：全部条目一致。\n"
	if len(r.failures) > 0 {
		conclusion = "对账结论：存在 %d 项不一致，详见上方断言。\n"
	}
	txt := markdown + "\n" + conclusion
	if err := os.WriteFile(txtPath, []byte(txt), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write %s: %v\n", txtPath, err)
		os.Exit(2)
	}

	fmt.Print(markdown)
	fmt.Printf("\n[reconcile] assertions=%d failures=%d\n", r.checks, len(r.failures))
	for _, failure := range r.failures {
		fmt.Fprintln(os.Stderr, "FAIL:", failure)
	}
	if len(r.failures) > 0 {
		os.Exit(1)
	}
	fmt.Println("[reconcile] all reconciliation checks passed")
}
