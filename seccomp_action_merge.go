package task

import (
	"errors"
	"sync"
)

var (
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
	mu    sync.Mutex
	cfg   SeccompConfig
	rules []SyscallRule
	stats SeccompStats
}

// NewSeccompRuleSet 按配置创建规则集。
func NewSeccompRuleSet(cfg SeccompConfig) *SeccompRuleSet {
	if cfg.MaxRules <= 0 {
		cfg.MaxRules = 64
	}
	if validateDefaultAction(cfg.DefaultAction) != nil {
		cfg.DefaultAction = ActionAllow
	}
	return &SeccompRuleSet{
		cfg:   cfg,
		rules: make([]SyscallRule, 0),
	}
}

// AddRule 追加一条系统调用规则。
func (s *SeccompRuleSet) AddRule(rule SyscallRule) error {
	if err := validateRule(rule); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.rules) >= s.cfg.MaxRules {
		return ErrRuleLimit
	}
	s.rules = append(s.rules, cloneRule(rule))
	return nil
}

// RemoveRule 删除指定架构与调用号的规则并返回删除条数。
func (s *SeccompRuleSet) RemoveRule(arch Arch, nr int) (int, error) {
	if !validArch(arch) {
		return 0, ErrInvalidArch
	}
	if nr < 0 {
		return 0, ErrInvalidInput
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	kept := make([]SyscallRule, 0, len(s.rules))
	removed := 0
	for _, rule := range s.rules {
		if rule.Arch == arch && rule.Nr == nr {
			removed++
			continue
		}
		kept = append(kept, rule)
	}
	s.rules = kept
	return removed, nil
}

// Merge 把另一份规则集并入当前规则集。
func (s *SeccompRuleSet) Merge(other *SeccompRuleSet) error {
	if other == nil {
		return ErrInvalidInput
	}

	other.mu.Lock()
	incoming := cloneRules(other.rules)
	other.mu.Unlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	merged := make([]SyscallRule, 0, len(s.rules)+len(incoming))
	for _, rule := range s.rules {
		if !containsRule(merged, rule) {
			merged = append(merged, rule)
		}
	}
	for _, rule := range incoming {
		if !containsRule(merged, rule) {
			merged = append(merged, rule)
		}
	}
	if len(merged) > s.cfg.MaxRules {
		return ErrRuleLimit
	}
	s.rules = merged
	return nil
}

// Match 按进程上下文给出最强动作。
func (s *SeccompRuleSet) Match(proc ProcContext) (Verdict, error) {
	if err := validateProcContext(proc); err != nil {
		return Verdict{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, rule := range s.rules {
		if rule.Nr == proc.Nr && rule.Arch != proc.Arch {
			s.stats.Evaluations++
			s.stats.ArchGates++
			s.stats.Kills++
			return Verdict{Action: ActionKill}, nil
		}
	}

	best := Verdict{}
	matched := false
	for _, rule := range s.rules {
		if rule.Arch != proc.Arch || rule.Nr != proc.Nr {
			continue
		}
		if rule.Bitness != 0 && rule.Bitness != proc.Bitness {
			continue
		}
		if !argsMatch(rule.Args, proc) {
			continue
		}
		if !matched || rule.Action > best.Action {
			matched = true
			best.Action = rule.Action
			best.Errno = 0
			if rule.Action == ActionErrno {
				best.Errno = rule.Errno
			}
		}
	}

	if !matched {
		best = Verdict{Action: s.cfg.DefaultAction}
	}

	s.stats.Evaluations++
	switch best.Action {
	case ActionAllow:
		s.stats.Allows++
	case ActionLog:
		s.stats.Logs++
	case ActionErrno:
		s.stats.Errnos++
	case ActionTrap:
		s.stats.Traps++
	case ActionKill:
		s.stats.Kills++
	}
	return best, nil
}

// Count 返回规则条数。
func (s *SeccompRuleSet) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.rules)
}

// Rules 返回全部规则的副本。
func (s *SeccompRuleSet) Rules() []SyscallRule {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneRules(s.rules)
}

// SetDefault 修改未命中任何规则时的动作。
func (s *SeccompRuleSet) SetDefault(action SeccompAction) error {
	if err := validateDefaultAction(action); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.DefaultAction = action
	return nil
}

// DefaultAction 返回未命中任何规则时的动作。
func (s *SeccompRuleSet) DefaultAction() SeccompAction {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.DefaultAction
}

// Stats 返回匹配与动作计数。
func (s *SeccompRuleSet) Stats() SeccompStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

// Snapshot 导出规则、默认动作与计数。
func (s *SeccompRuleSet) Snapshot() (SeccompState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return SeccompState{
		Version:       1,
		DefaultAction: s.cfg.DefaultAction,
		Rules:         cloneRules(s.rules),
		Stats:         s.stats,
	}, nil
}

// Restore 从快照恢复规则、默认动作与计数。
func (s *SeccompRuleSet) Restore(state SeccompState) error {
	if state.Version != 1 {
		return ErrInvalidInput
	}
	if err := validateDefaultAction(state.DefaultAction); err != nil {
		return err
	}

	rules := cloneRules(state.Rules)
	for _, rule := range rules {
		if err := validateRule(rule); err != nil {
			return err
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(rules) > s.cfg.MaxRules {
		return ErrRuleLimit
	}
	s.rules = rules
	s.cfg.DefaultAction = state.DefaultAction
	s.stats = state.Stats
	return nil
}

func validArch(arch Arch) bool {
	switch arch {
	case ArchX8664, ArchX86, ArchARM64, ArchARM:
		return true
	default:
		return false
	}
}

func validAction(action SeccompAction) bool {
	return action >= ActionAllow && action <= ActionKill
}

func validateDefaultAction(action SeccompAction) error {
	if !validAction(action) {
		return ErrInvalidAction
	}
	if action == ActionErrno {
		return ErrInvalidInput
	}
	return nil
}

func validateRule(rule SyscallRule) error {
	if !validArch(rule.Arch) {
		return ErrInvalidArch
	}
	if rule.Bitness != 0 && rule.Bitness != 32 && rule.Bitness != 64 {
		return ErrInvalidInput
	}
	if rule.Nr < 0 {
		return ErrInvalidInput
	}
	for _, arg := range rule.Args {
		if arg.Index < 0 || arg.Index >= 6 {
			return ErrInvalidInput
		}
	}
	if !validAction(rule.Action) {
		return ErrInvalidAction
	}
	if rule.Action == ActionErrno {
		if rule.Errno <= 0 {
			return ErrInvalidInput
		}
	} else if rule.Errno != 0 {
		return ErrInvalidInput
	}
	return nil
}

func validateProcContext(proc ProcContext) error {
	if !validArch(proc.Arch) {
		return ErrInvalidArch
	}
	if proc.Bitness != 32 && proc.Bitness != 64 {
		return ErrInvalidInput
	}
	if proc.Nr < 0 {
		return ErrInvalidInput
	}
	return nil
}

func argsMatch(args []ArgRule, proc ProcContext) bool {
	for _, arg := range args {
		value := proc.Args[arg.Index]
		if proc.Bitness == 32 {
			value &= 0xffffffff
		}
		if value&arg.Mask != arg.Value&arg.Mask {
			return false
		}
	}
	return true
}

func cloneRule(rule SyscallRule) SyscallRule {
	if rule.Args != nil {
		rule.Args = append([]ArgRule(nil), rule.Args...)
	}
	return rule
}

func cloneRules(rules []SyscallRule) []SyscallRule {
	cloned := make([]SyscallRule, len(rules))
	for i, rule := range rules {
		cloned[i] = cloneRule(rule)
	}
	return cloned
}

func containsRule(rules []SyscallRule, target SyscallRule) bool {
	for _, rule := range rules {
		if rulesEqual(rule, target) {
			return true
		}
	}
	return false
}

func rulesEqual(a, b SyscallRule) bool {
	if a.Arch != b.Arch ||
		a.Bitness != b.Bitness ||
		a.Nr != b.Nr ||
		a.Action != b.Action ||
		a.Errno != b.Errno ||
		len(a.Args) != len(b.Args) {
		return false
	}
	for i := range a.Args {
		if a.Args[i] != b.Args[i] {
			return false
		}
	}
	return true
}
