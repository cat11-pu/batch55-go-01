package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-game-09"
)

func newArbiter(t *testing.T) *impl.ControlArbiter {
	t.Helper()
	a, err := impl.NewControlArbiter(impl.ControlConfig{
		StunBase:    80,
		RootBase:    80,
		FearBase:    60,
		WindowTicks: 150,
	})
	if err != nil {
		t.Fatalf("new arbiter: %v", err)
	}
	return a
}

func submitAll(t *testing.T, a *impl.ControlArbiter, events ...impl.ControlEvent) []impl.ControlResult {
	t.Helper()
	res, err := a.Submit(events)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	return res
}

func TestSingleStunUsesBaseDuration(t *testing.T) {
	a := newArbiter(t)
	res := submitAll(t, a, impl.ControlEvent{Tick: 0, Seq: 1, Target: "mage", Category: impl.ControlStun})
	if len(res) != 1 {
		t.Fatalf("want 1 result, got %d", len(res))
	}
	r := res[0]
	if r.Tier != 1 || r.Duration != 80 || r.ExpireTick != 80 || r.Ignored {
		t.Fatalf("want tier1 duration80 expire80, got %+v", r)
	}
}

func TestRootAndFearUseOwnBaseDurations(t *testing.T) {
	a := newArbiter(t)
	res := submitAll(t, a,
		impl.ControlEvent{Tick: 0, Seq: 1, Target: "rogue", Category: impl.ControlRoot},
		impl.ControlEvent{Tick: 0, Seq: 2, Target: "beast", Category: impl.ControlFear},
	)
	if len(res) != 2 {
		t.Fatalf("want 2 results, got %d", len(res))
	}
	if res[0].Tier != 1 || res[0].Duration != 80 || res[0].ExpireTick != 80 {
		t.Fatalf("root: want tier1 duration80 expire80, got %+v", res[0])
	}
	if res[1].Tier != 1 || res[1].Duration != 60 || res[1].ExpireTick != 60 {
		t.Fatalf("fear: want tier1 duration60 expire60, got %+v", res[1])
	}
}

func TestTargetsKeepSeparateChains(t *testing.T) {
	a := newArbiter(t)
	submitAll(t, a,
		impl.ControlEvent{Tick: 0, Seq: 1, Target: "mage", Category: impl.ControlStun},
		impl.ControlEvent{Tick: 10, Seq: 2, Target: "rogue", Category: impl.ControlStun},
	)
	mage, ok := a.Status("mage", impl.ControlStun, 0)
	if !ok || mage.Tier != 1 || mage.ExpireTick != 80 {
		t.Fatalf("mage: want tier1 expire80, got %+v ok=%v", mage, ok)
	}
	rogue, ok := a.Status("rogue", impl.ControlStun, 0)
	if !ok || rogue.Tier != 1 || rogue.ExpireTick != 90 {
		t.Fatalf("rogue: want tier1 expire90, got %+v ok=%v", rogue, ok)
	}
}

func TestStatusRemainingCountsDownWithQueryTick(t *testing.T) {
	a := newArbiter(t)
	submitAll(t, a, impl.ControlEvent{Tick: 0, Seq: 1, Target: "mage", Category: impl.ControlStun})
	at30, ok := a.Status("mage", impl.ControlStun, 30)
	if !ok || at30.Remaining != 50 || at30.ExpireTick != 80 {
		t.Fatalf("t=30: want remaining50 expire80, got %+v ok=%v", at30, ok)
	}
	if at30.LastAttemptTick != 0 || at30.WindowEndTick != 150 {
		t.Fatalf("t=30: want last attempt 0 and window end 150, got %+v", at30)
	}
	at79, ok := a.Status("mage", impl.ControlStun, 79)
	if !ok || at79.Remaining != 1 {
		t.Fatalf("t=79: want remaining1, got %+v ok=%v", at79, ok)
	}
}

func TestStatusForUnknownTargetIsAbsent(t *testing.T) {
	a := newArbiter(t)
	if st, ok := a.Status("nobody", impl.ControlStun, 10); ok {
		t.Fatalf("want no status for unknown target, got %+v", st)
	}
}

func TestChainResetsAfterLongGap(t *testing.T) {
	a := newArbiter(t)
	submitAll(t, a, impl.ControlEvent{Tick: 0, Seq: 1, Target: "mage", Category: impl.ControlStun})
	res := submitAll(t, a, impl.ControlEvent{Tick: 160, Seq: 2, Target: "mage", Category: impl.ControlStun})
	if len(res) != 1 {
		t.Fatalf("want 1 result, got %d", len(res))
	}
	if res[0].Tier != 1 || res[0].Duration != 80 || res[0].ExpireTick != 240 {
		t.Fatalf("want tier1 duration80 expire240, got %+v", res[0])
	}
}

func TestSubmitSortsEventsByTick(t *testing.T) {
	a := newArbiter(t)
	res := submitAll(t, a,
		impl.ControlEvent{Tick: 50, Seq: 2, Target: "later", Category: impl.ControlRoot},
		impl.ControlEvent{Tick: 10, Seq: 1, Target: "early", Category: impl.ControlStun},
	)
	if len(res) != 2 {
		t.Fatalf("want 2 results, got %d", len(res))
	}
	if res[0].Tick != 10 || res[0].Target != "early" {
		t.Fatalf("first result: want tick10 target early, got %+v", res[0])
	}
	if res[1].Tick != 50 || res[1].Target != "later" {
		t.Fatalf("second result: want tick50 target later, got %+v", res[1])
	}
}

