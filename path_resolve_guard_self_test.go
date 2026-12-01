package task_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch55-go-sys-13"
)

func sys13SelfGuard(t *testing.T, maxLinks int) *impl.ResolveBeneathGuard {
	t.Helper()
	g := impl.NewResolveBeneathGuard("/srv", impl.GuardConfig{MaxLinks: maxLinks})
	must := func(err error, msg string) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", msg, err)
		}
	}
	must(g.AddDir("/srv", 1), "add root")
	must(g.AddDir("/srv/etc", 2), "add etc")
	must(g.AddFile("/srv/etc/app.conf", 10), "add app.conf")
	must(g.AddDir("/srv/data", 3), "add data")
	must(g.AddFile("/srv/data/blob.bin", 11), "add blob")
	return g
}

func TestSys13SelfRootNormalizationAndDefaultMaxLinks(t *testing.T) {
	g := impl.NewResolveBeneathGuard("/srv/./etc/..", impl.GuardConfig{})
	if got := g.Root(); got != "/srv" {
		t.Fatalf("Root() = %q, want /srv", got)
	}

	for _, max := range []int{0, -1, -8} {
		g := impl.NewResolveBeneathGuard("/srv", impl.GuardConfig{MaxLinks: max})
		if err := g.AddDir("/srv", 1); err != nil {
			t.Fatalf("add root max=%d: %v", max, err)
		}
		sys13BuildChain(t, g, 8)
		result, err := g.Resolve("l0", 0)
		if err != nil {
			t.Fatalf("8-link chain with MaxLinks=%d should succeed: %v", max, err)
		}
		if result.Links != 8 || result.Inode != 100 {
			t.Fatalf("chain result = %+v", result)
		}
	}
}

func sys13BuildChain(t *testing.T, g *impl.ResolveBeneathGuard, links int) {
	t.Helper()
	if err := g.AddFile("/srv/final", 100); err != nil {
		t.Fatalf("add final: %v", err)
	}
	for i := 0; i < links; i++ {
		target := "final"
		if i < links-1 {
			target = fmt.Sprintf("l%d", i+1)
		}
		if err := g.AddSymlink(fmt.Sprintf("/srv/l%d", i), target, uint64(200+i)); err != nil {
			t.Fatalf("add chain link %d: %v", i, err)
		}
	}
}

func TestSys13SelfMaxLinksBoundary(t *testing.T) {
	g := sys13SelfGuard(t, 2)
	if err := g.AddSymlink("/srv/c0", "c1", 200); err != nil {
		t.Fatal(err)
	}
	if err := g.AddSymlink("/srv/c1", "c2", 201); err != nil {
		t.Fatal(err)
	}
	if err := g.AddSymlink("/srv/c2", "blob.bin", 202); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Resolve("c0", 0); !errors.Is(err, impl.ErrTooManyLinks) {
		t.Fatalf("3 links with MaxLinks=2: want ErrTooManyLinks, got %v", err)
	}
	if got := g.Stats().TooManyLinks; got != 1 {
		t.Fatalf("TooManyLinks = %d, want 1", got)
	}

	g2 := sys13SelfGuard(t, 2)
	if err := g2.AddSymlink("/srv/c0", "c1", 200); err != nil {
		t.Fatal(err)
	}
	if err := g2.AddSymlink("/srv/c1", "data/blob.bin", 201); err != nil {
		t.Fatal(err)
	}
	result, err := g2.Resolve("c0", 0)
	if err != nil {
		t.Fatalf("2-link chain within limit: %v", err)
	}
	if result.Links != 2 || result.Inode != 11 {
		t.Fatalf("result = %+v", result)
	}
}

func TestSys13SelfAddValidation(t *testing.T) {
	g := sys13SelfGuard(t, 8)
	if err := g.AddFile("/srv/new-file", 0); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("inode 0 file: %v", err)
	}
	if err := g.AddDir("/srv/new-dir", 0); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("inode 0 dir: %v", err)
	}
	if err := g.AddSymlink("/srv/new-link", "app.conf", 0); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("inode 0 symlink: %v", err)
	}
	if err := g.AddMagicLink("/srv/magic-rel", "relative/target", 24); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("relative magic target: %v", err)
	}
	if err := g.AddMagicLink("/srv/magic-abs", "/proc/self", 24); err != nil {
		t.Fatalf("absolute magic target: %v", err)
	}
	if err := g.AddFile("/srv/etc/app.conf", 99); !errors.Is(err, impl.ErrDuplicateNode) {
		t.Fatalf("duplicate: %v", err)
	}
	if err := g.AddFile("/srv/missing-parent/x", 30); !errors.Is(err, impl.ErrNotFound) {
		t.Fatalf("missing parent: %v", err)
	}
	if err := g.AddDir("/srv/etc/app.conf/sub", 31); !errors.Is(err, impl.ErrNotDir) {
		t.Fatalf("file parent: %v", err)
	}
	if got := g.InodeCount(); got != 6 {
		t.Fatalf("InodeCount = %d, want 6 (5 base + magic-abs)", got)
	}
}

