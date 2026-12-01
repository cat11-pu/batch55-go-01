package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-game-17"
)

func newShield(t *testing.T, maxLayers int) *impl.ShieldLayers {
	t.Helper()
	s := impl.NewShieldLayers(impl.ShieldConfig{MaxLayers: maxLayers})
	if s == nil {
		t.Fatal("new shield ledger returned nil")
	}
	if err := s.Register("t1"); err != nil {
		t.Fatalf("register t1: %v", err)
	}
	return s
}

func TestLayerLimitIsEnforced(t *testing.T) {
	s := newShield(t, 2)
	if err := s.Add("t1", "a", 10, 1000, 0); err != nil {
		t.Fatalf("add first layer: %v", err)
	}
	if err := s.Add("t1", "b", 20, 1000, 0); err != nil {
		t.Fatalf("add second layer: %v", err)
	}
	if err := s.Add("t1", "c", 30, 1000, 0); !errors.Is(err, impl.ErrLayerLimit) {
		t.Fatalf("want ErrLayerLimit for the third layer, got %v", err)
	}
}

func TestRegisterRejectsDuplicateTarget(t *testing.T) {
	s := impl.NewShieldLayers(impl.ShieldConfig{MaxLayers: 4})
	if err := s.Register("t1"); err != nil {
		t.Fatalf("first register: %v", err)
	}
	if err := s.Register("t1"); !errors.Is(err, impl.ErrDuplicateTarget) {
		t.Fatalf("want ErrDuplicateTarget, got %v", err)
	}
}

func TestAddRequiresRegisteredTarget(t *testing.T) {
	s := impl.NewShieldLayers(impl.ShieldConfig{MaxLayers: 4})
	if err := s.Add("nope", "a", 10, 1000, 0); !errors.Is(err, impl.ErrUnknownTarget) {
		t.Fatalf("want ErrUnknownTarget, got %v", err)
	}
}

func TestAddRejectsNonPositiveAmount(t *testing.T) {
	s := newShield(t, 4)
	if err := s.Add("t1", "a", 0, 1000, 0); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for zero amount, got %v", err)
	}
}

func TestAddRejectsExpiredLayer(t *testing.T) {
	s := newShield(t, 4)
	if err := s.Add("t1", "a", 10, 5, 10); !errors.Is(err, impl.ErrExpired) {
		t.Fatalf("want ErrExpired for expireAt before now, got %v", err)
	}
}

func TestRemainingSumsLayers(t *testing.T) {
	s := newShield(t, 4)
	if err := s.Add("t1", "a", 50, 100, 0); err != nil {
		t.Fatalf("add a: %v", err)
	}
	if err := s.Add("t1", "b", 80, 200, 0); err != nil {
		t.Fatalf("add b: %v", err)
	}
	if got := s.Remaining("t1"); got != 130 {
		t.Fatalf("remaining: want 130, got %d", got)
	}
}

func TestLayersSortedByExpiry(t *testing.T) {
	s := newShield(t, 4)
	if err := s.Add("t1", "b", 10, 200, 0); err != nil {
		t.Fatalf("add b: %v", err)
	}
	if err := s.Add("t1", "a", 20, 100, 0); err != nil {
		t.Fatalf("add a: %v", err)
	}
	layers := s.Layers("t1")
	if len(layers) != 2 {
		t.Fatalf("layers: want 2, got %d", len(layers))
	}
	if layers[0].Source != "a" || layers[1].Source != "b" {
		t.Fatalf("layers must be ordered by expiry, got %+v", layers)
	}
}

func TestAbsorbPartialKeepsRemainder(t *testing.T) {
	s := newShield(t, 4)
	if err := s.Add("t1", "a", 50, 1000, 0); err != nil {
		t.Fatalf("add a: %v", err)
	}
	res, err := s.Absorb("t1", 20, 0)
	if err != nil {
		t.Fatalf("absorb: %v", err)
	}
	if res.Absorbed != 20 || res.Overflow != 0 {
		t.Fatalf("want absorbed 20 overflow 0, got %+v", res)
	}
	if len(res.Consumed) != 1 || res.Consumed[0].Source != "a" || res.Consumed[0].Amount != 20 {
		t.Fatalf("consumed: %+v", res.Consumed)
	}
	if got := s.Remaining("t1"); got != 30 {
		t.Fatalf("remaining: want 30, got %d", got)
	}
}

func TestAbsorbStopsAtCurrentLayer(t *testing.T) {
	s := newShield(t, 4)
	if err := s.Add("t1", "a", 50, 100, 0); err != nil {
		t.Fatalf("add a: %v", err)
	}
	if err := s.Add("t1", "b", 80, 200, 0); err != nil {
		t.Fatalf("add b: %v", err)
	}
	res, err := s.Absorb("t1", 20, 0)
	if err != nil {
		t.Fatalf("absorb: %v", err)
	}
	if res.Absorbed != 20 || res.Overflow != 0 {
		t.Fatalf("want absorbed 20 overflow 0, got %+v", res)
	}
	if len(res.Consumed) != 1 || res.Consumed[0].Source != "a" {
		t.Fatalf("damage must stay on the first layer, got %+v", res.Consumed)
	}
	if got := s.Remaining("t1"); got != 110 {
		t.Fatalf("remaining: want 110, got %d", got)
	}
}

