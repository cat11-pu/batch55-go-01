package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	// ErrInvalidInput 表示三态取值不合法。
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

const matrixStateVersion = 1

const (
	reasonDoctype             = "doctype"
	reasonDoctypeExternal     = "doctype+externalEntities"
	reasonExternalParameter   = "externalEntities+parameterEntities"
	reasonXInclude            = "xinclude"
	reasonXIncludeURIResolver = "xinclude+uriResolver"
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

type switchSpec struct {
	name string
	cost int
}

// switchSpecs 始终按开关名字典序排列。
var switchSpecs = []switchSpec{
	{name: "doctype", cost: 1},
	{name: "externalEntities", cost: 1},
	{name: "parameterEntities", cost: 1},
	{name: "uriResolver", cost: 2},
	{name: "xinclude", cost: 2},
}

// ParserConfig 按默认表评审开关组合并给出整改清单。
type ParserConfig struct {
	mu           sync.RWMutex
	profile      Profile
	assessments  int
	remediations int
}

// NewMatrix 用一份默认表创建评审器。
func NewMatrix(defaults Profile) *ParserConfig {
	return &ParserConfig{profile: defaults}
}

func validSetting(setting Setting) bool {
	return setting == Unset || setting == ExplicitOn || setting == ExplicitOff
}

func validateConfig(cfg Config) error {
	if !validSetting(cfg.Doctype) ||
		!validSetting(cfg.ExternalEntities) ||
		!validSetting(cfg.ParameterEntities) ||
		!validSetting(cfg.XInclude) ||
		!validSetting(cfg.URIResolver) {
		return ErrInvalidInput
	}
	return nil
}

func resolveSetting(setting Setting, defaultValue bool) Setting {
	switch setting {
	case ExplicitOn:
		return ExplicitOn
	case ExplicitOff:
		return ExplicitOff
	case Unset:
		if defaultValue {
			return ExplicitOn
		}
		return ExplicitOff
	default:
		return Unset
	}
}

func resolveConfig(cfg Config, profile Profile) (Config, error) {
	if err := validateConfig(cfg); err != nil {
		return Config{}, err
	}

	return Config{
		Doctype:           resolveSetting(cfg.Doctype, profile.Doctype),
		ExternalEntities:  resolveSetting(cfg.ExternalEntities, profile.ExternalEntities),
		ParameterEntities: resolveSetting(cfg.ParameterEntities, profile.ParameterEntities),
		XInclude:          resolveSetting(cfg.XInclude, profile.XInclude),
		URIResolver:       resolveSetting(cfg.URIResolver, profile.URIResolver),
	}, nil
}

func (p *ParserConfig) profileSnapshot() Profile {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.profile
}

func (p *ParserConfig) recordAssessment() {
	p.mu.Lock()
	p.assessments++
	p.mu.Unlock()
}

func (p *ParserConfig) recordRemediation() {
	p.mu.Lock()
	p.remediations++
	p.mu.Unlock()
}

func switchSetting(cfg Config, name string) Setting {
	switch name {
	case "doctype":
		return cfg.Doctype
	case "externalEntities":
		return cfg.ExternalEntities
	case "parameterEntities":
		return cfg.ParameterEntities
	case "xinclude":
		return cfg.XInclude
	case "uriResolver":
		return cfg.URIResolver
	default:
		return Unset
	}
}

func setSwitch(cfg Config, name string, value Setting) Config {
	switch name {
	case "doctype":
		cfg.Doctype = value
	case "externalEntities":
		cfg.ExternalEntities = value
	case "parameterEntities":
		cfg.ParameterEntities = value
	case "xinclude":
		cfg.XInclude = value
	case "uriResolver":
		cfg.URIResolver = value
	}
	return cfg
}

func profileSwitchOn(profile Profile, name string) bool {
	switch name {
	case "doctype":
		return profile.Doctype
	case "externalEntities":
		return profile.ExternalEntities
	case "parameterEntities":
		return profile.ParameterEntities
	case "xinclude":
		return profile.XInclude
	case "uriResolver":
		return profile.URIResolver
	default:
		return false
	}
}

// Resolve 把三态配置解析成生效配置。
func (p *ParserConfig) Resolve(cfg Config) (Config, error) {
	return resolveConfig(cfg, p.profileSnapshot())
}

// evaluateRisk 只接受已经解析为 ExplicitOn 或 ExplicitOff 的生效配置。
func evaluateRisk(cfg Config) (int, []string) {
	reasons := make([]string, 0, len(switchSpecs))
	score := 0

	if cfg.Doctype == ExplicitOn {
		score += 1
		reasons = append(reasons, reasonDoctype)
	}
	if cfg.Doctype == ExplicitOn && cfg.ExternalEntities == ExplicitOn {
		score += 2
		reasons = append(reasons, reasonDoctypeExternal)
	}
	if cfg.ExternalEntities == ExplicitOn && cfg.ParameterEntities == ExplicitOn {
		score += 2
		reasons = append(reasons, reasonExternalParameter)
	}
	if cfg.XInclude == ExplicitOn {
		score += 2
		reasons = append(reasons, reasonXInclude)
	}
	if cfg.XInclude == ExplicitOn && cfg.URIResolver == ExplicitOn {
		score += 2
		reasons = append(reasons, reasonXIncludeURIResolver)
	}

	if score > 4 {
		score = 4
	}
	sort.Strings(reasons)
	return score, reasons
}

// Risk 返回生效配置的风险等级；非法三态配置返回 -1。
func (p *ParserConfig) Risk(cfg Config) int {
	p.recordAssessment()
	effective, err := p.Resolve(cfg)
	if err != nil {
		return -1
	}
	level, _ := evaluateRisk(effective)
	return level
}

// Assess 返回风险等级、命中原因与生效配置。
func (p *ParserConfig) Assess(cfg Config) (RiskReport, error) {
	p.recordAssessment()
	effective, err := p.Resolve(cfg)
	if err != nil {
		return RiskReport{}, ErrInvalidInput
	}

	level, reasons := evaluateRisk(effective)
	return RiskReport{
		Level:     level,
		Reasons:   reasons,
		Effective: effective,
	}, nil
}

func switchCost(name string) int {
	for _, spec := range switchSpecs {
		if spec.name == name {
			return spec.cost
		}
	}
	return 0
}

func lexicographicallyLess(a, b []string) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

func betterRemediation(candidate []string, candidateCost int, best []string, bestCost int) bool {
	if len(candidate) != len(best) {
		return len(candidate) < len(best)
	}
	if candidateCost != bestCost {
		return candidateCost < bestCost
	}
	return lexicographicallyLess(candidate, best)
}

// minimumRemediation 枚举所有只关闭当前开启项的子集，并按规格选择最优方案。
func minimumRemediation(effective Config) []string {
	level, _ := evaluateRisk(effective)
	if level == 0 {
		return []string{}
	}

	active := make([]string, 0, len(switchSpecs))
	for _, spec := range switchSpecs {
		if switchSetting(effective, spec.name) == ExplicitOn {
			active = append(active, spec.name)
		}
	}

	best := []string(nil)
	bestCost := 0
	for mask := 1; mask < 1<<len(active); mask++ {
		selected := make([]string, 0, len(active))
		modified := effective
		cost := 0

		for index, name := range active {
			if mask&(1<<index) == 0 {
				continue
			}
			selected = append(selected, name)
			modified = setSwitch(modified, name, ExplicitOff)
			cost += switchCost(name)
		}

		candidateLevel, _ := evaluateRisk(modified)
		if candidateLevel != 0 {
			continue
		}
		if best == nil || betterRemediation(selected, cost, best, bestCost) {
			best = append([]string(nil), selected...)
			bestCost = cost
		}
	}

	if best == nil {
		return []string{}
	}
	return best
}

// Remediate 返回按开关数量、代价总和与字典序选出的最小整改开关集。
func (p *ParserConfig) Remediate(cfg Config) ([]string, error) {
	p.recordRemediation()
	effective, err := p.Resolve(cfg)
	if err != nil {
		return nil, ErrInvalidInput
	}
	return minimumRemediation(effective), nil
}

// Diff 返回两份配置生效值不同的开关名，结果按字典序排列。
func (p *ParserConfig) Diff(a, b Config) []string {
	profile := p.profileSnapshot()
	resolvedA, errA := resolveConfig(a, profile)
	resolvedB, errB := resolveConfig(b, profile)
	if errA != nil || errB != nil {
		return []string{}
	}

	differences := make([]string, 0, len(switchSpecs))
	for _, spec := range switchSpecs {
		if switchSetting(resolvedA, spec.name) != switchSetting(resolvedB, spec.name) {
			differences = append(differences, spec.name)
		}
	}
	return differences
}

// Explain 按开关名字典序输出生效值及来源。
func (p *ParserConfig) Explain(cfg Config) []string {
	profile := p.profileSnapshot()
	lines := make([]string, 0, len(switchSpecs))

	for _, spec := range switchSpecs {
		raw := switchSetting(cfg, spec.name)
		switch raw {
		case ExplicitOn:
			lines = append(lines, spec.name+"=on(explicit)")
		case ExplicitOff:
			lines = append(lines, spec.name+"=off(explicit)")
		case Unset:
			state := "off"
			if profileSwitchOn(profile, spec.name) {
				state = "on"
			}
			lines = append(lines, spec.name+"="+state+"(default)")
		default:
			return nil
		}
	}
	return lines
}

// Snapshot 返回版本 1 的默认表副本。
func (p *ParserConfig) Snapshot() (MatrixState, error) {
	p.mu.RLock()
	state := MatrixState{
		Version: matrixStateVersion,
		Profile: p.profile,
	}
	p.mu.RUnlock()
	return state, nil
}

// Restore 从版本 1 快照恢复默认表。
func (p *ParserConfig) Restore(state MatrixState) error {
	if state.Version != matrixStateVersion {
		return ErrStateMismatch
	}

	p.mu.Lock()
	p.profile = state.Profile
	p.mu.Unlock()
	return nil
}

// Stats 返回累计评审次数与整改次数。
func (p *ParserConfig) Stats() MatrixStats {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return MatrixStats{
		Assessments:  p.assessments,
		Remediations: p.remediations,
	}
}
