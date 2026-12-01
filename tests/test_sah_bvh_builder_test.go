package task

import (
	"errors"
	"math"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch55-go-gfx-05"
)

func boxAt(x, y, z, size float64) impl.Aabb {
	return impl.Aabb{MinX: x, MinY: y, MinZ: z, MaxX: x + size, MaxY: y + size, MaxZ: z + size}
}

func buildTree(t *testing.T, boxes []impl.Aabb) *impl.BvhTree {
	t.Helper()
	b := impl.NewBvhTree(impl.BvhConfig{LeafCapacity: 1, MaxDepth: 8})
	if err := b.Build(boxes); err != nil {
		t.Fatalf("build: %v", err)
	}
	return b
}

func TestNewBvhTreeDefaults(t *testing.T) {
	b := impl.NewBvhTree(impl.BvhConfig{})
	if got := b.LeafCapacity(); got != 4 {
		t.Fatalf("leaf capacity = %d, want 4", got)
	}
	if got := b.MaxDepth(); got != 16 {
		t.Fatalf("max depth = %d, want 16", got)
	}
}

func TestBuildRejectsInvalidBox(t *testing.T) {
	b := impl.NewBvhTree(impl.BvhConfig{})
	if err := b.Build([]impl.Aabb{{MinX: 2, MaxX: 1}}); !errors.Is(err, impl.ErrInvalidBox) {
		t.Fatalf("inverted: want ErrInvalidBox, got %v", err)
	}
	bad := boxAt(0, 0, 0, 1)
	bad.MaxY = math.NaN()
	if err := b.Build([]impl.Aabb{bad}); !errors.Is(err, impl.ErrInvalidBox) {
		t.Fatalf("nan: want ErrInvalidBox, got %v", err)
	}
	if got := b.NodeCount(); got != 0 {
		t.Fatalf("node count = %d, want 0 after rejected build", got)
	}
}

func TestBuildLeafRoot(t *testing.T) {
	box := boxAt(1, 2, 3, 2)
	b := buildTree(t, []impl.Aabb{box})
	if got := b.NodeCount(); got != 1 {
		t.Fatalf("node count = %d, want 1", got)
	}
	if got := b.Depth(); got != 1 {
		t.Fatalf("depth = %d, want 1", got)
	}
	root, ok := b.RootBox()
	if !ok || root != box {
		t.Fatalf("root = %+v ok=%v, want %+v", root, ok, box)
	}
	if got := b.SplitAxis(0); got != -1 {
		t.Fatalf("leaf axis = %d, want -1", got)
	}
}

func TestBuildSplitsAndDepth(t *testing.T) {
	boxes := make([]impl.Aabb, 0, 8)
	for i := 0; i < 8; i++ {
		boxes = append(boxes, boxAt(float64(i*10), 0, 0, 1))
	}
	b := buildTree(t, boxes)
	if got := b.NodeCount(); got <= 1 {
		t.Fatalf("node count = %d, want more than 1", got)
	}
	if got := b.Depth(); got < 2 {
		t.Fatalf("depth = %d, want >= 2", got)
	}
	axis := b.SplitAxis(0)
	if axis < 0 || axis > 2 {
		t.Fatalf("root axis = %d, want 0..2", axis)
	}
}

func TestQueryReturnsSortedIndices(t *testing.T) {
	boxes := []impl.Aabb{boxAt(0, 0, 0, 1), boxAt(10, 0, 0, 1), boxAt(20, 0, 0, 1)}
	b := buildTree(t, boxes)
	q := impl.Aabb{MinX: -1, MinY: -1, MinZ: -1, MaxX: 11, MaxY: 2, MaxZ: 2}
	got, err := b.Query(q)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if !reflect.DeepEqual(got, []int{0, 1}) {
		t.Fatalf("hits = %v, want [0 1]", got)
	}
}

func TestQueryBoundaryTouchIncluded(t *testing.T) {
	boxes := []impl.Aabb{boxAt(0, 0, 0, 1), boxAt(10, 0, 0, 1)}
	b := buildTree(t, boxes)
	q := impl.Aabb{MinX: 1, MinY: -1, MinZ: -1, MaxX: 1.5, MaxY: 2, MaxZ: 2}
	got, err := b.Query(q)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if !reflect.DeepEqual(got, []int{0}) {
		t.Fatalf("hits = %v, want [0]", got)
	}
}

func TestQueryEmptyResultNonNil(t *testing.T) {
	b := buildTree(t, []impl.Aabb{boxAt(0, 0, 0, 1)})
	got, err := b.Query(impl.Aabb{MinX: 100, MinY: 100, MinZ: 100, MaxX: 101, MaxY: 101, MaxZ: 101})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if got == nil {
		t.Fatal("empty query result is nil")
	}
	if len(got) != 0 {
		t.Fatalf("hits = %v, want empty", got)
	}
}

func TestQueryBeforeBuild(t *testing.T) {
	b := impl.NewBvhTree(impl.BvhConfig{})
	if _, err := b.Query(impl.Aabb{MinX: 0, MaxX: 1}); !errors.Is(err, impl.ErrNotBuilt) {
		t.Fatalf("query: want ErrNotBuilt, got %v", err)
	}
	if _, err := b.Traverse(impl.Aabb{MinX: 0, MaxX: 1}); !errors.Is(err, impl.ErrNotBuilt) {
		t.Fatalf("traverse: want ErrNotBuilt, got %v", err)
	}
}

