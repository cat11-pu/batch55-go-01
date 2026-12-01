package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示污点 id、模板标识、变量名或切片区间不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrTaintedTemplateSource 表示带污点的值被当成模板源送进编译。
	ErrTaintedTemplateSource = errors.New("tainted template source")
	// ErrStateMismatch 表示快照版本不受支持。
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

// TemplateTaint 追踪用户输入进入模板引擎的两条出口。
type TemplateTaint struct {
	cfg   TaintConfig
	flows map[string]Flow
	stats TaintStats
}

// NewTracker 按配置创建一个空追踪器。
func NewTracker(cfg TaintConfig) *TemplateTaint { return &TemplateTaint{cfg: cfg} }

// Source 给一个用户输入打上污点 id。
func (t *TemplateTaint) Source(id, value string) (Tainted, error) {
	return Tainted{}, errNotImplemented
}

// Constant 返回不带污点的常量值。
func (t *TemplateTaint) Constant(v string) Tainted { return Tainted{} }

// Concat 按顺序拼接多个值并合并污点标签。
func (t *TemplateTaint) Concat(parts ...Tainted) Tainted { return Tainted{} }

// Sprintf 按格式串拼装值并合并污点标签。
func (t *TemplateTaint) Sprintf(format string, args ...Tainted) (Tainted, error) {
	return Tainted{}, errNotImplemented
}

// Slice 取出子串并保留污点标签。
func (t *TemplateTaint) Slice(value Tainted, from, to int) (Tainted, error) {
	return Tainted{}, errNotImplemented
}

// Bind 把一个值绑定成模板变量。
func (t *TemplateTaint) Bind(tplID, name string, v Tainted) error { return errNotImplemented }

// Compile 编译模板源。
func (t *TemplateTaint) Compile(tplID string, src Tainted) error { return errNotImplemented }

// Report 返回按污点 id 增序排列的流转记录。
func (t *TemplateTaint) Report() []Flow { return nil }

// Snapshot 返回污点表快照。
func (t *TemplateTaint) Snapshot() (TaintState, error) { return TaintState{}, errNotImplemented }

// Restore 从快照恢复污点表。
func (t *TemplateTaint) Restore(state TaintState) error { return errNotImplemented }

// Stats 返回累计计数。
func (t *TemplateTaint) Stats() TaintStats { return TaintStats{} }
