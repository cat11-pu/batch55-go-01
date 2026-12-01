package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-vuln-16"
)

func mustAdd(t *testing.T, tp *impl.LinkTopology, e impl.Entry) {
	t.Helper()
	if err := tp.Add(e); err != nil {
		t.Fatalf("add %s: %v", e.Name, err)
	}
}

func TestInvalidRootRejected(t *testing.T) {
	tp := impl.NewTopology("relative/root")
	if _, err := tp.Plan(); !errors.Is(err, impl.ErrInvalidRoot) {
		t.Fatalf("want ErrInvalidRoot, got %v", err)
	}
}

func TestAddRejectsAbsoluteName(t *testing.T) {
	tp := impl.NewTopology("/srv/out")
	if err := tp.Add(impl.Entry{Name: "/etc/passwd", Kind: impl.File}); !errors.Is(err, impl.ErrInvalidName) {
		t.Fatalf("want ErrInvalidName, got %v", err)
	}
}

func TestAddRejectsParentSegment(t *testing.T) {
	tp := impl.NewTopology("/srv/out")
	if err := tp.Add(impl.Entry{Name: "../x", Kind: impl.File}); !errors.Is(err, impl.ErrInvalidName) {
		t.Fatalf("want ErrInvalidName for ../x, got %v", err)
	}
	if err := tp.Add(impl.Entry{Name: "a/../../b", Kind: impl.File}); !errors.Is(err, impl.ErrInvalidName) {
		t.Fatalf("want ErrInvalidName for a/../../b, got %v", err)
	}
}

func TestAddRejectsInvalidKind(t *testing.T) {
	tp := impl.NewTopology("/srv/out")
	if err := tp.Add(impl.Entry{Name: "x", Kind: impl.EntryKind(9)}); !errors.Is(err, impl.ErrInvalidEntry) {
		t.Fatalf("want ErrInvalidEntry for kind, got %v", err)
	}
	if err := tp.Add(impl.Entry{Name: "x", Kind: impl.Symlink}); !errors.Is(err, impl.ErrInvalidEntry) {
		t.Fatalf("want ErrInvalidEntry for empty target, got %v", err)
	}
}

func TestPlanSimpleFileAndDir(t *testing.T) {
	tp := impl.NewTopology("/srv/out")
	mustAdd(t, tp, impl.Entry{Name: "logs", Kind: impl.Dir})
	mustAdd(t, tp, impl.Entry{Name: "app.bin", Kind: impl.File})
	plan, err := tp.Plan()
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	want := []impl.PlannedEntry{
		{Name: "app.bin", Kind: impl.File, Path: "/srv/out/app.bin"},
		{Name: "logs", Kind: impl.Dir, Path: "/srv/out/logs"},
	}
	if !reflect.DeepEqual(plan, want) {
		t.Fatalf("want %v, got %v", want, plan)
	}
}

func TestResolveFile(t *testing.T) {
	tp := impl.NewTopology("/srv/out")
	mustAdd(t, tp, impl.Entry{Name: "x", Kind: impl.File})
	got, err := tp.Resolve("x")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got != "/srv/out/x" {
		t.Fatalf("want /srv/out/x, got %q", got)
	}
}

func TestResolveUnknownEntry(t *testing.T) {
	tp := impl.NewTopology("/srv/out")
	mustAdd(t, tp, impl.Entry{Name: "x", Kind: impl.File})
	if _, err := tp.Resolve("missing"); !errors.Is(err, impl.ErrUnknownEntry) {
		t.Fatalf("want ErrUnknownEntry, got %v", err)
	}
}

func TestSymlinkAtRootResolvesSibling(t *testing.T) {
	tp := impl.NewTopology("/srv/out")
	mustAdd(t, tp, impl.Entry{Name: "x", Kind: impl.File})
	mustAdd(t, tp, impl.Entry{Name: "link", Kind: impl.Symlink, Target: "x"})
	got, err := tp.Resolve("link")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got != "/srv/out/x" {
		t.Fatalf("want /srv/out/x, got %q", got)
	}
	plan, err := tp.Plan()
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	for _, item := range plan {
		if item.Name == "link" {
			if item.Target != "/srv/out/x" {
				t.Fatalf("want link target /srv/out/x, got %q", item.Target)
			}
			return
		}
	}
	t.Fatalf("link missing from plan %v", plan)
}

