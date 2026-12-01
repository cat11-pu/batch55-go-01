package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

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
func (p *ModuleLoadPolicy) AddModule(spec ModuleSpec) error { return errNotImplemented }

// AddAlias 登记一条别名改写规则。
func (p *ModuleLoadPolicy) AddAlias(rule AliasRule) error { return errNotImplemented }

// AddBlacklist 登记一条 blacklist 声明。
func (p *ModuleLoadPolicy) AddBlacklist(rule BlacklistRule) error { return errNotImplemented }

// AddInstall 登记一条 install 覆盖声明。
func (p *ModuleLoadPolicy) AddInstall(rule InstallRule) error { return errNotImplemented }

// ResolveAlias 返回别名改写后的名字以及是否发生改写。
func (p *ModuleLoadPolicy) ResolveAlias(name string) (string, bool) { return "", false }

// Blacklisted 返回模块的 blacklist 原因。
func (p *ModuleLoadPolicy) Blacklisted(name string) (string, bool) { return "", false }

// Install 返回模块的 install 声明。
func (p *ModuleLoadPolicy) Install(name string) (InstallRule, bool) {
	return InstallRule{}, false
}

// Module 返回模块声明。
func (p *ModuleLoadPolicy) Module(name string) (ModuleSpec, bool) { return ModuleSpec{}, false }

// Load 裁决一次模块加载请求。
func (p *ModuleLoadPolicy) Load(name string) (LoadPlan, error) { return LoadPlan{}, errNotImplemented }

// ModuleCount 返回已登记的模块数。
func (p *ModuleLoadPolicy) ModuleCount() int { return 0 }

// Stats 返回分支命中计数。
func (p *ModuleLoadPolicy) Stats() PolicyStats { return PolicyStats{} }

// Snapshot 输出版本 1 的规则表。
func (p *ModuleLoadPolicy) Snapshot() (PolicyState, error) { return PolicyState{}, errNotImplemented }

// Restore 从版本 1 的快照恢复。
func (p *ModuleLoadPolicy) Restore(state PolicyState) error { return errNotImplemented }
