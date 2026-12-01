package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"
)

func regressionMustRegistry(t *testing.T, specs ...Region) *VmaSealRegistry {
	t.Helper()
	registry := NewVmaSealRegistry()
	for _, spec := range specs {
		if err := registry.Map(spec.Start, spec.End, spec.Prot, spec.Origin); err != nil {
			t.Fatal(err)
		}
	}
	return registry
}

func regressionRequireRegions(t *testing.T, registry *VmaSealRegistry, want []Region) {
	t.Helper()
	if got := registry.Regions(); !reflect.DeepEqual(got, want) {
		t.Fatalf("regions:\n got %+v\nwant %+v", got, want)
	}
}

func TestRegressionPartialSealKeepsOutsideOpen(t *testing.T) {
	registry := regressionMustRegistry(t, Region{Start: 0, End: 100, Prot: ProtRead, Origin: "heap"})
	changed, err := registry.Seal(20, 80)
	if err != nil || changed != 1 {
		t.Fatalf("seal: changed=%d err=%v", changed, err)
	}
	regressionRequireRegions(t, registry, []Region{
		{Start: 0, End: 20, Prot: ProtRead, Origin: "heap"},
		{Start: 20, End: 80, Prot: ProtRead, Sealed: true, Origin: "heap"},
		{Start: 80, End: 100, Prot: ProtRead, Origin: "heap"},
	})
	if info, ok := registry.Query(0, 100); !ok || info.Sealed {
		t.Fatalf("whole range must remain partially open: %+v %v", info, ok)
	}
	changed, err = registry.Seal(30, 70)
	if err != nil || changed != 0 {
		t.Fatalf("repeat seal: changed=%d err=%v", changed, err)
	}
	if got := registry.Count(); got != 3 {
		t.Fatalf("repeat seal changed boundaries: count=%d", got)
	}
}

func TestRegressionSealedBoundaryRejectsWithoutMutation(t *testing.T) {
	registry := regressionMustRegistry(t,
		Region{Start: 0, End: 50, Prot: ProtRead, Origin: "heap"},
		Region{Start: 50, End: 100, Prot: ProtRead, Origin: "heap"},
	)
	if _, err := registry.Seal(0, 50); err != nil {
		t.Fatal(err)
	}
	before := registry.Regions()

	if err := registry.Unmap(25, 75); !errors.Is(err, ErrSealed) {
		t.Fatalf("unmap: %v", err)
	}
	if got := registry.Regions(); !reflect.DeepEqual(got, before) {
		t.Fatalf("unmap mutated on reject: %+v", got)
	}
	if err := registry.Mprotect(25, 75, ProtExec); !errors.Is(err, ErrSealed) {
		t.Fatalf("mprotect: %v", err)
	}
	if got := registry.Regions(); !reflect.DeepEqual(got, before) {
		t.Fatalf("mprotect mutated on reject: %+v", got)
	}
	if err := registry.Remap(25, 75, ProtExec, "stack"); !errors.Is(err, ErrSealed) {
		t.Fatalf("remap: %v", err)
	}
	if got := registry.Regions(); !reflect.DeepEqual(got, before) {
		t.Fatalf("remap mutated on reject: %+v", got)
	}
	if err := registry.Merge(0, 100); !errors.Is(err, ErrSealMerge) {
		t.Fatalf("merge: %v", err)
	}
	if got := registry.Regions(); !reflect.DeepEqual(got, before) {
		t.Fatalf("merge mutated on reject: %+v", got)
	}
}

func TestRegressionMergeSealedAndSplitInheritance(t *testing.T) {
	registry := regressionMustRegistry(t,
		Region{Start: 0, End: 50, Prot: ProtRead | ProtWrite, Origin: "heap"},
		Region{Start: 50, End: 100, Prot: ProtRead | ProtWrite, Origin: "heap"},
	)
	if _, err := registry.Seal(0, 100); err != nil {
		t.Fatal(err)
	}
	if err := registry.Merge(0, 100); err != nil {
		t.Fatal(err)
	}
	regressionRequireRegions(t, registry, []Region{
		{Start: 0, End: 100, Prot: ProtRead | ProtWrite, Sealed: true, Origin: "heap"},
	})
	if err := registry.Split(40); err != nil {
		t.Fatal(err)
	}
	regressionRequireRegions(t, registry, []Region{
		{Start: 0, End: 40, Prot: ProtRead | ProtWrite, Sealed: true, Origin: "heap"},
		{Start: 40, End: 100, Prot: ProtRead | ProtWrite, Sealed: true, Origin: "heap"},
	})
}

