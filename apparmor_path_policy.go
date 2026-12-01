package task

import (
	"errors"
	"strings"
	"sync"
)

var (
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

// 裁决 Reason 取值。
const (
	reasonAllow          = "allow"
	reasonDeny           = ActionDeny
	reasonNoMatch        = "no_match"
	reasonMissingPerm    = "missing_perm"
	reasonMissingProfile = "missing_profile"
)

// 内部固定参数。
const (
	snapshotVersion = 1
	defaultMaxRules = 64
	arrowToken      = "->"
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
	cfg      PolicyConfig
	maxRules int

	// mu 串行化 LoadProfile、UnloadProfile、AppendRule、Access 以及
	// Snapshot/Restore/Stats 等只读视图，保证读到的规则表永远完整。
	mu       sync.Mutex
	profiles map[string]*ProfileRecord
	stats    PolicyStats
}

// NewAppArmorPathPolicy 按配置创建策略表。
func NewAppArmorPathPolicy(cfg PolicyConfig) *AppArmorPathPolicy {
	maxRules := cfg.MaxRulesPerProfile
	if maxRules <= 0 {
		maxRules = defaultMaxRules
		cfg.MaxRulesPerProfile = maxRules
	}
	return &AppArmorPathPolicy{
		cfg:      cfg,
		maxRules: maxRules,
		profiles: make(map[string]*ProfileRecord),
	}
}

// LoadProfile 加载一个 profile；空名返回 ErrInvalidInput，重复加载返回 ErrDuplicateProfile。
func (p *AppArmorPathPolicy) LoadProfile(name string) error {
	if name == "" {
		return ErrInvalidInput
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if _, exists := p.profiles[name]; exists {
		return ErrDuplicateProfile
	}
	p.profiles[name] = &ProfileRecord{Name: name}
	p.stats.Profiles++
	return nil
}

// UnloadProfile 卸载一个 profile；未知 profile 返回 ErrUnknownProfile。
func (p *AppArmorPathPolicy) UnloadProfile(name string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	record, ok := p.profiles[name]
	if !ok {
		return ErrUnknownProfile
	}
	delete(p.profiles, name)
	p.stats.Profiles--
	p.stats.Rules -= len(record.Rules)
	return nil
}

// IsLoaded 判断 profile 是否已加载。
func (p *AppArmorPathPolicy) IsLoaded(name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.profiles[name]
	return ok
}

// AppendRule 向 profile 追加一条规则行；语法不合法时返回 ErrRuleSyntax 且不写入规则表。
func (p *AppArmorPathPolicy) AppendRule(profile string, line string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	record, ok := p.profiles[profile]
	if !ok {
		return ErrUnknownProfile
	}

	rule, err := parseRuleLine(line)
	if err != nil {
		p.stats.SyntaxErrors++
		return err
	}
	if len(record.Rules) >= p.maxRules {
		return ErrRuleLimit
	}

	rule.Index = len(record.Rules)
	record.Rules = append(record.Rules, rule)
	p.stats.Rules++
	return nil
}

// Rules 返回 profile 内已加载的规则数；未知 profile 返回 0。
func (p *AppArmorPathPolicy) Rules(profile string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	record, ok := p.profiles[profile]
	if !ok {
		return 0
	}
	return len(record.Rules)
}

// Access 裁决一次路径访问请求。
func (p *AppArmorPathPolicy) Access(profile string, path string, perm byte) (Decision, error) {
	if !validPermByte(perm) {
		return Decision{}, ErrInvalidInput
	}
	if path == "" || !strings.HasPrefix(path, "/") {
		return Decision{}, ErrInvalidInput
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	record, ok := p.profiles[profile]
	if !ok {
		return Decision{}, ErrUnknownProfile
	}
	return p.adjudicateLocked(record, path, perm), nil
}

// Profiles 返回已加载的 profile 数。
func (p *AppArmorPathPolicy) Profiles() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.profiles)
}

// Stats 返回 profile、规则与裁决计数的副本。
func (p *AppArmorPathPolicy) Stats() PolicyStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stats
}