func TestSys13SelfLookupIsLiteral(t *testing.T) {
	g := sys13SelfGuard(t, 8)
	if err := g.AddSymlink("/srv/etc/current", "app.conf", 20); err != nil {
		t.Fatal(err)
	}
	node, ok := g.Lookup("/srv/etc/current")
	if !ok {
		t.Fatal("Lookup returned false for existing symlink")
	}
	if node.Kind != impl.KindSymlink || node.Target != "app.conf" || node.Inode != 20 || node.Magic {
		t.Fatalf("Lookup node = %+v", node)
	}
	if _, ok := g.Lookup("/srv/etc/current/"); !ok {
		t.Fatal("Lookup with trailing slash should normalize to the link")
	}
	if _, ok := g.Lookup("/srv/etc/missing"); ok {
		t.Fatal("Lookup missing should return false")
	}
}

func TestSys13SelfRemoveRules(t *testing.T) {
	g := sys13SelfGuard(t, 8)
	if err := g.AddDir("/srv/empty", 40); err != nil {
		t.Fatal(err)
	}
	if err := g.AddFile("/srv/leaf", 41); err != nil {
		t.Fatal(err)
	}
	if err := g.Remove("/srv"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("remove root: want ErrInvalidInput, got %v", err)
	}
	if err := g.Remove("/srv/etc"); !errors.Is(err, impl.ErrHasChildren) {
		t.Fatalf("remove non-empty dir: want ErrHasChildren, got %v", err)
	}
	if err := g.Remove("/srv/missing"); !errors.Is(err, impl.ErrNotFound) {
		t.Fatalf("remove missing: want ErrNotFound, got %v", err)
	}
	if err := g.Remove("/srv/leaf"); err != nil {
		t.Fatalf("remove leaf file: %v", err)
	}
	if _, ok := g.Lookup("/srv/leaf"); ok {
		t.Fatal("leaf still present after remove")
	}
	if err := g.Remove("/srv/empty"); err != nil {
		t.Fatalf("remove empty dir: %v", err)
	}
	if got := g.InodeCount(); got != 5 {
		t.Fatalf("InodeCount = %d, want 5", got)
	}
}

func TestSys13SelfDecisionTableClampRow(t *testing.T) {
	g := impl.NewResolveBeneathGuard("/srv", impl.GuardConfig{MaxLinks: 8})
	mustAdd := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	mustAdd(g.AddDir("/srv", 1))
	mustAdd(g.AddDir("/srv/a", 2))
	mustAdd(g.AddFile("/srv/x", 3))

	result, err := g.Resolve("a/../../x", 0)
	if err != nil {
		t.Fatalf("a/../../x should clamp and resolve: %v", err)
	}
	if result.Path != "/srv/x" {
		t.Fatalf("Path = %q, want /srv/x", result.Path)
	}
	if result.Inode != 3 || !result.Clamped || result.Links != 0 {
		t.Fatalf("result = %+v", result)
	}
	if stats := g.Stats(); stats.Clamps != 1 || stats.Resolves != 1 {
		t.Fatalf("stats = %+v, want Clamps=1 Resolves=1", stats)
	}

	// 两个越根 .. 产生两次钳制事件，落点仍是根内 /srv/x。
	result2, err := g.Resolve("a/../../../x", 0)
	if err != nil {
		t.Fatalf("a/../../../x: %v", err)
	}
	if result2.Path != "/srv/x" || !result2.Clamped {
		t.Fatalf("result2 = %+v", result2)
	}
	if got := g.Stats().Clamps; got != 3 {
		t.Fatalf("Clamps = %d, want 3 (1+2 events)", got)
	}

	// 链接目标里的 .. 按链接所在目录计算，越根部分同样钳制。
	mustAdd(g.AddSymlink("/srv/a/link", "../../x", 30))
	result3, err := g.Resolve("a/link", 0)
	if err != nil {
		t.Fatalf("link with dotdot target: %v", err)
	}
	if result3.Path != "/srv/x" || result3.Inode != 3 || !result3.Clamped || result3.Links != 1 {
		t.Fatalf("result3 = %+v", result3)
	}
}

