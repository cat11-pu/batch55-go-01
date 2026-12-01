package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch55-go-game-02"
)

func newCurve(t *testing.T, thresholds []int, percent int) *impl.LevelCurve {
	t.Helper()
	c, err := impl.NewLevelCurve(impl.CurveConfig{Thresholds: thresholds, OverflowPercent: percent})
	if err != nil {
		t.Fatalf("new curve: %v", err)
	}
	return c
}

func addXP(t *testing.T, c *impl.LevelCurve, amount int) impl.AddResult {
	t.Helper()
	result, err := c.AddXP(amount)
	if err != nil {
		t.Fatalf("add %d xp: %v", amount, err)
	}
	return result
}

func TestNewValidatesConfig(t *testing.T) {
	bad := []impl.CurveConfig{
		{Thresholds: nil, OverflowPercent: 10},
		{Thresholds: []int{}, OverflowPercent: 10},
		{Thresholds: []int{100, 0}, OverflowPercent: 10},
		{Thresholds: []int{-5}, OverflowPercent: 10},
		{Thresholds: []int{100}, OverflowPercent: -1},
		{Thresholds: []int{100}, OverflowPercent: 101},
	}
	for _, cfg := range bad {
		if _, err := impl.NewLevelCurve(cfg); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("cfg %+v: want ErrInvalidConfig, got %v", cfg, err)
		}
	}
	c := newCurve(t, []int{100, 200, 300}, 10)
	if c.MaxLevel() != 4 || c.OverflowPercent() != 10 {
		t.Fatalf("max level=%d percent=%d", c.MaxLevel(), c.OverflowPercent())
	}
	table := c.Thresholds()
	if len(table) != 3 || table[0] != 100 || table[1] != 200 || table[2] != 300 {
		t.Fatalf("thresholds: %v", table)
	}
	table[0] = 1
	if c.Thresholds()[0] != 100 {
		t.Fatal("Thresholds must return a copy")
	}
}

func TestInitialState(t *testing.T) {
	c := newCurve(t, []int{100, 200}, 10)
	if c.Level() != 1 || c.Remainder() != 0 || c.TotalXP() != 0 || c.Overflow() != 0 {
		t.Fatalf("fresh state: level=%d remainder=%d total=%d overflow=%d", c.Level(), c.Remainder(), c.TotalXP(), c.Overflow())
	}
	remainder, need := c.Progress()
	if remainder != 0 || need != 100 {
		t.Fatalf("progress: %d/%d", remainder, need)
	}
	if len(c.Events()) != 0 || len(c.PendingEvents()) != 0 {
		t.Fatalf("fresh events: %+v %+v", c.Events(), c.PendingEvents())
	}
}

func TestAddXPBelowThreshold(t *testing.T) {
	c := newCurve(t, []int{100, 200}, 10)
	result := addXP(t, c, 40)
	if result.Applied != 40 || result.Level != 1 || result.Remainder != 40 || result.OverflowGained != 0 {
		t.Fatalf("result: %+v", result)
	}
	if len(result.Events) != 0 {
		t.Fatalf("no level up expected: %+v", result.Events)
	}
	if c.Level() != 1 || c.Remainder() != 40 || c.TotalXP() != 40 {
		t.Fatalf("state: level=%d remainder=%d total=%d", c.Level(), c.Remainder(), c.TotalXP())
	}
	remainder, need := c.Progress()
	if remainder != 40 || need != 100 {
		t.Fatalf("progress: %d/%d", remainder, need)
	}
}

func TestAddXPExactlyReachesLevel(t *testing.T) {
	c := newCurve(t, []int{100, 200}, 10)
	result := addXP(t, c, 100)
	if result.Level != 2 || result.Remainder != 0 || len(result.Events) != 1 {
		t.Fatalf("result: %+v", result)
	}
	ev := result.Events[0]
	if ev.FromLevel != 1 || ev.ToLevel != 2 || ev.Consumed != 100 {
		t.Fatalf("event: %+v", ev)
	}
	if c.Level() != 2 || c.Remainder() != 0 {
		t.Fatalf("state: level=%d remainder=%d", c.Level(), c.Remainder())
	}
	if len(c.PendingEvents()) != 1 {
		t.Fatalf("pending events: %+v", c.PendingEvents())
	}
	remainder, need := c.Progress()
	if remainder != 0 || need != 200 {
		t.Fatalf("progress: %d/%d", remainder, need)
	}
}

