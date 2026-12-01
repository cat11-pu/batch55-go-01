package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-game-01"
)

func TestAgentTimelineReconciliation(t *testing.T) {
	s, err := impl.NewArchetypeStore(impl.StoreConfig{MaxComponents: 8})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RegisterComponent("a"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RegisterComponent("b"); err != nil {
		t.Fatal(err)
	}
	e1, _ := s.Create(1)
	e2, _ := s.Create(2)
	e3, _ := s.Create(1)
	if got, err := s.Query(0); err != nil || len(got) != 3 || got[0] != e1 || got[1] != e2 || got[2] != e3 {
		t.Fatalf("creation order: %+v %v", got, err)
	}

	assertTimelineState(t, s, 3, 3, 0, 2, 2, 1, 0, 0, 0, 0)
	if err := s.AddComponent(e1, "b"); err != nil {
		t.Fatal(err)
	}
	assertTimelineState(t, s, 3, 3, 0, 3, 1, 1, 1, 1, 0, 0)
	if err := s.Destroy(e2); err != nil {
		t.Fatal(err)
	}
	assertTimelineState(t, s, 3, 2, 1, 3, 1, 1, 1, 1, 0, 0)
	if n := s.Flush(); n != 1 {
		t.Fatalf("flush removed %d, want 1", n)
	}
	assertTimelineState(t, s, 2, 2, 0, 2, 1, 0, 1, 1, 1, 1)
	snap := s.Snapshot()
	if snap.State.NextIndex != 4 || len(snap.State.FreeSlots) != 1 ||
		snap.State.FreeSlots[0] != (impl.FreeSlot{Index: 2, Gen: 1}) {
		t.Fatalf("snapshot allocation state: %+v", snap.State)
	}

	e4, err := s.Create(2)
	if err != nil {
		t.Fatal(err)
	}
	if e4 != (impl.EntityHandle{Index: 2, Gen: 2}) {
		t.Fatalf("reuse handle: %+v", e4)
	}
	if s.Alive(e2) || !s.Alive(e4) {
		t.Fatalf("stale/new alive mismatch: stale=%v new=%v", s.Alive(e2), s.Alive(e4))
	}
	assertTimelineState(t, s, 3, 3, 0, 3, 1, 1, 1, 1, 1, 1)
	if err := s.Destroy(e2); !errors.Is(err, impl.ErrDeadEntity) {
		t.Fatalf("destroy stale: %v", err)
	}

	if err := s.Destroy(e3); err != nil {
		t.Fatal(err)
	}
	pendingSnap := s.Snapshot()
	r, err := impl.NewArchetypeStore(impl.StoreConfig{MaxComponents: 8})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Restore(pendingSnap); err != nil {
		t.Fatal(err)
	}
	if r.Metrics() != (impl.StoreMetrics{Entities: 3, Alive: 2, Pending: 1, Archetypes: 3}) {
		t.Fatalf("restored pending metrics: %+v", r.Metrics())
	}
	if got, err := r.Query(0); err != nil || len(got) != 3 || got[0] != e1 || got[1] != e3 || got[2] != e4 {
		t.Fatalf("restored pending order: %+v %v", got, err)
	}
	if n := r.Flush(); n != 1 {
		t.Fatalf("restored flush removed %d, want 1", n)
	}
	e5, err := r.Create(1)
	if err != nil {
		t.Fatal(err)
	}
	if e5 != (impl.EntityHandle{Index: 3, Gen: 2}) || r.Alive(e3) {
		t.Fatalf("restored reuse: new=%+v stale-alive=%v", e5, r.Alive(e3))
	}
}

func assertTimelineState(t *testing.T, s *impl.ArchetypeStore, entities, alive, pending, archetypes, aCount, bCount, abCount, migrations, destroyed, flushes int) {
	t.Helper()
	m := s.Metrics()
	if m.Entities != entities || m.Alive != alive || m.Pending != pending || m.Archetypes != archetypes {
		t.Fatalf("metrics: %+v", m)
	}
	if s.ArchetypeCount(1) != aCount || s.ArchetypeCount(2) != bCount || s.ArchetypeCount(3) != abCount {
		t.Fatalf("counts: a=%d b=%d ab=%d", s.ArchetypeCount(1), s.ArchetypeCount(2), s.ArchetypeCount(3))
	}
	st := s.Stats()
	if st.Migrations != migrations || st.Destroyed != destroyed || st.Flushes != flushes {
		t.Fatalf("stats: %+v", st)
	}
}