func TestRegressionMergeIncompatibleAndGap(t *testing.T) {
	registry := regressionMustRegistry(t,
		Region{Start: 0, End: 50, Prot: ProtRead, Origin: "heap"},
		Region{Start: 50, End: 100, Prot: ProtRead, Origin: "file"},
	)
	before := registry.Regions()
	if err := registry.Merge(0, 100); !errors.Is(err, ErrIncompatible) {
		t.Fatalf("origin mismatch: %v", err)
	}
	if got := registry.Regions(); !reflect.DeepEqual(got, before) {
		t.Fatalf("merge mutated on incompatible: %+v", got)
	}
	if err := registry.Merge(0, 150); !errors.Is(err, ErrNoOverlap) {
		t.Fatalf("gap: %v", err)
	}
	if got := registry.Regions(); !reflect.DeepEqual(got, before) {
		t.Fatalf("merge mutated on gap: %+v", got)
	}
}

func TestRegressionForkInheritsSealButIsIsolated(t *testing.T) {
	parent := regressionMustRegistry(t, Region{Start: 0, End: 100, Prot: ProtRead | ProtWrite, Origin: "heap"})
	if _, err := parent.Seal(20, 80); err != nil {
		t.Fatal(err)
	}
	child := parent.Fork()
	if got := child.Stats().Regions; got != 3 {
		t.Fatalf("child stats regions=%d", got)
	}
	if err := child.Unmap(30, 40); !errors.Is(err, ErrSealed) {
		t.Fatalf("child unmap: %v", err)
	}
	if err := child.Mprotect(30, 40, ProtExec); !errors.Is(err, ErrSealed) {
		t.Fatalf("child mprotect: %v", err)
	}
	if err := child.Unmap(0, 10); err != nil {
		t.Fatal(err)
	}
	if _, ok := parent.Query(0, 10); !ok {
		t.Fatal("parent changed by child")
	}
	if stats := parent.Stats(); stats.Regions != 3 || stats.Unmaps != 0 {
		t.Fatalf("parent stats changed: %+v", stats)
	}
}

func TestRegressionSnapshotDeepCopyAndRestoreAtomicity(t *testing.T) {
	registry := regressionMustRegistry(t, Region{Start: 0, End: 100, Prot: ProtRead, Origin: "heap"})
	if _, err := registry.Seal(20, 80); err != nil {
		t.Fatal(err)
	}
	snapshot := registry.Snapshot()
	snapshot.Regions[0].Sealed = true
	if info, _ := registry.Query(0, 20); info.Sealed {
		t.Fatal("snapshot aliases live regions")
	}

	before := registry.Regions()
	if err := registry.Restore(SealSnapshot{Version: 1, Regions: []Region{
		{Start: 0, End: 50, Prot: ProtRead, Origin: "heap"},
		{Start: 40, End: 60, Prot: ProtRead, Origin: "heap"},
	}}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("overlap restore: %v", err)
	}
	if got := registry.Regions(); !reflect.DeepEqual(got, before) {
		t.Fatalf("restore mutated on reject: %+v", got)
	}
}

func TestRegressionConcurrentOperationsRemainConsistent(t *testing.T) {
	registry := NewVmaSealRegistry()
	var wait sync.WaitGroup
	for i := uintptr(0); i < 100; i++ {
		wait.Add(1)
		go func(base uintptr) {
			defer wait.Done()
			if err := registry.Map(base*20, base*20+10, ProtRead, "heap"); err != nil {
				t.Error(err)
			}
			if _, err := registry.Seal(base*20+2, base*20+8); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wait.Wait()
	if got := registry.Count(); got != 300 {
		t.Fatalf("count=%d", got)
	}
	regions := registry.Regions()
	for i := 1; i < len(regions); i++ {
		if regions[i-1].End > regions[i].Start {
			t.Fatalf("overlap after concurrency: %+v", regions)
		}
	}
}
