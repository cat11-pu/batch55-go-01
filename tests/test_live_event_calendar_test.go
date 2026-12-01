package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-game-06"
)

var calBase = time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)

func newCalendar(t *testing.T) *impl.EventCalendar {
	t.Helper()
	c, err := impl.NewEventCalendar()
	if err != nil {
		t.Fatalf("new calendar: %v", err)
	}
	return c
}

func eventSpec(id, group, title string, priority int, start, end time.Time) impl.EventSpec {
	return impl.EventSpec{EventID: id, GroupID: group, Title: title, Priority: priority, Start: start, End: end}
}

func TestNewCalendar(t *testing.T) {
	c := newCalendar(t)
	if got := c.Count(); got != 0 {
		t.Fatalf("count: want 0, got %d", got)
	}
	if got := c.List(); len(got) != 0 {
		t.Fatalf("list: want empty, got %+v", got)
	}
	active, err := c.ActiveAt(calBase)
	if err != nil {
		t.Fatalf("active: %v", err)
	}
	if len(active) != 0 {
		t.Fatalf("active: want empty, got %+v", active)
	}
}

func TestScheduleValidation(t *testing.T) {
	c := newCalendar(t)
	bad := []impl.EventSpec{
		eventSpec("", "g1", "x", 1, calBase, calBase.Add(2*time.Hour)),
		eventSpec("e1", "", "x", 1, calBase, calBase.Add(2*time.Hour)),
		eventSpec("e2", "g1", "x", -1, calBase, calBase.Add(2*time.Hour)),
		eventSpec("e3", "g1", "x", 1, time.Time{}, calBase.Add(2*time.Hour)),
		eventSpec("e4", "g1", "x", 1, calBase, calBase),
		eventSpec("e5", "g1", "x", 1, calBase.Add(2*time.Hour), calBase),
	}
	for _, spec := range bad {
		if err := c.Schedule(spec); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("spec %+v: want ErrInvalidInput, got %v", spec, err)
		}
	}
	if err := c.Schedule(eventSpec("e1", "g1", "double", 1, calBase, calBase.Add(2*time.Hour))); err != nil {
		t.Fatalf("valid schedule: %v", err)
	}
	if got := c.Count(); got != 1 {
		t.Fatalf("count: want 1, got %d", got)
	}
}

func TestScheduleDuplicateEvent(t *testing.T) {
	c := newCalendar(t)
	if err := c.Schedule(eventSpec("e1", "g1", "double", 1, calBase, calBase.Add(2*time.Hour))); err != nil {
		t.Fatalf("schedule: %v", err)
	}
	again := eventSpec("e1", "g2", "other", 2, calBase.Add(3*time.Hour), calBase.Add(4*time.Hour))
	if err := c.Schedule(again); !errors.Is(err, impl.ErrDuplicateEvent) {
		t.Fatalf("want ErrDuplicateEvent, got %v", err)
	}
	if got := c.Count(); got != 1 {
		t.Fatalf("count after duplicate: want 1, got %d", got)
	}
}

func TestActiveAtSingleEvent(t *testing.T) {
	c := newCalendar(t)
	if err := c.Schedule(eventSpec("e1", "g1", "shop", 2, calBase, calBase.Add(2*time.Hour))); err != nil {
		t.Fatalf("schedule: %v", err)
	}
	for _, at := range []time.Time{calBase, calBase.Add(time.Hour)} {
		active, err := c.ActiveAt(at)
		if err != nil {
			t.Fatalf("active at %v: %v", at, err)
		}
		if len(active) != 1 || active[0].EventID != "e1" {
			t.Fatalf("active at %v: want e1, got %+v", at, active)
		}
	}
	active, err := c.ActiveAt(calBase.Add(-time.Minute))
	if err != nil || len(active) != 0 {
		t.Fatalf("before start: want empty, got %+v err=%v", active, err)
	}
	active, err = c.ActiveAt(calBase.Add(3 * time.Hour))
	if err != nil || len(active) != 0 {
		t.Fatalf("after end: want empty, got %+v err=%v", active, err)
	}
}

func TestActiveAtMultipleGroups(t *testing.T) {
	c := newCalendar(t)
	if err := c.Schedule(eventSpec("e1", "g1", "shop", 1, calBase, calBase.Add(2*time.Hour))); err != nil {
		t.Fatalf("schedule e1: %v", err)
	}
	if err := c.Schedule(eventSpec("e2", "g2", "raid", 1, calBase.Add(30*time.Minute), calBase.Add(90*time.Minute))); err != nil {
		t.Fatalf("schedule e2: %v", err)
	}
	active, err := c.ActiveAt(calBase.Add(45 * time.Minute))
	if err != nil {
		t.Fatalf("active: %v", err)
	}
	if len(active) != 2 || active[0].GroupID != "g1" || active[1].GroupID != "g2" {
		t.Fatalf("want both groups sorted, got %+v", active)
	}
	active, err = c.ActiveAt(calBase.Add(105 * time.Minute))
	if err != nil || len(active) != 1 || active[0].EventID != "e1" {
		t.Fatalf("after g2 ends: want only e1, got %+v err=%v", active, err)
	}
}