func TestAddXPCarriesIntoLevel(t *testing.T) {
	c := newCurve(t, []int{100, 200}, 10)
	addXP(t, c, 50)
	result := addXP(t, c, 100)
	if result.Level != 2 || result.Remainder != 50 {
		t.Fatalf("result: %+v", result)
	}
	if len(result.Events) != 1 || result.Events[0].Consumed != 50 {
		t.Fatalf("carry event: %+v", result.Events)
	}
	if c.TotalXP() != 150 || c.Remainder() != 50 {
		t.Fatalf("state: total=%d remainder=%d", c.TotalXP(), c.Remainder())
	}
}

func TestAddXPRejectsNonPositive(t *testing.T) {
	c := newCurve(t, []int{100, 200}, 10)
	for _, amount := range []int{0, -5} {
		if _, err := c.AddXP(amount); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("amount %d: want ErrInvalidInput, got %v", amount, err)
		}
	}
	addXP(t, c, 30)
	if _, err := c.AddXP(0); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("zero after gain: want ErrInvalidInput, got %v", err)
	}
	if c.Remainder() != 30 || c.TotalXP() != 30 {
		t.Fatalf("rejected add must not change state: remainder=%d total=%d", c.Remainder(), c.TotalXP())
	}
}

func TestEventsAndDrain(t *testing.T) {
	c := newCurve(t, []int{100, 200}, 10)
	addXP(t, c, 100)
	addXP(t, c, 200)
	events := c.Events()
	if len(events) != 2 {
		t.Fatalf("events: want 2, got %+v", events)
	}
	if events[0].FromLevel != 1 || events[0].ToLevel != 2 || events[1].FromLevel != 2 || events[1].ToLevel != 3 {
		t.Fatalf("events order: %+v", events)
	}
	if len(c.PendingEvents()) != 2 {
		t.Fatalf("pending: %+v", c.PendingEvents())
	}
	drained := c.DrainEvents()
	if len(drained) != 2 {
		t.Fatalf("drain: %+v", drained)
	}
	if len(c.PendingEvents()) != 0 {
		t.Fatalf("pending after drain: %+v", c.PendingEvents())
	}
	if len(c.Events()) != 2 {
		t.Fatalf("history must survive drain: %+v", c.Events())
	}
	if len(c.DrainEvents()) != 0 {
		t.Fatalf("second drain must be empty")
	}
	drained[0].FromLevel = 99
	if c.Events()[0].FromLevel != 1 {
		t.Fatal("Events must return a copy")
	}
}

func TestDeductXPWithinRemainder(t *testing.T) {
	c := newCurve(t, []int{100, 200}, 10)
	addXP(t, c, 40)
	result, err := c.DeductXP(15)
	if err != nil {
		t.Fatalf("deduct: %v", err)
	}
	if result.Deducted != 15 || result.Level != 1 || result.Remainder != 25 {
		t.Fatalf("result: %+v", result)
	}
	if c.Remainder() != 25 || c.TotalXP() != 40 {
		t.Fatalf("state: remainder=%d total=%d", c.Remainder(), c.TotalXP())
	}
}

func TestDeductXPDropsLevel(t *testing.T) {
	c := newCurve(t, []int{100, 200}, 10)
	addXP(t, c, 120)
	result, err := c.DeductXP(50)
	if err != nil {
		t.Fatalf("deduct: %v", err)
	}
	if result.Deducted != 50 || result.Level != 1 || result.Remainder != 70 {
		t.Fatalf("result: %+v", result)
	}
	if c.Level() != 1 || c.Remainder() != 70 {
		t.Fatalf("state: level=%d remainder=%d", c.Level(), c.Remainder())
	}
}

func TestDeductXPClampsAtLevelOne(t *testing.T) {
	c := newCurve(t, []int{100, 200}, 10)
	addXP(t, c, 100)
	result, err := c.DeductXP(500)
	if err != nil {
		t.Fatalf("deduct: %v", err)
	}
	if result.Deducted != 100 || result.Level != 1 || result.Remainder != 0 {
		t.Fatalf("result: %+v", result)
	}
	if c.Level() != 1 || c.Remainder() != 0 {
		t.Fatalf("state: level=%d remainder=%d", c.Level(), c.Remainder())
	}
}

func TestDeductRejectsNonPositive(t *testing.T) {
	c := newCurve(t, []int{100, 200}, 10)
	addXP(t, c, 40)
	for _, amount := range []int{0, -2} {
		if _, err := c.DeductXP(amount); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("amount %d: want ErrInvalidInput, got %v", amount, err)
		}
	}
	if c.Remainder() != 40 {
		t.Fatalf("rejected deduct must not change state: %d", c.Remainder())
	}
}

