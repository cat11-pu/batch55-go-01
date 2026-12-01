package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-sys-28"
)

type mapSpec struct {
	start  uintptr
	end    uintptr
	prot   int
	origin string
}

func mustVma(t *testing.T, specs ...mapSpec) *impl.VmaSealRegistry {
	t.Helper()
	v := impl.NewVmaSealRegistry()
	for _, s := range specs {
		if err := v.Map(s.start, s.end, s.prot, s.origin); err != nil {
			t.Fatalf("map %+v: %v", s, err)
		}
	}
	return v
}

func TestMapValidatesRange(t *testing.T) {
	v := impl.NewVmaSealRegistry()
	if err := v.Map(100, 100, impl.ProtRead, "anon"); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("empty range: want ErrInvalidRange, got %v", err)
	}
	if err := v.Map(0, 100, impl.ProtRead|impl.ProtWrite, "anon"); err != nil {
		t.Fatalf("map: %v", err)
	}
	if err := v.Map(50, 150, impl.ProtRead, "anon"); !errors.Is(err, impl.ErrOverlap) {
		t.Fatalf("overlap: want ErrOverlap, got %v", err)
	}
	if got := v.Count(); got != 1 {
		t.Fatalf("count = %d, want 1", got)
	}
}

func TestMapStoresRegion(t *testing.T) {
	v := impl.NewVmaSealRegistry()
	if err := v.Map(0, 100, impl.ProtRead|impl.ProtWrite, "file"); err != nil {
		t.Fatalf("map first: %v", err)
	}
	if err := v.Map(200, 300, impl.ProtRead, ""); err != nil {
		t.Fatalf("map second: %v", err)
	}
	regions := v.Regions()
	if len(regions) != 2 {
		t.Fatalf("regions = %d, want 2", len(regions))
	}
	if regions[0].Start != 0 || regions[0].End != 100 || regions[0].Origin != "file" {
		t.Fatalf("first region = %+v", regions[0])
	}
	if regions[0].Prot != impl.ProtRead|impl.ProtWrite || regions[0].Sealed {
		t.Fatalf("first region = %+v", regions[0])
	}
	if regions[1].Origin != "anon" {
		t.Fatalf("default origin = %q, want anon", regions[1].Origin)
	}
	if got := v.Stats().Maps; got != 2 {
		t.Fatalf("maps = %d, want 2", got)
	}
}

func TestSealMarksWholeRegion(t *testing.T) {
	v := mustVma(t, mapSpec{start: 0, end: 100, prot: impl.ProtRead | impl.ProtWrite, origin: "anon"})
	changed, err := v.Seal(0, 100)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if changed != 1 {
		t.Fatalf("changed = %d, want 1", changed)
	}
	info, ok := v.Query(0, 100)
	if !ok || !info.Sealed {
		t.Fatalf("query = %+v, ok=%v", info, ok)
	}
	if got := v.Stats().Seals; got != 1 {
		t.Fatalf("seals = %d, want 1", got)
	}
}

func TestSealAcrossAdjacentRegions(t *testing.T) {
	v := mustVma(t,
		mapSpec{start: 0, end: 100, prot: impl.ProtRead, origin: "anon"},
		mapSpec{start: 100, end: 200, prot: impl.ProtRead, origin: "anon"},
	)
	changed, err := v.Seal(0, 200)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if changed != 2 {
		t.Fatalf("changed = %d, want 2", changed)
	}
	for _, bounds := range [][2]uintptr{{0, 100}, {100, 200}} {
		info, ok := v.Query(bounds[0], bounds[1])
		if !ok || !info.Sealed {
			t.Fatalf("query %v = %+v, ok=%v", bounds, info, ok)
		}
	}
	if got := v.Count(); got != 2 {
		t.Fatalf("count = %d, want 2", got)
	}
}

func TestSealNoOverlapRejected(t *testing.T) {
	v := mustVma(t, mapSpec{start: 0, end: 100, prot: impl.ProtRead, origin: "anon"})
	if _, err := v.Seal(200, 300); !errors.Is(err, impl.ErrNoOverlap) {
		t.Fatalf("seal gap: want ErrNoOverlap, got %v", err)
	}
	if _, err := v.Seal(100, 200); !errors.Is(err, impl.ErrNoOverlap) {
		t.Fatalf("seal adjacent: want ErrNoOverlap, got %v", err)
	}
	if got := v.Count(); got != 1 {
		t.Fatalf("count = %d, want 1", got)
	}
}

