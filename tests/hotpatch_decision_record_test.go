package task

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch55-go-sys-09"
)

// TestHotpatchDecisionRecord 以一次内核热补丁窗口为背景，产出模块加载
// 判定记录：blacklist 拦截的直接请求、别名改写请求、依赖链 LoadOrder，
// 以及 install / blacklist 两个分支各自的命中次数。
func TestHotpatchDecisionRecord(t *testing.T) {
	p := newPolicy(t)

	// 补丁模块与其依赖链：hotpatch -> fs/patch_core -> vfs。
	addModule(t, p, impl.ModuleSpec{Name: "hotpatch", Depends: []string{"fs", "patch_core"}, Signed: true})
	addModule(t, p, impl.ModuleSpec{Name: "fs", Depends: []string{"vfs"}, Signed: true})
	addModule(t, p, impl.ModuleSpec{Name: "vfs", Signed: true})
	addModule(t, p, impl.ModuleSpec{Name: "patch_core", Signed: true})
	addModule(t, p, impl.ModuleSpec{Name: "nvme_core", Signed: true})

	// 历史 blacklist 只应挡住对 fs 的直接请求。
	if err := p.AddBlacklist(impl.BlacklistRule{Name: "fs", Reason: "historical blacklist: data corruption"}); err != nil {
		t.Fatalf("add blacklist: %v", err)
	}
	// loop 同时存在 install 与 blacklist，install 必须优先。
	if err := p.AddInstall(impl.InstallRule{Name: "loop", Command: "/usr/local/sbin/loop-helper", Reason: "managed by storage daemon"}); err != nil {
		t.Fatalf("add install: %v", err)
	}
	if err := p.AddBlacklist(impl.BlacklistRule{Name: "loop", Reason: "legacy blacklist"}); err != nil {
		t.Fatalf("add loop blacklist: %v", err)
	}
	// 别名改写：nvme -> nvme_core；n1 -> n2 -> n3 只允许展开一层。
	if err := p.AddAlias(impl.AliasRule{From: "nvme", To: "nvme_core"}); err != nil {
		t.Fatalf("add nvme alias: %v", err)
	}
	if err := p.AddAlias(impl.AliasRule{From: "n1", To: "n2"}); err != nil {
		t.Fatalf("add n1 alias: %v", err)
	}
	if err := p.AddAlias(impl.AliasRule{From: "n2", To: "n3"}); err != nil {
		t.Fatalf("add n2 alias: %v", err)
	}

	// 记录 1：被 blacklist 拦下的直接请求。
	if _, err := p.Load("fs"); !errors.Is(err, impl.ErrBlacklisted) {
		t.Fatalf("direct fs load: want ErrBlacklisted, got %v", err)
	}

	// 记录 2：走别名改写的请求，只展开一层。
	if got, ok := p.ResolveAlias("n1"); !ok || got != "n2" {
		t.Fatalf("n1 should resolve one level to n2, got %q (%v)", got, ok)
	}
	plan, err := p.Load("nvme")
	if err != nil {
		t.Fatalf("load nvme: %v", err)
	}
	if !plan.Aliased || plan.Requested != "nvme" || plan.Resolved != "nvme_core" {
		t.Fatalf("alias plan = %+v", plan)
	}

	// 记录 3：依赖链 LoadOrder；fs 虽在 blacklist 上，作为依赖照常入列。
	chain, err := p.Load("hotpatch")
	if err != nil {
		t.Fatalf("load hotpatch: %v", err)
	}
	wantOrder := []string{"vfs", "fs", "patch_core", "hotpatch"}
	if !reflect.DeepEqual(chain.LoadOrder, wantOrder) {
		t.Fatalf("load order = %v, want %v", chain.LoadOrder, wantOrder)
	}

	// 同一请求重复裁决必须得到相同 LoadOrder。
	again, err := p.Load("hotpatch")
	if err != nil {
		t.Fatalf("repeat load hotpatch: %v", err)
	}
	if !reflect.DeepEqual(again.LoadOrder, chain.LoadOrder) {
		t.Fatalf("nondeterministic order: %v vs %v", again.LoadOrder, chain.LoadOrder)
	}

	// 记录 4：install 与 blacklist 同命中时走 install 分支。
	if _, err := p.Load("loop"); !errors.Is(err, impl.ErrInstallOverride) {
		t.Fatalf("loop load: want ErrInstallOverride, got %v", err)
	}

	stats := p.Stats()
	if stats.BlacklistHits != 1 {
		t.Fatalf("blacklist hits = %d, want 1", stats.BlacklistHits)
	}
	if stats.InstallHits != 1 {
		t.Fatalf("install hits = %d, want 1", stats.InstallHits)
	}
	if stats.AliasRewrites != 1 {
		t.Fatalf("alias rewrites = %d, want 1", stats.AliasRewrites)
	}
	// nvme 1 个模块 + hotpatch 两次各 4 个模块（重复裁决同样计入）。
	if stats.DependencyLoads != 1+2*len(wantOrder) {
		t.Fatalf("dependency loads = %d, want %d", stats.DependencyLoads, 1+2*len(wantOrder))
	}

	t.Logf("判定记录: blacklist 直接拒绝 fs; 别名 nvme->%s; hotpatch LoadOrder=%v; BlacklistHits=%d InstallHits=%d",
		plan.Resolved, chain.LoadOrder, stats.BlacklistHits, stats.InstallHits)
	fmt.Printf("\n模块加载判定记录:\n  直接请求 fs        -> ErrBlacklisted(historical blacklist: data corruption)\n")
	fmt.Printf("  别名请求 nvme      -> %s (Aliased=true)\n", plan.Resolved)
	fmt.Printf("  依赖链 hotpatch    -> %v\n", chain.LoadOrder)
	fmt.Printf("  命中次数           -> BlacklistHits=%d InstallHits=%d\n", stats.BlacklistHits, stats.InstallHits)
}

