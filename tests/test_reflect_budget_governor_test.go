package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-game-22"
)

func newBudget(t *testing.T) *impl.ThornBudget {
	t.Helper()
	return impl.NewThornBudget(impl.ThornConfig{WindowMS: 1000})
}

func registerUnit(t *testing.T, b *impl.ThornBudget, id string, ratio float64, capPerSec int64) {
	t.Helper()
	if err := b.RegisterUnit(id, ratio, capPerSec); err != nil {
		t.Fatalf("register %s: %v", id, err)
	}
}

func TestRegisterUnitStores(t *testing.T) {
	b := newBudget(t)
	registerUnit(t, b, "thorn", 0.5, 100)
	if err := b.RegisterUnit("thorn", 0.5, 100); !errors.Is(err, impl.ErrDuplicateUnit) {
		t.Fatalf("want ErrDuplicateUnit, got %v", err)
	}
}

func TestRegisterUnitRejectsBadRatio(t *testing.T) {
	b := newBudget(t)
	if err := b.RegisterUnit("thorn", -0.1, 100); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative ratio: want ErrInvalidInput, got %v", err)
	}
	if err := b.RegisterUnit("", 0.5, 100); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty id: want ErrInvalidInput, got %v", err)
	}
}

func TestHitReflectsRatio(t *testing.T) {
	b := newBudget(t)
	registerUnit(t, b, "thorn", 0.5, 1000)
	result, err := b.Hit("thorn", "enemy", 61, 0)
	if err != nil {
		t.Fatalf("hit: %v", err)
	}
	if result.Reflect != 30 || result.Suppressed != 0 {
		t.Fatalf("result = %+v, want reflect 30", result)
	}
}

func TestHitCapsAtBudget(t *testing.T) {
	b := newBudget(t)
	registerUnit(t, b, "thorn", 1.0, 100)
	result, err := b.Hit("thorn", "enemy", 150, 0)
	if err != nil {
		t.Fatalf("hit: %v", err)
	}
	if result.Reflect != 100 || result.Suppressed != 50 {
		t.Fatalf("result = %+v, want reflect 100 suppressed 50", result)
	}
}

func TestWindowResetsAfterSecond(t *testing.T) {
	b := newBudget(t)
	registerUnit(t, b, "thorn", 1.0, 100)
	first, err := b.Hit("thorn", "enemy", 60, 0)
	if err != nil {
		t.Fatalf("first hit: %v", err)
	}
	second, err := b.Hit("thorn", "enemy", 60, 1001)
	if err != nil {
		t.Fatalf("second hit: %v", err)
	}
	if first.Reflect != 60 || second.Reflect != 60 {
		t.Fatalf("reflects = %d/%d, want 60/60", first.Reflect, second.Reflect)
	}
	if got := b.WindowUsed("thorn", "enemy"); got != 60 {
		t.Fatalf("window used = %d, want 60", got)
	}
}

func TestHitUnknownTarget(t *testing.T) {
	b := newBudget(t)
	if _, err := b.Hit("ghost", "enemy", 10, 0); !errors.Is(err, impl.ErrUnknownUnit) {
		t.Fatalf("want ErrUnknownUnit, got %v", err)
	}
}

func TestHitRejectsNonPositiveDamage(t *testing.T) {
	b := newBudget(t)
	registerUnit(t, b, "thorn", 1.0, 100)
	if _, err := b.Hit("thorn", "enemy", 0, 0); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("zero damage: want ErrInvalidInput, got %v", err)
	}
	if _, err := b.Hit("thorn", "enemy", -3, 0); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative damage: want ErrInvalidInput, got %v", err)
	}
}