func TestUnmapSealedRejected(t *testing.T) {
	v := mustVma(t, mapSpec{start: 0, end: 100, prot: impl.ProtRead, origin: "anon"})
	if _, err := v.Seal(0, 100); err != nil {
		t.Fatalf("seal: %v", err)
	}
	if err := v.Unmap(20, 30); !errors.Is(err, impl.ErrSealed) {
		t.Fatalf("unmap sealed: want ErrSealed, got %v", err)
	}
	if got := v.Count(); got != 1 {
		t.Fatalf("count = %d, want 1", got)
	}
	if info, ok := v.Query(20, 30); !ok || !info.Sealed {
		t.Fatalf("query = %+v, ok=%v", info, ok)
	}
}

func TestUnmapSplitsRegion(t *testing.T) {
	v := mustVma(t, mapSpec{start: 0, end: 100, prot: impl.ProtRead, origin: "anon"})
	if err := v.Unmap(40, 60); err != nil {
		t.Fatalf("unmap: %v", err)
	}
	if got := v.Count(); got != 2 {
		t.Fatalf("count = %d, want 2", got)
	}
	if _, ok := v.Query(0, 40); !ok {
		t.Fatal("range 0-40 should stay mapped")
	}
	if _, ok := v.Query(40, 60); ok {
		t.Fatal("range 40-60 should be unmapped")
	}
	if _, ok := v.Query(60, 100); !ok {
		t.Fatal("range 60-100 should stay mapped")
	}
}

func TestMprotectSealedRejected(t *testing.T) {
	v := mustVma(t, mapSpec{start: 0, end: 100, prot: impl.ProtRead | impl.ProtWrite, origin: "anon"})
	if _, err := v.Seal(0, 100); err != nil {
		t.Fatalf("seal: %v", err)
	}
	if err := v.Mprotect(0, 100, impl.ProtRead); !errors.Is(err, impl.ErrSealed) {
		t.Fatalf("mprotect sealed: want ErrSealed, got %v", err)
	}
	info, _ := v.Query(0, 100)
	if info.Prot != impl.ProtRead|impl.ProtWrite {
		t.Fatalf("prot = %d, want unchanged", info.Prot)
	}
}

func TestMprotectUpdatesUnsealed(t *testing.T) {
	v := mustVma(t, mapSpec{start: 0, end: 100, prot: impl.ProtRead | impl.ProtWrite, origin: "anon"})
	if err := v.Mprotect(20, 80, impl.ProtRead); err != nil {
		t.Fatalf("mprotect: %v", err)
	}
	if got := v.Count(); got != 3 {
		t.Fatalf("count = %d, want 3", got)
	}
	if info, _ := v.Query(20, 80); info.Prot != impl.ProtRead {
		t.Fatalf("middle prot = %d, want read", info.Prot)
	}
	if info, _ := v.Query(0, 20); info.Prot != impl.ProtRead|impl.ProtWrite {
		t.Fatalf("left prot = %d", info.Prot)
	}
	if info, _ := v.Query(80, 100); info.Prot != impl.ProtRead|impl.ProtWrite {
		t.Fatalf("right prot = %d", info.Prot)
	}
	if got := v.Stats().Mprotects; got != 1 {
		t.Fatalf("mprotects = %d, want 1", got)
	}
}

func TestRemapReplacesRange(t *testing.T) {
	v := mustVma(t, mapSpec{start: 0, end: 100, prot: impl.ProtRead | impl.ProtWrite, origin: "file"})
	if err := v.Remap(20, 80, impl.ProtExec, "stack"); err != nil {
		t.Fatalf("remap: %v", err)
	}
	if got := v.Count(); got != 3 {
		t.Fatalf("count = %d, want 3", got)
	}
	info, ok := v.Query(20, 80)
	if !ok || info.Prot != impl.ProtExec {
		t.Fatalf("remapped = %+v, ok=%v", info, ok)
	}
	var middle impl.Region
	for _, r := range v.Regions() {
		if r.Start == 20 && r.End == 80 {
			middle = r
		}
	}
	if middle.Origin != "stack" || middle.Sealed {
		t.Fatalf("middle region = %+v", middle)
	}
	if info, _ := v.Query(0, 20); info.Prot != impl.ProtRead|impl.ProtWrite {
		t.Fatalf("left prot = %d", info.Prot)
	}
}

