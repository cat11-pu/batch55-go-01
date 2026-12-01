package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-av-04"
)

func newScheduler() *impl.PresentSlotScheduler {
	return impl.NewPresentSlotScheduler(impl.SchedulerConfig{Slots: 8, ToleranceNanos: 20_000_000})
}

func mustRegisterFrame(t *testing.T, s *impl.PresentSlotScheduler, f impl.Frame) {
	t.Helper()
	if err := s.Register(f); err != nil {
		t.Fatalf("register seq %d: %v", f.Seq, err)
	}
}

func TestRegisterRejectsInvalidConfig(t *testing.T) {
	cases := []impl.SchedulerConfig{
		{Slots: 0, ToleranceNanos: 0},
		{Slots: 4, ToleranceNanos: -1},
	}
	for i, cfg := range cases {
		s := impl.NewPresentSlotScheduler(cfg)
		err := s.Register(impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 1000})
		if !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("case %d: want ErrInvalidConfig, got %v", i, err)
		}
	}
}

func TestRegisterRejectsDuplicateAndUnknownReference(t *testing.T) {
	s := newScheduler()
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 1000})
	if err := s.Register(impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 2000}); !errors.Is(err, impl.ErrDuplicateFrame) {
		t.Fatalf("duplicate: want ErrDuplicateFrame, got %v", err)
	}
	if err := s.Register(impl.Frame{Seq: 1, DeadlineNanos: 2000, RefSeq: 9, Layer: 1}); !errors.Is(err, impl.ErrUnknownReference) {
		t.Fatalf("unknown ref: want ErrUnknownReference, got %v", err)
	}
}

func TestRegisterValidatesReferenceLayer(t *testing.T) {
	s := newScheduler()
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 1000})
	if err := s.Register(impl.Frame{Seq: 1, DeadlineNanos: 2000, RefSeq: 0, Layer: 0}); !errors.Is(err, impl.ErrLayerMismatch) {
		t.Fatalf("dependent at layer 0: want ErrLayerMismatch, got %v", err)
	}
	if err := s.Register(impl.Frame{RefSeq: -1, Seq: 2, DeadlineNanos: 2000, Layer: 1}); !errors.Is(err, impl.ErrLayerMismatch) {
		t.Fatalf("independent at layer 1: want ErrLayerMismatch, got %v", err)
	}
	mustRegisterFrame(t, s, impl.Frame{Seq: 3, DeadlineNanos: 2000, RefSeq: 0, Layer: 1})
}

func TestRegisterEnforcesSlotCapacity(t *testing.T) {
	s := impl.NewPresentSlotScheduler(impl.SchedulerConfig{Slots: 2, ToleranceNanos: 0})
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 1000})
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 1, DeadlineNanos: 2000})
	if err := s.Register(impl.Frame{RefSeq: -1, Seq: 2, DeadlineNanos: 3000}); !errors.Is(err, impl.ErrSlotTableFull) {
		t.Fatalf("want ErrSlotTableFull, got %v", err)
	}
}

func TestRegisterValidatesFrameTimes(t *testing.T) {
	s := newScheduler()
	if err := s.Register(impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 0}); !errors.Is(err, impl.ErrInvalidFrame) {
		t.Fatalf("zero deadline: want ErrInvalidFrame, got %v", err)
	}
	if err := s.Register(impl.Frame{RefSeq: -1, Seq: 0, ArrivalNanos: -1, DeadlineNanos: 1000}); !errors.Is(err, impl.ErrInvalidFrame) {
		t.Fatalf("negative arrival: want ErrInvalidFrame, got %v", err)
	}
	if got := s.Stats().Registered; got != 0 {
		t.Fatalf("rejected frames must not be counted, got %d", got)
	}
}

func TestNextWaitsForArrival(t *testing.T) {
	s := newScheduler()
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 0, ArrivalNanos: 500, DeadlineNanos: 1000})
	if _, ok := s.Next(400); ok {
		t.Fatal("frame must not leave before it arrives")
	}
	if got := s.Pending(); !reflect.DeepEqual(got, []int{0}) {
		t.Fatalf("want [0] pending, got %v", got)
	}
	taken, ok := s.Next(500)
	if !ok || taken.Seq != 0 {
		t.Fatalf("want frame 0 at its arrival time, got %+v ok=%v", taken, ok)
	}
}