func TestAbsorbOverflowBeyondTotal(t *testing.T) {
	s := newShield(t, 4)
	if err := s.Add("t1", "a", 30, 1000, 0); err != nil {
		t.Fatalf("add a: %v", err)
	}
	res, err := s.Absorb("t1", 100, 0)
	if err != nil {
		t.Fatalf("absorb: %v", err)
	}
	if res.Absorbed != 30 || res.Overflow != 70 {
		t.Fatalf("want absorbed 30 overflow 70, got %+v", res)
	}
	if got := s.Remaining("t1"); got != 0 {
		t.Fatalf("remaining: want 0, got %d", got)
	}
}

func TestAbsorbZeroDamage(t *testing.T) {
	s := newShield(t, 4)
	if err := s.Add("t1", "a", 30, 1000, 0); err != nil {
		t.Fatalf("add a: %v", err)
	}
	res, err := s.Absorb("t1", 0, 0)
	if err != nil {
		t.Fatalf("absorb: %v", err)
	}
	if res.Absorbed != 0 || res.Overflow != 0 || len(res.Consumed) != 0 {
		t.Fatalf("zero damage must consume nothing, got %+v", res)
	}
	if got := s.Remaining("t1"); got != 30 {
		t.Fatalf("remaining: want 30, got %d", got)
	}
}

func TestPurgeRemovesExpiredLayers(t *testing.T) {
	s := newShield(t, 4)
	if err := s.Add("t1", "a", 30, 100, 0); err != nil {
		t.Fatalf("add a: %v", err)
	}
	if err := s.Add("t1", "b", 80, 300, 0); err != nil {
		t.Fatalf("add b: %v", err)
	}
	if got := s.Purge(101); got != 1 {
		t.Fatalf("purged: want 1, got %d", got)
	}
	if got := s.Remaining("t1"); got != 80 {
		t.Fatalf("remaining: want 80, got %d", got)
	}
}

func TestRemoveSourceRemovesAllLayers(t *testing.T) {
	s := newShield(t, 4)
	if err := s.Add("t1", "s1", 10, 100, 0); err != nil {
		t.Fatalf("add first: %v", err)
	}
	if err := s.Add("t1", "s1", 20, 200, 0); err != nil {
		t.Fatalf("add second: %v", err)
	}
	if got := s.RemoveSource("t1", "s1"); got != 2 {
		t.Fatalf("removed: want 2, got %d", got)
	}
	if got := s.Remaining("t1"); got != 0 {
		t.Fatalf("remaining: want 0, got %d", got)
	}
}

func TestSnapshotRestorePreservesOrder(t *testing.T) {
	s := newShield(t, 4)
	if err := s.Add("t1", "s1", 10, 300, 0); err != nil {
		t.Fatalf("add s1: %v", err)
	}
	if err := s.Add("t1", "s2", 20, 100, 0); err != nil {
		t.Fatalf("add s2: %v", err)
	}
	if err := s.Add("t1", "s3", 30, 200, 0); err != nil {
		t.Fatalf("add s3: %v", err)
	}
	rows, err := s.Snapshot("t1")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(rows) != 3 || rows[0].Source != "s2" || rows[1].Source != "s3" || rows[2].Source != "s1" {
		t.Fatalf("snapshot rows must be in consumption order, got %+v", rows)
	}
	s.RemoveSource("t1", "s1")
	s.RemoveSource("t1", "s2")
	s.RemoveSource("t1", "s3")
	if err := s.Restore("t1", rows); err != nil {
		t.Fatalf("restore: %v", err)
	}
	layers := s.Layers("t1")
	if len(layers) != 3 {
		t.Fatalf("layers after restore: want 3, got %d", len(layers))
	}
	for i := range rows {
		if layers[i].Source != rows[i].Source || layers[i].Amount != rows[i].Amount || layers[i].ExpireAt != rows[i].ExpireAt || layers[i].Seq != rows[i].Seq {
			t.Fatalf("layer %d not restored in order: want %+v got %+v", i, rows[i], layers[i])
		}
	}
}

func TestRestoreRejectsBadRows(t *testing.T) {
	s := newShield(t, 4)
	badAmount := []impl.ShieldRow{{Source: "a", Amount: 0, ExpireAt: 100, Seq: 0}}
	if err := s.Restore("t1", badAmount); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot for zero amount, got %v", err)
	}
	badSeq := []impl.ShieldRow{
		{Source: "a", Amount: 10, ExpireAt: 100, Seq: 1},
		{Source: "b", Amount: 10, ExpireAt: 200, Seq: 1},
	}
	if err := s.Restore("t1", badSeq); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot for duplicate seq, got %v", err)
	}
}
