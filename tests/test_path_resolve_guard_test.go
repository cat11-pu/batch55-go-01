package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-sys-13"
)

func newGuard(t *testing.T) *impl.ResolveBeneathGuard {
	t.Helper()
	g := impl.NewResolveBeneathGuard("/srv", impl.GuardConfig{MaxLinks: 8})
	addGuardDir(t, g, "/srv", 1)
	addGuardDir(t, g, "/srv/etc", 2)
	addGuardFile(t, g, "/srv/etc/app.conf", 10)
	addGuardDir(t, g, "/srv/data", 3)
	addGuardFile(t, g, "/srv/data/blob.bin", 11)
	return g
}

func addGuardDir(t *testing.T, g *impl.ResolveBeneathGuard, path string, inode uint64) {
	t.Helper()
	if err := g.AddDir(path, inode); err != nil {
		t.Fatalf("add dir %q: %v", path, err)
	}
}

func addGuardFile(t *testing.T, g *impl.ResolveBeneathGuard, path string, inode uint64) {
	t.Helper()
	if err := g.AddFile(path, inode); err != nil {
		t.Fatalf("add file %q: %v", path, err)
	}
}

func TestResolveRelativeFile(t *testing.T) {
	g := newGuard(t)
	result, err := g.Resolve("etc/app.conf", 0)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if result.Inode != 10 || result.Path != "/srv/etc/app.conf" {
		t.Fatalf("result = %+v", result)
	}
	if result.Links != 0 || result.Clamped {
		t.Fatalf("result = %+v", result)
	}
	if got := g.Stats().Resolves; got != 1 {
		t.Fatalf("resolves = %d, want 1", got)
	}
}

func TestResolveAbsolutePath(t *testing.T) {
	g := newGuard(t)
	result, err := g.Resolve("/srv/etc/app.conf", 0)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if result.Inode != 10 || result.Path != "/srv/etc/app.conf" {
		t.Fatalf("result = %+v", result)
	}
}

func TestResolveRootDot(t *testing.T) {
	g := newGuard(t)
	result, err := g.Resolve(".", 0)
	if err != nil {
		t.Fatalf("resolve dot: %v", err)
	}
	if result.Inode != 1 || result.Path != "/srv" {
		t.Fatalf("result = %+v", result)
	}
}