func TestNextPresentsEarliestDeadline(t *testing.T) {
	s := newScheduler()
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 1, DeadlineNanos: 30_000_000})
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 2, DeadlineNanos: 1_000_000})
	taken, ok := s.Next(10)
	if !ok || taken.Seq != 2 {
		t.Fatalf("want the earliest deadline first, got %+v", taken)
	}
	taken, ok = s.Next(10)
	if !ok || taken.Seq != 1 {
		t.Fatalf("want the remaining frame next, got %+v", taken)
	}
}

func TestNextRespectsReferenceOrder(t *testing.T) {
	s := newScheduler()
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 1_000_000})
	mustRegisterFrame(t, s, impl.Frame{Seq: 1, DeadlineNanos: 2_000_000, RefSeq: 0, Layer: 1})
	mustRegisterFrame(t, s, impl.Frame{Seq: 2, DeadlineNanos: 3_000_000, RefSeq: 1, Layer: 2})
	for want := 0; want < 3; want++ {
		taken, ok := s.Next(10)
		if !ok || taken.Seq != want {
			t.Fatalf("want frame %d, got %+v ok=%v", want, taken, ok)
		}
	}
}

func TestNextMarksPresented(t *testing.T) {
	s := newScheduler()
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 1_000})
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 1, DeadlineNanos: 2_000})
	taken, ok := s.Next(10)
	if !ok || taken.Seq != 0 {
		t.Fatalf("want frame 0, got %+v", taken)
	}
	if taken.Slot != 0 {
		t.Fatalf("first take must use slot 0, got %d", taken.Slot)
	}
	if got := s.Presented(); !reflect.DeepEqual(got, []int{0}) {
		t.Fatalf("want presented [0], got %v", got)
	}
	if got := s.Pending(); !reflect.DeepEqual(got, []int{1}) {
		t.Fatalf("want pending [1], got %v", got)
	}
	if used, capacity := s.Slots(); used != 1 || capacity != 8 {
		t.Fatalf("want slots 1/8, got %d/%d", used, capacity)
	}
	if stats := s.Stats(); stats.Registered != 2 || stats.Presented != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	second, ok := s.Next(10)
	if !ok || second.Slot != 1 {
		t.Fatalf("second take must use slot 1, got %+v", second)
	}
}

func TestNextOnEmptyTable(t *testing.T) {
	s := newScheduler()
	if _, ok := s.Next(0); ok {
		t.Fatal("empty table must not return a frame")
	}
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 1_000})
	if _, ok := s.Next(0); !ok {
		t.Fatal("registered frame must be taken")
	}
	if _, ok := s.Next(0); ok {
		t.Fatal("the same frame must not be taken twice")
	}
	if got := s.Stats().Presented; got != 1 {
		t.Fatalf("want 1 presented, got %d", got)
	}
}

func TestMarkLateInvalidatesLeaf(t *testing.T) {
	s := newScheduler()
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 1_000})
	mustRegisterFrame(t, s, impl.Frame{Seq: 1, DeadlineNanos: 2_000, RefSeq: 0, Layer: 1})
	if _, ok := s.Next(10); !ok {
		t.Fatal("want frame 0 presented")
	}
	got, err := s.MarkLate(1, 20)
	if err != nil {
		t.Fatalf("mark late: %v", err)
	}
	if !reflect.DeepEqual(got, []int{1}) {
		t.Fatalf("want [1] invalidated, got %v", got)
	}
	if inv := s.Invalidated(); !reflect.DeepEqual(inv, []int{1}) {
		t.Fatalf("want invalidated [1], got %v", inv)
	}
	if got := s.Pending(); len(got) != 0 {
		t.Fatalf("want empty pending, got %v", got)
	}
}

