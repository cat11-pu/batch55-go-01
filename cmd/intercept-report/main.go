// Command intercept-report 用 ProtoKeyGuard 的真实实现复现热更新演练中的
// 三类拦截场景，并生成交付物《拦截清单》(artifacts/intercept_checklist.md)。
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	guard "gsb/batch55-go-vuln-11"
)

const fullWidthProto = "\uff3f\uff3fproto\uff3f\uff3f" // ＿＿proto＿＿

type foldCase struct {
	label string
	raw   string
	want  string
}

type compareRow struct {
	path   string
	before string
	after  string
	equal  bool
}

func main() {
	out := flag.String("out", "artifacts/intercept_checklist.md", "report output path")
	flag.Parse()

	var report bytes.Buffer
	w := &report

	g := guard.NewGuard(guard.GuardConfig{})
	now := time.Now().In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04:05 MST")

	fmt.Fprintf(w, "# ProtoKeyGuard 拦截清单\n\n")
	fmt.Fprintf(w, "- 任务范围：`gsb/batch55-go-vuln-11` / `proto_key_guard.go`（包 `task`，类型 `ProtoKeyGuard`）\n")
	fmt.Fprintf(w, "- 生成方式：`go run ./cmd/intercept-report`，所有结果均由当前实现真实运行得到\n")
	fmt.Fprintf(w, "- 生成时间：%s\n", now)
	fmt.Fprintf(w, "- 默认受保护段：`__proto__`、`constructor`、`prototype`；所有比较均使用 `Fold` 折叠后的形态\n\n")

	// ---------- 场景一：全角 proto 键折叠比较 ----------
	foldCases := []foldCase{
		{label: "全角下划线拼出的 proto 键（演练主样本）", raw: fullWidthProto, want: "__proto__"},
		{label: "全角下划线 + 全角小写字母", raw: "\uff3f\uff3f\uff50\uff52\uff4f\uff54\uff4f\uff3f\uff3f", want: "__proto__"},
		{label: "全角大写 PROTOTYPE", raw: "\uff30\uff32\uff2f\uff34\uff2f\uff34\uff39\uff30\uff25", want: "prototype"},
		{label: "全角大写 CONSTRUCTOR", raw: "\uff23\uff2f\uff2e\uff33\uff34\uff32\uff35\uff23\uff34\uff2f\uff32", want: "constructor"},
		{label: "全角空格首尾包裹", raw: "\u3000__proto__\u3000", want: "__proto__"},
	}

	fmt.Fprintf(w, "## 1. 全角写法的 proto 键：折叠与比较结果\n\n")
	fmt.Fprintf(w, "`Fold` 规则：`U+3000` 全角空格折为普通空格；`U+FF01–U+FF5E` 全角 ASCII 区段减去 `0xFEE0` 折回半角；随后 `TrimSpace` 去首尾空白并 `ToLower`。\n\n")
	fmt.Fprintf(w, "| # | 原始键（Go 字面量） | 可见写法 | Fold 结果 | Protected | Merge 返回 | 冲突完整路径 |\n")
	fmt.Fprintf(w, "|---|---|---|---|---|---|---|\n")
	for i, tc := range foldCases {
		folded := g.Fold(tc.raw)
		if folded != tc.want {
			fatalf("Fold(%q) = %q, want %q", tc.raw, folded, tc.want)
		}
		protected := g.Protected(tc.raw)
		if !protected {
			fatalf("Protected(%q) = false, folded = %q", tc.raw, folded)
		}
		probe := map[string]any{tc.raw: map[string]any{"polluted": true}}
		err := g.Merge(map[string]any{"keep": 1}, probe)
		if !errors.Is(err, guard.ErrProtectedKey) {
			fatalf("case %d: want ErrProtectedKey, got %v", i+1, err)
		}
		conflict, ok := g.LastConflict()
		if !ok || conflict.Path != tc.raw {
			fatalf("case %d: conflict = %+v ok=%v, want path %q", i+1, conflict, ok, tc.raw)
		}
		fmt.Fprintf(w, "| %d | `%s` | `%s` | `%s` | **true** | `ErrProtectedKey` | `%s` |\n",
			i+1, goQuote(tc.raw), displayKey(tc.raw), folded, goQuote(conflict.Path))
	}
	fmt.Fprintf(w, "\n码点明细（非 ASCII 部分）：\n\n")
	for _, tc := range foldCases {
		fmt.Fprintf(w, "- %s：`%s` → Fold `%s`\n", tc.label, codepoints(tc.raw), g.Fold(tc.raw))
	}
	fmt.Fprintf(w, "\n首次命中样例错误信息：`%v`\n", mustError(g, map[string]any{fullWidthProto: map[string]any{"polluted": true}}))

	// ---------- 场景二：数组元素里的受保护键 ----------
	fmt.Fprintf(w, "\n## 2. 数组元素内受保护键的命中完整路径\n\n")
	arraySrc := map[string]any{
		"env": "gray",
		"items": []any{
			map[string]any{"name": "order-api", "port": 8080, "__proto__": map[string]any{"polluted": true}},
			map[string]any{"name": "raw-element"},
		},
	}
	arrayPaths := g.Paths(arraySrc)
	fmt.Fprintf(w, "覆盖片段（JSON 形态，首个数组元素对象内夹带 `__proto__`）：\n\n")
	fmt.Fprintf(w, "```json\n%s\n```\n\n", mustJSON(arraySrc))
	fmt.Fprintf(w, "`Paths` 展开顺序（父先于子、同级字典序、数组下标）：\n\n")
	fmt.Fprintf(w, "```text\n%s\n```\n\n", strings.Join(arrayPaths, "\n"))

	arrayDst := map[string]any{"items": []any{map[string]any{"name": "old-instance"}}, "env": "prod"}
	arrayBefore, err := g.Snapshot(arrayDst)
	if err != nil {
		fatalf("snapshot array scenario: %v", err)
	}
	arrayErr := g.Merge(arrayDst, arraySrc)
	arrayConflict, arrayOK := g.LastConflict()
	if !errors.Is(arrayErr, guard.ErrProtectedKey) {
		fatalf("array scenario: want ErrProtectedKey, got %v", arrayErr)
	}
	if !arrayOK || arrayConflict.Path != "items[0].__proto__" {
		fatalf("array conflict = %+v ok=%v", arrayConflict, arrayOK)
	}
	if !reflect.DeepEqual(arrayDst, arrayBefore.Data) {
		fatalf("array scenario target mutated after rejection")
	}
	fmt.Fprintf(w, "合并结果：`%v`\n\n", arrayErr)
	fmt.Fprintf(w, "**首个命中的完整路径：`%s`**（冲突键段 `Key = %s`，按折叠形态 `%s` 命中默认集合）。\n\n",
		arrayConflict.Path, goQuote(arrayConflict.Key), g.Fold(arrayConflict.Key))

	extraArrayHits := []struct {
		name string
		src  map[string]any
		want string
	}{
		{
			name: "第二个数组元素内 constructor",
			src: map[string]any{"rows": []any{
				"raw",
				map[string]any{"constructor": map[string]any{"x": 1}},
			}},
			want: "rows[1].constructor",
		},
		{
			name: "嵌套数组元素内 prototype",
			src: map[string]any{"grid": []any{
				[]any{map[string]any{"prototype": 1}},
			}},
			want: "grid[0][0].prototype",
		},
		{
			name: "Extra 追加键进入数组对象",
			src: map[string]any{"list": []any{
				map[string]any{"_class": "x"},
			}},
			want: "list[0]._class",
		},
	}
	extraGuard := guard.NewGuard(guard.GuardConfig{Extra: []string{"_class"}})
	fmt.Fprintf(w, "更多数组/嵌套位置的命中路径（同一两阶段预检规则）：\n\n")
	fmt.Fprintf(w, "| 场景 | 命中完整路径 | 结果 |\n|---|---|---|\n")
	for _, tc := range extraArrayHits {
		hitGuard := extraGuard
		if tc.name != "Extra 追加键进入数组对象" {
			hitGuard = g
		}
		err := hitGuard.Merge(map[string]any{}, tc.src)
		conflict, ok := hitGuard.LastConflict()
		if !errors.Is(err, guard.ErrProtectedKey) || !ok || conflict.Path != tc.want {
			fatalf("extra array case %q: err=%v conflict=%+v ok=%v want %q", tc.name, err, conflict, ok, tc.want)
		}
		fmt.Fprintf(w, "| %s | `%s` | `ErrProtectedKey` |\n", tc.name, conflict.Path)
	}

	// ---------- 场景三：失败合并前后逐键比对 ----------
	fmt.Fprintf(w, "\n## 3. 一次失败合并前后目标对象逐键比对\n\n")
	atomicGuard := guard.NewGuard(guard.GuardConfig{})
	dst := map[string]any{
		"service":       "order-api",
		"replica":       "gray-3",
		"region":        "cn-east",
		"max_conn":      64,
		"feature_flags": map[string]any{"new_checkout": false, "timeout_ms": 500},
		"items":         []any{map[string]any{"name": "order-api", "port": 8080}},
	}
	fragment := map[string]any{
		"service":       "order-api-canary",
		"replica":       "gray-9",
		"max_conn":      128,
		"feature_flags": map[string]any{"timeout_ms": 900, "canary": true},
		"items":         []any{map[string]any{"name": "evil", "port": 1}},
		fullWidthProto:  map[string]any{"polluted": "gray-instance-default"},
	}

	beforeSnap, err := atomicGuard.Snapshot(dst)
	if err != nil {
		fatalf("before snapshot: %v", err)
	}
	beforeJSON := mustJSONIndent(beforeSnap.Data)
	mergeErr := atomicGuard.Merge(dst, fragment)
	afterConflict, afterOK := atomicGuard.LastConflict()
	afterStats := atomicGuard.Stats()
	if !errors.Is(mergeErr, guard.ErrProtectedKey) {
		fatalf("atomic scenario: want ErrProtectedKey, got %v", mergeErr)
	}
	if !afterOK || afterConflict.Path != fullWidthProto {
		fatalf("atomic scenario conflict = %+v ok=%v", afterConflict, afterOK)
	}
	afterJSON := mustJSONIndent(dst)
	if !reflect.DeepEqual(dst, beforeSnap.Data) {
		fatalf("target differs after failed merge")
	}

	fmt.Fprintf(w, "提交前目标（灰度实例现有配置，快照深拷贝）：\n\n```json\n%s\n```\n\n", beforeJSON)
	fmt.Fprintf(w, "本次提交的覆盖片段（含全角下划线键与多项正常覆盖）：\n\n```json\n%s\n```\n\n", mustJSONIndent(fragment))
	fmt.Fprintf(w, "合并返回：`%v`；冲突记录：`{Path: %s, Key: %s}`。\n\n",
		mergeErr, goQuote(afterConflict.Path), goQuote(afterConflict.Key))

	rows := buildCompareRows(beforeSnap.Data, dst)
	fmt.Fprintf(w, "逐键比对（展平到全部路径；`值` 为该路径节点的实际内容）：\n\n")
	fmt.Fprintf(w, "| 键路径 | 提交前的值 | 失败合并后的值 | 比对 |\n|---|---|---|---|\n")
	allEqual := true
	for _, row := range rows {
		status := "一致（未改动）"
		if !row.equal {
			status = "**不一致**"
			allEqual = false
		}
		fmt.Fprintf(w, "| `%s` | `%s` | `%s` | %s |\n", row.path, escapeCell(row.before), escapeCell(row.after), status)
	}
	fmt.Fprintf(w, "\n比对结论：%d 个路径全部一致 = %v；`reflect.DeepEqual(提交前快照, 失败后目标)` = **%v**。\n\n",
		len(rows), allEqual, reflect.DeepEqual(dst, beforeSnap.Data))
	fmt.Fprintf(w, "失败合并后目标对象 JSON（与提交前逐字节语义相同）：\n\n```json\n%s\n```\n\n", afterJSON)
	fmt.Fprintf(w, "守卫计数：`Stats() = %+v`（成功合并 %d 次、拦截 %d 次、最近展开路径 %d 条）。\n",
		afterStats, afterStats.Merges, afterStats.Blocked, afterStats.Paths)

	// ---------- 结论 ----------
	fmt.Fprintf(w, "\n## 4. 结论与处置要点\n\n")
	fmt.Fprintf(w, "- 全角下划线 `＿`(U+FF3F) 经 `Fold` 折回半角 `_`，`＿＿proto＿＿` 与全角字母变体一律比较为 `__proto__`，在预检阶段即被拦截。\n")
	fmt.Fprintf(w, "- 数组不会阻断路径展开：`items[0].__proto__`、`rows[1].constructor`、`grid[0][0].prototype` 等数组元素内部的同名键都能得到完整下标路径并命中。\n")
	fmt.Fprintf(w, "- `Merge` 在同一把守卫锁内完成“整份展开 + 逐段预检 + 一次性写入”；命中即返回 `ErrProtectedKey`，写入阶段不启动，目标（含原有嵌套对象与数组）零变化。\n")
	fmt.Fprintf(w, "- 重复合并幂等；`SetProtected` 折叠去重且空键整批拒绝；`Snapshot/Restore` 以版本 1 搬运目标深拷贝与 Merges/Conflicts 计数，支持 JSON 持久化跨重启延续。\n")

	// ---------- 场景四：自查证据 ----------
	fmt.Fprintf(w, "\n## 5. 自查命令与结果\n\n")
	for _, command := range [][]string{
		{"go", "test", "./...", "-count=1"},
		{"go", "test", "-race", "./...", "-count=1"},
		{"go", "vet", "./..."},
	} {
		output, err := runCommand(command...)
		fmt.Fprintf(w, "命令：`%s`\n\n```text\n%s\n```\n\n", strings.Join(command, " "), strings.TrimRight(output, "\n"))
		if err != nil {
			fatalf("verification command failed (%s): %v\n%s", strings.Join(command, " "), err, output)
		}
	}

	content := report.Bytes()
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(*out, content, 0o644); err != nil {
		fatalf("write %s: %v", *out, err)
	}
	chineseName := filepath.Join(filepath.Dir(*out), "拦截清单.md")
	if err := os.WriteFile(chineseName, content, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "warning: write %s: %v\n", chineseName, err)
	}
	fmt.Print(string(content))
	fmt.Fprintf(os.Stderr, "\nREPORT CHECKS PASSED; wrote %s and %s (%d bytes)\n", *out, chineseName, len(content))
}

