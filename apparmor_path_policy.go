package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数为空或取值范围不对。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownProfile 表示 profile 没有加载。
	ErrUnknownProfile = errors.New("unknown profile")
	// ErrDuplicateProfile 表示 profile 已经加载。
	ErrDuplicateProfile = errors.New("duplicate profile")
	// ErrRuleSyntax 表示规则行不符合约定语法。
	ErrRuleSyntax = errors.New("rule syntax error")
	// ErrRuleLimit 表示 profile 内规则数已达上限。
	ErrRuleLimit = errors.New("rule limit reached")
)

// 规则动作取值。
const (
	ActionAllow = "allow"
	ActionDeny  = "deny"
)

// 过渡取值。
const (
	TransitionInherit    = "ix"
	TransitionProfile    = "px"
	TransitionUnconfined = "ux"
)

// Rule 是一条解析后的路径规则。
type Rule struct {
	Action     string
	Pattern    string
	Perms      string
	Transition string
	Target     string
	Index      int
}

// Decision 是一次访问请求的裁决结果。
type Decision struct {
	Allowed    bool
	Action     string
	RuleIndex  int
	Transition string
	Target     string
	Reason     string
}

// PolicyConfig 是策略表的容量配置。
type PolicyConfig struct {
	MaxRulesPerProfile int
}

// ProfileRecord 是一个 profile 及其规则表。
type ProfileRecord struct {
	Name  string
	Rules []Rule
}

// PolicyStats 汇总 profile、规则与裁决计数。
type PolicyStats struct {
	Profiles     int
	Rules        int
	Allows       int
	Denies       int
	Conflicts    int
	Transitions  int
	SyntaxErrors int
}

// PolicyState 是策略表的可持久化快照。
type PolicyState struct {
	Version  int
	Profiles map[string]ProfileRecord
	Stats    PolicyStats
}

// AppArmorPathPolicy 负责路径规则的加载、匹配与访问裁决。
type AppArmorPathPolicy struct {
	cfg PolicyConfig
}

// NewAppArmorPathPolicy 按配置创建策略表。
func NewAppArmorPathPolicy(cfg PolicyConfig) *AppArmorPathPolicy {
	return &AppArmorPathPolicy{cfg: cfg}
}

// LoadProfile 加载一个 profile。
func (p *AppArmorPathPolicy) LoadProfile(name string) error {
	return errNotImplemented
}

// UnloadProfile 卸载一个 profile。
func (p *AppArmorPathPolicy) UnloadProfile(name string) error {
	return errNotImplemented
}

// IsLoaded 判断 profile 是否已加载。
func (p *AppArmorPathPolicy) IsLoaded(name string) bool {
	return false
}

// AppendRule 向 profile 追加一条规则行。
func (p *AppArmorPathPolicy) AppendRule(profile string, line string) error {
	return errNotImplemented
}

// Rules 返回 profile 内已加载的规则数。
func (p *AppArmorPathPolicy) Rules(profile string) int {
	return 0
}

// Access 裁决一次路径访问请求。
func (p *AppArmorPathPolicy) Access(profile string, path string, perm byte) (Decision, error) {
	return Decision{}, errNotImplemented
}

// Profiles 返回已加载的 profile 数。
func (p *AppArmorPathPolicy) Profiles() int {
	return 0
}

// Stats 返回 profile、规则与裁决计数。
func (p *AppArmorPathPolicy) Stats() PolicyStats {
	return PolicyStats{}
}

// Snapshot 导出 profile、规则与计数。
func (p *AppArmorPathPolicy) Snapshot() (PolicyState, error) {
	return PolicyState{}, errNotImplemented
}

// Restore 从快照恢复 profile、规则与计数。
func (p *AppArmorPathPolicy) Restore(state PolicyState) error {
	return errNotImplemented
}
