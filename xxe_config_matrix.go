package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示三态取值不合法或配置项名称未知。
	ErrInvalidInput = errors.New("invalid input")
	// ErrStateMismatch 表示快照版本不受支持。
	ErrStateMismatch = errors.New("state mismatch")
)

// Setting 是配置项的三态取值：未设置、显式打开、显式关闭。
type Setting int

const (
	// Unset 表示调用方没有表态，沿用解析器 profile 的默认值。
	Unset Setting = iota
	// ExplicitOn 表示显式打开。
	ExplicitOn
	// ExplicitOff 表示显式关闭。
	ExplicitOff
)

// Config 是一份待评审的解析器开关配置。
type Config struct {
	Doctype           Setting
	ExternalEntities  Setting
	ParameterEntities Setting
	XInclude          Setting
	URIResolver       Setting
}

// Profile 是解析器发行版的默认开关表。
type Profile struct {
	Doctype           bool
	ExternalEntities  bool
	ParameterEntities bool
	XInclude          bool
	URIResolver       bool
}

// RiskReport 是一次评审的结论。
type RiskReport struct {
	Level     int
	Reasons   []string
	Effective Config
}

// MatrixState 是可以跨重启保存的默认表快照。
type MatrixState struct {
	Version int
	Profile Profile
}

// MatrixStats 汇总评审计数。
type MatrixStats struct {
	Assessments  int
	Remediations int
}

// ParserConfig 按默认表评审开关组合并给出整改清单。
type ParserConfig struct {
	profile Profile
	stats   MatrixStats
}

// NewMatrix 用一份默认表创建评审器。
func NewMatrix(defaults Profile) *ParserConfig { return &ParserConfig{profile: defaults} }

// Resolve 把三态配置解析成生效配置。
func (p *ParserConfig) Resolve(cfg Config) (Config, error) { return Config{}, errNotImplemented }

// Risk 返回生效配置的风险等级。
func (p *ParserConfig) Risk(cfg Config) int { return 0 }

// Assess 返回风险等级、命中原因与生效配置。
func (p *ParserConfig) Assess(cfg Config) (RiskReport, error) { return RiskReport{}, errNotImplemented }

// Remediate 返回按代价排序的最小整改开关集。
func (p *ParserConfig) Remediate(cfg Config) ([]string, error) { return nil, errNotImplemented }

// Diff 返回两份配置生效值不同的开关名。
func (p *ParserConfig) Diff(a, b Config) []string { return nil }

// Explain 逐项说明生效值与来源。
func (p *ParserConfig) Explain(cfg Config) []string { return nil }

// Snapshot 返回默认表快照。
func (p *ParserConfig) Snapshot() (MatrixState, error) { return MatrixState{}, errNotImplemented }

// Restore 从快照恢复默认表。
func (p *ParserConfig) Restore(state MatrixState) error { return errNotImplemented }

// Stats 返回累计计数。
func (p *ParserConfig) Stats() MatrixStats { return MatrixStats{} }
