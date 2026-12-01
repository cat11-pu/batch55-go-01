package task

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	impl "gsb/batch55-go-game-10"
)

func newWarriorPool(t *testing.T) *impl.ResourcePool {
	t.Helper()
	p := impl.NewResourcePool()
	spec := impl.PoolSpec{Max: 100, RegenPerTick: 10, DecayFloor: 20, DecayPerTick: 30}
	if err := p.Register("warrior", spec); err != nil {
		t.Fatalf("register warrior: %v", err)
	}
	return p
}

func TestRegisterAndDuplicateUnit(t *testing.T) {
	p := impl.NewResourcePool()
	spec := impl.PoolSpec{Max: 100, RegenPerTick: 5, DecayFloor: 10, DecayPerTick: 20}
	if err := p.Register("warrior", spec); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := p.Register("warrior", spec); !errors.Is(err, impl.ErrDuplicateUnit) {
		t.Fatalf("duplicate: want ErrDuplicateUnit, got %v", err)
	}
	value, err := p.Value("warrior")
	if err != nil {
		t.Fatalf("value: %v", err)
	}
	if value != 0 {
		t.Fatalf("fresh pool: want 0, got %d", value)
	}
}

func TestRegisterRejectsInvalidSpec(t *testing.T) {
	p := impl.NewResourcePool()
	cases := []struct {
		unit string
		spec impl.PoolSpec
	}{
		{"", impl.PoolSpec{Max: 100}},
		{"a", impl.PoolSpec{Max: -1}},
		{"b", impl.PoolSpec{Max: 10, RegenPerTick: -1}},
		{"c", impl.PoolSpec{Max: 10, DecayPerTick: -1}},
		{"d", impl.PoolSpec{Max: 10, DecayFloor: 20}},
	}
	for _, c := range cases {
		if err := p.Register(c.unit, c.spec); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("unit %q: want ErrInvalidInput, got %v", c.unit, err)
		}
	}
}

func TestSpendSucceeds(t *testing.T) {
	p := newWarriorPool(t)
	if err := p.SetValue("warrior", 50); err != nil {
		t.Fatalf("set value: %v", err)
	}
	if err := p.Spend("warrior", 20); err != nil {
		t.Fatalf("spend: %v", err)
	}
	value, err := p.Value("warrior")
	if err != nil {
		t.Fatalf("value: %v", err)
	}
	if value != 30 {
		t.Fatalf("want 30, got %d", value)
	}
	stats, err := p.Stats("warrior")
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.SpentTotal != 20 {
		t.Fatalf("spent total: want 20, got %d", stats.SpentTotal)
	}
}

func TestSpendRejectsNonPositiveCost(t *testing.T) {
	p := newWarriorPool(t)
	if err := p.SetValue("warrior", 50); err != nil {
		t.Fatalf("set value: %v", err)
	}
	for _, cost := range []int{0, -3} {
		if err := p.Spend("warrior", cost); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("cost %d: want ErrInvalidInput, got %v", cost, err)
		}
	}
	value, err := p.Value("warrior")
	if err != nil || value != 50 {
		t.Fatalf("value after rejected spends: want 50, got %d err=%v", value, err)
	}
}

func TestSpendUnknownUnit(t *testing.T) {
	p := newWarriorPool(t)
	if err := p.Spend("ghost", 1); !errors.Is(err, impl.ErrUnknownUnit) {
		t.Fatalf("want ErrUnknownUnit, got %v", err)
	}
}

func TestTickCapsAtMax(t *testing.T) {
	p := newWarriorPool(t)
	if err := p.SetValue("warrior", 90); err != nil {
		t.Fatalf("set value: %v", err)
	}
	if err := p.Tick([]string{"warrior"}); err != nil {
		t.Fatalf("tick: %v", err)
	}
	value, err := p.Value("warrior")
	if err != nil || value != 100 {
		t.Fatalf("want 100, got %d err=%v", value, err)
	}
	stats, err := p.Stats("warrior")
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.RegenTotal != 10 {
		t.Fatalf("regen total: want 10, got %d", stats.RegenTotal)
	}
}

func TestTickUnknownUnitLeavesState(t *testing.T) {
	p := newWarriorPool(t)
	if err := p.SetValue("warrior", 50); err != nil {
		t.Fatalf("set value: %v", err)
	}
	if err := p.Tick([]string{"warrior", "ghost"}); !errors.Is(err, impl.ErrUnknownUnit) {
		t.Fatalf("want ErrUnknownUnit, got %v", err)
	}
	value, err := p.Value("warrior")
	if err != nil || value != 50 {
		t.Fatalf("batch must be all-or-nothing: want 50, got %d err=%v", value, err)
	}
}

func TestSetValueClampsAboveMax(t *testing.T) {
	p := newWarriorPool(t)
	if err := p.SetValue("warrior", 150); err != nil {
		t.Fatalf("set value: %v", err)
	}
	value, err := p.Value("warrior")
	if err != nil || value != 100 {
		t.Fatalf("want 100, got %d err=%v", value, err)
	}
}