func TestSplitSplitsRegion(t *testing.T) {
	v := mustVma(t, mapSpec{start: 0, end: 100, prot: impl.ProtRead | impl.ProtWrite, origin: "anon"})
	if err := v.Split(50); err != nil {
		t.Fatalf("split: %v", err)
	}
	regions := v.Regions()
	if len(regions) != 2 {
		t.Fatalf("regions = %d, want 2", len(regions))
	}
	if regions[0].Start != 0 || regions[0].End != 50 || regions[1].Start != 50 || regions[1].End != 100 {
		t.Fatalf("regions = %+v", regions)
	}
	if regions[0].Prot != impl.ProtRead|impl.ProtWrite || regions[1].Prot != impl.ProtRead|impl.ProtWrite {
		t.Fatalf("regions = %+v", regions)
	}
	if err := v.Split(0); !errors.Is(err, impl.ErrNoOverlap) {
		t.Fatalf("split at edge: want ErrNoOverlap, got %v", err)
	}
	if err := v.Split(150); !errors.Is(err, impl.ErrNoOverlap) {
		t.Fatalf("split outside: want ErrNoOverlap, got %v", err)
	}
	if got := v.Count(); got != 2 {
		t.Fatalf("count = %d, want 2", got)
	}
}

func TestMergeUnsealedRegions(t *testing.T) {
	v := mustVma(t,
		mapSpec{start: 0, end: 50, prot: impl.ProtRead | impl.ProtWrite, origin: "anon"},
		mapSpec{start: 50, end: 100, prot: impl.ProtRead | impl.ProtWrite, origin: "anon"},
	)
	if err := v.Merge(0, 100); err != nil {
		t.Fatalf("merge: %v", err)
	}
	if got := v.Count(); got != 1 {
		t.Fatalf("count = %d, want 1", got)
	}
	info, ok := v.Query(0, 100)
	if !ok || info.Prot != impl.ProtRead|impl.ProtWrite || info.Sealed {
		t.Fatalf("merged = %+v, ok=%v", info, ok)
	}
	if got := v.Stats().Merges; got != 1 {
		t.Fatalf("merges = %d, want 1", got)
	}
}

func TestMergeRejectsDifferentProt(t *testing.T) {
	v := mustVma(t,
		mapSpec{start: 0, end: 50, prot: impl.ProtRead | impl.ProtWrite, origin: "anon"},
		mapSpec{start: 50, end: 100, prot: impl.ProtRead, origin: "anon"},
	)
	if err := v.Merge(0, 100); !errors.Is(err, impl.ErrIncompatible) {
		t.Fatalf("merge: want ErrIncompatible, got %v", err)
	}
	if got := v.Count(); got != 2 {
		t.Fatalf("count = %d, want 2", got)
	}
}

func TestForkCopiesRegions(t *testing.T) {
	parent := mustVma(t,
		mapSpec{start: 0, end: 50, prot: impl.ProtRead | impl.ProtWrite, origin: "anon"},
		mapSpec{start: 50, end: 100, prot: impl.ProtRead, origin: "anon"},
	)
	child := parent.Fork()
	if child == nil {
		t.Fatal("fork returned nil")
	}
	if got := child.Count(); got != 2 {
		t.Fatalf("child count = %d, want 2", got)
	}
	childRegions := child.Regions()
	if len(childRegions) != 2 || childRegions[0].Prot != impl.ProtRead|impl.ProtWrite {
		t.Fatalf("child regions = %+v", childRegions)
	}
	if err := child.Unmap(0, 25); err != nil {
		t.Fatalf("child unmap: %v", err)
	}
	if _, ok := child.Query(0, 25); ok {
		t.Fatal("child range should be unmapped")
	}
	if _, ok := parent.Query(0, 25); !ok {
		t.Fatal("parent range should stay mapped")
	}
	if got := parent.Count(); got != 2 {
		t.Fatalf("parent count = %d, want 2", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	v := mustVma(t,
		mapSpec{start: 0, end: 40, prot: impl.ProtRead | impl.ProtWrite, origin: "anon"},
		mapSpec{start: 40, end: 100, prot: impl.ProtRead | impl.ProtWrite, origin: "anon"},
	)
	if _, err := v.Seal(0, 40); err != nil {
		t.Fatalf("seal: %v", err)
	}
	snap := v.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewVmaSealRegistry()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Count(); got != 2 {
		t.Fatalf("restored count = %d, want 2", got)
	}
	if info, ok := restored.Query(0, 40); !ok || !info.Sealed {
		t.Fatalf("restored sealed = %+v, ok=%v", info, ok)
	}
	if info, ok := restored.Query(40, 100); !ok || info.Sealed {
		t.Fatalf("restored open = %+v, ok=%v", info, ok)
	}
	if err := restored.Restore(impl.SealSnapshot{Version: 2}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 2: want ErrInvalidInput, got %v", err)
	}
	if got := restored.Count(); got != 2 {
		t.Fatalf("count after failed restore = %d, want 2", got)
	}
}
