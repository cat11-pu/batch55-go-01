package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-vuln-22"
)

func pixConfig() impl.BudgetConfig {
	return impl.BudgetConfig{
		MaxFramePixels: 4_000_000,
		MaxFrames:      120,
		MaxTotalPixels: 8_000_000,
		RequestPixels:  5_000_000,
	}
}

func pixBudget(t *testing.T) *impl.PixelBudget {
	t.Helper()
	p := impl.NewPixelBudget(pixConfig())
	if err := p.RegisterFormat("jpeg", []int{1, 2, 4, 8}); err != nil {
		t.Fatalf("register jpeg: %v", err)
	}
	if err := p.RegisterFormat("png", []int{1}); err != nil {
		t.Fatalf("register png: %v", err)
	}
	return p
}

func TestRegisterFormatRejectsEmptyName(t *testing.T) {
	p := impl.NewPixelBudget(pixConfig())
	if err := p.RegisterFormat("  ", []int{1}); !errors.Is(err, impl.ErrInvalidFormat) {
		t.Fatalf("want ErrInvalidFormat, got %v", err)
	}
}

func TestRegisterFormatRequiresTierOne(t *testing.T) {
	p := impl.NewPixelBudget(pixConfig())
	for _, tiers := range [][]int{{2, 4}, {}, {1, 0}, {1, -2}} {
		if err := p.RegisterFormat("jpeg", tiers); !errors.Is(err, impl.ErrInvalidTier) {
			t.Fatalf("tiers %v: want ErrInvalidTier, got %v", tiers, err)
		}
	}
}

func TestRegisterFormatRejectsDuplicate(t *testing.T) {
	p := impl.NewPixelBudget(pixConfig())
	if err := p.RegisterFormat("jpeg", []int{1, 2}); err != nil {
		t.Fatalf("first: %v", err)
	}
	if err := p.RegisterFormat("JPEG", []int{1}); !errors.Is(err, impl.ErrFormatExists) {
		t.Fatalf("want ErrFormatExists, got %v", err)
	}
}

func TestRegisterFormatNormalizesTiers(t *testing.T) {
	p := impl.NewPixelBudget(pixConfig())
	if err := p.RegisterFormat(" JPEG ", []int{4, 1, 2, 2}); err != nil {
		t.Fatalf("register: %v", err)
	}
	st, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(st.Formats) != 1 || st.Formats[0].Name != "jpeg" {
		t.Fatalf("unexpected formats %+v", st.Formats)
	}
	if !reflect.DeepEqual(st.Formats[0].Tiers, []int{1, 2, 4}) {
		t.Fatalf("want tiers [1 2 4], got %v", st.Formats[0].Tiers)
	}
}

func TestPlanForRejectsInvalidDescriptor(t *testing.T) {
	p := pixBudget(t)
	bad := []impl.ImageDescriptor{
		{ID: "", Format: "jpeg", Width: 10, Height: 10, Frames: 1},
		{ID: "a", Format: "jpeg", Width: 0, Height: 10, Frames: 1},
		{ID: "a", Format: "jpeg", Width: 10, Height: 10, Frames: 0},
	}
	for i, d := range bad {
		if _, err := p.PlanFor(d); !errors.Is(err, impl.ErrInvalidDescriptor) {
			t.Fatalf("case %d: want ErrInvalidDescriptor, got %v", i, err)
		}
	}
}

func TestPlanForRejectsUnknownFormat(t *testing.T) {
	p := pixBudget(t)
	if _, err := p.PlanFor(impl.ImageDescriptor{ID: "a", Format: "webp", Width: 10, Height: 10, Frames: 1}); !errors.Is(err, impl.ErrUnknownFormat) {
		t.Fatalf("want ErrUnknownFormat, got %v", err)
	}
}

