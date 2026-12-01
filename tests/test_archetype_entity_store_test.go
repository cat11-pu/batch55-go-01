package task

import (
	"errors"
	"sort"
	"sync"
	"testing"

	impl "gsb/batch55-go-game-01"
)

func newStore(t *testing.T, maxComponents int, names ...string) *impl.ArchetypeStore {
	t.Helper()
	s, err := impl.NewArchetypeStore(impl.StoreConfig{MaxComponents: maxComponents})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	for _, name := range names {
		if _, err := s.RegisterComponent(name); err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
	}
	return s
}

func mustCreate(t *testing.T, s *impl.ArchetypeStore, mask uint64) impl.EntityHandle {
	t.Helper()
	h, err := s.Create(mask)
	if err != nil {
		t.Fatalf("create mask %d: %v", mask, err)
	}
	return h
}

func handleList(s []impl.EntityHandle) []impl.EntityHandle {
	return append([]impl.EntityHandle(nil), s...)
}

func TestNewValidatesConfig(t *testing.T) {
	for _, max := range []int{0, -3, 65} {
		if _, err := impl.NewArchetypeStore(impl.StoreConfig{MaxComponents: max}); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("max %d: want ErrInvalidConfig, got %v", max, err)
		}
	}
	s := newStore(t, 8)
	if s.ComponentCount() != 0 {
		t.Fatalf("fresh component count: want 0, got %d", s.ComponentCount())
	}
	if m := s.Metrics(); m.Entities != 0 || m.Alive != 0 || m.Pending != 0 || m.Archetypes != 0 {
		t.Fatalf("fresh metrics: %+v", m)
	}
}

func TestRegisterComponentAssignsBits(t *testing.T) {
	s := newStore(t, 8)
	if bit, err := s.RegisterComponent("health"); err != nil || bit != 1 {
		t.Fatalf("health bit: %d err=%v", bit, err)
	}
	if bit, err := s.RegisterComponent("position"); err != nil || bit != 2 {
		t.Fatalf("position bit: %d err=%v", bit, err)
	}
	if bit, err := s.RegisterComponent("velocity"); err != nil || bit != 4 {
		t.Fatalf("velocity bit: %d err=%v", bit, err)
	}
	if bit, err := s.RegisterComponent("health"); err != nil || bit != 1 {
		t.Fatalf("duplicate registration must return original bit: %d err=%v", bit, err)
	}
	if s.ComponentCount() != 3 {
		t.Fatalf("component count: want 3, got %d", s.ComponentCount())
	}
	if _, err := s.RegisterComponent(""); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty name: want ErrInvalidInput, got %v", err)
	}
	if bit, ok := s.ComponentBit("position"); !ok || bit != 2 {
		t.Fatalf("ComponentBit: %d %v", bit, ok)
	}
	if _, ok := s.ComponentBit("missing"); ok {
		t.Fatal("unknown component bit must be false")
	}
	names := s.ComponentNames()
	if len(names) != 3 || names[0] != "health" || names[1] != "position" || names[2] != "velocity" {
		t.Fatalf("component names: %v", names)
	}
	names[0] = "mutated"
	if s.ComponentNames()[0] != "health" {
		t.Fatal("ComponentNames must return a copy")
	}
	small := newStore(t, 2)
	if _, err := small.RegisterComponent("a"); err != nil {
		t.Fatalf("register a: %v", err)
	}
	if _, err := small.RegisterComponent("b"); err != nil {
		t.Fatalf("register b: %v", err)
	}
	if _, err := small.RegisterComponent("c"); !errors.Is(err, impl.ErrTooManyComponents) {
		t.Fatalf("third component: want ErrTooManyComponents, got %v", err)
	}
}