func TestResolveMissingPath(t *testing.T) {
	g := newGuard(t)
	if _, err := g.Resolve("etc/missing.conf", 0); !errors.Is(err, impl.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if got := g.Stats().NotFound; got != 1 {
		t.Fatalf("not found = %d, want 1", got)
	}
}

func TestResolveEmptyPath(t *testing.T) {
	g := newGuard(t)
	if _, err := g.Resolve("", 0); !errors.Is(err, impl.ErrInvalidPath) {
		t.Fatalf("want ErrInvalidPath, got %v", err)
	}
}

func TestResolveOutsideRootAbsolute(t *testing.T) {
	g := newGuard(t)
	if _, err := g.Resolve("/etc/passwd", 0); !errors.Is(err, impl.ErrEscape) {
		t.Fatalf("want ErrEscape, got %v", err)
	}
	if got := g.Stats().Escapes; got != 1 {
		t.Fatalf("escapes = %d, want 1", got)
	}
}

func TestResolveDotDotWithinRoot(t *testing.T) {
	g := newGuard(t)
	result, err := g.Resolve("etc/../data/blob.bin", 0)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if result.Inode != 11 || result.Path != "/srv/data/blob.bin" {
		t.Fatalf("result = %+v", result)
	}
	if result.Clamped {
		t.Fatalf("path should not clamp: %+v", result)
	}
}

func TestResolveRelativeSymlink(t *testing.T) {
	g := newGuard(t)
	if err := g.AddSymlink("/srv/etc/current", "app.conf", 20); err != nil {
		t.Fatalf("add symlink: %v", err)
	}
	result, err := g.Resolve("etc/current", 0)
	if err != nil {
		t.Fatalf("resolve symlink: %v", err)
	}
	if result.Inode != 10 || result.Links != 1 {
		t.Fatalf("result = %+v", result)
	}
}

func TestSymlinkLoop(t *testing.T) {
	g := newGuard(t)
	if err := g.AddSymlink("/srv/a", "b", 21); err != nil {
		t.Fatalf("add a: %v", err)
	}
	if err := g.AddSymlink("/srv/b", "a", 22); err != nil {
		t.Fatalf("add b: %v", err)
	}
	if _, err := g.Resolve("a", 0); !errors.Is(err, impl.ErrTooManyLinks) {
		t.Fatalf("want ErrTooManyLinks, got %v", err)
	}
	if got := g.Stats().TooManyLinks; got != 1 {
		t.Fatalf("too many links = %d, want 1", got)
	}
}

func TestBeneathRejectsAbsoluteSymlink(t *testing.T) {
	g := newGuard(t)
	if err := g.AddSymlink("/srv/link", "/tmp/escape", 23); err != nil {
		t.Fatalf("add symlink: %v", err)
	}
	if _, err := g.Resolve("link", impl.FlagBeneath); !errors.Is(err, impl.ErrEscape) {
		t.Fatalf("want ErrEscape, got %v", err)
	}
	if got := g.Stats().Escapes; got != 1 {
		t.Fatalf("escapes = %d, want 1", got)
	}
}

func TestNoMagiclinksRejectsMagicLink(t *testing.T) {
	g := newGuard(t)
	if err := g.AddMagicLink("/srv/proc", "/proc/self", 24); err != nil {
		t.Fatalf("add magic link: %v", err)
	}
	if _, err := g.Resolve("proc", impl.FlagNoMagiclinks); !errors.Is(err, impl.ErrMagicLink) {
		t.Fatalf("want ErrMagicLink, got %v", err)
	}
	if got := g.Stats().MagicDenied; got != 1 {
		t.Fatalf("magic denied = %d, want 1", got)
	}
}

func TestNoSymlinksRejectsAbsoluteSymlink(t *testing.T) {
	g := newGuard(t)
	if err := g.AddSymlink("/srv/link", "/tmp/escape", 23); err != nil {
		t.Fatalf("add symlink: %v", err)
	}
	if _, err := g.Resolve("link", impl.FlagNoSymlinks); !errors.Is(err, impl.ErrSymlinkDenied) {
		t.Fatalf("want ErrSymlinkDenied, got %v", err)
	}
	if got := g.Stats().SymlinkDenied; got != 1 {
		t.Fatalf("symlink denied = %d, want 1", got)
	}
}

func TestAddDuplicateNode(t *testing.T) {
	g := newGuard(t)
	if err := g.AddFile("/srv/etc/app.conf", 99); !errors.Is(err, impl.ErrDuplicateNode) {
		t.Fatalf("duplicate file: want ErrDuplicateNode, got %v", err)
	}
	if err := g.AddDir("/srv/etc", 99); !errors.Is(err, impl.ErrDuplicateNode) {
		t.Fatalf("duplicate dir: want ErrDuplicateNode, got %v", err)
	}
}

func TestAddUnderMissingParent(t *testing.T) {
	g := newGuard(t)
	if err := g.AddFile("/srv/missing/x.conf", 30); !errors.Is(err, impl.ErrNotFound) {
		t.Fatalf("missing parent: want ErrNotFound, got %v", err)
	}
	if err := g.AddDir("/srv/etc/app.conf/sub", 31); !errors.Is(err, impl.ErrNotDir) {
		t.Fatalf("file parent: want ErrNotDir, got %v", err)
	}
}

func TestSnapshotRestore(t *testing.T) {
	g := newGuard(t)
	if _, err := g.Resolve("etc/app.conf", 0); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	state, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Version != 1 {
		t.Fatalf("version = %d, want 1", state.Version)
	}
	q := impl.NewResolveBeneathGuard("/srv", impl.GuardConfig{MaxLinks: 8})
	if err := q.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	result, err := q.Resolve("etc/app.conf", 0)
	if err != nil {
		t.Fatalf("resolve after restore: %v", err)
	}
	if result.Inode != 10 {
		t.Fatalf("inode = %d, want 10", result.Inode)
	}
	if got := q.InodeCount(); got != 5 {
		t.Fatalf("inode count = %d, want 5", got)
	}
	if got := q.Stats().Resolves; got != 2 {
		t.Fatalf("restored resolves = %d, want 2", got)
	}
}
