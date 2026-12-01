package main

import (
	"encoding/json"
	"errors"
	"fmt"

	impl "gsb/batch55-go-vuln-07"
)

func check(err error, want error, step string) {
	if !errors.Is(err, want) {
		panic(fmt.Sprintf("%s: want %v, got %v", step, want, err))
	}
	fmt.Printf("  -> %s => %v\n", step, err)
}

func main() {
	tr := impl.NewTracker(impl.TaintConfig{})

	fmt.Println("== 三个用户来源打标签 ==")
	u1, err := tr.Source("u1", "{{7*7}}")
	if err != nil {
		panic(err)
	}
	fmt.Printf("Source(u1, %q) -> Value=%q Label=%q Count=%d\n", u1.Value, u1.Value, u1.Label, u1.Count)

	u2, err := tr.Source("u2", "xx{{7*7}}yy")
	if err != nil {
		panic(err)
	}
	fmt.Printf("Source(u2, %q) -> Value=%q Label=%q Count=%d\n", u2.Value, u2.Value, u2.Label, u2.Count)

	u3, err := tr.Source("u3", "Alice")
	if err != nil {
		panic(err)
	}
	fmt.Printf("Source(u3, %q) -> Value=%q Label=%q Count=%d\n", u3.Value, u3.Value, u3.Label, u3.Count)

	fmt.Println("\n== 路径一：u1 被拼进模板源码（预览区花括号表达式） ==")
	src1 := tr.Concat(tr.Constant("preview: "), u1)
	fmt.Printf("Concat(Constant(\"preview: \"), u1) -> Value=%q Label=%q Count=%d\n", src1.Value, src1.Label, src1.Count)
	check(tr.Compile("preview", src1), impl.ErrTaintedTemplateSource, "Compile(preview, 拼接源)")

	fmt.Println("\n== 路径二：u2 被规整成子串后仍被认出（切片不丢标签） ==")
	sub, err := tr.Slice(u2, 2, 9)
	if err != nil {
		panic(err)
	}
	fmt.Printf("Slice(u2, 2, 9) 字节区间 -> Value=%q Label=%q Count=%d  (原文长度 %d)\n", sub.Value, sub.Label, sub.Count, len(u2.Value))
	check(tr.Compile("preview-slice", sub), impl.ErrTaintedTemplateSource, "Compile(preview-slice, 子串)")

	benign, err := tr.Slice(u2, 0, 2)
	if err != nil {
		panic(err)
	}
	fmt.Printf("再切一个看似无害的前缀 Slice(u2, 0, 2) -> Value=%q Label=%q Count=%d\n", benign.Value, benign.Label, benign.Count)
	check(tr.Compile("benign-prefix", benign), impl.ErrTaintedTemplateSource, "Compile(benign-prefix, 无害子串)")

	fmt.Println("\n== 路径三：u3 作为变量绑定是数据，常量模板正常编译 ==")
	check(tr.Bind("page", "name", u3), nil, "Bind(page, name, u3)")
	constTpl := tr.Constant("Hello {{.name}}")
	fmt.Printf("Constant(%q) -> Label=%q Count=%d\n", constTpl.Value, constTpl.Label, constTpl.Count)
	check(tr.Compile("page", constTpl), nil, "Compile(page, 常量模板)")

	fmt.Println("\n== 同一 id(u1) 两次拼进同一模板(render) ==")
	twice := tr.Concat(u1, tr.Constant("||"), u1)
	fmt.Printf("Concat(u1, Constant(\"||\"), u1) -> Value=%q Label=%q Count=%d\n", twice.Value, twice.Label, twice.Count)
	check(tr.Compile("render", twice), impl.ErrTaintedTemplateSource, "Compile(render, 双拼源)")

	fmt.Println("\n== Report（先按 ID 增序，再按模板名增序） ==")
	for _, f := range tr.Report() {
		fmt.Printf("Flow{Template: %-14q ID: %-3q Occurrences: %d}\n", f.Template, f.ID, f.Occurrences)
	}

	fmt.Println("\n== Stats ==")
	st := tr.Stats()
	fmt.Printf("Stats{Sources: %d, Binds: %d, Compiles: %d, Rejections: %d}\n", st.Sources, st.Binds, st.Compiles, st.Rejections)

	fmt.Println("\n== 快照跨重启恢复 ==")
	snap, err := tr.Snapshot()
	if err != nil {
		panic(err)
	}
	data, err := json.Marshal(snap)
	if err != nil {
		panic(err)
	}
	fmt.Printf("Snapshot JSON: %s\n", data)

	var reopened impl.TaintState
	if err := json.Unmarshal(data, &reopened); err != nil {
		panic(err)
	}
	restarted := impl.NewTracker(impl.TaintConfig{})
	if err := restarted.Restore(reopened); err != nil {
		panic(err)
	}
	fmt.Println("重启后 Report:")
	for _, f := range restarted.Report() {
		fmt.Printf("Flow{Template: %-14q ID: %-3q Occurrences: %d}\n", f.Template, f.ID, f.Occurrences)
	}

	err = restarted.Restore(impl.TaintState{Version: 2, Flows: snap.Flows})
	fmt.Printf("Restore(Version=2) => %v (errors.Is ErrStateMismatch=%v)\n", err, errors.Is(err, impl.ErrStateMismatch))

	fmt.Println("\n== 同一份双拼输入重复编译的累计次数 ==")
	check(tr.Compile("render", twice), impl.ErrTaintedTemplateSource, "再次 Compile(render, 同一双拼源)")
	check(tr.Compile("render", twice), impl.ErrTaintedTemplateSource, "第三次 Compile(render, 同一双拼源)")
	for _, f := range tr.Report() {
		if f.Template == "render" && f.ID == "u1" {
			fmt.Printf("render/u1 最终 Occurrences=%d （首次登记 %d + 两次重复各累加 Count=%d）\n", f.Occurrences, 2, twice.Count)
		}
	}
}