func TestCreateAssignsSequentialHandles(t *testing.T) {
	s := newStore(t, 8, "a")
	e1 := mustCreate(t, s, 0)
	e2 := mustCreate(t, s, 1)
	e3 := mustCreate(t, s, 1)
	if e1.Index != 1 || e1.Gen != 1 || e2.Index != 2 || e2.Gen != 1 || e3.Index != 3 || e3.Gen != 1 {
		t.Fatalf("handles: %+v %+v %+v", e1, e2, e3)
	}
	if !s.Alive(e1) || !s.Alive(e3) {
		t.Fatal("fresh entities must be alive")
	}
	if m := s.Metrics(); m.Entities != 3 || m.Alive != 3 || m.Pending != 0 || m.Archetypes != 2 {
		t.Fatalf("metrics: %+v", m)
	}
	if st := s.Stats(); st.Created != 3 || st.Destroyed != 0 {
		t.Fatalf("stats: %+v", st)
	}
	if _, err := s.Create(1 << 6); !errors.Is(err, impl.ErrUnknownComponent) {
		t.Fatalf("unknown bit: want ErrUnknownComponent, got %v", err)
	}
}

func TestQueryFiltersByMask(t *testing.T) {
	s := newStore(t, 8, "a", "b", "c")
	e1 := mustCreate(t, s, 1)
	e2 := mustCreate(t, s, 3)
	e3 := mustCreate(t, s, 6)
	got, err := s.Query(1)
	if err != nil {
		t.Fatalf("query a: %v", err)
	}
	if len(got) != 2 || got[0] != e1 || got[1] != e2 {
		t.Fatalf("query a: want [e1 e2], got %+v", got)
	}
	got, err = s.Query(3)
	if err != nil {
		t.Fatalf("query a|b: %v", err)
	}
	if len(got) != 1 || got[0] != e2 {
		t.Fatalf("query a|b: %+v", got)
	}
	got, err = s.Query(0)
	if err != nil {
		t.Fatalf("query all: %v", err)
	}
	if len(got) != 3 || got[0] != e1 || got[1] != e2 || got[2] != e3 {
		t.Fatalf("query all must keep creation order: %+v", got)
	}
	got, err = s.Query(5)
	if err != nil {
		t.Fatalf("query a|c: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("query a|c: want empty, got %+v", got)
	}
	if _, err := s.Query(1 << 6); !errors.Is(err, impl.ErrUnknownComponent) {
		t.Fatalf("unknown bit query: want ErrUnknownComponent, got %v", err)
	}
}

func TestQueryByComponents(t *testing.T) {
	s := newStore(t, 8, "a", "b", "c")
	e1 := mustCreate(t, s, 1)
	e2 := mustCreate(t, s, 3)
	got, err := s.QueryByComponents("a", "b")
	if err != nil {
		t.Fatalf("query a,b: %v", err)
	}
	if len(got) != 1 || got[0] != e2 {
		t.Fatalf("query a,b: %+v", got)
	}
	got, err = s.QueryByComponents()
	if err != nil {
		t.Fatalf("query none: %v", err)
	}
	if len(got) != 2 || got[0] != e1 || got[1] != e2 {
		t.Fatalf("query none: %+v", got)
	}
	if _, err := s.QueryByComponents("zz"); !errors.Is(err, impl.ErrUnknownComponent) {
		t.Fatalf("unknown name: want ErrUnknownComponent, got %v", err)
	}
}

func TestAddComponentMigratesArchetype(t *testing.T) {
	s := newStore(t, 8, "a", "b")
	e1 := mustCreate(t, s, 1)
	if err := s.AddComponent(e1, "b"); err != nil {
		t.Fatalf("add b: %v", err)
	}
	if s.ArchetypeCount(1) != 0 || s.ArchetypeCount(3) != 1 {
		t.Fatalf("archetype counts after add: a=%d a|b=%d", s.ArchetypeCount(1), s.ArchetypeCount(3))
	}
	if m := s.Metrics(); m.Archetypes != 1 || m.Entities != 1 {
		t.Fatalf("metrics after migration: %+v", m)
	}
	if st := s.Stats(); st.Migrations != 1 {
		t.Fatalf("migrations: want 1, got %d", st.Migrations)
	}
}

func TestAddDuplicateComponentRejected(t *testing.T) {
	s := newStore(t, 8, "a", "b")
	e1 := mustCreate(t, s, 3)
	if err := s.AddComponent(e1, "a"); !errors.Is(err, impl.ErrDuplicateComponent) {
		t.Fatalf("duplicate add: want ErrDuplicateComponent, got %v", err)
	}
	if st := s.Stats(); st.Migrations != 0 {
		t.Fatalf("rejected add must not migrate: %+v", st)
	}
	has, err := s.HasComponent(e1, "a")
	if err != nil || !has {
		t.Fatalf("has a: %v %v", has, err)
	}
}

func TestRemoveComponentMigratesArchetype(t *testing.T) {
	s := newStore(t, 8, "a", "b")
	e1 := mustCreate(t, s, 3)
	if err := s.RemoveComponent(e1, "b"); err != nil {
		t.Fatalf("remove b: %v", err)
	}
	if s.ArchetypeCount(3) != 0 || s.ArchetypeCount(1) != 1 {
		t.Fatalf("archetype counts after remove: a|b=%d a=%d", s.ArchetypeCount(3), s.ArchetypeCount(1))
	}
	if st := s.Stats(); st.Migrations != 1 {
		t.Fatalf("migrations: want 1, got %d", st.Migrations)
	}
}

func TestHasComponentReportsMembership(t *testing.T) {
	s := newStore(t, 8, "a", "b")
	e1 := mustCreate(t, s, 3)
	e2 := mustCreate(t, s, 1)
	if has, err := s.HasComponent(e1, "a"); err != nil || !has {
		t.Fatalf("e1 has a: %v %v", has, err)
	}
	if has, err := s.HasComponent(e2, "b"); err != nil || has {
		t.Fatalf("e2 must not have b: %v %v", has, err)
	}
	if _, err := s.HasComponent(e1, "zz"); !errors.Is(err, impl.ErrUnknownComponent) {
		t.Fatalf("unknown component: want ErrUnknownComponent, got %v", err)
	}
}

func TestDestroyThenFlushRemovesEntity(t *testing.T) {
	s := newStore(t, 8, "a")
	e1 := mustCreate(t, s, 1)
	e2 := mustCreate(t, s, 1)
	if err := s.Destroy(e1); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	if s.Alive(e1) {
		t.Fatal("destroyed entity must not be alive")
	}
	s.Flush()
	got, err := s.Query(0)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(got) != 1 || got[0] != e2 {
		t.Fatalf("after flush only e2 expected: %+v", got)
	}
	if m := s.Metrics(); m.Entities != 1 || m.Alive != 1 || m.Pending != 0 {
		t.Fatalf("metrics after flush: %+v", m)
	}
	if st := s.Stats(); st.Destroyed != 1 || st.Flushes != 1 {
		t.Fatalf("stats after flush: %+v", st)
	}
}

func TestFlushWithoutPending(t *testing.T) {
	s := newStore(t, 8, "a")
	mustCreate(t, s, 1)
	mustCreate(t, s, 1)
	if n := s.Flush(); n != 0 {
		t.Fatalf("flush without pending: want 0, got %d", n)
	}
	if m := s.Metrics(); m.Entities != 2 || m.Alive != 2 {
		t.Fatalf("metrics: %+v", m)
	}
	if st := s.Stats(); st.Flushes != 1 || st.Destroyed != 0 {
		t.Fatalf("stats: %+v", st)
	}
}

func TestDestroyTwiceRejected(t *testing.T) {
	s := newStore(t, 8, "a")
	e1 := mustCreate(t, s, 1)
	if err := s.Destroy(e1); err != nil {
		t.Fatalf("first destroy: %v", err)
	}
	if err := s.Destroy(e1); !errors.Is(err, impl.ErrDeadEntity) {
		t.Fatalf("second destroy: want ErrDeadEntity, got %v", err)
	}
	if err := s.Destroy(impl.EntityHandle{Index: 9, Gen: 1}); !errors.Is(err, impl.ErrDeadEntity) {
		t.Fatalf("unknown handle: want ErrDeadEntity, got %v", err)
	}
}

func TestHandleReuseBumpsGeneration(t *testing.T) {
	s := newStore(t, 8, "a")
	e1 := mustCreate(t, s, 1)
	if err := s.Destroy(e1); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	s.Flush()
	e2 := mustCreate(t, s, 1)
	if e2.Index != 1 || e2.Gen != 2 {
		t.Fatalf("reused handle: want index 1 gen 2, got %+v", e2)
	}
	if s.Alive(e1) {
		t.Fatal("stale handle must be dead")
	}
	if err := s.AddComponent(e1, "a"); !errors.Is(err, impl.ErrDeadEntity) {
		t.Fatalf("stale handle add: want ErrDeadEntity, got %v", err)
	}
	got, err := s.Query(0)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(got) != 1 || got[0] != e2 {
		t.Fatalf("query after reuse: %+v", got)
	}
}

func TestSnapshotRestore(t *testing.T) {
	s := newStore(t, 8, "a", "b")
	e1 := mustCreate(t, s, 1)
	e2 := mustCreate(t, s, 2)
	if err := s.Destroy(e1); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	s.Flush()
	e3 := mustCreate(t, s, 3)
	snap := s.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("version: want 1, got %d", snap.Version)
	}
	r := newStore(t, 8)
	if err := r.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if r.ComponentCount() != 2 || r.ComponentNames()[1] != "b" {
		t.Fatalf("restored components: %v", r.ComponentNames())
	}
	got, err := r.Query(0)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(got) != 2 || got[0] != e2 || got[1] != e3 {
		t.Fatalf("restored entities: %+v", got)
	}
	if !r.Alive(e3) || r.ArchetypeCount(2) != 1 || r.ArchetypeCount(3) != 1 {
		t.Fatalf("restored state mismatch: metrics=%+v", r.Metrics())
	}
	if st := r.Stats(); st.Created != 3 || st.Destroyed != 1 || st.Flushes != 1 {
		t.Fatalf("restored stats: %+v", st)
	}
	e4 := mustCreate(t, r, 0)
	if e4.Index != 3 || e4.Gen != 1 {
		t.Fatalf("create after restore: %+v", e4)
	}
	if err := r.Restore(impl.StoreSnapshot{Version: 2}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("bad version: want ErrInvalidSnapshot, got %v", err)
	}
	dup := impl.StoreSnapshot{Version: 1, State: impl.StoreState{
		Components: []string{"a"},
		Entities: []impl.EntityState{
			{Index: 1, Gen: 1, Mask: 1, Seq: 1},
			{Index: 1, Gen: 1, Mask: 1, Seq: 2},
		},
		NextIndex: 2,
	}}
	if err := r.Restore(dup); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("duplicate index: want ErrInvalidSnapshot, got %v", err)
	}
	badMask := impl.StoreSnapshot{Version: 1, State: impl.StoreState{
		Components: []string{"a"},
		Entities:   []impl.EntityState{{Index: 1, Gen: 1, Mask: 2, Seq: 1}},
		NextIndex:  2,
	}}
	if err := r.Restore(badMask); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("unknown mask bit: want ErrInvalidSnapshot, got %v", err)
	}
	after, err := r.Query(0)
	if err != nil {
		t.Fatalf("query after failed restore: %v", err)
	}
	if len(after) != 3 || after[0] != e2 || after[1] != e3 || after[2] != e4 {
		t.Fatalf("failed restore must keep state: %+v", handleList(after))
	}
}

