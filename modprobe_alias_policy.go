package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
	// ErrInvalidInput 表示参数为空或取值不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDuplicateRule 表示同名的模块或规则已经登记。
	ErrDuplicateRule = errors.New("duplicate rule")
	// ErrUnknownModule 表示请求的模块没有声明。
	ErrUnknownModule = errors.New("unknown module")
	// ErrBlacklisted 表示直接请求命中了 blacklist。
	ErrBlacklisted = errors.New("module blacklisted")
	// ErrInstallOverride 表示直接请求命中了 install 覆盖分支。
	ErrInstallOverride = errors.New("install rule overrides load")
	// ErrUntrustedModule 表示强制签名模式下模块未受信。
	ErrUntrustedModule = errors.New("module not signed")
	// ErrDependencyCycle 表示依赖关系成环。
	ErrDependencyCycle = errors.New("dependency cycle")
)

// PolicyConfig 是加载策略的全局开关。
type PolicyConfig struct {
	ForceSignature bool
}

// ModuleSpec 是一条模块声明。
type ModuleSpec struct {
	Name    string
	Depends []string
	Signed  bool
}

// AliasRule 是一条别名改写规则。
type AliasRule struct {
	From string
	To   string
}

// BlacklistRule 是一条直接加载的 blacklist 声明。
type BlacklistRule struct {
	Name   string
	Reason string
}

// InstallRule 是一条 install 覆盖声明。
type InstallRule struct {
	Name    string
	Command string
	Reason  string
}

// LoadPlan 是一次加载请求的裁决结果。
type LoadPlan struct {
	Requested string
	Resolved  string
	Aliased   bool
	LoadOrder []string
}

// PolicyStats 汇总各分支的命中次数。
type PolicyStats struct {
	Requests         int
	AliasRewrites    int
	BlacklistHits    int
	InstallHits      int
	SignatureRejects int
	DependencyLoads  int
	UnknownModules   int
	CycleRejects     int
}

// PolicyState 是可持久化的规则表快照。
type PolicyState struct {
	Version   int
	Modules   []ModuleSpec
	Aliases   []AliasRule
	Blacklist []BlacklistRule
	Installs  []InstallRule
	Stats     PolicyStats
}

// ModuleLoadPolicy 维护模块声明与三类加载规则。
type ModuleLoadPolicy struct {
	mu        sync.Mutex
	cfg       PolicyConfig
	modules   map[string]ModuleSpec
	aliases   map[string]string
	blacklist map[string]string
	installs  map[string]InstallRule
	stats     PolicyStats
}

// NewModuleLoadPolicy 创建一个加载策略表。
func NewModuleLoadPolicy(cfg PolicyConfig) *ModuleLoadPolicy {
	return &ModuleLoadPolicy{
		cfg:       cfg,
		modules:   make(map[string]ModuleSpec),
		aliases:   make(map[string]string),
		blacklist: make(map[string]string),
		installs:  make(map[string]InstallRule),
	}
}

// AddModule 登记一条模块声明。
func (p *ModuleLoadPolicy) AddModule(spec ModuleSpec) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if spec.Name == "" {
		return ErrInvalidInput
	}
	for _, dep := range spec.Depends {
		if dep == "" {
			return ErrInvalidInput
		}
	}
	if _, exists := p.modules[spec.Name]; exists {
		return ErrDuplicateRule
	}
	spec.Depends = append([]string(nil), spec.Depends...)
	p.modules[spec.Name] = spec
	return nil
}

// AddAlias 登记一条别名改写规则。
func (p *ModuleLoadPolicy) AddAlias(rule AliasRule) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if rule.From == "" || rule.To == "" || rule.From == rule.To {
		return ErrInvalidInput
	}
	if _, exists := p.aliases[rule.From]; exists {
		return ErrDuplicateRule
	}
	p.aliases[rule.From] = rule.To
	return nil
}

