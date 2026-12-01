package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

const stateVersion = 1

var (
	// ErrInvalidInput 表示污点 id、模板标识、变量名或切片区间不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrTaintedTemplateSource 表示带污点的值被当成模板源送进编译。
	ErrTaintedTemplateSource = errors.New("tainted template source")
	// ErrStateMismatch 表示快照版本不受支持或内容不完整。
	ErrStateMismatch = errors.New("state mismatch")
)

// Tainted 是带污点标签的值；Label 为空表示常量。
type Tainted struct {
	Value string
	Label string
	Count int
}

// TaintConfig 是追踪器的配置。
type TaintConfig struct {
	// MaxFlows 为正时，污点表最多保留这么多条（模板、污点 id）流；
	// 超出上限的新流不登记，但对应的编译仍然拒绝。
	MaxFlows int
}

// Flow 是一条污点流：某个污点 id 进入某个模板的累计次数。
type Flow struct {
	Template    string
	ID          string
	Occurrences int
}

// TaintState 是可以跨重启保存的污点表快照。
type TaintState struct {
	Version int
	Flows   []Flow
}

// TaintStats 汇总登记与裁决计数。
type TaintStats struct {
	Sources    int
	Binds      int
	Compiles   int
	Rejections int
}

// flowKey 唯一标识一条（模板，污点 id）流。
type flowKey struct {
	template string
	id       string
}

// TemplateTaint 追踪用户输入进入模板引擎的两条出口：
// 污点进入模板源码时拒绝并登记 Flow；作为变量绑定则只计数、放行。
type TemplateTaint struct {
	mu    sync.Mutex
	cfg   TaintConfig
	flows map[flowKey]Flow
	stats TaintStats
}

// NewTracker 按配置创建一个空追踪器。
func NewTracker(cfg TaintConfig) *TemplateTaint {
	return &TemplateTaint{
		cfg:   cfg,
		flows: make(map[flowKey]Flow),
	}
}

// Source 给一个用户输入打上污点 id。id 去除首尾空白后作为标签，
// 空白 id 返回 ErrInvalidInput；新来源的计数为 1。
func (t *TemplateTaint) Source(id, value string) (Tainted, error) {
	label := strings.TrimSpace(id)
	if label == "" {
		return Tainted{}, ErrInvalidInput
	}
	t.mu.Lock()
	t.stats.Sources++
	t.mu.Unlock()
	return Tainted{Value: value, Label: label, Count: 1}, nil
}

// Constant 返回不带污点的常量值；是否干净只看 Label，与内容无关。
func (t *TemplateTaint) Constant(v string) Tainted {
	return Tainted{Value: v}
}

// Concat 按顺序拼接多个值并合并污点标签：标签取最左侧的非空标签，
// 同一标签的计数相加；全部是常量时结果干净。
func (t *TemplateTaint) Concat(parts ...Tainted) Tainted {
	label, count := mergeLabelCount(parts)
	return Tainted{Value: concatValues(parts), Label: label, Count: count}
}

// Sprintf 按格式串拼装各参数的 Value，标签合并规则与 Concat 一致；
// 格式串去掉空白后为空时返回 ErrInvalidInput。
func (t *TemplateTaint) Sprintf(format string, args ...Tainted) (Tainted, error) {
	if strings.TrimSpace(format) == "" {
		return Tainted{}, ErrInvalidInput
	}
	values := make([]any, len(args))
	for i, arg := range args {
		values[i] = arg.Value
	}
	label, count := mergeLabelCount(args)
	return Tainted{
		Value: fmt.Sprintf(format, values...),
		Label: label,
		Count: count,
	}, nil
}

// Slice 按字节区间取出子串。区间必须满足 0 <= from <= to <= 字节长度，
// 否则返回 ErrInvalidInput；子串原样保留标签与计数，不依赖内容判断。
func (t *TemplateTaint) Slice(value Tainted, from, to int) (Tainted, error) {
	length := len(value.Value)
	if from < 0 || to < from || to > length {
		return Tainted{}, ErrInvalidInput
	}
	return Tainted{
		Value: value.Value[from:to],
		Label: value.Label,
		Count: value.Count,
	}, nil
}

