package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-sys-09"
)

func newPolicy(t *testing.T) *impl.ModuleLoadPolicy {
	t.Helper()
	return impl.NewModuleLoadPolicy(impl.PolicyConfig{})
}

func addModule(t *testing.T, p *impl.ModuleLoadPolicy, spec impl.ModuleSpec) {
	t.Helper()
	if err := p.AddModule(spec); err != nil {
		t.Fatalf("add module %q: %v", spec.Name, err)
	}
}

func TestLoadUnknownModule(t *testing.T) {
	p := newPolicy(t)
	_, err := p.Load("missing")
	if !errors.Is(err, impl.ErrUnknownModule) {
		t.Fatalf("want ErrUnknownModule, got %v", err)
	}
	if got := p.Stats().UnknownModules; got != 1 {
		t.Fatalf("unknown modules = %d, want 1", got)
	}
	if got := p.Stats().Requests; got != 1 {
		t.Fatalf("requests = %d, want 1", got)
	}
}

func TestLoadSingleModule(t *testing.T) {
	p := newPolicy(t)
	addModule(t, p, impl.ModuleSpec{Name: "nvme", Signed: true})
	plan, err := p.Load("nvme")
	if err != nil {
		t.Fatalf("load nvme: %v", err)
	}
	if plan.Requested != "nvme" || plan.Resolved != "nvme" || plan.Aliased {
		t.Fatalf("plan = %+v", plan)
	}
	if !reflect.DeepEqual(plan.LoadOrder, []string{"nvme"}) {
		t.Fatalf("load order = %v, want [nvme]", plan.LoadOrder)
	}
	if got := p.Stats().DependencyLoads; got != 1 {
		t.Fatalf("dependency loads = %d, want 1", got)
	}
}

func TestLoadRejectsEmptyName(t *testing.T) {
	p := newPolicy(t)
	if _, err := p.Load(""); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("load empty: want ErrInvalidInput, got %v", err)
	}
	if err := p.AddModule(impl.ModuleSpec{Name: ""}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("add empty: want ErrInvalidInput, got %v", err)
	}
}

func TestAddModuleRejectsDuplicateAndEmptyDependency(t *testing.T) {
	p := newPolicy(t)
	addModule(t, p, impl.ModuleSpec{Name: "fs-x"})
	if err := p.AddModule(impl.ModuleSpec{Name: "fs-x"}); !errors.Is(err, impl.ErrDuplicateRule) {
		t.Fatalf("duplicate: want ErrDuplicateRule, got %v", err)
	}
	if err := p.AddModule(impl.ModuleSpec{Name: "fs-y", Depends: []string{""}}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty dependency: want ErrInvalidInput, got %v", err)
	}
	if got := p.ModuleCount(); got != 1 {
		t.Fatalf("module count = %d, want 1", got)
	}
}

func TestAliasRewritesRequest(t *testing.T) {
	p := newPolicy(t)
	addModule(t, p, impl.ModuleSpec{Name: "nvme_core", Signed: true})
	if err := p.AddAlias(impl.AliasRule{From: "nvme", To: "nvme_core"}); err != nil {
		t.Fatalf("add alias: %v", err)
	}
	if name, ok := p.ResolveAlias("nvme"); !ok || name != "nvme_core" {
		t.Fatalf("resolve alias = %q, %v", name, ok)
	}
	if name, ok := p.ResolveAlias("other"); ok || name != "other" {
		t.Fatalf("unknown alias = %q, %v", name, ok)
	}
	plan, err := p.Load("nvme")
	if err != nil {
		t.Fatalf("load alias: %v", err)
	}
	if !plan.Aliased || plan.Resolved != "nvme_core" || plan.Requested != "nvme" {
		t.Fatalf("plan = %+v", plan)
	}
	if !reflect.DeepEqual(plan.LoadOrder, []string{"nvme_core"}) {
		t.Fatalf("load order = %v", plan.LoadOrder)
	}
	if got := p.Stats().AliasRewrites; got != 1 {
		t.Fatalf("alias rewrites = %d, want 1", got)
	}
}

