package task

import (
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch55-go-av-04"
)

// 对账单一：链式依赖三帧，截止期越早的反而层级越深，
// 验证出队顺序只按参考关系推进，节拍号从 0 递增。
func TestReconciliationChainOrderAndSlots(t *testing.T) {
	s := newScheduler()
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 3_000_000})
	mustRegisterFrame(t, s, impl.Frame{Seq: 1, RefSeq: 0, Layer: 1, DeadlineNanos: 1_000_000})
	mustRegisterFrame(t, s, impl.Frame{Seq: 2, RefSeq: 1, Layer: 2, DeadlineNanos: 500_000})

	want := []struct {
		seq  int
		slot int64
	}{{0, 0}, {1, 1}, {2, 2}}
	for _, item := range want {
		taken, ok := s.Next(10)
		if !ok {
			t.Fatalf("want frame %d, table returned nothing", item.seq)
		}
		if taken.Seq != item.seq || taken.Slot != item.slot {
			t.Fatalf("want seq %d slot %d, got seq %d slot %d", item.seq, item.slot, taken.Seq, taken.Slot)
		}
	}
	if _, ok := s.Next(10); ok {
		t.Fatal("chain exhausted, no frame should remain")
	}
	if stats := s.Stats(); stats.Presented != 3 {
		t.Fatalf("want 3 presented, got %+v", stats)
	}
}

// 对账单二：作废参考帧 0，必须带走全部直接与间接依赖，
// 独立帧与已显示帧不受影响，重复作废幂等。
func TestReconciliationCascadeInvalidation(t *testing.T) {
	s := newScheduler()
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 1_000})
	mustRegisterFrame(t, s, impl.Frame{Seq: 1, RefSeq: 0, Layer: 1, DeadlineNanos: 2_000})
	mustRegisterFrame(t, s, impl.Frame{Seq: 2, RefSeq: 1, Layer: 2, DeadlineNanos: 3_000})
	mustRegisterFrame(t, s, impl.Frame{Seq: 3, RefSeq: 0, Layer: 1, DeadlineNanos: 4_000})
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 4, DeadlineNanos: 5_000})

	got, err := s.MarkLate(0, 20)
	if err != nil {
		t.Fatalf("mark late: %v", err)
	}
	if want := []int{0, 1, 2, 3}; !reflect.DeepEqual(got, want) {
		t.Fatalf("cascade list want %v, got %v", want, got)
	}
	if inv := s.Invalidated(); !reflect.DeepEqual(inv, []int{0, 1, 2, 3}) {
		t.Fatalf("invalidated list mismatch: %v", inv)
	}
	if pending := s.Pending(); !reflect.DeepEqual(pending, []int{4}) {
		t.Fatalf("independent frame 4 must stay pending, got %v", pending)
	}
	if used, capacity := s.Slots(); used != 1 || capacity != 8 {
		t.Fatalf("want slots 1/8 after cascade, got %d/%d", used, capacity)
	}
	if stats := s.Stats(); stats.Invalidated != 4 {
		t.Fatalf("want 4 invalidated counted once, got %+v", stats)
	}

	again, err := s.MarkLate(0, 30)
	if err != nil {
		t.Fatalf("idempotent mark late: %v", err)
	}
	if want := []int{0, 1, 2, 3}; !reflect.DeepEqual(again, want) {
		t.Fatalf("repeat call must return same cascade list, got %v", again)
	}
	if stats := s.Stats(); stats.Invalidated != 4 {
		t.Fatalf("repeat invalidation must not recount, got %+v", stats)
	}

	taken, ok := s.Next(10)
	if !ok || taken.Seq != 4 {
		t.Fatalf("only independent frame 4 can still present, got %+v ok=%v", taken, ok)
	}
	if _, err := s.MarkLate(4, 40); err != impl.ErrFramePresented {
		t.Fatalf("presented frame want ErrFramePresented, got %v", err)
	}
}

// 对账单三：容差窗口内同层级帧允许换序，
// 换序后第一帧是序号更小的 3，下一帧才是截止期最早的 5。
func TestReconciliationToleranceSameLayerSwap(t *testing.T) {
	s := impl.NewPresentSlotScheduler(impl.SchedulerConfig{Slots: 8, ToleranceNanos: 20_000_000})
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 5, DeadlineNanos: 1_000_000})
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 3, DeadlineNanos: 1_010_000})
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 8, DeadlineNanos: 1_050_000})

	first, ok := s.Next(10)
	if !ok || first.Seq != 3 {
		t.Fatalf("swapped first frame want seq 3, got %+v ok=%v", first, ok)
	}
	second, ok := s.Next(10)
	if !ok || second.Seq != 5 {
		t.Fatalf("frame after swap want seq 5, got %+v ok=%v", second, ok)
	}
	third, ok := s.Next(10)
	if !ok || third.Seq != 8 {
		t.Fatalf("frame outside tolerance keeps deadline order, got %+v ok=%v", third, ok)
	}

	// 容差为 0 时禁止任何换序，严格按截止期出队。
	strict := impl.NewPresentSlotScheduler(impl.SchedulerConfig{Slots: 8, ToleranceNanos: 0})
	mustRegisterFrame(t, strict, impl.Frame{RefSeq: -1, Seq: 5, DeadlineNanos: 1_000_000})
	mustRegisterFrame(t, strict, impl.Frame{RefSeq: -1, Seq: 3, DeadlineNanos: 1_010_000})
	taken, ok := strict.Next(10)
	if !ok || taken.Seq != 5 {
		t.Fatalf("zero tolerance must keep deadline order, got %+v ok=%v", taken, ok)
	}
}