func TestSubmitOrdersSameTickBySeq(t *testing.T) {
	a := newArbiter(t)
	res := submitAll(t, a,
		impl.ControlEvent{Tick: 10, Seq: 5, Target: "second", Category: impl.ControlFear},
		impl.ControlEvent{Tick: 10, Seq: 3, Target: "first", Category: impl.ControlStun},
	)
	if len(res) != 2 {
		t.Fatalf("want 2 results, got %d", len(res))
	}
	if res[0].Seq != 3 || res[0].Target != "first" {
		t.Fatalf("first result: want seq3 target first, got %+v", res[0])
	}
	if res[1].Seq != 5 || res[1].Target != "second" {
		t.Fatalf("second result: want seq5 target second, got %+v", res[1])
	}
}

func TestSubmitEmptyBatchIsAccepted(t *testing.T) {
	a := newArbiter(t)
	res, err := a.Submit(nil)
	if err != nil {
		t.Fatalf("want nil error, got %v", err)
	}
	if len(res) != 0 {
		t.Fatalf("want empty result, got %d", len(res))
	}
	stats := a.Stats()
	if stats.Attempts != 0 || stats.Applied != 0 {
		t.Fatalf("want zero stats, got %+v", stats)
	}
}

func TestSubmitRejectsInvalidEvents(t *testing.T) {
	a := newArbiter(t)
	cases := []impl.ControlEvent{
		{Tick: -1, Seq: 1, Target: "a", Category: impl.ControlStun},
		{Tick: 0, Seq: 0, Target: "a", Category: impl.ControlStun},
		{Tick: 0, Seq: 1, Target: "", Category: impl.ControlStun},
		{Tick: 0, Seq: 1, Target: "a", Category: impl.ControlCategory(9)},
	}
	for i, ev := range cases {
		if _, err := a.Submit([]impl.ControlEvent{ev}); !errors.Is(err, impl.ErrInvalidEvent) {
			t.Fatalf("case %d: want ErrInvalidEvent, got %v", i, err)
		}
	}
}

func TestStatsCountAppliedAttempts(t *testing.T) {
	a := newArbiter(t)
	submitAll(t, a, impl.ControlEvent{Tick: 0, Seq: 1, Target: "mage", Category: impl.ControlStun})
	stats := a.Stats()
	if stats.Attempts != 1 || stats.Applied != 1 {
		t.Fatalf("after one stun: want attempts1 applied1, got %+v", stats)
	}
	submitAll(t, a, impl.ControlEvent{Tick: 5, Seq: 2, Target: "rogue", Category: impl.ControlRoot})
	stats = a.Stats()
	if stats.Attempts != 2 || stats.Applied != 2 || stats.Resisted != 0 || stats.Immune != 0 || stats.Ignored != 0 {
		t.Fatalf("after two events: got %+v", stats)
	}
}

func TestSnapshotRestoreKeepsPerCategoryState(t *testing.T) {
	a := newArbiter(t)
	submitAll(t, a,
		impl.ControlEvent{Tick: 0, Seq: 1, Target: "mage", Category: impl.ControlStun},
		impl.ControlEvent{Tick: 10, Seq: 2, Target: "rogue", Category: impl.ControlFear},
	)
	snap, err := a.Snapshot()
	if err != nil || len(snap) == 0 {
		t.Fatalf("snapshot: len=%d err=%v", len(snap), err)
	}
	a.Reset()
	if _, ok := a.Status("mage", impl.ControlStun, 0); ok {
		t.Fatal("reset should drop recorded targets")
	}
	if err := a.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	stun, ok := a.Status("mage", impl.ControlStun, 0)
	if !ok || stun.Tier != 1 || stun.ExpireTick != 80 {
		t.Fatalf("restored stun: want tier1 expire80, got %+v ok=%v", stun, ok)
	}
	fear, ok := a.Status("rogue", impl.ControlFear, 0)
	if !ok || fear.Tier != 1 || fear.ExpireTick != 70 {
		t.Fatalf("restored fear: want tier1 expire70, got %+v ok=%v", fear, ok)
	}
}

func TestRestoreRejectsBrokenSnapshot(t *testing.T) {
	a := newArbiter(t)
	if err := a.Restore([]byte("{")); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot, got %v", err)
	}
}

func TestDigestChangesOnlyWithState(t *testing.T) {
	first := newArbiter(t)
	submitAll(t, first, impl.ControlEvent{Tick: 0, Seq: 1, Target: "mage", Category: impl.ControlStun})
	second := newArbiter(t)
	submitAll(t, second, impl.ControlEvent{Tick: 0, Seq: 1, Target: "mage", Category: impl.ControlStun})
	d1, d2 := first.Digest(), second.Digest()
	if d1 == "" || d1 != d2 {
		t.Fatalf("want identical non-empty digests, got %q and %q", d1, d2)
	}
	submitAll(t, second, impl.ControlEvent{Tick: 0, Seq: 2, Target: "rogue", Category: impl.ControlRoot})
	if second.Digest() == d1 {
		t.Fatalf("digest should change after a new target, still %q", d1)
	}
}

func TestActiveListsOnlyLiveControls(t *testing.T) {
	a := newArbiter(t)
	submitAll(t, a,
		impl.ControlEvent{Tick: 0, Seq: 1, Target: "mage", Category: impl.ControlStun},
		impl.ControlEvent{Tick: 50, Seq: 2, Target: "mage", Category: impl.ControlFear},
	)
	active := a.Active("mage", 100)
	if len(active) != 1 {
		t.Fatalf("want 1 active control at t=100, got %+v", active)
	}
	if active[0].Category != impl.ControlFear || active[0].Remaining != 10 {
		t.Fatalf("want fear remaining10, got %+v", active[0])
	}
}