func TestBlacklistBlocksDirectRequest(t *testing.T) {
	p := newPolicy(t)
	addModule(t, p, impl.ModuleSpec{Name: "fs-x"})
	if err := p.AddBlacklist(impl.BlacklistRule{Name: "fs-x", Reason: "known data loss on this kernel"}); err != nil {
		t.Fatalf("add blacklist: %v", err)
	}
	reason, ok := p.Blacklisted("fs-x")
	if !ok || reason != "known data loss on this kernel" {
		t.Fatalf("blacklist = %q, %v", reason, ok)
	}
	_, err := p.Load("fs-x")
	if !errors.Is(err, impl.ErrBlacklisted) {
		t.Fatalf("want ErrBlacklisted, got %v", err)
	}
	if got := p.Stats().BlacklistHits; got != 1 {
		t.Fatalf("blacklist hits = %d, want 1", got)
	}
}

func TestInstallRuleRejectsDirectRequest(t *testing.T) {
	p := newPolicy(t)
	addModule(t, p, impl.ModuleSpec{Name: "loop"})
	rule := impl.InstallRule{Name: "loop", Command: "/usr/local/sbin/loop-helper", Reason: "loop devices are managed by the storage daemon"}
	if err := p.AddInstall(rule); err != nil {
		t.Fatalf("add install: %v", err)
	}
	got, ok := p.Install("loop")
	if !ok || got.Command != rule.Command || got.Reason != rule.Reason {
		t.Fatalf("install = %+v, %v", got, ok)
	}
	_, err := p.Load("loop")
	if !errors.Is(err, impl.ErrInstallOverride) {
		t.Fatalf("want ErrInstallOverride, got %v", err)
	}
	if got := p.Stats().InstallHits; got != 1 {
		t.Fatalf("install hits = %d, want 1", got)
	}
}

func TestDependencyOrder(t *testing.T) {
	p := newPolicy(t)
	addModule(t, p, impl.ModuleSpec{Name: "api", Depends: []string{"db"}})
	addModule(t, p, impl.ModuleSpec{Name: "db", Depends: []string{"storage"}})
	addModule(t, p, impl.ModuleSpec{Name: "storage"})
	plan, err := p.Load("api")
	if err != nil {
		t.Fatalf("load api: %v", err)
	}
	if !reflect.DeepEqual(plan.LoadOrder, []string{"storage", "db", "api"}) {
		t.Fatalf("load order = %v", plan.LoadOrder)
	}
	if got := p.Stats().DependencyLoads; got != 3 {
		t.Fatalf("dependency loads = %d, want 3", got)
	}
}

func TestMissingDependency(t *testing.T) {
	p := newPolicy(t)
	addModule(t, p, impl.ModuleSpec{Name: "api", Depends: []string{"ghost"}})
	_, err := p.Load("api")
	if !errors.Is(err, impl.ErrUnknownModule) {
		t.Fatalf("want ErrUnknownModule, got %v", err)
	}
	if got := p.Stats().UnknownModules; got != 1 {
		t.Fatalf("unknown modules = %d, want 1", got)
	}
}

func TestForceSignatureRejectsUnsignedModule(t *testing.T) {
	p := impl.NewModuleLoadPolicy(impl.PolicyConfig{ForceSignature: true})
	addModule(t, p, impl.ModuleSpec{Name: "unsigned"})
	addModule(t, p, impl.ModuleSpec{Name: "signed", Signed: true})
	if _, err := p.Load("unsigned"); !errors.Is(err, impl.ErrUntrustedModule) {
		t.Fatalf("want ErrUntrustedModule, got %v", err)
	}
	if got := p.Stats().SignatureRejects; got != 1 {
		t.Fatalf("signature rejects = %d, want 1", got)
	}
	if _, err := p.Load("signed"); err != nil {
		t.Fatalf("signed module: %v", err)
	}
}