// Snapshot 导出 profile、规则表与计数；返回的地图与切片均为深拷贝。
func (p *AppArmorPathPolicy) Snapshot() (PolicyState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	state := PolicyState{
		Version:  snapshotVersion,
		Stats:    p.stats,
		Profiles: make(map[string]ProfileRecord, len(p.profiles)),
	}
	for name, record := range p.profiles {
		rules := make([]Rule, len(record.Rules))
		copy(rules, record.Rules)
		state.Profiles[name] = ProfileRecord{Name: record.Name, Rules: rules}
	}
	return state, nil
}

// Restore 从快照恢复 profile、规则表与计数；只接受版本 1，其余返回 ErrInvalidInput。
func (p *AppArmorPathPolicy) Restore(state PolicyState) error {
	if state.Version != snapshotVersion {
		return ErrInvalidInput
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	profiles := make(map[string]*ProfileRecord, len(state.Profiles))
	totalRules := 0
	for name, record := range state.Profiles {
		rules := make([]Rule, len(record.Rules))
		copy(rules, record.Rules)
		for index := range rules {
			rules[index].Index = index
		}
		profiles[name] = &ProfileRecord{Name: record.Name, Rules: rules}
		totalRules += len(rules)
	}

	p.profiles = profiles
	p.stats = state.Stats
	p.stats.Profiles = len(profiles)
	p.stats.Rules = totalRules
	return nil
}

// validPermByte 判断权限字节是否为 r、w、x。
func validPermByte(perm byte) bool {
	return perm == 'r' || perm == 'w' || perm == 'x'
}

// validPermString 判断权限字母串是否只由 r、w、x 组成且非空。
func validPermString(perms string) bool {
	if perms == "" {
		return false
	}
	for i := 0; i < len(perms); i++ {
		if !validPermByte(perms[i]) {
			return false
		}
	}
	return true
}

// parseRuleLine 解析一条规则行。
//
// 行格式为：
//
//	allow|deny <以 '/' 开头的路径模式> <r|w|x 权限字母> [ix|ux|px [-> 目标 profile]]
//
// 任何不符合约定的组合都返回 ErrRuleSyntax，由调用方保证不写入规则表。
func parseRuleLine(line string) (Rule, error) {
	fields := strings.Fields(line)
	if len(fields) < 3 {
		return Rule{}, ErrRuleSyntax
	}

	action := fields[0]
	if action != ActionAllow && action != ActionDeny {
		return Rule{}, ErrRuleSyntax
	}

	pattern := fields[1]
	if !strings.HasPrefix(pattern, "/") {
		return Rule{}, ErrRuleSyntax
	}

	perms := fields[2]
	if !validPermString(perms) {
		return Rule{}, ErrRuleSyntax
	}

	rule := Rule{
		Action:  action,
		Pattern: pattern,
		Perms:   perms,
	}

	rest := fields[3:]
	if len(rest) == 0 {
		return rule, nil
	}

	switch rest[0] {
	case TransitionInherit, TransitionUnconfined:
		// ix 与 ux 不接受目标 profile。
		if len(rest) != 1 {
			return Rule{}, ErrRuleSyntax
		}
		rule.Transition = rest[0]
	case TransitionProfile:
		switch len(rest) {
		case 1:
			// 单独的 px 合法，目标在裁决时按缺失处理。
			rule.Transition = TransitionProfile
		case 3:
			if rest[1] != arrowToken || rest[2] == "" {
				return Rule{}, ErrRuleSyntax
			}
			rule.Transition = TransitionProfile
			rule.Target = rest[2]
		default:
			return Rule{}, ErrRuleSyntax
		}
	default:
		return Rule{}, ErrRuleSyntax
	}

	// 过渡只允许出现在 allow 规则上。
	if rule.Action == ActionDeny && rule.Transition != "" {
		return Rule{}, ErrRuleSyntax
	}
	return rule, nil
}

// adjudicateLocked 在持有 p.mu 的前提下完成一次访问裁决，
// 并同步累加 Allows、Denies、Conflicts 与 Transitions 计数。
func (p *AppArmorPathPolicy) adjudicateLocked(record *ProfileRecord, path string, perm byte) Decision {
	permToken := string(perm)

	var denyWinner *Rule
	var allowWinner *Rule
	var pathBest *Rule
	pathMatched := false

	for i := range record.Rules {
		rule := &record.Rules[i]
		if !patternMatches(rule.Pattern, path) {
			continue
		}
		pathMatched = true
		if pathBest == nil || preferredRule(rule, pathBest) {
			candidate := *rule
			pathBest = &candidate
		}
		if !strings.Contains(rule.Perms, permToken) {
			continue
		}
		switch rule.Action {
		case ActionDeny:
			if denyWinner == nil || preferredRule(rule, denyWinner) {
				candidate := *rule
				denyWinner = &candidate
			}
		case ActionAllow:
			if allowWinner == nil || preferredRule(rule, allowWinner) {
				candidate := *rule
				allowWinner = &candidate
			}
		}
	}

	// deny 命中一律拒绝；即使存在更具体的命中 allow，也记一次冲突。
	if denyWinner != nil {
		p.stats.Denies++
		if allowWinner != nil {
			p.stats.Conflicts++
		}
		return Decision{
			Allowed:   false,
			Action:    ActionDeny,
			RuleIndex: denyWinner.Index,
			Reason:    reasonDeny,
		}
	}

	// 没有权限匹配的 allow：区分路径命中但权限不足与完全无匹配。
	if allowWinner == nil {
		p.stats.Denies++
		decision := Decision{Allowed: false, Reason: reasonNoMatch}
		if pathMatched {
			decision.Reason = reasonMissingPerm
			if pathBest != nil {
				decision.RuleIndex = pathBest.Index
				decision.Action = pathBest.Action
			}
		}
		return decision
	}

	// 执行权限上的过渡裁决；读写请求即使命中带过渡的规则也不返回过渡信息。
	if perm == 'x' && allowWinner.Transition != "" {
		switch allowWinner.Transition {
		case TransitionInherit:
			p.stats.Allows++
			p.stats.Transitions++
			return Decision{
				Allowed:    true,
				Action:     ActionAllow,
				RuleIndex:  allowWinner.Index,
				Transition: TransitionInherit,
				Reason:     reasonAllow,
			}
		case TransitionUnconfined:
			p.stats.Allows++
			p.stats.Transitions++
			return Decision{
				Allowed:    true,
				Action:     ActionAllow,
				RuleIndex:  allowWinner.Index,
				Transition: TransitionUnconfined,
				Reason:     reasonAllow,
			}
		case TransitionProfile:
			target := allowWinner.Target
			if target != "" {
				if _, loaded := p.profiles[target]; loaded {
					p.stats.Allows++
					p.stats.Transitions++
					return Decision{
						Allowed:    true,
						Action:     ActionAllow,
						RuleIndex:  allowWinner.Index,
						Transition: TransitionProfile,
						Target:     target,
						Reason:     reasonAllow,
					}
				}
			}
			// 缺目标或目标 profile 未加载：按拒绝处理并带回 Target。
			p.stats.Denies++
			return Decision{
				Allowed:   false,
				Action:    ActionAllow,
				RuleIndex: allowWinner.Index,
				Target:    target,
				Reason:    reasonMissingProfile,
			}
		}
	}

	p.stats.Allows++
	return Decision{
		Allowed:   true,
		Action:    ActionAllow,
		RuleIndex: allowWinner.Index,
		Reason:    reasonAllow,
	}
}

// patternMatches 按固定语义判断路径是否被模式命中：
//
//   - 单星号 '*' 只匹配单个路径段内的任意字符，不跨 '/'，也不匹配空段；
//   - 双星号 '**' 作为独立段可跨任意层级（含零层）；
//   - 以 '/' 结尾的目录模式只覆盖目录本身及其直接子项；
//   - 其余模式按段做字面与单星通配比较。
func patternMatches(pattern, path string) bool {
	if pattern == "" || path == "" || !strings.HasPrefix(pattern, "/") {
		return false
	}

	pathSegments := splitPathSegments(path)

	if strings.HasSuffix(pattern, "/") {
		base := splitPathSegments(strings.TrimSuffix(pattern, "/"))
		if matchSegments(base, pathSegments) {
			// 目录本身。
			return true
		}
		// 仅允许再深一层的直接子项，且子项段非空。
		if len(pathSegments) == len(base)+1 && pathSegments[len(pathSegments)-1] != "" {
			return matchSegments(base, pathSegments[:len(base)])
		}
		return false
	}

	return matchSegments(splitPathSegments(pattern), pathSegments)
}

// splitPathSegments 按 '/' 切分路径，并丢弃末尾斜杠产生的空段；
// 绝对路径开头的空段保留，作为根分隔符的固定锚点。
func splitPathSegments(value string) []string {
	segments := strings.Split(value, "/")
	if len(segments) > 1 && segments[len(segments)-1] == "" {
		segments = segments[:len(segments)-1]
	}
	return segments
}

// matchSegments 按段递归比较模式段与路径段。
func matchSegments(pattern, path []string) bool {
	if len(pattern) == 0 {
		return len(path) == 0
	}

	head := pattern[0]
	if head == "**" {
		// '**' 可消费零到任意个完整路径段。
		for skipped := 0; skipped <= len(path); skipped++ {
			if matchSegments(pattern[1:], path[skipped:]) {
				return true
			}
		}
		return false
	}

	if len(path) == 0 {
		return false
	}
	if head == "*" && path[0] == "" {
		// 单星号不匹配空段。
		return false
	}
	if !matchSegmentGlob(head, path[0]) {
		return false
	}
	return matchSegments(pattern[1:], path[1:])
}

// matchSegmentGlob 在单个路径段内做通配比较，'*' 匹配段内任意字符序列。
// 段内不含 '/'，因此单星号天然不跨斜杠。
func matchSegmentGlob(pattern, value string) bool {
	patternIndex := 0
	valueIndex := 0
	starPattern := -1
	starValue := 0

	for valueIndex < len(value) {
		switch {
		case patternIndex < len(pattern) && pattern[patternIndex] == '*':
			starPattern = patternIndex
			starValue = valueIndex
			patternIndex++
		case patternIndex < len(pattern) && pattern[patternIndex] == value[valueIndex]:
			patternIndex++
			valueIndex++
		case starPattern >= 0:
			patternIndex = starPattern + 1
			starValue++
			valueIndex = starValue
		default:
			return false
		}
	}

	for patternIndex < len(pattern) && pattern[patternIndex] == '*' {
		patternIndex++
	}
	return patternIndex == len(pattern)
}

// literalScore 统计模式中字面字符（非 '*' 通配符）的数量，
// 作为“最具体匹配”的排序依据。
func literalScore(pattern string) int {
	score := 0
	for _, ch := range pattern {
		if ch != '*' {
			score++
		}
	}
	return score
}

// preferredRule 判断 candidate 是否比 current 更应胜出：
// 字面字符多者优先；字面数相同时 Index 更大（后追加）者优先。
func preferredRule(candidate, current *Rule) bool {
	candidateScore := literalScore(candidate.Pattern)
	currentScore := literalScore(current.Pattern)
	if candidateScore != currentScore {
		return candidateScore > currentScore
	}
	return candidate.Index > current.Index
}
