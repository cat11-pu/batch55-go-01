package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrUnknownStage 表示阶段名不在配置里。
	ErrUnknownStage = errors.New("unknown stage")
	// ErrInvalidEntry 表示黑名单条目的类型或模式不合法。
	ErrInvalidEntry = errors.New("invalid deny entry")
	// ErrEmptyLabel 表示待检查标签为空。
	ErrEmptyLabel = errors.New("empty label")
	// ErrFoldBudget 表示折叠后的展开长度超过上限。
	ErrFoldBudget = errors.New("fold budget exceeded")
	// ErrStateMismatch 表示快照版本不受支持。
	ErrStateMismatch = errors.New("state version mismatch")
)

// 四个折叠阶段的名字。
const (
	StageMarks    = "marks"
	StageWidth    = "width"
	StageLower    = "lower"
	StageSkeleton = "skeleton"
)

// StageConfig 是一个阶段的开关。
type StageConfig struct {
	Name    string
	Enabled bool
}

// FoldConfig 是折叠流水线的配置。
type FoldConfig struct {
	MaxExpanded int
	Stages      []StageConfig
}

// DenyEntry 是一条黑名单条目。
type DenyEntry struct {
	Pattern string
	Kind    string
}

// StageResult 是一个阶段的输入输出与是否变化。
type StageResult struct {
	Stage   string
	In      string
	Out     string
	Changed bool
}

// FoldTrace 是一次完整折叠的全部阶段结果。
type FoldTrace struct {
	Skeleton string
	Stages   []StageResult
	Rejected bool
}

// Verdict 是一次黑名单检查结论。
type Verdict struct {
	Hit      bool
	Pattern  string
	Kind     string
	Stage    string
	Skeleton string
}

// FoldState 是可持久化的折叠配置快照。
type FoldState struct {
	Version     int
	MaxExpanded int
	Stages      []StageConfig
	Denylist    []DenyEntry
}

// FoldStats 汇总折叠与检查计数。
type FoldStats struct {
	Folds    int
	Checks   int
	Hits     int
	Rejected int
}

// FoldAudit 按阶段折叠账号标签并比对黑名单。
type FoldAudit struct{}

// NewFoldAudit 创建折叠审计器。
func NewFoldAudit(cfg FoldConfig) *FoldAudit { return &FoldAudit{} }

// LoadDenylist 整体替换黑名单条目。
func (a *FoldAudit) LoadDenylist(entries []DenyEntry) error { return errNotImplemented }

// Fold 执行一次折叠流水线。
func (a *FoldAudit) Fold(label string) FoldTrace { return FoldTrace{} }

// Check 折叠标签并比对黑名单。
func (a *FoldAudit) Check(label string) (Verdict, error) { return Verdict{}, errNotImplemented }

// Explain 返回发生变化的阶段结果。
func (a *FoldAudit) Explain(label string) []StageResult { return nil }

// SetStage 切换一个阶段的开关。
func (a *FoldAudit) SetStage(name string, enabled bool) error { return errNotImplemented }

// StageOrder 返回配置里的阶段顺序。
func (a *FoldAudit) StageOrder() []string { return nil }

// Snapshot 导出配置与黑名单。
func (a *FoldAudit) Snapshot() (FoldState, error) { return FoldState{}, errNotImplemented }

// Restore 从快照恢复配置与黑名单。
func (a *FoldAudit) Restore(s FoldState) error { return errNotImplemented }

// Stats 返回折叠与检查计数。
func (a *FoldAudit) Stats() FoldStats { return FoldStats{} }

// Reset 只清空计数，保留配置与黑名单。
func (a *FoldAudit) Reset() {}