func TestSys13SelfDecisionTableRootPrefixAbsoluteBeneath(t *testing.T) {
	g := sys13SelfGuard(t, 8)
	if err := g.AddSymlink("/srv/rootprefix", "/srv/../tmp/escape", 23); err != nil {
		t.Fatal(err)
	}
	_, err := g.Resolve("rootprefix", impl.FlagBeneath)
	if !errors.Is(err, impl.ErrEscape) {
		t.Fatalf("root-prefix absolute link under BENEATH: want ErrEscape, got %v", err)
	}
	if got := g.Stats().Escapes; got != 1 {
		t.Fatalf("Escapes = %d, want 1", got)
	}

	// 即使绝对目标清理后仍在根内，BENEATH 下也一律判逃逸。
	if err := g.AddSymlink("/srv/inside-abs", "/srv/data/blob.bin", 25); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Resolve("inside-abs", impl.FlagBeneath); !errors.Is(err, impl.ErrEscape) {
		t.Fatalf("inside absolute link under BENEATH: want ErrEscape, got %v", err)
	}
}

func TestSys13SelfDecisionTableNoSymlinksRootInside(t *testing.T) {
	g := sys13SelfGuard(t, 8)
	if err := g.AddSymlink("/srv/inside", "data/blob.bin", 40); err != nil {
		t.Fatal(err)
	}
	result, err := g.Resolve("inside", impl.FlagNoSymlinks)
	if !errors.Is(err, impl.ErrSymlinkDenied) {
		t.Fatalf("root-inside link under NO_SYMLINKS: want ErrSymlinkDenied, got %v (result=%+v)", err, result)
	}
	if got := g.Stats().SymlinkDenied; got != 1 {
		t.Fatalf("SymlinkDenied = %d, want 1", got)
	}

	// 绝对但根内的链接在 NO_SYMLINKS 下同样拒绝，错误码与逃逸不同。
	if err := g.AddSymlink("/srv/inside-abs", "/srv/data/blob.bin", 41); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Resolve("inside-abs", impl.FlagNoSymlinks); !errors.Is(err, impl.ErrSymlinkDenied) {
		t.Fatalf("absolute root-inside link under NO_SYMLINKS: %v", err)
	}
	if errors.Is(err, impl.ErrEscape) {
		t.Fatal("symlink denial must not be reported as escape")
	}
}

func TestSys13SelfMagicLinkAllowedWithoutFlag(t *testing.T) {
	g := sys13SelfGuard(t, 8)
	if err := g.AddDir("/proc", 50); err != nil {
		t.Fatal(err)
	}
	if err := g.AddFile("/proc/self", 51); err != nil {
		t.Fatal(err)
	}
	if err := g.AddMagicLink("/srv/proc", "/proc/self", 24); err != nil {
		t.Fatal(err)
	}
	result, err := g.Resolve("proc", 0)
	if err != nil {
		t.Fatalf("magic link without denial flag: %v", err)
	}
	if result.Inode != 51 || result.Path != "/proc/self" || result.Links != 1 {
		t.Fatalf("magic result = %+v", result)
	}
}

