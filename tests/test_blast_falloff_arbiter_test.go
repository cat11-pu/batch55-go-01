package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-game-23"
)

func newWave(t *testing.T, base int64, friendlyFire bool) *impl.BlastWave {
	t.Helper()
	return impl.NewBlastWave(impl.BlastConfig{BaseDamage: base, FriendlyFire: friendlyFire})
}

func registerBlast(t *testing.T, w *impl.BlastWave, id string, radius float64) {
	t.Helper()
	if err := w.RegisterBlast(id, "hero", "blue", impl.Vec3{}, radius); err != nil {
		t.Fatalf("register blast %s: %v", id, err)
	}
}

func TestRegisterBlastStores(t *testing.T) {
	w := newWave(t, 100, false)
	registerBlast(t, w, "b1", 10)
	if got := w.Stats().Blasts; got != 1 {
		t.Fatalf("blasts = %d, want 1", got)
	}
}

func TestRegisterBlastRejectsDuplicate(t *testing.T) {
	w := newWave(t, 100, false)
	registerBlast(t, w, "b1", 10)
	if err := w.RegisterBlast("b1", "hero", "blue", impl.Vec3{}, 10); !errors.Is(err, impl.ErrDuplicateBlast) {
		t.Fatalf("want ErrDuplicateBlast, got %v", err)
	}
}

func TestRegisterBlastRejectsBadRadius(t *testing.T) {
	w := newWave(t, 100, false)
	if err := w.RegisterBlast("b1", "hero", "blue", impl.Vec3{}, 0); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("zero radius: want ErrInvalidInput, got %v", err)
	}
	if err := w.RegisterBlast("", "hero", "blue", impl.Vec3{}, 10); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty id: want ErrInvalidInput, got %v", err)
	}
}

func TestAddTargetUnknownBlast(t *testing.T) {
	w := newWave(t, 100, false)
	err := w.AddTarget("missing", "u1", "red", impl.Vec3{}, 0)
	if !errors.Is(err, impl.ErrUnknownBlast) {
		t.Fatalf("want ErrUnknownBlast, got %v", err)
	}
}

func TestAddTargetRejectsDuplicate(t *testing.T) {
	w := newWave(t, 100, false)
	registerBlast(t, w, "b1", 10)
	if err := w.AddTarget("b1", "u1", "red", impl.Vec3{}, 0); err != nil {
		t.Fatalf("first target: %v", err)
	}
	err := w.AddTarget("b1", "u1", "red", impl.Vec3{X: 1}, 0)
	if !errors.Is(err, impl.ErrDuplicateTarget) {
		t.Fatalf("want ErrDuplicateTarget, got %v", err)
	}
}

func TestAddBlockerUnknownBlast(t *testing.T) {
	w := newWave(t, 100, false)
	plane := impl.BlastPlane{Normal: impl.Vec3{X: 1}, Offset: 2}
	if err := w.AddBlocker("missing", plane); !errors.Is(err, impl.ErrUnknownBlast) {
		t.Fatalf("want ErrUnknownBlast, got %v", err)
	}
}

func TestResolveFullDamageAtCenter(t *testing.T) {
	w := newWave(t, 100, false)
	registerBlast(t, w, "b1", 10)
	if err := w.AddTarget("b1", "u1", "red", impl.Vec3{}, 0); err != nil {
		t.Fatalf("add target: %v", err)
	}
	report, err := w.Resolve("b1")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if report.Affected != 1 || len(report.Entries) != 1 {
		t.Fatalf("report = %+v, want one affected entry", report)
	}
	entry := report.Entries[0]
	if entry.Coeff != 100 || entry.Damage != 100 || entry.Distance != 0 {
		t.Fatalf("entry = %+v, want coeff 100 damage 100 distance 0", entry)
	}
	if report.TotalDamage != 100 {
		t.Fatalf("total damage = %d, want 100", report.TotalDamage)
	}
}

func TestResolveFalloffAtDistance(t *testing.T) {
	w := newWave(t, 100, false)
	registerBlast(t, w, "b1", 10)
	if err := w.AddTarget("b1", "u1", "red", impl.Vec3{X: 10}, 0); err != nil {
		t.Fatalf("add target: %v", err)
	}
	report, err := w.Resolve("b1")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(report.Entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(report.Entries))
	}
	entry := report.Entries[0]
	if entry.Distance != 10 || entry.Coeff != 50 || entry.Damage != 50 {
		t.Fatalf("entry = %+v, want distance 10 coeff 50 damage 50", entry)
	}
}

