package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示快照版本或结构不符合约定。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidEntry 表示卷名或底层设备为空。
	ErrInvalidEntry = errors.New("invalid entry")
	// ErrDuplicateVolume 表示卷名重复。
	ErrDuplicateVolume = errors.New("duplicate volume")
	// ErrKeySourceConflict 表示密钥文件与 keyscript 同时出现。
	ErrKeySourceConflict = errors.New("key source conflict")
	// ErrUnknownOption 表示选项不受支持。
	ErrUnknownOption = errors.New("unknown option")
	// ErrDuplicateOption 表示同一选项出现两次。
	ErrDuplicateOption = errors.New("duplicate option")
	// ErrInvalidOption 表示选项取值不合法。
	ErrInvalidOption = errors.New("invalid option")
	// ErrCycle 表示卷之间的依赖成环。
	ErrCycle = errors.New("dependency cycle")
	// ErrUnknownVolume 表示卷名没有登记。
	ErrUnknownVolume = errors.New("unknown volume")
	// ErrUnlockFailed 表示不带 nofail 的卷解锁失败。
	ErrUnlockFailed = errors.New("unlock failed")
)

// Entry 是卷表里的一条原始记录。
type Entry struct {
	Name      string
	Device    string
	KeyFile   string
	KeyScript string
	Options   []string
}

// KeySource 是解析后的密钥来源。
type KeySource struct {
	Kind   string
	Path   string
	Size   int
	Offset int
}

// PlanStep 是解锁计划里的一步。
type PlanStep struct {
	Name      string
	Device    string
	DependsOn []string
	Source    KeySource
	Options   map[string]string
}

// UnlockPlan 是按依赖排序后的解锁计划。
type UnlockPlan struct {
	Steps []PlanStep
}

// RunResult 是一次解锁执行的结果。
type RunResult struct {
	Order    []string
	Statuses map[string]string
	Unlocked int
	Failed   int
	Skipped  int
}

// PlanState 是卷表的可持久化快照。
type PlanState struct {
	Version int
	Entries []Entry
}

// PlanStats 汇总登记与执行计数。
type PlanStats struct {
	Added      int
	Rejected   int
	Builds     int
	Cycles     int
	Executions int
	Unlocked   int
	Failed     int
	Skipped    int
}

// CrypttabPlan 维护卷表、密钥来源与解锁顺序。
type CrypttabPlan struct{}

// NewCrypttabPlan 创建一个空的卷表。
func NewCrypttabPlan() *CrypttabPlan {
	return &CrypttabPlan{}
}

// Add 登记一条卷记录。
func (p *CrypttabPlan) Add(entry Entry) error {
	return errNotImplemented
}

// Load 用一批记录整体替换卷表。
func (p *CrypttabPlan) Load(entries []Entry) error {
	return errNotImplemented
}

// Entries 按登记顺序返回卷记录副本。
func (p *CrypttabPlan) Entries() []Entry {
	return nil
}

// Validate 校验整张卷表的密钥来源与选项。
func (p *CrypttabPlan) Validate() error {
	return errNotImplemented
}

// ResolveKey 返回指定卷的密钥来源。
func (p *CrypttabPlan) ResolveKey(name string) (KeySource, error) {
	return KeySource{}, errNotImplemented
}

// Plan 生成按依赖排序的解锁计划。
func (p *CrypttabPlan) Plan() (UnlockPlan, error) {
	return UnlockPlan{}, errNotImplemented
}

// Order 返回计划中的卷名顺序。
func (p *CrypttabPlan) Order() ([]string, error) {
	return nil, errNotImplemented
}

// Dependents 返回直接依赖指定卷的卷名。
func (p *CrypttabPlan) Dependents(name string) ([]string, error) {
	return nil, errNotImplemented
}

// Execute 按计划顺序执行解锁回调。
func (p *CrypttabPlan) Execute(simulate func(PlanStep) error) (RunResult, error) {
	return RunResult{}, errNotImplemented
}

// Snapshot 导出版本 1 的卷表。
func (p *CrypttabPlan) Snapshot() (PlanState, error) {
	return PlanState{}, errNotImplemented
}

// Restore 从快照恢复卷表。
func (p *CrypttabPlan) Restore(state PlanState) error {
	return errNotImplemented
}

// Stats 返回登记与执行计数。
func (p *CrypttabPlan) Stats() PlanStats {
	return PlanStats{}
}