func TestSys13SelfStatsMixAndReset(t *testing.T) {
	g := sys13SelfGuard(t, 8)
	mustErr := func(path string, flags impl.ResolveFlags, target error) {
		t.Helper()
		if _, err := g.Resolve(path, flags); !errors.Is(err, target) {
			t.Fatalf("Resolve(%q,%b) = %v, want %v", path, flags, err, target)
		}
	}
	if _, err := g.Resolve("etc/app.conf", 0); err != nil {
		t.Fatal(err)
	}
	mustErr("missing/x", 0, impl.ErrNotFound)
	mustErr("etc/app.conf/sub", 0, impl.ErrNotDir)
	mustErr("/etc/passwd", 0, impl.ErrEscape)
	if err := g.AddSymlink("/srv/link", "/tmp/x", 1); err != nil {
		t.Fatal(err)
	}
	mustErr("link", impl.FlagNoSymlinks, impl.ErrSymlinkDenied)
	if err := g.AddMagicLink("/srv/magic", "/proc/x", 2); err != nil {
		t.Fatal(err)
	}
	mustErr("magic", impl.FlagNoMagiclinks, impl.ErrMagicLink)
	if err := g.AddSymlink("/srv/a", "b", 3); err != nil {
		t.Fatal(err)
	}
	if err := g.AddSymlink("/srv/b", "a", 4); err != nil {
		t.Fatal(err)
	}
	mustErr("a", 0, impl.ErrTooManyLinks)
	mustErr("etc/../../x", 0, impl.ErrNotFound) // 钳制在 /srv 后 /srv/x 不存在

	stats := g.Stats()
	if stats.Resolves != 8 {
		t.Fatalf("Resolves = %d, want 8", stats.Resolves)
	}
	if stats.Escapes != 1 || stats.SymlinkDenied != 1 || stats.MagicDenied != 1 ||
		stats.TooManyLinks != 1 || stats.NotFound != 2 || stats.NotDir != 1 || stats.Clamps != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	g.ResetStats()
	if got := g.Stats(); got != (impl.GuardStats{}) {
		t.Fatalf("stats after reset = %+v", got)
	}
	if got := g.InodeCount(); got != 9 {
		t.Fatalf("InodeCount after reset = %d, want 9", got)
	}
}

func TestSys13SelfSnapshotRestoreRoundTrip(t *testing.T) {
	g := sys13SelfGuard(t, 8)
	if _, err := g.Resolve("etc/app.conf", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Resolve("nope", 0); !errors.Is(err, impl.ErrNotFound) {
		t.Fatal("seed notfound")
	}
	state, err := g.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if state.Version != 1 || state.Root != "/srv" || len(state.Nodes) != 5 {
		t.Fatalf("bad snapshot state: %+v", state)
	}

	// 坏版本必须拒绝且不破坏现有守卫。
	for _, version := range []int{0, 2, -1} {
		bad := state
		bad.Version = version
		if err := g.Restore(bad); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("Restore version %d: want ErrInvalidInput, got %v", version, err)
		}
	}
	if got := g.Stats().Resolves; got != 2 {
		t.Fatalf("failed Restore mutated stats: Resolves=%d", got)
	}

	q := impl.NewResolveBeneathGuard("/other", impl.GuardConfig{MaxLinks: 3})
	if err := q.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if q.Root() != "/srv" || q.InodeCount() != 5 {
		t.Fatalf("restored root=%q count=%d", q.Root(), q.InodeCount())
	}
	before := g.Stats()
	qr, err := q.Resolve("etc/app.conf", 0)
	if err != nil || qr.Inode != 10 || qr.Path != "/srv/etc/app.conf" {
		t.Fatalf("restored resolve = %+v err=%v", qr, err)
	}
	if _, err := q.Resolve("nope", 0); !errors.Is(err, impl.ErrNotFound) {
		t.Fatal("restored guard lost node table")
	}
	if got := q.Stats(); got.Resolves != before.Resolves+2 || got.NotFound != before.NotFound+1 {
		t.Fatalf("restored stats = %+v, before=%+v", got, before)
	}

	// 快照与恢复后的节点表互不别名：修改快照切片不影响守卫。
	state.Nodes[0] = impl.FsNode{Path: "/hacked", Inode: 999}
	if _, ok := q.Lookup("/hacked"); ok {
		t.Fatal("Restore aliased the snapshot nodes slice")
	}
}

func TestSys13SelfConcurrentAccess(t *testing.T) {
	g := sys13SelfGuard(t, 8)
	if err := g.AddDir("/srv/conc", 60); err != nil {
		t.Fatal(err)
	}
	const writers = 8
	const perWriter = 50
	var wg sync.WaitGroup
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWriter; i++ {
				path := fmt.Sprintf("/srv/conc/f-%d-%d", w, i)
				if err := g.AddFile(path, uint64(1000+w*perWriter+i)); err != nil {
					t.Errorf("concurrent add %s: %v", path, err)
					return
				}
			}
		}(w)
	}
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				if _, err := g.Resolve("etc/app.conf", 0); err != nil {
					t.Errorf("concurrent resolve: %v", err)
					return
				}
				_, _ = g.Lookup("/srv/data/blob.bin")
				_ = g.Stats()
				_ = g.InodeCount()
				_, _ = g.Snapshot()
			}
		}()
	}
	wg.Wait()
	if got := g.InodeCount(); got != 5+1+writers*perWriter {
		t.Fatalf("InodeCount = %d, want %d", got, 6+writers*perWriter)
	}
}