// AddBlacklist 登记一条 blacklist 声明。
func (p *ModuleLoadPolicy) AddBlacklist(rule BlacklistRule) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if rule.Name == "" || rule.Reason == "" {
		return ErrInvalidInput
	}
	if _, exists := p.blacklist[rule.Name]; exists {
		return ErrDuplicateRule
	}
	p.blacklist[rule.Name] = rule.Reason
	return nil
}

// AddInstall 登记一条 install 覆盖声明。
func (p *ModuleLoadPolicy) AddInstall(rule InstallRule) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if rule.Name == "" || rule.Reason == "" {
		return ErrInvalidInput
	}
	if _, exists := p.installs[rule.Name]; exists {
		return ErrDuplicateRule
	}
	p.installs[rule.Name] = rule
	return nil
}

// ResolveAlias 返回别名改写后的名字以及是否发生改写。
func (p *ModuleLoadPolicy) ResolveAlias(name string) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if to, ok := p.aliases[name]; ok {
		return to, true
	}
	return name, false
}

// Blacklisted 返回模块的 blacklist 原因。
func (p *ModuleLoadPolicy) Blacklisted(name string) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	reason, ok := p.blacklist[name]
	return reason, ok
}

// Install 返回模块的 install 声明。
func (p *ModuleLoadPolicy) Install(name string) (InstallRule, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	rule, ok := p.installs[name]
	return rule, ok
}

// Module 返回模块声明。
func (p *ModuleLoadPolicy) Module(name string) (ModuleSpec, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	spec, ok := p.modules[name]
	if !ok {
		return ModuleSpec{}, false
	}
	spec.Depends = append([]string(nil), spec.Depends...)
	return spec, true
}

// Load 裁决一次模块加载请求。
func (p *ModuleLoadPolicy) Load(name string) (LoadPlan, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.stats.Requests++
	if name == "" {
		return LoadPlan{}, ErrInvalidInput
	}

	resolved := name
	aliased := false
	if to, ok := p.aliases[name]; ok {
		resolved = to
		aliased = true
		p.stats.AliasRewrites++
	}

	// install 与 blacklist 只作用于直接请求，install 优先于 blacklist。
	if rule, ok := p.installs[resolved]; ok {
		p.stats.InstallHits++
		return LoadPlan{}, fmt.Errorf("%w: %s", ErrInstallOverride, rule.Reason)
	}
	if reason, ok := p.blacklist[resolved]; ok {
		p.stats.BlacklistHits++
		return LoadPlan{}, fmt.Errorf("%w: %s", ErrBlacklisted, reason)
	}

	if _, ok := p.modules[resolved]; !ok {
		p.stats.UnknownModules++
		return LoadPlan{}, ErrUnknownModule
	}

	order, err := p.expandLocked(resolved)
	if err != nil {
		if errors.Is(err, ErrDependencyCycle) {
			p.stats.CycleRejects++
		} else if errors.Is(err, ErrUnknownModule) {
			p.stats.UnknownModules++
		}
		return LoadPlan{}, err
	}

	if p.cfg.ForceSignature {
		for _, mod := range order {
			if !p.modules[mod].Signed {
				p.stats.SignatureRejects++
				return LoadPlan{}, ErrUntrustedModule
			}
		}
	}

	p.stats.DependencyLoads += len(order)
	return LoadPlan{
		Requested: name,
		Resolved:  resolved,
		Aliased:   aliased,
		LoadOrder: order,
	}, nil
}

// expandLocked 按依赖优先的后序展开模块图，同一模块只进入序列一次，
// 依赖缺失返回 ErrUnknownModule，成环返回 ErrDependencyCycle。
// 调用方必须持有 p.mu。
func (p *ModuleLoadPolicy) expandLocked(root string) ([]string, error) {
	const (
		white = 0
		gray  = 1
		black = 2
	)
	color := make(map[string]int)
	order := make([]string, 0)
	var visit func(string) error
	visit = func(mod string) error {
		switch color[mod] {
		case black:
			return nil
		case gray:
			return ErrDependencyCycle
		}
		spec, ok := p.modules[mod]
		if !ok {
			return ErrUnknownModule
		}
		color[mod] = gray
		for _, dep := range spec.Depends {
			if err := visit(dep); err != nil {
				return err
			}
		}
		color[mod] = black
		order = append(order, mod)
		return nil
	}
	if err := visit(root); err != nil {
		return nil, err
	}
	return order, nil
}