func buildCompareRows(before, after map[string]any) []compareRow {
	beforePaths := collectPathValues("", before)
	afterPaths := collectPathValues("", after)
	pathSet := map[string]struct{}{}
	for p := range beforePaths {
		pathSet[p] = struct{}{}
	}
	for p := range afterPaths {
		pathSet[p] = struct{}{}
	}
	paths := make([]string, 0, len(pathSet))
	for p := range pathSet {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	rows := make([]compareRow, 0, len(paths))
	for _, p := range paths {
		bv, bok := beforePaths[p]
		av, aok := afterPaths[p]
		equal := bok && aok && reflect.DeepEqual(bv, av)
		rows = append(rows, compareRow{
			path:   p,
			before: formatValue(bv, bok),
			after:  formatValue(av, aok),
			equal:  equal,
		})
	}
	return rows
}

// collectPathValues 收集根映射下每个路径节点 -> 该节点值。
func collectPathValues(prefix string, value any) map[string]any {
	out := map[string]any{}
	collectInto(prefix, value, out)
	return out
}

func collectInto(prefix string, value any, out map[string]any) {
	switch typed := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for k := range typed {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			path := joinPath(prefix, k)
			out[path] = typed[k]
			collectInto(path, typed[k], out)
		}
	case []any:
		for i, elem := range typed {
			path := fmt.Sprintf("%s[%d]", prefix, i)
			out[path] = elem
			collectInto(path, elem, out)
		}
	}
}