// TestHotpatchPolicyConcurrent 验证登记与裁决在同一把锁下并发安全，
// 需配合 go test -race 运行。
func TestHotpatchPolicyConcurrent(t *testing.T) {
	p := newPolicy(t)
	addModule(t, p, impl.ModuleSpec{Name: "a", Depends: []string{"b"}, Signed: true})
	addModule(t, p, impl.ModuleSpec{Name: "b", Signed: true})

	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			plan, err := p.Load("a")
			if err != nil {
				t.Errorf("concurrent load: %v", err)
				return
			}
			if !reflect.DeepEqual(plan.LoadOrder, []string{"b", "a"}) {
				t.Errorf("concurrent order = %v", plan.LoadOrder)
			}
			_ = p.Stats()
			_ = p.ModuleCount()
		}()
	}
	// 重复登记必须稳定返回 ErrDuplicateRule，不能读到半更新状态。
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := p.AddModule(impl.ModuleSpec{Name: "a"}); !errors.Is(err, impl.ErrDuplicateRule) {
				t.Errorf("concurrent add: want ErrDuplicateRule, got %v", err)
			}
		}()
	}
	wg.Wait()
}

// TestSnapshotRoundTripPreservesRulesAndStats 验证规则表与全部计数
// 可经 Snapshot/Restore 跨重启延续。
func TestSnapshotRoundTripPreservesRulesAndStats(t *testing.T) {
	p := impl.NewModuleLoadPolicy(impl.PolicyConfig{ForceSignature: true})
	addModule(t, p, impl.ModuleSpec{Name: "signed", Signed: true})
	addModule(t, p, impl.ModuleSpec{Name: "unsigned"})
	if err := p.AddAlias(impl.AliasRule{From: "alias", To: "signed"}); err != nil {
		t.Fatalf("add alias: %v", err)
	}
	if err := p.AddBlacklist(impl.BlacklistRule{Name: "blocked", Reason: "r"}); err != nil {
		t.Fatalf("add blacklist: %v", err)
	}
	if err := p.AddInstall(impl.InstallRule{Name: "hook", Command: "/bin/hook", Reason: "r"}); err != nil {
		t.Fatalf("add install: %v", err)
	}
	if _, err := p.Load("signed"); err != nil {
		t.Fatalf("load signed: %v", err)
	}
	if _, err := p.Load("unsigned"); !errors.Is(err, impl.ErrUntrustedModule) {
		t.Fatalf("unsigned: want ErrUntrustedModule, got %v", err)
	}
	if _, err := p.Load("alias"); err != nil {
		t.Fatalf("load alias: %v", err)
	}

	state, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	q := impl.NewModuleLoadPolicy(impl.PolicyConfig{ForceSignature: true})
	if err := q.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if q.ModuleCount() != 2 {
		t.Fatalf("restored module count = %d, want 2", q.ModuleCount())
	}
	if got, ok := q.ResolveAlias("alias"); !ok || got != "signed" {
		t.Fatalf("restored alias = %q, %v", got, ok)
	}
	if reason, ok := q.Blacklisted("blocked"); !ok || reason != "r" {
		t.Fatalf("restored blacklist = %q, %v", reason, ok)
	}
	if rule, ok := q.Install("hook"); !ok || rule.Command != "/bin/hook" {
		t.Fatalf("restored install = %+v, %v", rule, ok)
	}
	original := p.Stats()
	if restored := q.Stats(); restored != original {
		t.Fatalf("restored stats = %+v, want %+v", restored, original)
	}
	if _, err := q.Load("unsigned"); !errors.Is(err, impl.ErrUntrustedModule) {
		t.Fatalf("restored signature enforcement lost: %v", err)
	}
	if got := q.Stats().SignatureRejects; got != original.SignatureRejects+1 {
		t.Fatalf("signature rejects after restore = %d, want %d", got, original.SignatureRejects+1)
	}
}