// ModuleCount 返回已登记的模块数。
func (p *ModuleLoadPolicy) ModuleCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.modules)
}

// Stats 返回分支命中计数。
func (p *ModuleLoadPolicy) Stats() PolicyStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stats
}

// Snapshot 输出版本 1 的规则表。
func (p *ModuleLoadPolicy) Snapshot() (PolicyState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	state := PolicyState{
		Version: 1,
		Stats:   p.stats,
	}

	moduleNames := make([]string, 0, len(p.modules))
	for name := range p.modules {
		moduleNames = append(moduleNames, name)
	}
	sort.Strings(moduleNames)
	for _, name := range moduleNames {
		spec := p.modules[name]
		spec.Depends = append([]string(nil), spec.Depends...)
		state.Modules = append(state.Modules, spec)
	}

	aliasFroms := make([]string, 0, len(p.aliases))
	for from := range p.aliases {
		aliasFroms = append(aliasFroms, from)
	}
	sort.Strings(aliasFroms)
	for _, from := range aliasFroms {
		state.Aliases = append(state.Aliases, AliasRule{From: from, To: p.aliases[from]})
	}

	blacklistNames := make([]string, 0, len(p.blacklist))
	for name := range p.blacklist {
		blacklistNames = append(blacklistNames, name)
	}
	sort.Strings(blacklistNames)
	for _, name := range blacklistNames {
		state.Blacklist = append(state.Blacklist, BlacklistRule{Name: name, Reason: p.blacklist[name]})
	}

	installNames := make([]string, 0, len(p.installs))
	for name := range p.installs {
		installNames = append(installNames, name)
	}
	sort.Strings(installNames)
	for _, name := range installNames {
		state.Installs = append(state.Installs, p.installs[name])
	}

	return state, nil
}

// Restore 从版本 1 的快照恢复。
func (p *ModuleLoadPolicy) Restore(state PolicyState) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if state.Version != 1 {
		return ErrInvalidInput
	}

	modules := make(map[string]ModuleSpec, len(state.Modules))
	for _, spec := range state.Modules {
		if spec.Name == "" {
			return ErrInvalidInput
		}
		for _, dep := range spec.Depends {
			if dep == "" {
				return ErrInvalidInput
			}
		}
		if _, dup := modules[spec.Name]; dup {
			return ErrInvalidInput
		}
		spec.Depends = append([]string(nil), spec.Depends...)
		modules[spec.Name] = spec
	}

	aliases := make(map[string]string, len(state.Aliases))
	for _, rule := range state.Aliases {
		if rule.From == "" || rule.To == "" || rule.From == rule.To {
			return ErrInvalidInput
		}
		if _, dup := aliases[rule.From]; dup {
			return ErrInvalidInput
		}
		aliases[rule.From] = rule.To
	}

	blacklist := make(map[string]string, len(state.Blacklist))
	for _, rule := range state.Blacklist {
		if rule.Name == "" || rule.Reason == "" {
			return ErrInvalidInput
		}
		if _, dup := blacklist[rule.Name]; dup {
			return ErrInvalidInput
		}
		blacklist[rule.Name] = rule.Reason
	}

	installs := make(map[string]InstallRule, len(state.Installs))
	for _, rule := range state.Installs {
		if rule.Name == "" || rule.Reason == "" {
			return ErrInvalidInput
		}
		if _, dup := installs[rule.Name]; dup {
			return ErrInvalidInput
		}
		installs[rule.Name] = rule
	}

	p.modules = modules
	p.aliases = aliases
	p.blacklist = blacklist
	p.installs = installs
	p.stats = state.Stats
	return nil
}