// 即使截止期落在容差窗口内，跨参考层级也不得换序。
func TestToleranceNeverSwapsAcrossLayers(t *testing.T) {
	s := impl.NewPresentSlotScheduler(impl.SchedulerConfig{Slots: 8, ToleranceNanos: 20_000_000})
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 1_000})
	if _, ok := s.Next(10); !ok {
		t.Fatal("want frame 0 presented first")
	}
	mustRegisterFrame(t, s, impl.Frame{Seq: 1, RefSeq: 0, Layer: 1, DeadlineNanos: 1_000_000})
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 2, Layer: 0, DeadlineNanos: 1_010_000})

	taken, ok := s.Next(10)
	if !ok || taken.Seq != 1 {
		t.Fatalf("cross-layer swap forbidden, want seq 1, got %+v ok=%v", taken, ok)
	}
}

// 显示或作废释放挂起槽位，容量始终是硬上限。
func TestSlotCapacityIsHardLimit(t *testing.T) {
	s := impl.NewPresentSlotScheduler(impl.SchedulerConfig{Slots: 2, ToleranceNanos: 0})
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 1_000})
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 1, DeadlineNanos: 2_000})
	if err := s.Register(impl.Frame{RefSeq: -1, Seq: 2, DeadlineNanos: 3_000}); err != impl.ErrSlotTableFull {
		t.Fatalf("want ErrSlotTableFull, got %v", err)
	}
	if _, ok := s.Next(10); !ok {
		t.Fatal("want frame 0 presented")
	}
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 2, DeadlineNanos: 3_000})
	if used, cap := s.Slots(); used != 2 || cap != 2 {
		t.Fatalf("want 2/2 slots, got %d/%d", used, cap)
	}
}

// 快照跨重启延续帧状态与节拍号，配置不一致一律拒绝。
func TestSnapshotContinuesSlotCounter(t *testing.T) {
	s := newScheduler()
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 1_000})
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 1, DeadlineNanos: 2_000})
	if _, ok := s.Next(10); !ok {
		t.Fatal("want frame 0")
	}
	if _, ok := s.Next(10); !ok {
		t.Fatal("want frame 1")
	}

	snap := s.Snapshot()
	restored := newScheduler()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	mustRegisterFrame(t, restored, impl.Frame{RefSeq: -1, Seq: 2, DeadlineNanos: 3_000})
	taken, ok := restored.Next(10)
	if !ok || taken.Seq != 2 || taken.Slot != 2 {
		t.Fatalf("restored scheduler must continue slot at 2, got %+v ok=%v", taken, ok)
	}

	otherTolerance := impl.NewPresentSlotScheduler(impl.SchedulerConfig{Slots: 8, ToleranceNanos: 1})
	if err := otherTolerance.Restore(snap); err != impl.ErrSnapshotMismatch {
		t.Fatalf("tolerance mismatch want ErrSnapshotMismatch, got %v", err)
	}
}

// 登记时参考帧已作废，新帧立即随级联作废，永远不会被 Next 取出。
func TestRegisterUnderInvalidatedReference(t *testing.T) {
	s := newScheduler()
	mustRegisterFrame(t, s, impl.Frame{RefSeq: -1, Seq: 0, DeadlineNanos: 1_000})
	if _, err := s.MarkLate(0, 5); err != nil {
		t.Fatalf("mark late: %v", err)
	}
	mustRegisterFrame(t, s, impl.Frame{Seq: 1, RefSeq: 0, Layer: 1, DeadlineNanos: 2_000})
	if _, ok := s.Next(10); ok {
		t.Fatal("frame depending on invalidated ref must never present")
	}
	if inv := s.Invalidated(); !reflect.DeepEqual(inv, []int{0, 1}) {
		t.Fatalf("want invalidated [0 1], got %v", inv)
	}
}

// 并发压力：所有公开操作互斥，竞态检测下状态保持自洽。
func TestConcurrentAccess(t *testing.T) {
	s := newScheduler()
	var wg sync.WaitGroup
	for worker := 0; worker < 4; worker++ {
		wg.Add(1)
		go func(base int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				seq := base*100 + i
				_ = s.Register(impl.Frame{RefSeq: -1, Seq: seq, DeadlineNanos: int64(1000 + i)})
				_, _ = s.Next(10)
				_, _ = s.MarkLate(seq, 10)
				_ = s.Snapshot()
				_ = s.Pending()
				_ = s.Stats()
			}
		}(worker)
	}
	wg.Wait()

	stats := s.Stats()
	if stats.Presented+stats.Invalidated > stats.Registered {
		t.Fatalf("state counts inconsistent: %+v", stats)
	}
}