func TestSetValueRejectsNegative(t *testing.T) {
	p := newWarriorPool(t)
	if err := p.SetValue("warrior", -1); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestSetMaxRejectsNegativeAndUnknownUnit(t *testing.T) {
	p := newWarriorPool(t)
	if err := p.SetMax("warrior", -5); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative max: want ErrInvalidInput, got %v", err)
	}
	if err := p.SetMax("ghost", 50); !errors.Is(err, impl.ErrUnknownUnit) {
		t.Fatalf("unknown unit: want ErrUnknownUnit, got %v", err)
	}
}

func TestStatsUnknownUnit(t *testing.T) {
	p := newWarriorPool(t)
	if _, err := p.Stats("ghost"); !errors.Is(err, impl.ErrUnknownUnit) {
		t.Fatalf("want ErrUnknownUnit, got %v", err)
	}
}

func TestConcurrentSpendSerialized(t *testing.T) {
	p := newWarriorPool(t)
	if err := p.SetValue("warrior", 10); err != nil {
		t.Fatalf("set value: %v", err)
	}
	var ok, failed int64
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := p.Spend("warrior", 1); err != nil {
				atomic.AddInt64(&failed, 1)
				return
			}
			atomic.AddInt64(&ok, 1)
		}()
	}
	wg.Wait()
	if ok != 10 || failed != 10 {
		t.Fatalf("want ok=10 failed=10, got ok=%d failed=%d", ok, failed)
	}
	value, err := p.Value("warrior")
	if err != nil || value != 0 {
		t.Fatalf("want 0, got %d err=%v", value, err)
	}
}

func TestLeaveCombatAppliesDecay(t *testing.T) {
	p := impl.NewResourcePool()
	spec := impl.PoolSpec{Max: 1000, RegenPerTick: 0, DecayFloor: 20, DecayPerTick: 30}
	if err := p.Register("mage", spec); err != nil {
		t.Fatalf("register mage: %v", err)
	}
	if err := p.SetValue("mage", 120); err != nil {
		t.Fatalf("set value: %v", err)
	}
	if err := p.LeaveCombat([]string{"mage"}); err != nil {
		t.Fatalf("leave combat: %v", err)
	}
	value, err := p.Value("mage")
	if err != nil || value != 90 {
		t.Fatalf("want 90, got %d err=%v", value, err)
	}
	stats, err := p.Stats("mage")
	if err != nil || stats.DecayTotal != 30 {
		t.Fatalf("decay total: want 30, got %d err=%v", stats.DecayTotal, err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	p := newWarriorPool(t)
	if err := p.SetValue("warrior", 70); err != nil {
		t.Fatalf("set value: %v", err)
	}
	if err := p.Spend("warrior", 40); err != nil {
		t.Fatalf("spend: %v", err)
	}
	snap := p.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version: want 1, got %d", snap.Version)
	}
	if len(snap.Units) != 1 || snap.Units[0].Unit != "warrior" {
		t.Fatalf("unexpected snapshot units: %+v", snap.Units)
	}
	q := impl.NewResourcePool()
	if err := q.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	value, err := q.Value("warrior")
	if err != nil || value != 30 {
		t.Fatalf("restored value: want 30, got %d err=%v", value, err)
	}
	stats, err := q.Stats("warrior")
	if err != nil || stats.SpentTotal != 40 || stats.Max != 100 {
		t.Fatalf("restored stats: %+v err=%v", stats, err)
	}
	if err := q.Register("warrior", impl.PoolSpec{Max: 1}); !errors.Is(err, impl.ErrDuplicateUnit) {
		t.Fatalf("restored registry must know warrior: got %v", err)
	}
}

func TestRestoreRejectsBadSnapshot(t *testing.T) {
	p := impl.NewResourcePool()
	if err := p.Restore(impl.PoolSnapshot{Version: 2}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("bad version: want ErrInvalidSnapshot, got %v", err)
	}
	if err := p.Restore(impl.PoolSnapshot{Version: 1, Units: []impl.PoolState{{Unit: "", Spec: impl.PoolSpec{Max: 10}}}}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("empty unit: want ErrInvalidSnapshot, got %v", err)
	}
	if err := p.Restore(impl.PoolSnapshot{Version: 1, Units: []impl.PoolState{{Unit: "a", Value: -1, Spec: impl.PoolSpec{Max: 10}}}}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("negative value: want ErrInvalidSnapshot, got %v", err)
	}
	if err := p.Restore(impl.PoolSnapshot{Version: 1, Units: []impl.PoolState{{Unit: "a", Value: 20, Spec: impl.PoolSpec{Max: 10}}}}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("value above max: want ErrInvalidSnapshot, got %v", err)
	}
}