func joinPath(prefix, key string) string {
	if prefix == "" {
		return key
	}
	return prefix + "." + key
}

func formatValue(value any, present bool) string {
	if !present {
		return "<缺失>"
	}
	switch typed := value.(type) {
	case string:
		return fmt.Sprintf("%q", typed)
	case map[string]any, []any:
		raw, err := json.Marshal(typed)
		if err != nil {
			return fmt.Sprintf("%v", typed)
		}
		return string(raw)
	case nil:
		return "null"
	default:
		return fmt.Sprintf("%v", typed)
	}
}

func escapeCell(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

func goQuote(s string) string {
	return fmt.Sprintf("%q", s)
}

func displayKey(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 0x20 && r < 0x7F {
			b.WriteRune(r)
		} else if r == '\u3000' {
			b.WriteString("␣")
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func codepoints(s string) string {
	parts := make([]string, 0, len(s))
	for _, r := range s {
		if r >= 0x80 || r == '\u3000' {
			parts = append(parts, fmt.Sprintf("U+%04X", r))
		} else {
			parts = append(parts, fmt.Sprintf("%q", r))
		}
	}
	return strings.Join(parts, " ")
}

func mustJSON(value any) string {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		fatalf("json: %v", err)
	}
	return string(raw)
}

func mustJSONIndent(value any) string { return mustJSON(value) }

func mustError(g *guard.ProtoKeyGuard, src map[string]any) error {
	return g.Merge(map[string]any{"keep": 1}, src)
}

func runCommand(args ...string) (string, error) {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = "."
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "REPORT GENERATION FAILED: "+format+"\n", args...)
	os.Exit(1)
}
