package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-sys-21"
)

func mustMigration(t *testing.T, wide impl.CapMask) *impl.BoundingMigration {
	t.Helper()
	m, err := impl.NewBoundingMigration(wide)
	if err != nil {
		t.Fatalf("new migration: %v", err)
	}
	return m
}

func TestNewRejectsEmptyWideMask(t *testing.T) {
	if _, err := impl.NewBoundingMigration(0); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("zero wide mask: want ErrInvalidInput, got %v", err)
	}
	m := mustMigration(t, impl.CapChown|impl.CapNetBindService)
	if got := m.Wide(); got != impl.CapChown|impl.CapNetBindService {
		t.Fatalf("wide = %b", got)
	}
	if m.Current() != 0 {
		t.Fatalf("current = %d, want 0", m.Current())
	}
}

func TestSeedRejectsMaskOutsideWide(t *testing.T) {
	m := mustMigration(t, impl.CapChown|impl.CapNetBindService)
	if _, err := m.Seed(1, impl.CapChown|impl.CapSysAdmin); !errors.Is(err, impl.ErrCannotWiden) {
		t.Fatalf("want ErrCannotWiden, got %v", err)
	}
	if got := m.Slots(); len(got) != 0 {
		t.Fatalf("slots = %+v, want empty", got)
	}
	if got := m.Stats().Seeds; got != 0 {
		t.Fatalf("seeds = %d, want 0", got)
	}
}

func TestSeedRequiresFollowingGeneration(t *testing.T) {
	m := mustMigration(t, impl.CapChown|impl.CapNetBindService)
	if _, err := m.Seed(2, impl.CapChown); !errors.Is(err, impl.ErrGenerationOrder) {
		t.Fatalf("gen 2 before gen 1: want ErrGenerationOrder, got %v", err)
	}
	seed, err := m.Seed(1, impl.CapChown)
	if err != nil || seed == "" {
		t.Fatalf("seed gen 1: id=%q err=%v", seed, err)
	}
}

func TestDuplicateSeedRejected(t *testing.T) {
	m := mustMigration(t, impl.CapChown|impl.CapNetBindService)
	if _, err := m.Seed(1, impl.CapChown|impl.CapNetBindService); err != nil {
		t.Fatalf("first seed: %v", err)
	}
	if _, err := m.Seed(1, impl.CapChown); !errors.Is(err, impl.ErrGenerationExists) {
		t.Fatalf("second seed: want ErrGenerationExists, got %v", err)
	}
}

func TestSeedBoundingAndSlotList(t *testing.T) {
	m := mustMigration(t, impl.CapChown|impl.CapNetBindService|impl.CapKill)
	seed, err := m.Seed(1, impl.CapChown|impl.CapNetBindService)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	got, ok := m.Bounding(seed)
	if !ok || got != impl.CapChown|impl.CapNetBindService {
		t.Fatalf("bounding = %b ok=%v", got, ok)
	}
	slots := m.Slots()
	if len(slots) != 1 {
		t.Fatalf("slots = %+v", slots)
	}
	if !slots[0].Seed || slots[0].Generation != 1 || slots[0].ID != seed {
		t.Fatalf("slot = %+v", slots[0])
	}
	if m.Current() != 0 {
		t.Fatalf("current = %d, want 0 until commit", m.Current())
	}
	if m.Stats().Seeds != 1 {
		t.Fatalf("stats = %+v", m.Stats())
	}
}

func TestForkChildBoundingIsTarget(t *testing.T) {
	m := mustMigration(t, impl.CapChown|impl.CapNetBindService|impl.CapKill)
	seed, _ := m.Seed(1, impl.CapChown|impl.CapNetBindService|impl.CapKill)
	child, err := m.Fork(seed, impl.CapChown)
	if err != nil {
		t.Fatalf("fork: %v", err)
	}
	if child == seed || child == "" {
		t.Fatalf("child id = %q", child)
	}
	if got, ok := m.Bounding(child); !ok || got != impl.CapChown {
		t.Fatalf("child bounding = %b ok=%v", got, ok)
	}
	if slots := m.Slots(); len(slots) != 2 {
		t.Fatalf("slots = %+v", slots)
	}
	if gen, ok := m.Generation(1); !ok || gen != seed {
		t.Fatalf("generation = %q ok=%v", gen, ok)
	}
	if m.Stats().Forks != 1 {
		t.Fatalf("stats = %+v", m.Stats())
	}
}

func TestForkUnknownSeed(t *testing.T) {
	m := mustMigration(t, impl.CapChown|impl.CapNetBindService)
	seed, _ := m.Seed(1, impl.CapChown|impl.CapNetBindService)
	child, _ := m.Fork(seed, impl.CapChown)
	if _, err := m.Fork("g9-seed", impl.CapChown); !errors.Is(err, impl.ErrUnknownSlot) {
		t.Fatalf("missing seed: want ErrUnknownSlot, got %v", err)
	}
	if _, err := m.Fork(child, impl.CapChown); !errors.Is(err, impl.ErrUnknownSlot) {
		t.Fatalf("non-seed: want ErrUnknownSlot, got %v", err)
	}
}

func TestCommitRequiresReadyChildren(t *testing.T) {
	m := mustMigration(t, impl.CapChown|impl.CapNetBindService)
	seed, _ := m.Seed(1, impl.CapChown|impl.CapNetBindService)
	child, _ := m.Fork(seed, impl.CapChown)
	if err := m.Commit(1); !errors.Is(err, impl.ErrNotReady) {
		t.Fatalf("want ErrNotReady, got %v", err)
	}
	if m.Current() != 0 {
		t.Fatalf("current = %d, want 0", m.Current())
	}
	if err := m.MarkReady(child); err != nil {
		t.Fatalf("mark ready: %v", err)
	}
	if err := m.Commit(1); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if m.Current() != 1 {
		t.Fatalf("current = %d, want 1", m.Current())
	}
}