func TestWindowUsedAndSuppressed(t *testing.T) {
	b := newBudget(t)
	registerUnit(t, b, "thorn", 1.0, 100)
	if _, err := b.Hit("thorn", "enemy", 150, 0); err != nil {
		t.Fatalf("hit: %v", err)
	}
	if got := b.WindowUsed("thorn", "enemy"); got != 100 {
		t.Fatalf("window used = %d, want 100", got)
	}
	if got := b.Suppressed("thorn", "enemy"); got != 50 {
		t.Fatalf("suppressed = %d, want 50", got)
	}
}

func TestResetWindowClears(t *testing.T) {
	b := newBudget(t)
	registerUnit(t, b, "thorn", 1.0, 100)
	if _, err := b.Hit("thorn", "enemy", 60, 0); err != nil {
		t.Fatalf("first hit: %v", err)
	}
	if err := b.ResetWindow("thorn", "enemy"); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if got := b.WindowUsed("thorn", "enemy"); got != 0 {
		t.Fatalf("window used = %d, want 0", got)
	}
	result, err := b.Hit("thorn", "enemy", 60, 1)
	if err != nil {
		t.Fatalf("second hit: %v", err)
	}
	if result.Reflect != 60 {
		t.Fatalf("reflect = %d, want 60", result.Reflect)
	}
}

func TestSetCapChangesCeiling(t *testing.T) {
	b := newBudget(t)
	registerUnit(t, b, "thorn", 1.0, 100)
	if err := b.SetCap("thorn", 30); err != nil {
		t.Fatalf("set cap: %v", err)
	}
	result, err := b.Hit("thorn", "enemy", 50, 0)
	if err != nil {
		t.Fatalf("hit: %v", err)
	}
	if result.Reflect != 30 || result.Suppressed != 20 {
		t.Fatalf("result = %+v, want reflect 30 suppressed 20", result)
	}
}

func TestSetCapUnknownUnit(t *testing.T) {
	b := newBudget(t)
	if err := b.SetCap("ghost", 10); !errors.Is(err, impl.ErrUnknownUnit) {
		t.Fatalf("want ErrUnknownUnit, got %v", err)
	}
}

func TestRemoveUnit(t *testing.T) {
	b := newBudget(t)
	registerUnit(t, b, "thorn", 1.0, 100)
	if _, err := b.Hit("thorn", "enemy", 10, 0); err != nil {
		t.Fatalf("hit: %v", err)
	}
	if err := b.RemoveUnit("thorn"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := b.Hit("thorn", "enemy", 10, 0); !errors.Is(err, impl.ErrUnknownUnit) {
		t.Fatalf("want ErrUnknownUnit, got %v", err)
	}
}

func TestSnapshotRestore(t *testing.T) {
	b := newBudget(t)
	registerUnit(t, b, "thorn", 1.0, 100)
	if _, err := b.Hit("thorn", "enemy", 60, 0); err != nil {
		t.Fatalf("hit: %v", err)
	}
	snap, err := b.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := newBudget(t)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.WindowUsed("thorn", "enemy"); got != 60 {
		t.Fatalf("window used = %d, want 60", got)
	}
	if got := restored.Stats().Reflected; got != 60 {
		t.Fatalf("reflected = %d, want 60", got)
	}
}

func TestRestoreRejectsVersion(t *testing.T) {
	b := newBudget(t)
	if err := b.Restore(impl.ThornState{Version: 5}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot, got %v", err)
	}
}

func TestStatsCounters(t *testing.T) {
	b := newBudget(t)
	registerUnit(t, b, "first", 1.0, 100)
	registerUnit(t, b, "second", 0.5, 100)
	if _, err := b.Hit("first", "enemy", 60, 0); err != nil {
		t.Fatalf("first hit: %v", err)
	}
	if _, err := b.Hit("second", "enemy", 40, 0); err != nil {
		t.Fatalf("second hit: %v", err)
	}
	stats := b.Stats()
	if stats.Hits != 2 || stats.Reflected != 80 || stats.Suppressed != 0 || stats.Windows != 2 {
		t.Fatalf("stats = %+v, want hits 2 reflected 80 suppressed 0 windows 2", stats)
	}
}