func TestActiveAtEmptyBeforeStart(t *testing.T) {
	c := newCalendar(t)
	if err := c.Schedule(eventSpec("e1", "g1", "shop", 1, calBase, calBase.Add(time.Hour))); err != nil {
		t.Fatalf("schedule: %v", err)
	}
	active, err := c.ActiveAt(calBase.Add(-2 * time.Hour))
	if err != nil {
		t.Fatalf("active: %v", err)
	}
	if len(active) != 0 {
		t.Fatalf("want empty, got %+v", active)
	}
}

func TestStateScheduledAndEnded(t *testing.T) {
	c := newCalendar(t)
	if err := c.Schedule(eventSpec("e1", "g1", "shop", 1, calBase, calBase.Add(2*time.Hour))); err != nil {
		t.Fatalf("schedule: %v", err)
	}
	state, err := c.StateAt("e1", calBase.Add(-time.Hour))
	if err != nil || state != impl.StateScheduled {
		t.Fatalf("before start: want scheduled, got %q err=%v", state, err)
	}
	state, err = c.StateAt("e1", calBase.Add(150*time.Minute))
	if err != nil || state != impl.StateEnded {
		t.Fatalf("after end: want ended, got %q err=%v", state, err)
	}
}

func TestStateUnknownEvent(t *testing.T) {
	c := newCalendar(t)
	if _, err := c.StateAt("ghost", calBase); !errors.Is(err, impl.ErrUnknownEvent) {
		t.Fatalf("want ErrUnknownEvent, got %v", err)
	}
}

func TestCancelRemovesEvent(t *testing.T) {
	c := newCalendar(t)
	if err := c.Schedule(eventSpec("e1", "g1", "shop", 1, calBase, calBase.Add(2*time.Hour))); err != nil {
		t.Fatalf("schedule: %v", err)
	}
	if err := c.Cancel("e1"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if _, ok := c.Get("e1"); ok {
		t.Fatal("cancelled event must be gone")
	}
	active, err := c.ActiveAt(calBase.Add(30 * time.Minute))
	if err != nil || len(active) != 0 {
		t.Fatalf("cancelled event must not be active, got %+v err=%v", active, err)
	}
	if err := c.Cancel("e1"); !errors.Is(err, impl.ErrUnknownEvent) {
		t.Fatalf("second cancel: want ErrUnknownEvent, got %v", err)
	}
	if err := c.Cancel("ghost"); !errors.Is(err, impl.ErrUnknownEvent) {
		t.Fatalf("unknown cancel: want ErrUnknownEvent, got %v", err)
	}
}

func TestHigherPrioritySuspendsLower(t *testing.T) {
	c := newCalendar(t)
	if err := c.Schedule(eventSpec("low", "g1", "weekly", 1, calBase, calBase.Add(2*time.Hour))); err != nil {
		t.Fatalf("schedule low: %v", err)
	}
	if err := c.Schedule(eventSpec("high", "g1", "festival", 5, calBase.Add(30*time.Minute), calBase.Add(time.Hour))); err != nil {
		t.Fatalf("schedule high: %v", err)
	}
	active, err := c.ActiveAt(calBase.Add(45 * time.Minute))
	if err != nil {
		t.Fatalf("active: %v", err)
	}
	if len(active) != 1 || active[0].EventID != "high" {
		t.Fatalf("want only the high priority event, got %+v", active)
	}
	if state, err := c.StateAt("low", calBase.Add(45*time.Minute)); err != nil || state != impl.StateSuspended {
		t.Fatalf("low state: want suspended, got %q err=%v", state, err)
	}
	if state, err := c.StateAt("high", calBase.Add(45*time.Minute)); err != nil || state != impl.StateActive {
		t.Fatalf("high state: want active, got %q err=%v", state, err)
	}
	active, err = c.ActiveAt(calBase.Add(90 * time.Minute))
	if err != nil || len(active) != 1 || active[0].EventID != "low" {
		t.Fatalf("after preemption: want low active again, got %+v err=%v", active, err)
	}
	if state, err := c.StateAt("low", calBase.Add(-time.Hour)); err != nil || state != impl.StateScheduled {
		t.Fatalf("low before start: want scheduled, got %q err=%v", state, err)
	}
}

func TestSamePriorityDifferentGroups(t *testing.T) {
	c := newCalendar(t)
	if err := c.Schedule(eventSpec("e1", "g1", "a", 2, calBase, calBase.Add(2*time.Hour))); err != nil {
		t.Fatalf("schedule e1: %v", err)
	}
	if err := c.Schedule(eventSpec("e2", "g2", "b", 2, calBase, calBase.Add(2*time.Hour))); err != nil {
		t.Fatalf("schedule e2: %v", err)
	}
	active, err := c.ActiveAt(calBase.Add(30 * time.Minute))
	if err != nil || len(active) != 2 {
		t.Fatalf("want both active, got %+v err=%v", active, err)
	}
}

func TestUpcoming(t *testing.T) {
	c := newCalendar(t)
	for i, start := range []time.Time{calBase, calBase.Add(90 * time.Minute), calBase.Add(3 * time.Hour)} {
		id := "e" + string(rune('1'+i))
		if err := c.Schedule(eventSpec(id, "g1", "x", 1, start, start.Add(time.Hour))); err != nil {
			t.Fatalf("schedule %s: %v", id, err)
		}
	}
	got, err := c.Upcoming(calBase.Add(30*time.Minute), calBase.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("upcoming: %v", err)
	}
	if len(got) != 1 || got[0].EventID != "e2" {
		t.Fatalf("want only e2, got %+v", got)
	}
	got, err = c.Upcoming(calBase, calBase.Add(time.Hour))
	if err != nil || len(got) != 1 || got[0].EventID != "e1" {
		t.Fatalf("inclusive start: want e1, got %+v err=%v", got, err)
	}
}

func TestUpcomingInvalidRange(t *testing.T) {
	c := newCalendar(t)
	if _, err := c.Upcoming(calBase, calBase); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty range: want ErrInvalidInput, got %v", err)
	}
	if _, err := c.Upcoming(calBase.Add(time.Hour), calBase); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("reversed range: want ErrInvalidInput, got %v", err)
	}
}