func TestMarkLateRejectsUnknownAndPresented(t *testing.T) {
	s := newScheduler()
	if _, err := s.MarkLate(9, 0); !errors.Is(err, impl.ErrUnknownFrame) {
		t.Fatalf("unknown: want ErrUnknownFrame, got %v", err)
	}
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 1_000})
	if _, ok := s.Next(10); !ok {
		t.Fatal("want frame 0 presented")
	}
	if _, err := s.MarkLate(0, 20); !errors.Is(err, impl.ErrFramePresented) {
		t.Fatalf("presented: want ErrFramePresented, got %v", err)
	}
}

func TestStateListsTrackTransitions(t *testing.T) {
	s := newScheduler()
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 1_000})
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 1, DeadlineNanos: 2_000})
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 2, DeadlineNanos: 3_000})
	if _, ok := s.Next(10); !ok {
		t.Fatal("want frame 0 presented")
	}
	if _, err := s.MarkLate(2, 20); err != nil {
		t.Fatalf("mark late: %v", err)
	}
	if got := s.Presented(); !reflect.DeepEqual(got, []int{0}) {
		t.Fatalf("want presented [0], got %v", got)
	}
	if got := s.Invalidated(); !reflect.DeepEqual(got, []int{2}) {
		t.Fatalf("want invalidated [2], got %v", got)
	}
	if got := s.Pending(); !reflect.DeepEqual(got, []int{1}) {
		t.Fatalf("want pending [1], got %v", got)
	}
	f, ok := s.Frame(1)
	if !ok || f.DeadlineNanos != 2_000 {
		t.Fatalf("unexpected frame 1: %+v ok=%v", f, ok)
	}
	if _, ok := s.Frame(7); ok {
		t.Fatal("unknown frame must not be found")
	}
	if stats := s.Stats(); stats.Presented != 1 || stats.Invalidated != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	s := newScheduler()
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 1_000})
	mustRegisterFrame(t, s, impl.Frame{Seq: 1, DeadlineNanos: 2_000, RefSeq: 0, Layer: 1})
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 2, DeadlineNanos: 3_000})
	if _, ok := s.Next(10); !ok {
		t.Fatal("want frame 0 presented")
	}
	if _, err := s.MarkLate(2, 20); err != nil {
		t.Fatalf("mark late: %v", err)
	}
	snap := s.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("want snapshot version 1, got %d", snap.Version)
	}
	restored := newScheduler()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !reflect.DeepEqual(restored.Pending(), s.Pending()) {
		t.Fatalf("pending mismatch after restore: %v vs %v", restored.Pending(), s.Pending())
	}
	if !reflect.DeepEqual(restored.Presented(), s.Presented()) {
		t.Fatalf("presented mismatch after restore: %v vs %v", restored.Presented(), s.Presented())
	}
	if !reflect.DeepEqual(restored.Invalidated(), s.Invalidated()) {
		t.Fatalf("invalidated mismatch after restore: %v vs %v", restored.Invalidated(), s.Invalidated())
	}
	taken, ok := restored.Next(10)
	if !ok || taken.Seq != 1 {
		t.Fatalf("restored table must continue with frame 1, got %+v ok=%v", taken, ok)
	}
	other := impl.NewPresentSlotScheduler(impl.SchedulerConfig{Slots: 4, ToleranceNanos: 20_000_000})
	if err := other.Restore(snap); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("config mismatch: want ErrSnapshotMismatch, got %v", err)
	}
	bad := snap
	bad.Version = 2
	if err := restored.Restore(bad); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("bad version: want ErrSnapshotMismatch, got %v", err)
	}
}

func TestResetClearsTable(t *testing.T) {
	s := newScheduler()
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 1_000})
	if _, ok := s.Next(10); !ok {
		t.Fatal("want frame 0 presented")
	}
	if err := s.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if len(s.Pending()) != 0 || len(s.Presented()) != 0 || len(s.Invalidated()) != 0 {
		t.Fatalf("reset must clear lists, got pending=%v presented=%v invalidated=%v",
			s.Pending(), s.Presented(), s.Invalidated())
	}
	if stats := s.Stats(); stats.Registered != 0 || stats.Presented != 0 {
		t.Fatalf("reset must clear stats, got %+v", stats)
	}
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 1_000})
	taken, ok := s.Next(10)
	if !ok || taken.Slot != 0 {
		t.Fatalf("want a fresh table after reset, got %+v ok=%v", taken, ok)
	}
}