func TestSymlinkEscapeRejected(t *testing.T) {
	tp := impl.NewTopology("/srv/out")
	mustAdd(t, tp, impl.Entry{Name: "link", Kind: impl.Symlink, Target: "../etc"})
	if _, err := tp.Resolve("link"); !errors.Is(err, impl.ErrEscape) {
		t.Fatalf("resolve: want ErrEscape, got %v", err)
	}
	plan, err := tp.Plan()
	if !errors.Is(err, impl.ErrEscape) {
		t.Fatalf("plan: want ErrEscape, got %v", err)
	}
	if len(plan) != 0 {
		t.Fatalf("want empty plan, got %v", plan)
	}
	var le *impl.LinkError
	if !errors.As(err, &le) {
		t.Fatalf("want LinkError, got %T", err)
	}
	if len(le.Chain) < 2 || le.Chain[0] != "link" {
		t.Fatalf("unexpected chain %v", le.Chain)
	}
}

func TestSymlinkChainResolved(t *testing.T) {
	tp := impl.NewTopology("/srv/out")
	mustAdd(t, tp, impl.Entry{Name: "x", Kind: impl.File})
	mustAdd(t, tp, impl.Entry{Name: "l2", Kind: impl.Symlink, Target: "x"})
	mustAdd(t, tp, impl.Entry{Name: "l1", Kind: impl.Symlink, Target: "l2"})
	got, err := tp.Resolve("l1")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got != "/srv/out/x" {
		t.Fatalf("want /srv/out/x, got %q", got)
	}
}

func TestHardlinkPlan(t *testing.T) {
	tp := impl.NewTopology("/srv/out")
	mustAdd(t, tp, impl.Entry{Name: "x", Kind: impl.File})
	mustAdd(t, tp, impl.Entry{Name: "h", Kind: impl.Hardlink, Target: "x"})
	got, err := tp.Resolve("h")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got != "/srv/out/x" {
		t.Fatalf("want /srv/out/x, got %q", got)
	}
	plan, err := tp.Plan()
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	for _, item := range plan {
		if item.Name == "h" {
			if item.Target != "/srv/out/x" {
				t.Fatalf("want target /srv/out/x, got %q", item.Target)
			}
			return
		}
	}
	t.Fatalf("h missing from plan %v", plan)
}

func TestStatsCounts(t *testing.T) {
	tp := impl.NewTopology("/srv/out")
	mustAdd(t, tp, impl.Entry{Name: "d", Kind: impl.Dir})
	mustAdd(t, tp, impl.Entry{Name: "f", Kind: impl.File})
	mustAdd(t, tp, impl.Entry{Name: "s", Kind: impl.Symlink, Target: "f"})
	mustAdd(t, tp, impl.Entry{Name: "h", Kind: impl.Hardlink, Target: "f"})
	st := tp.Stats()
	want := impl.TopologyStats{Entries: 4, Dirs: 1, Files: 1, Symlinks: 1, Hardlinks: 1}
	if st != want {
		t.Fatalf("want %+v, got %+v", want, st)
	}
}

func TestEntriesDeclarationOrder(t *testing.T) {
	tp := impl.NewTopology("/srv/out")
	mustAdd(t, tp, impl.Entry{Name: "z", Kind: impl.File})
	mustAdd(t, tp, impl.Entry{Name: "a", Kind: impl.File})
	mustAdd(t, tp, impl.Entry{Name: "m", Kind: impl.File})
	if got := tp.Entries(); !reflect.DeepEqual(got, []string{"z", "a", "m"}) {
		t.Fatalf("want [z a m], got %v", got)
	}
	if got := tp.Count(); got != 3 {
		t.Fatalf("want count 3, got %d", got)
	}
	if got := tp.Root(); got != "/srv/out" {
		t.Fatalf("want root /srv/out, got %q", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	tp := impl.NewTopology("/srv/out")
	mustAdd(t, tp, impl.Entry{Name: "x", Kind: impl.File})
	mustAdd(t, tp, impl.Entry{Name: "link", Kind: impl.Symlink, Target: "x"})
	st, err := tp.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if st.Version != 1 {
		t.Fatalf("want version 1, got %d", st.Version)
	}
	restored := impl.NewTopology("/srv/out")
	if err := restored.Restore(st); err != nil {
		t.Fatalf("restore: %v", err)
	}
	want, err := tp.Plan()
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	got, err := restored.Plan()
	if err != nil {
		t.Fatalf("restored plan: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("want %v, got %v", want, got)
	}
}

func TestRestoreRejectsVersionMismatch(t *testing.T) {
	tp := impl.NewTopology("/srv/out")
	if err := tp.Restore(impl.TopologyState{Version: 2}); !errors.Is(err, impl.ErrStateMismatch) {
		t.Fatalf("want ErrStateMismatch, got %v", err)
	}
}