func TestListOrdering(t *testing.T) {
	c := newCalendar(t)
	specs := []impl.EventSpec{
		eventSpec("b", "g1", "later", 1, calBase.Add(time.Hour), calBase.Add(2*time.Hour)),
		eventSpec("c", "g2", "second", 1, calBase, calBase.Add(30*time.Minute)),
		eventSpec("a", "g1", "first", 1, calBase, calBase.Add(30*time.Minute)),
	}
	for _, spec := range specs {
		if err := c.Schedule(spec); err != nil {
			t.Fatalf("schedule %s: %v", spec.EventID, err)
		}
	}
	list := c.List()
	if len(list) != 3 {
		t.Fatalf("want 3, got %d", len(list))
	}
	want := []string{"a", "c", "b"}
	for i, id := range want {
		if list[i].EventID != id {
			t.Fatalf("order at %d: want %s, got %s", i, id, list[i].EventID)
		}
	}
}

func TestSnapshotRestore(t *testing.T) {
	c := newCalendar(t)
	if err := c.Schedule(eventSpec("e2", "g2", "b", 2, calBase.Add(30*time.Minute), calBase.Add(90*time.Minute))); err != nil {
		t.Fatalf("schedule e2: %v", err)
	}
	if err := c.Schedule(eventSpec("e1", "g1", "a", 1, calBase, calBase.Add(2*time.Hour))); err != nil {
		t.Fatalf("schedule e1: %v", err)
	}
	snap := c.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("version: want 1, got %d", snap.Version)
	}
	if len(snap.Events) != 2 || snap.Events[0].EventID != "e1" || snap.Events[1].EventID != "e2" {
		t.Fatalf("snapshot must be sorted by id: %+v", snap.Events)
	}
	m := newCalendar(t)
	if err := m.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := m.Count(); got != 2 {
		t.Fatalf("restored count: want 2, got %d", got)
	}
	active, err := m.ActiveAt(calBase.Add(45 * time.Minute))
	if err != nil || len(active) != 2 {
		t.Fatalf("restored active: %+v err=%v", active, err)
	}
	if err := m.Restore(impl.CalendarSnapshot{Version: 2}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("bad version: want ErrInvalidSnapshot, got %v", err)
	}
	malformed := impl.CalendarSnapshot{
		Version: 1,
		Events:  []impl.Event{{EventID: "x", GroupID: "g1", Priority: 1, Start: calBase, End: calBase}},
	}
	if err := m.Restore(malformed); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("malformed event: want ErrInvalidSnapshot, got %v", err)
	}
	if got := m.Count(); got != 2 {
		t.Fatalf("failed restore must keep the old calendar, got %d", got)
	}
}
