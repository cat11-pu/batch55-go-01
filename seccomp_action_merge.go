package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数、位数或版本号不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidArch 表示架构字段不受支持。
	ErrInvalidArch = errors.New("invalid architecture")
	// ErrInvalidAction 表示动作取值不受支持。
	ErrInvalidAction = errors.New("invalid action")
	// ErrRuleLimit 表示规则数量已达上限。
	ErrRuleLimit = errors.New("rule limit reached")
)

// SeccompAction 是规则命中的动作，取值越大优先级越高。
type SeccompAction int

const (
	// ActionAllow 表示放行系统调用。
	ActionAllow SeccompAction = iota
	// ActionLog 表示放行并记一条审计。
	ActionLog
	// ActionErrno 表示以指定 errno 拒绝。
	ActionErrno
	// ActionTrap 表示向进程投递陷阱。
	ActionTrap
	// ActionKill 表示直接杀掉进程。
	ActionKill
)

// Arch 是规则声明的架构。
type Arch string

const (
	// ArchX8664 是 x86_64 架构。
	ArchX8664 Arch = "x86_64"
	// ArchX86 是 32 位 x86 架构。
	ArchX86 Arch = "x86"
	// ArchARM64 是 aarch64 架构。
	ArchARM64 Arch = "aarch64"
	// ArchARM 是 32 位 arm 架构。
	ArchARM Arch = "arm"
)

// ArgRule 是一条参数比较条件。
type ArgRule struct {
	Index int
	Mask  uint64
	Value uint64
}

// SyscallRule 是一条系统调用规则。
type SyscallRule struct {
	Arch    Arch
	Bitness int
	Nr      int
	Args    []ArgRule
	Action  SeccompAction
	Errno   int
}

// ProcContext 是一次规则匹配的进程上下文。
type ProcContext struct {
	Arch    Arch
	Bitness int
	Nr      int
	Args    [6]uint64
}

// Verdict 是一次匹配的最终动作。
type Verdict struct {
	Action SeccompAction
	Errno  int
}

// SeccompConfig 是规则集配置。
type SeccompConfig struct {
	DefaultAction SeccompAction
	MaxRules      int
}

// SeccompStats 汇总匹配与各类动作计数。
type SeccompStats struct {
	Evaluations int
	Allows      int
	Logs        int
	Errnos      int
	Traps       int
	Kills       int
	ArchGates   int
}

// SeccompState 是规则集的可持久化快照。
type SeccompState struct {
	Version       int
	DefaultAction SeccompAction
	Rules         []SyscallRule
	Stats         SeccompStats
}

// SeccompRuleSet 维护系统调用规则并给出合并后的判定。
type SeccompRuleSet struct {
	cfg SeccompConfig
}

// NewSeccompRuleSet 按配置创建规则集。
func NewSeccompRuleSet(cfg SeccompConfig) *SeccompRuleSet {
	return &SeccompRuleSet{cfg: cfg}
}

// AddRule 追加一条系统调用规则。
func (s *SeccompRuleSet) AddRule(rule SyscallRule) error {
	return errNotImplemented
}

// RemoveRule 删除指定架构与调用号的规则并返回删除条数。
func (s *SeccompRuleSet) RemoveRule(arch Arch, nr int) (int, error) {
	return 0, errNotImplemented
}

// Merge 把另一份规则集并入当前规则集。
func (s *SeccompRuleSet) Merge(other *SeccompRuleSet) error {
	return errNotImplemented
}

// Match 按进程上下文给出最强动作。
func (s *SeccompRuleSet) Match(proc ProcContext) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// Count 返回规则条数。
func (s *SeccompRuleSet) Count() int {
	return 0
}

// Rules 返回全部规则的副本。
func (s *SeccompRuleSet) Rules() []SyscallRule {
	return nil
}

// SetDefault 修改未命中任何规则时的动作。
func (s *SeccompRuleSet) SetDefault(action SeccompAction) error {
	return errNotImplemented
}

// DefaultAction 返回未命中任何规则时的动作。
func (s *SeccompRuleSet) DefaultAction() SeccompAction {
	return ActionAllow
}

// Stats 返回匹配与动作计数。
func (s *SeccompRuleSet) Stats() SeccompStats {
	return SeccompStats{}
}

// Snapshot 导出规则、默认动作与计数。
func (s *SeccompRuleSet) Snapshot() (SeccompState, error) {
	return SeccompState{}, errNotImplemented
}

// Restore 从快照恢复规则、默认动作与计数。
func (s *SeccompRuleSet) Restore(state SeccompState) error {
	return errNotImplemented
}