func TestTraverseStats(t *testing.T) {
	boxes := []impl.Aabb{boxAt(0, 0, 0, 1), boxAt(4, 0, 0, 1), boxAt(8, 0, 0, 1)}
	b := buildTree(t, boxes)
	q := impl.Aabb{MinX: -1, MinY: -1, MinZ: -1, MaxX: 20, MaxY: 2, MaxZ: 2}
	st, err := b.Traverse(q)
	if err != nil {
		t.Fatalf("traverse: %v", err)
	}
	if st.Hits != 3 {
		t.Fatalf("hits = %d, want 3", st.Hits)
	}
	if st.TestedPrimitives != 3 {
		t.Fatalf("tested = %d, want 3", st.TestedPrimitives)
	}
	if st.VisitedNodes < 1 {
		t.Fatalf("visited = %d, want >= 1", st.VisitedNodes)
	}
}

func TestRootBoxUnion(t *testing.T) {
	boxes := []impl.Aabb{boxAt(0, 0, 0, 1), boxAt(5, 0, 0, 1)}
	b := buildTree(t, boxes)
	root, ok := b.RootBox()
	if !ok {
		t.Fatal("root box missing")
	}
	want := impl.Aabb{MinX: 0, MinY: 0, MinZ: 0, MaxX: 6, MaxY: 1, MaxZ: 1}
	if root != want {
		t.Fatalf("root = %+v, want %+v", root, want)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	boxes := []impl.Aabb{boxAt(0, 0, 0, 1), boxAt(4, 0, 0, 1), boxAt(8, 0, 0, 1)}
	b := buildTree(t, boxes)
	q := impl.Aabb{MinX: -1, MinY: -1, MinZ: -1, MaxX: 20, MaxY: 2, MaxZ: 2}
	before, err := b.Query(q)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	st, err := b.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if st.Version != 1 || len(st.Nodes) == 0 || len(st.Boxes) != 3 {
		t.Fatalf("snapshot = %+v", st)
	}
	if err := b.Build([]impl.Aabb{boxAt(100, 0, 0, 1)}); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if err := b.Restore(st); err != nil {
		t.Fatalf("restore: %v", err)
	}
	after, err := b.Query(q)
	if err != nil {
		t.Fatalf("query after restore: %v", err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("hits changed after restore: %v vs %v", before, after)
	}
	bad := st
	bad.Version = 5
	if err := b.Restore(bad); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot, got %v", err)
	}
}

func TestStatsCounts(t *testing.T) {
	boxes := []impl.Aabb{boxAt(0, 0, 0, 1), boxAt(4, 0, 0, 1)}
	b := buildTree(t, boxes)
	st := b.Stats()
	if st.Builds != 1 {
		t.Fatalf("builds = %d, want 1", st.Builds)
	}
	if st.Nodes != b.NodeCount() {
		t.Fatalf("stats nodes = %d, want %d", st.Nodes, b.NodeCount())
	}
	for i := 0; i < 2; i++ {
		if _, err := b.Query(impl.Aabb{MinX: -1, MaxX: 10, MinY: -1, MaxY: 2, MinZ: -1, MaxZ: 2}); err != nil {
			t.Fatalf("query %d: %v", i, err)
		}
	}
	if got := b.Stats().Queries; got != 2 {
		t.Fatalf("queries = %d, want 2", got)
	}
}

func TestConcurrentQueryConsistent(t *testing.T) {
	boxes := []impl.Aabb{boxAt(0, 0, 0, 1), boxAt(4, 0, 0, 1), boxAt(8, 0, 0, 1)}
	b := buildTree(t, boxes)
	q := impl.Aabb{MinX: -1, MinY: -1, MinZ: -1, MaxX: 20, MaxY: 2, MaxZ: 2}
	results := make([][]int, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			hits, err := b.Query(q)
			if err != nil {
				return
			}
			results[idx] = hits
		}(i)
	}
	wg.Wait()
	for i, hits := range results {
		if !reflect.DeepEqual(hits, []int{0, 1, 2}) {
			t.Fatalf("goroutine %d hits = %v", i, hits)
		}
	}
	if got := b.Stats().Queries; got != 8 {
		t.Fatalf("queries = %d, want 8", got)
	}
}

func TestRestoreInvalidConfig(t *testing.T) {
	b := buildTree(t, []impl.Aabb{boxAt(0, 0, 0, 1)})
	st, err := b.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	bad := st
	bad.Config.LeafCapacity = 0
	if err := b.Restore(bad); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("leaf capacity 0: want ErrInvalidSnapshot, got %v", err)
	}
	bad = st
	bad.Order = []int{7}
	if err := b.Restore(bad); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("order out of range: want ErrInvalidSnapshot, got %v", err)
	}
	if got := b.NodeCount(); got != 1 {
		t.Fatalf("node count = %d after rejected restores, want 1", got)
	}
}

func TestBuildDeterministicRepeat(t *testing.T) {
	boxes := []impl.Aabb{boxAt(0, 0, 0, 1), boxAt(3, 0, 0, 1), boxAt(6, 0, 0, 1), boxAt(9, 0, 0, 1)}
	b := impl.NewBvhTree(impl.BvhConfig{LeafCapacity: 1, MaxDepth: 8})
	if err := b.Build(boxes); err != nil {
		t.Fatalf("build 1: %v", err)
	}
	n1, d1, a1 := b.NodeCount(), b.Depth(), b.SplitAxis(0)
	if err := b.Build(boxes); err != nil {
		t.Fatalf("build 2: %v", err)
	}
	n2, d2, a2 := b.NodeCount(), b.Depth(), b.SplitAxis(0)
	if n1 != n2 || d1 != d2 || a1 != a2 {
		t.Fatalf("rebuild changed tree: nodes %d/%d depth %d/%d axis %d/%d", n1, n2, d1, d2, a1, a2)
	}
}