func TestFalloffBoundaries(t *testing.T) {
	w := newWave(t, 100, false)
	cases := []struct {
		distance int64
		want     int
	}{
		{0, 100},
		{5, 100},
		{6, 90},
		{10, 50},
		{15, 0},
		{20, 0},
	}
	for _, tc := range cases {
		if got := w.Falloff(tc.distance); got != tc.want {
			t.Fatalf("falloff(%d) = %d, want %d", tc.distance, got, tc.want)
		}
	}
}

func TestResolveExcludesOutOfRange(t *testing.T) {
	w := newWave(t, 100, false)
	registerBlast(t, w, "b1", 10)
	if err := w.AddTarget("b1", "u1", "red", impl.Vec3{X: 20}, 0); err != nil {
		t.Fatalf("add target: %v", err)
	}
	report, err := w.Resolve("b1")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if report.Affected != 0 || len(report.Entries) != 0 {
		t.Fatalf("report = %+v, want no affected target", report)
	}
}

func TestResolveFriendlyFire(t *testing.T) {
	off := newWave(t, 100, false)
	registerBlast(t, off, "b1", 10)
	if err := off.AddTarget("b1", "u1", "blue", impl.Vec3{}, 0); err != nil {
		t.Fatalf("add target: %v", err)
	}
	report, err := off.Resolve("b1")
	if err != nil {
		t.Fatalf("resolve off: %v", err)
	}
	if report.Affected != 0 || len(report.Entries) != 0 {
		t.Fatalf("friendly fire off report = %+v, want skipped", report)
	}
	on := newWave(t, 100, true)
	registerBlast(t, on, "b1", 10)
	if err := on.AddTarget("b1", "u1", "blue", impl.Vec3{}, 0); err != nil {
		t.Fatalf("add target: %v", err)
	}
	report, err = on.Resolve("b1")
	if err != nil {
		t.Fatalf("resolve on: %v", err)
	}
	if report.Affected != 1 || len(report.Entries) != 1 {
		t.Fatalf("friendly fire on report = %+v, want one entry", report)
	}
}

func TestResolveTwiceRejects(t *testing.T) {
	w := newWave(t, 100, false)
	registerBlast(t, w, "b1", 10)
	if err := w.AddTarget("b1", "u1", "red", impl.Vec3{}, 0); err != nil {
		t.Fatalf("add target: %v", err)
	}
	if _, err := w.Resolve("b1"); err != nil {
		t.Fatalf("first resolve: %v", err)
	}
	if _, err := w.Resolve("b1"); !errors.Is(err, impl.ErrAlreadyResolved) {
		t.Fatalf("want ErrAlreadyResolved, got %v", err)
	}
}

func TestRemoveTarget(t *testing.T) {
	w := newWave(t, 100, false)
	registerBlast(t, w, "b1", 10)
	if err := w.AddTarget("b1", "u1", "red", impl.Vec3{}, 0); err != nil {
		t.Fatalf("add target: %v", err)
	}
	if err := w.RemoveTarget("b1", "u1"); err != nil {
		t.Fatalf("remove target: %v", err)
	}
	report, err := w.Resolve("b1")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if report.Affected != 0 {
		t.Fatalf("affected = %d, want 0", report.Affected)
	}
}

func TestSnapshotRestore(t *testing.T) {
	w := newWave(t, 100, false)
	registerBlast(t, w, "b1", 10)
	if err := w.AddTarget("b1", "u1", "red", impl.Vec3{}, 0); err != nil {
		t.Fatalf("add target: %v", err)
	}
	snap, err := w.Snapshot("b1")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := newWave(t, 100, false)
	if err := restored.Restore("b1", snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	report, err := restored.Resolve("b1")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if report.Affected != 1 || report.TotalDamage != 100 {
		t.Fatalf("report = %+v, want affected 1 damage 100", report)
	}
}

func TestRestoreRejectsVersion(t *testing.T) {
	w := newWave(t, 100, false)
	if err := w.Restore("b1", impl.BlastState{Version: 9, BlastID: "b1", Radius: 10}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot, got %v", err)
	}
}