// Bind 把一个值登记为模板变量。模板标识与变量名都必须非空；
// 绑定只累计绑定次数，不产生污点流——此时污点只是合法渲染的数据。
func (t *TemplateTaint) Bind(tplID, name string, _ Tainted) error {
	if tplID == "" || name == "" {
		return ErrInvalidInput
	}
	t.mu.Lock()
	t.stats.Binds++
	t.mu.Unlock()
	return nil
}

// Compile 编译模板源。带标签的源属于“污点进入模板源码”出口：
// 返回 ErrTaintedTemplateSource，并把（模板、标签）这一对的次数累加；
// 同一对只保留一条 Flow。常量源直接成功且不产生任何 Flow。
// 整个检查与登记在同一把锁内完成，保证一次编译看到的污点表来自同一时刻。
func (t *TemplateTaint) Compile(tplID string, src Tainted) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.stats.Compiles++
	if src.Label == "" {
		return nil
	}

	t.stats.Rejections++
	occurrences := src.Count
	if occurrences <= 0 {
		occurrences = 1
	}

	key := flowKey{template: tplID, id: src.Label}
	if flow, ok := t.flows[key]; ok {
		flow.Occurrences += occurrences
		t.flows[key] = flow
		return ErrTaintedTemplateSource
	}
	if t.cfg.MaxFlows <= 0 || len(t.flows) < t.cfg.MaxFlows {
		t.flows[key] = Flow{
			Template:    tplID,
			ID:          src.Label,
			Occurrences: occurrences,
		}
	}
	return ErrTaintedTemplateSource
}

// Report 返回流转记录，先按污点 id 增序、再按模板名增序排列；
// 返回的是副本，调用方修改不会影响追踪器内部状态。
func (t *TemplateTaint) Report() []Flow {
	t.mu.Lock()
	defer t.mu.Unlock()
	return sortedFlows(t.flows)
}

// Snapshot 输出版本 1 的污点表快照，流转记录按 Report 相同的顺序排列。
func (t *TemplateTaint) Snapshot() (TaintState, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return TaintState{Version: stateVersion, Flows: sortedFlows(t.flows)}, nil
}

// Restore 用快照重建污点表。只接受版本 1 且字段完整的快照，
// 版本不符返回 ErrStateMismatch；恢复后 Report 的顺序与内容与快照一致。
func (t *TemplateTaint) Restore(state TaintState) error {
	if state.Version != stateVersion {
		return ErrStateMismatch
	}
	for _, flow := range state.Flows {
		if flow.ID == "" || flow.Template == "" {
			return ErrStateMismatch
		}
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	restored := make(map[flowKey]Flow, len(state.Flows))
	for _, flow := range state.Flows {
		key := flowKey{template: flow.Template, id: flow.ID}
		if existing, ok := restored[key]; ok {
			existing.Occurrences += flow.Occurrences
			restored[key] = existing
			continue
		}
		restored[key] = flow
	}
	t.flows = restored
	return nil
}

// Stats 返回来源、绑定、编译与拒绝的累计计数。
func (t *TemplateTaint) Stats() TaintStats {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.stats
}

// concatValues 按顺序拼接所有值的 Value。
func concatValues(parts []Tainted) string {
	var builder strings.Builder
	builder.Grow(len(parts))
	for _, part := range parts {
		builder.WriteString(part.Value)
	}
	return builder.String()
}

// mergeLabelCount 实现标签传播规则：结果标签是最左侧的非空标签，
// 该标签在各段中的 Count 相加；其它标签的段只贡献 Value，不改变结果标签。
func mergeLabelCount(parts []Tainted) (string, int) {
	label := ""
	count := 0
	for _, part := range parts {
		if part.Label == "" {
			continue
		}
		if label == "" {
			label = part.Label
			count = part.Count
			continue
		}
		if part.Label == label {
			count += part.Count
		}
	}
	return label, count
}

// sortedFlows 把污点表展开为按 ID、Template 增序排列的副本。
func sortedFlows(table map[flowKey]Flow) []Flow {
	flows := make([]Flow, 0, len(table))
	for _, flow := range table {
		flows = append(flows, flow)
	}
	sort.Slice(flows, func(i, j int) bool {
		if flows[i].ID != flows[j].ID {
			return flows[i].ID < flows[j].ID
		}
		return flows[i].Template < flows[j].Template
	})
	return flows
}
