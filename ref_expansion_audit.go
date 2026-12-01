package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示图编号、根或节点为空。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDuplicateNode 表示同一节点 id 重复出现。
	ErrDuplicateNode = errors.New("duplicate node")
	// ErrUnknownRef 表示引用指向不存在的节点。
	ErrUnknownRef = errors.New("unknown ref")
	// ErrMissingRoot 表示根节点不在节点表里。
	ErrMissingRoot = errors.New("missing root")
	// ErrDuplicateGraph 表示同一图编号重复装载。
	ErrDuplicateGraph = errors.New("duplicate graph")
	// ErrGraphNotFound 表示图编号没有装载。
	ErrGraphNotFound = errors.New("graph not found")
)

// Node 是对象图里的一个节点及其引用。
type Node struct {
	ID   string
	Refs []string
}

// AuditConfig 是放大判定配置。
type AuditConfig struct {
	Threshold     int64
	MaxInputBytes int64
}

// ExpansionReport 是引用放大审计的完整结论。
type ExpansionReport struct {
	GraphID       string
	Root          string
	NaiveCount    string
	DistinctCount int
	NodeCount     int
	Ratio         string
	Amplified     bool
	Cycle         []string
	MaxDepth      int
	FirstOverflow string
	InputBytes    int
}

// GraphState 是快照里的一张图。
type GraphState struct {
	ID    string
	Root  string
	Nodes []Node
}

// AuditStats 汇总装载与审计计数。
type AuditStats struct {
	Graphs    int
	Audits    int
	Amplified int
	Cycles    int
}

// AuditState 是可持久化的审计状态。
type AuditState struct {
	Version int
	Graphs  []GraphState
	Stats   AuditStats
}

// RefExpansionAudit 维护对象图并计算引用放大。
type RefExpansionAudit struct {
	cfg AuditConfig
}

// NewRefExpansionAudit 创建一个空的审计器。
func NewRefExpansionAudit(cfg AuditConfig) *RefExpansionAudit {
	return &RefExpansionAudit{cfg: cfg}
}

// Load 装载一张带根的对象图。
func (a *RefExpansionAudit) Load(graphID, rootID string, nodes []Node) error {
	return errNotImplemented
}

// Graphs 返回已装载的图编号。
func (a *RefExpansionAudit) Graphs() []string {
	return nil
}

// Expand 计算一张图的展开、去重与放大结论。
func (a *RefExpansionAudit) Expand(graphID string) (ExpansionReport, error) {
	return ExpansionReport{}, errNotImplemented
}

// Naive 返回朴素展开实例数。
func (a *RefExpansionAudit) Naive(graphID string) (string, error) {
	return "", errNotImplemented
}

// Distinct 返回按对象身份去重的实例数。
func (a *RefExpansionAudit) Distinct(graphID string) (int, error) {
	return 0, errNotImplemented
}

// Cycle 返回环路径。
func (a *RefExpansionAudit) Cycle(graphID string) ([]string, error) {
	return nil, errNotImplemented
}

// Amplified 返回是否判定为引用放大。
func (a *RefExpansionAudit) Amplified(graphID string) (bool, error) {
	return false, errNotImplemented
}

// FirstOverflow 返回首个越界节点的路径。
func (a *RefExpansionAudit) FirstOverflow(graphID string) (string, error) {
	return "", errNotImplemented
}

// Snapshot 导出版本 1 的审计状态。
func (a *RefExpansionAudit) Snapshot() (AuditState, error) {
	return AuditState{}, errNotImplemented
}

// Restore 从快照恢复审计状态。
func (a *RefExpansionAudit) Restore(state AuditState) error {
	return errNotImplemented
}

// Stats 返回装载与审计计数。
func (a *RefExpansionAudit) Stats() AuditStats {
	return AuditStats{}
}