func TestDependencyCycleRejected(t *testing.T) {
	p := newPolicy(t)
	addModule(t, p, impl.ModuleSpec{Name: "a", Depends: []string{"b"}})
	addModule(t, p, impl.ModuleSpec{Name: "b", Depends: []string{"a"}})
	_, err := p.Load("a")
	if !errors.Is(err, impl.ErrDependencyCycle) {
		t.Fatalf("want ErrDependencyCycle, got %v", err)
	}
	if got := p.Stats().CycleRejects; got != 1 {
		t.Fatalf("cycle rejects = %d, want 1", got)
	}
}

func TestDependencyDeduplicated(t *testing.T) {
	p := newPolicy(t)
	addModule(t, p, impl.ModuleSpec{Name: "api", Depends: []string{"db", "cache"}})
	addModule(t, p, impl.ModuleSpec{Name: "db", Depends: []string{"cache"}})
	addModule(t, p, impl.ModuleSpec{Name: "cache"})
	plan, err := p.Load("api")
	if err != nil {
		t.Fatalf("load api: %v", err)
	}
	if !reflect.DeepEqual(plan.LoadOrder, []string{"cache", "db", "api"}) {
		t.Fatalf("load order = %v", plan.LoadOrder)
	}
	if got := p.Stats().DependencyLoads; got != 3 {
		t.Fatalf("dependency loads = %d, want 3", got)
	}
}

func TestStatsAccumulate(t *testing.T) {
	p := newPolicy(t)
	addModule(t, p, impl.ModuleSpec{Name: "nvme", Signed: true})
	if _, err := p.Load("nvme"); err != nil {
		t.Fatalf("load nvme: %v", err)
	}
	if _, err := p.Load("missing"); !errors.Is(err, impl.ErrUnknownModule) {
		t.Fatalf("load missing: %v", err)
	}
	stats := p.Stats()
	if stats.Requests != 2 || stats.DependencyLoads != 1 || stats.UnknownModules != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestSnapshotRestore(t *testing.T) {
	p := newPolicy(t)
	addModule(t, p, impl.ModuleSpec{Name: "nvme_core", Signed: true})
	addModule(t, p, impl.ModuleSpec{Name: "fs-x"})
	if err := p.AddAlias(impl.AliasRule{From: "nvme", To: "nvme_core"}); err != nil {
		t.Fatalf("add alias: %v", err)
	}
	if err := p.AddBlacklist(impl.BlacklistRule{Name: "fs-x", Reason: "tainted"}); err != nil {
		t.Fatalf("add blacklist: %v", err)
	}
	if err := p.AddInstall(impl.InstallRule{Name: "loop", Command: "/bin/loopctl", Reason: "managed"}); err != nil {
		t.Fatalf("add install: %v", err)
	}
	if _, err := p.Load("nvme"); err != nil {
		t.Fatalf("load nvme: %v", err)
	}
	state, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", state.Version)
	}
	q := newPolicy(t)
	if err := q.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if name, ok := q.ResolveAlias("nvme"); !ok || name != "nvme_core" {
		t.Fatalf("restored alias = %q, %v", name, ok)
	}
	if reason, ok := q.Blacklisted("fs-x"); !ok || reason != "tainted" {
		t.Fatalf("restored blacklist = %q, %v", reason, ok)
	}
	if rule, ok := q.Install("loop"); !ok || rule.Command != "/bin/loopctl" {
		t.Fatalf("restored install = %+v, %v", rule, ok)
	}
	if _, err := q.Load("nvme"); err != nil {
		t.Fatalf("load after restore: %v", err)
	}
	if got := q.Stats().Requests; got != 2 {
		t.Fatalf("restored requests = %d, want 2", got)
	}
}

func TestRestoreRejectsBadVersion(t *testing.T) {
	p := newPolicy(t)
	if err := p.Restore(impl.PolicyState{Version: 2}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