func TestPlanForRejectsFramePixels(t *testing.T) {
	p := impl.NewPixelBudget(impl.BudgetConfig{
		MaxFramePixels: 1_000_000,
		MaxFrames:      120,
		MaxTotalPixels: 8_000_000,
		RequestPixels:  9_000_000,
	})
	if err := p.RegisterFormat("jpeg", []int{1, 2, 4, 8}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := p.PlanFor(impl.ImageDescriptor{ID: "a", Format: "jpeg", Width: 4000, Height: 3000, Frames: 1}); !errors.Is(err, impl.ErrFramePixels) {
		t.Fatalf("want ErrFramePixels, got %v", err)
	}
}

func TestPlanForStillTierOne(t *testing.T) {
	p := pixBudget(t)
	plan, err := p.PlanFor(impl.ImageDescriptor{ID: "a", Format: "jpeg", Width: 1000, Height: 800, Frames: 1})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.Tier != 1 || plan.Width != 1000 || plan.Height != 800 || plan.Reserved != 800_000 {
		t.Fatalf("unexpected plan %+v", plan)
	}
}

func TestPlanForDoesNotReserve(t *testing.T) {
	p := pixBudget(t)
	if _, err := p.PlanFor(impl.ImageDescriptor{ID: "a", Format: "jpeg", Width: 1000, Height: 800, Frames: 1}); err != nil {
		t.Fatalf("plan: %v", err)
	}
	if used := p.BudgetUsed(); used != 0 {
		t.Fatalf("plan must not reserve, used=%d", used)
	}
}

func TestReserveBatchAccumulates(t *testing.T) {
	p := pixBudget(t)
	plans, err := p.ReserveBatch([]impl.ImageDescriptor{
		{ID: "a", Format: "jpeg", Width: 1000, Height: 800, Frames: 1},
		{ID: "b", Format: "png", Width: 1200, Height: 500, Frames: 1},
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if len(plans) != 2 {
		t.Fatalf("want 2 plans, got %d", len(plans))
	}
	if used := p.BudgetUsed(); used != 1_400_000 {
		t.Fatalf("want 1400000 used, got %d", used)
	}
	if left := p.Remaining(); left != 3_600_000 {
		t.Fatalf("want 3600000 remaining, got %d", left)
	}
}

func TestReserveBatchDuplicateIDIdempotent(t *testing.T) {
	p := pixBudget(t)
	desc := impl.ImageDescriptor{ID: "a", Format: "jpeg", Width: 1000, Height: 800, Frames: 1}
	plans, err := p.ReserveBatch([]impl.ImageDescriptor{desc, desc})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if len(plans) != 2 {
		t.Fatalf("want 2 plans, got %d", len(plans))
	}
	if used := p.BudgetUsed(); used != 800_000 {
		t.Fatalf("duplicate id must reserve once, used=%d", used)
	}
	if st := p.Stats(); st.Reservations != 1 {
		t.Fatalf("want 1 reservation, got %d", st.Reservations)
	}
}

func TestReserveBatchConflictOnSameID(t *testing.T) {
	p := pixBudget(t)
	if _, err := p.ReserveBatch([]impl.ImageDescriptor{{ID: "a", Format: "jpeg", Width: 1000, Height: 800, Frames: 1}}); err != nil {
		t.Fatalf("first reserve: %v", err)
	}
	_, err := p.ReserveBatch([]impl.ImageDescriptor{{ID: "a", Format: "jpeg", Width: 900, Height: 900, Frames: 1}})
	if !errors.Is(err, impl.ErrReservationConflict) {
		t.Fatalf("want ErrReservationConflict, got %v", err)
	}
	if used := p.BudgetUsed(); used != 800_000 {
		t.Fatalf("conflict must not change used, got %d", used)
	}
}

func TestReleaseBatchFrees(t *testing.T) {
	p := pixBudget(t)
	if _, err := p.ReserveBatch([]impl.ImageDescriptor{
		{ID: "a", Format: "jpeg", Width: 1000, Height: 800, Frames: 1},
		{ID: "b", Format: "png", Width: 1200, Height: 500, Frames: 1},
	}); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if n := p.ReleaseBatch([]string{"a", "missing"}); n != 1 {
		t.Fatalf("want 1 released, got %d", n)
	}
	if used := p.BudgetUsed(); used != 600_000 {
		t.Fatalf("want 600000 used, got %d", used)
	}
	if n := p.ReleaseBatch([]string{"a"}); n != 0 {
		t.Fatalf("second release must be 0, got %d", n)
	}
	if st := p.Stats(); st.Released != 1 {
		t.Fatalf("want 1 released stat, got %+v", st)
	}
}

func TestExplainUnknownAndKnown(t *testing.T) {
	p := pixBudget(t)
	if _, err := p.Explain("missing"); !errors.Is(err, impl.ErrUnknownReservation) {
		t.Fatalf("want ErrUnknownReservation, got %v", err)
	}
	if _, err := p.ReserveBatch([]impl.ImageDescriptor{{ID: "a", Format: "jpeg", Width: 1000, Height: 800, Frames: 1}}); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	plan, err := p.Explain("a")
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	if plan.Reserved != 800_000 || plan.Tier != 1 {
		t.Fatalf("unexpected plan %+v", plan)
	}
}

func TestSnapshotRestoreAndVersionGuard(t *testing.T) {
	p := pixBudget(t)
	if _, err := p.ReserveBatch([]impl.ImageDescriptor{{ID: "a", Format: "jpeg", Width: 1000, Height: 800, Frames: 1}}); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	st, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if st.Version != 1 {
		t.Fatalf("want version 1, got %d", st.Version)
	}
	other := impl.NewPixelBudget(pixConfig())
	if err := other.Restore(st); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !reflect.DeepEqual(other.Stats(), p.Stats()) {
		t.Fatalf("stats mismatch: %+v vs %+v", other.Stats(), p.Stats())
	}
	if err := other.Restore(impl.PixelState{Version: 2}); !errors.Is(err, impl.ErrStateMismatch) {
		t.Fatalf("want ErrStateMismatch, got %v", err)
	}
}