func TestConcurrentCreates(t *testing.T) {
	s := newStore(t, 8, "a")
	const workers, perWorker = 8, 10
	var (
		mu      sync.Mutex
		handles []impl.EntityHandle
		wg      sync.WaitGroup
	)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				h, err := s.Create(uint64(w % 2))
				if err != nil {
					t.Errorf("create: %v", err)
					return
				}
				mu.Lock()
				handles = append(handles, h)
				mu.Unlock()
			}
		}(w)
	}
	wg.Wait()
	if len(handles) != workers*perWorker {
		t.Fatalf("handles: want %d, got %d", workers*perWorker, len(handles))
	}
	indexes := make([]int, 0, len(handles))
	seen := map[uint32]bool{}
	for _, h := range handles {
		if seen[h.Index] {
			t.Fatalf("duplicate index %d", h.Index)
		}
		seen[h.Index] = true
		indexes = append(indexes, int(h.Index))
	}
	sort.Ints(indexes)
	for i, idx := range indexes {
		if idx != i+1 {
			t.Fatalf("indexes must be contiguous from 1: %v", indexes)
		}
	}
	if m := s.Metrics(); m.Entities != workers*perWorker || m.Alive != workers*perWorker {
		t.Fatalf("metrics after concurrent creates: %+v", m)
	}
	if st := s.Stats(); st.Created != workers*perWorker {
		t.Fatalf("created counter: %+v", st)
	}
}