func TestProgressAtMaxLevel(t *testing.T) {
	c := newCurve(t, []int{100, 200}, 10)
	addXP(t, c, 100)
	addXP(t, c, 200)
	if c.Level() != 3 || c.MaxLevel() != 3 {
		t.Fatalf("level=%d max=%d", c.Level(), c.MaxLevel())
	}
	remainder, need := c.Progress()
	if remainder != 0 || need != 0 {
		t.Fatalf("progress at max: %d/%d", remainder, need)
	}
	if c.Remainder() != 0 || c.TotalXP() != 300 || c.Overflow() != 0 {
		t.Fatalf("state: remainder=%d total=%d overflow=%d", c.Remainder(), c.TotalXP(), c.Overflow())
	}
}

func TestSetThresholds(t *testing.T) {
	c := newCurve(t, []int{100, 200}, 10)
	addXP(t, c, 40)
	if err := c.SetThresholds([]int{0, 200}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero threshold: want ErrInvalidConfig, got %v", err)
	}
	if err := c.SetThresholds([]int{30, 200, 300}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("threshold below remainder: want ErrInvalidConfig, got %v", err)
	}
	if c.MaxLevel() != 3 || c.Remainder() != 40 {
		t.Fatalf("rejected SetThresholds must not change state: max=%d remainder=%d", c.MaxLevel(), c.Remainder())
	}
	if err := c.SetThresholds([]int{50, 250, 400}); err != nil {
		t.Fatalf("SetThresholds: %v", err)
	}
	if c.MaxLevel() != 4 {
		t.Fatalf("max level after raise: want 4, got %d", c.MaxLevel())
	}
	remainder, need := c.Progress()
	if remainder != 40 || need != 50 {
		t.Fatalf("progress after raise: %d/%d", remainder, need)
	}
}

func TestSnapshotRestore(t *testing.T) {
	c := newCurve(t, []int{100, 200, 300}, 10)
	addXP(t, c, 100)
	addXP(t, c, 30)
	c.DrainEvents()
	snap := c.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("version: want 1, got %d", snap.Version)
	}
	r := newCurve(t, []int{100, 200, 300}, 10)
	if err := r.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if r.Level() != 2 || r.Remainder() != 30 || r.TotalXP() != 130 {
		t.Fatalf("restored state: level=%d remainder=%d total=%d", r.Level(), r.Remainder(), r.TotalXP())
	}
	if len(r.Events()) != 1 || r.Events()[0].Consumed != 100 {
		t.Fatalf("restored events: %+v", r.Events())
	}
	if len(r.PendingEvents()) != 0 {
		t.Fatalf("restored pending must be empty: %+v", r.PendingEvents())
	}
	remainder, need := r.Progress()
	if remainder != 30 || need != 200 {
		t.Fatalf("restored progress: %d/%d", remainder, need)
	}
	if err := r.Restore(impl.LevelSnapshot{Version: 2}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("bad version: want ErrInvalidSnapshot, got %v", err)
	}
	if err := r.Restore(impl.LevelSnapshot{Version: 1, State: impl.LevelState{Level: 0}}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("zero level: want ErrInvalidSnapshot, got %v", err)
	}
	over := impl.LevelSnapshot{Version: 1, State: impl.LevelState{Level: 2, Remainder: 500}}
	if err := r.Restore(over); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("remainder above threshold: want ErrInvalidSnapshot, got %v", err)
	}
	badEvent := impl.LevelSnapshot{Version: 1, State: impl.LevelState{
		Level:  1,
		Events: []impl.LevelUpEvent{{FromLevel: 1, ToLevel: 3, Consumed: 10}},
	}}
	if err := r.Restore(badEvent); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("non consecutive event: want ErrInvalidSnapshot, got %v", err)
	}
	if r.Level() != 2 || r.Remainder() != 30 || r.TotalXP() != 130 {
		t.Fatalf("failed restore must keep state: level=%d remainder=%d total=%d", r.Level(), r.Remainder(), r.TotalXP())
	}
}

func TestConcurrentAdds(t *testing.T) {
	c := newCurve(t, []int{100000}, 0)
	const workers, perWorker = 8, 100
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				if _, err := c.AddXP(1); err != nil {
					t.Errorf("add: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
	if c.Level() != 1 || c.Remainder() != workers*perWorker || c.TotalXP() != int64(workers*perWorker) {
		t.Fatalf("state: level=%d remainder=%d total=%d", c.Level(), c.Remainder(), c.TotalXP())
	}
	if len(c.Events()) != 0 {
		t.Fatalf("no level up expected: %+v", c.Events())
	}
}
