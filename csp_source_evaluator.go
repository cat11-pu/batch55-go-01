package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数为空或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidPolicy 表示策略文本为空或没有任何有效指令。
	ErrInvalidPolicy = errors.New("invalid policy")
	// ErrInvalidResource 表示待裁决的资源地址缺少协议或主机。
	ErrInvalidResource = errors.New("invalid resource")
	// ErrDirectiveMissing 表示指令自身和 default-src 都没有定义。
	ErrDirectiveMissing = errors.New("directive missing")
	// ErrStateMismatch 表示快照版本或站点源与当前实例不一致。
	ErrStateMismatch = errors.New("state mismatch")
)

// Kind 是资源类别，决定回落链从哪条指令开始。
type Kind int

const (
	// Script 对应脚本资源。
	Script Kind = iota
	// Style 对应样式资源。
	Style
	// Connect 对应连接类资源。
	Connect
	// Image 对应图片资源。
	Image
)

// String 返回资源类别的名字。
func (k Kind) String() string { return "" }

// Origin 是站点的协议、主机与端口三元组。
type Origin struct {
	Scheme string
	Host   string
	Port   int
}

// PolicyState 是可以跨重启保存的策略快照。
type PolicyState struct {
	Version int
	Policy  string
	Self    Origin
}

// PolicyStats 汇总裁决计数。
type PolicyStats struct {
	Evaluations int
	Hits        int
	Misses      int
	Evictions   int
	Denials     int
	Version     int
}

// PolicyCheck 按一条 CSP 策略裁决资源是否放行。
type PolicyCheck struct {
	policy string
	self   Origin
}

// NewPolicy 解析策略文本并绑定站点源。
func NewPolicy(policy string, self Origin) (*PolicyCheck, error) { return nil, errNotImplemented }

// Effective 返回本次裁决实际使用的指令名与源列表。
func (p *PolicyCheck) Effective(directive string) (string, []string, error) {
	return "", nil, errNotImplemented
}

// Allow 裁决一条资源是否放行。
func (p *PolicyCheck) Allow(kind Kind, resource, nonce string) (bool, error) {
	return false, errNotImplemented
}

// Directive 返回指令自身的源列表原文。
func (p *PolicyCheck) Directive(name string) []string { return nil }

// Directives 返回已定义的指令名，按字典序。
func (p *PolicyCheck) Directives() []string { return nil }

// Missing 返回既没有自身指令也没有 default-src 的类别指令名。
func (p *PolicyCheck) Missing() []string { return nil }

// Update 整体替换策略并清空裁决缓存。
func (p *PolicyCheck) Update(policy string) error { return errNotImplemented }

// Snapshot 返回可持久化的策略快照。
func (p *PolicyCheck) Snapshot() (PolicyState, error) { return PolicyState{}, errNotImplemented }

// Restore 从快照恢复策略。
func (p *PolicyCheck) Restore(state PolicyState) error { return errNotImplemented }

// Stats 返回累计裁决计数。
func (p *PolicyCheck) Stats() PolicyStats { return PolicyStats{} }