func TestMarkReadyRejectsUnknownAndSeed(t *testing.T) {
	m := mustMigration(t, impl.CapChown)
	seed, _ := m.Seed(1, impl.CapChown)
	if err := m.MarkReady("g1-s99"); !errors.Is(err, impl.ErrUnknownSlot) {
		t.Fatalf("unknown slot: want ErrUnknownSlot, got %v", err)
	}
	if err := m.MarkReady(seed); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("seed: want ErrInvalidInput, got %v", err)
	}
}

func TestCommitRequiresChild(t *testing.T) {
	m := mustMigration(t, impl.CapChown|impl.CapNetBindService)
	if _, err := m.Seed(1, impl.CapChown); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := m.Commit(1); !errors.Is(err, impl.ErrEmptyGeneration) {
		t.Fatalf("want ErrEmptyGeneration, got %v", err)
	}
	if m.Current() != 0 {
		t.Fatalf("current = %d, want 0", m.Current())
	}
}

func TestCommitUnknownGeneration(t *testing.T) {
	m := mustMigration(t, impl.CapChown)
	if err := m.Commit(1); !errors.Is(err, impl.ErrUnknownGeneration) {
		t.Fatalf("no seed: want ErrUnknownGeneration, got %v", err)
	}
	seed, _ := m.Seed(1, impl.CapChown)
	child, _ := m.Fork(seed, impl.CapChown)
	_ = m.MarkReady(child)
	if err := m.Commit(3); !errors.Is(err, impl.ErrUnknownGeneration) {
		t.Fatalf("gen 3: want ErrUnknownGeneration, got %v", err)
	}
}

func TestCommitClosesGeneration(t *testing.T) {
	m := mustMigration(t, impl.CapChown|impl.CapNetBindService)
	seed, _ := m.Seed(1, impl.CapChown|impl.CapNetBindService)
	child, _ := m.Fork(seed, impl.CapChown|impl.CapNetBindService)
	_ = m.MarkReady(child)
	if err := m.Commit(1); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := m.Fork(seed, impl.CapChown); !errors.Is(err, impl.ErrGenerationClosed) {
		t.Fatalf("fork after commit: want ErrGenerationClosed, got %v", err)
	}
	if _, err := m.Seed(2, impl.CapChown); err != nil {
		t.Fatalf("seed next generation: %v", err)
	}
	if got := m.Stats().Commits; got != 1 {
		t.Fatalf("commits = %d, want 1", got)
	}
}

func TestRetireChildRemovesSlot(t *testing.T) {
	m := mustMigration(t, impl.CapChown|impl.CapNetBindService)
	seed, _ := m.Seed(1, impl.CapChown|impl.CapNetBindService)
	first, _ := m.Fork(seed, impl.CapChown|impl.CapNetBindService)
	second, _ := m.Fork(seed, impl.CapChown|impl.CapNetBindService)
	if err := m.Retire(first); err != nil {
		t.Fatalf("retire child: %v", err)
	}
	if _, ok := m.Bounding(first); ok {
		t.Fatal("retired slot still bounds")
	}
	if slots := m.Slots(); len(slots) != 2 {
		t.Fatalf("slots = %+v, want seed and second child", slots)
	}
	if _, ok := m.Bounding(second); !ok {
		t.Fatal("sibling should survive")
	}
	if got := m.Stats().SlotReclaimed; got != 1 {
		t.Fatalf("reclaimed = %d, want 1", got)
	}
	if err := m.Retire(first); !errors.Is(err, impl.ErrUnknownSlot) {
		t.Fatalf("second retire: want ErrUnknownSlot, got %v", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	m := mustMigration(t, impl.CapChown|impl.CapNetBindService|impl.CapKill)
	seed, _ := m.Seed(1, impl.CapChown|impl.CapNetBindService|impl.CapKill)
	child, _ := m.Fork(seed, impl.CapChown|impl.CapNetBindService)
	second, _ := m.Fork(seed, impl.CapChown|impl.CapNetBindService)
	_ = m.MarkReady(child)
	_ = m.MarkReady(second)
	snap := m.Snapshot()

	other := mustMigration(t, impl.CapChown)
	if err := other.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if other.Current() != m.Current() || other.Wide() != m.Wide() {
		t.Fatalf("current/wide = %d/%b, want %d/%b", other.Current(), other.Wide(), m.Current(), m.Wide())
	}
	if other.Stats() != m.Stats() {
		t.Fatalf("stats = %+v, want %+v", other.Stats(), m.Stats())
	}
	a := m.Slots()
	b := other.Slots()
	if len(a) != len(b) {
		t.Fatalf("slots = %+v, want %+v", b, a)
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("slot %d = %+v, want %+v", i, b[i], a[i])
		}
	}
	if err := other.Commit(1); err != nil {
		t.Fatalf("restored commit: %v", err)
	}
	if other.Current() != 1 {
		t.Fatalf("current = %d, want 1", other.Current())
	}
}

func TestRestoreRejectsBadSnapshot(t *testing.T) {
	m := mustMigration(t, impl.CapChown|impl.CapNetBindService)
	seed, _ := m.Seed(1, impl.CapChown)
	snap := m.Snapshot()
	snap.Version = 2
	if err := m.Restore(snap); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 2: want ErrInvalidInput, got %v", err)
	}
	snap = m.Snapshot()
	snap.Slots = append(snap.Slots, impl.SlotInfo{ID: seed + "-bad", Generation: 1, Bounding: impl.CapSysAdmin})
	if err := m.Restore(snap); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("bounding outside wide: want ErrInvalidInput, got %v", err)
	}
}
