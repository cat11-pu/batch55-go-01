package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-gfx-19"
)

func newLifecycle(t *testing.T, area, budget int) *impl.PageLifecycle {
	t.Helper()
	lc, err := impl.NewPageLifecycle(impl.PageConfig{PageArea: area, PageBudget: budget})
	if err != nil {
		t.Fatalf("new lifecycle: %v", err)
	}
	return lc
}

func beginFrame(t *testing.T, lc *impl.PageLifecycle) int {
	t.Helper()
	frame, err := lc.BeginFrame()
	if err != nil {
		t.Fatalf("begin frame: %v", err)
	}
	return frame
}

func submitSprite(t *testing.T, lc *impl.PageLifecycle, id string, area int) impl.DrawItem {
	t.Helper()
	item, err := lc.Submit(impl.Sprite{ID: id, Area: area})
	if err != nil {
		t.Fatalf("submit %s: %v", id, err)
	}
	return item
}

func endFrame(t *testing.T, lc *impl.PageLifecycle) impl.FrameStats {
	t.Helper()
	stats, err := lc.EndFrame()
	if err != nil {
		t.Fatalf("end frame: %v", err)
	}
	return stats
}

func fillFirstPage(t *testing.T, lc *impl.PageLifecycle, ids ...string) {
	t.Helper()
	for _, id := range ids {
		submitSprite(t, lc, id, 4)
	}
}

func TestNewPageLifecycleValidatesConfig(t *testing.T) {
	if _, err := impl.NewPageLifecycle(impl.PageConfig{PageArea: 0, PageBudget: 2}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero area: want ErrInvalidConfig, got %v", err)
	}
	if _, err := impl.NewPageLifecycle(impl.PageConfig{PageArea: 16, PageBudget: 0}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero budget: want ErrInvalidConfig, got %v", err)
	}
	if _, err := impl.NewPageLifecycle(impl.PageConfig{PageArea: 16, PageBudget: 2}); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
}

func TestSubmitPlacesFirstSprite(t *testing.T) {
	lc := newLifecycle(t, 16, 4)
	beginFrame(t, lc)
	item := submitSprite(t, lc, "A", 4)
	if item.Sprite != "A" || item.Page != 1 || item.Slot != 0 {
		t.Fatalf("want A on page1 slot0, got %+v", item)
	}
	info, ok := lc.Page(1)
	if !ok || info.Used != 4 || info.Capacity != 16 || info.Sealed {
		t.Fatalf("page1 info mismatch: %+v ok=%v", info, ok)
	}
}

func TestPageFillsAndOpensNext(t *testing.T) {
	lc := newLifecycle(t, 16, 4)
	beginFrame(t, lc)
	fillFirstPage(t, lc, "A", "B", "C", "D")
	last := submitSprite(t, lc, "E", 4)
	if last.Page != 2 {
		t.Fatalf("fifth sprite should open page2, got %+v", last)
	}
	stats := endFrame(t, lc)
	if stats.Draws != 5 || stats.Batches != 2 || stats.Pages != 2 {
		t.Fatalf("frame stats mismatch: %+v", stats)
	}
}

func TestSubmitRejectsOversizedSprite(t *testing.T) {
	lc := newLifecycle(t, 16, 4)
	beginFrame(t, lc)
	if _, err := lc.Submit(impl.Sprite{ID: "big", Area: 20}); !errors.Is(err, impl.ErrSpriteTooLarge) {
		t.Fatalf("want ErrSpriteTooLarge, got %v", err)
	}
	if lc.PageCount() != 0 {
		t.Fatalf("rejected sprite should not create a page, got %d", lc.PageCount())
	}
}

func TestSubmitBeforeBeginFrameFails(t *testing.T) {
	lc := newLifecycle(t, 16, 4)
	if _, err := lc.Submit(impl.Sprite{ID: "A", Area: 4}); !errors.Is(err, impl.ErrNoFrame) {
		t.Fatalf("want ErrNoFrame, got %v", err)
	}
}

func TestBeginFrameTwiceFails(t *testing.T) {
	lc := newLifecycle(t, 16, 4)
	beginFrame(t, lc)
	if _, err := lc.BeginFrame(); !errors.Is(err, impl.ErrFrameOpen) {
		t.Fatalf("want ErrFrameOpen, got %v", err)
	}
}

func TestFrameReusesSlotsInSubmissionOrder(t *testing.T) {
	lc := newLifecycle(t, 16, 4)
	beginFrame(t, lc)
	fillFirstPage(t, lc, "A", "B", "C", "D")
	submitSprite(t, lc, "E", 4)
	endFrame(t, lc)
	beginFrame(t, lc)
	first := submitSprite(t, lc, "E", 4)
	second := submitSprite(t, lc, "A", 4)
	if first.Page != 2 || second.Page != 1 {
		t.Fatalf("want E on page2 then A on page1, got %+v %+v", first, second)
	}
	draws := lc.Draws()
	if len(draws) != 2 || draws[0].Sprite != "E" || draws[1].Sprite != "A" {
		t.Fatalf("draw order should follow submissions, got %+v", draws)
	}
	if stats := endFrame(t, lc); stats.Batches != 2 {
		t.Fatalf("want 2 batches, got %+v", stats)
	}
}

func TestSubmitRejectsInvalidSprite(t *testing.T) {
	lc := newLifecycle(t, 16, 4)
	beginFrame(t, lc)
	if _, err := lc.Submit(impl.Sprite{ID: "", Area: 4}); !errors.Is(err, impl.ErrInvalidSprite) {
		t.Fatalf("empty id: want ErrInvalidSprite, got %v", err)
	}
	if _, err := lc.Submit(impl.Sprite{ID: "A", Area: 0}); !errors.Is(err, impl.ErrInvalidSprite) {
		t.Fatalf("zero area: want ErrInvalidSprite, got %v", err)
	}
}

func TestBatchesSplitOnPageChange(t *testing.T) {
	lc := newLifecycle(t, 16, 4)
	beginFrame(t, lc)
	fillFirstPage(t, lc, "A", "B", "C", "D")
	submitSprite(t, lc, "E", 4)
	endFrame(t, lc)
	beginFrame(t, lc)
	submitSprite(t, lc, "A", 4)
	submitSprite(t, lc, "E", 4)
	submitSprite(t, lc, "B", 4)
	stats := endFrame(t, lc)
	if stats.Draws != 3 || stats.Batches != 3 {
		t.Fatalf("want 3 draws in 3 batches, got %+v", stats)
	}
	pages := lc.Batches()
	if len(pages) != 3 || pages[0] != 1 || pages[1] != 2 || pages[2] != 1 {
		t.Fatalf("batch pages should be 1,2,1, got %+v", pages)
	}
}

func TestUploadBytesOnlyForNewSlots(t *testing.T) {
	lc := newLifecycle(t, 16, 4)
	beginFrame(t, lc)
	submitSprite(t, lc, "A", 4)
	submitSprite(t, lc, "E", 8)
	if stats := endFrame(t, lc); stats.UploadBytes != 12 {
		t.Fatalf("want 12 uploaded bytes, got %+v", stats)
	}
	beginFrame(t, lc)
	submitSprite(t, lc, "A", 4)
	submitSprite(t, lc, "E", 8)
	if stats := endFrame(t, lc); stats.UploadBytes != 0 {
		t.Fatalf("reused slots should upload nothing, got %+v", stats)
	}
}

func TestPageNumbersIncrease(t *testing.T) {
	lc := newLifecycle(t, 16, 4)
	beginFrame(t, lc)
	fillFirstPage(t, lc, "A", "B", "C", "D")
	submitSprite(t, lc, "E", 4)
	if got := lc.PageCount(); got != 2 {
		t.Fatalf("want 2 pages, got %d", got)
	}
	pages := lc.Pages()
	if len(pages) != 2 || pages[0].Page != 1 || pages[1].Page != 2 {
		t.Fatalf("page numbers should be 1 and 2, got %+v", pages)
	}
}

func TestPlacementReportsSlot(t *testing.T) {
	lc := newLifecycle(t, 16, 4)
	beginFrame(t, lc)
	submitSprite(t, lc, "A", 4)
	submitSprite(t, lc, "B", 4)
	submitSprite(t, lc, "C", 4)
	place, ok := lc.Placement("C")
	if !ok || place.Page != 1 || place.Slot != 2 {
		t.Fatalf("want C on page1 slot2, got %+v ok=%v", place, ok)
	}
	if _, ok := lc.Placement("missing"); ok {
		t.Fatal("unknown sprite should have no placement")
	}
}

func TestStatsCountFramesAndDraws(t *testing.T) {
	lc := newLifecycle(t, 16, 4)
	beginFrame(t, lc)
	submitSprite(t, lc, "A", 4)
	submitSprite(t, lc, "B", 4)
	endFrame(t, lc)
	beginFrame(t, lc)
	submitSprite(t, lc, "A", 4)
	endFrame(t, lc)
	stats := lc.Stats()
	if stats.Frames != 2 || stats.Draws != 3 {
		t.Fatalf("want 2 frames and 3 draws, got %+v", stats)
	}
}

func TestSubmitAfterEndFrameNeedsBeginFrame(t *testing.T) {
	lc := newLifecycle(t, 16, 4)
	beginFrame(t, lc)
	submitSprite(t, lc, "A", 4)
	endFrame(t, lc)
	if _, err := lc.Submit(impl.Sprite{ID: "B", Area: 4}); !errors.Is(err, impl.ErrNoFrame) {
		t.Fatalf("want ErrNoFrame, got %v", err)
	}
}

func TestResetClearsAtlas(t *testing.T) {
	lc := newLifecycle(t, 16, 4)
	beginFrame(t, lc)
	submitSprite(t, lc, "A", 4)
	endFrame(t, lc)
	lc.Reset()
	if got := lc.PageCount(); got != 0 {
		t.Fatalf("want 0 pages after reset, got %d", got)
	}
	if _, ok := lc.Placement("A"); ok {
		t.Fatal("reset should drop placements")
	}
	if frame := beginFrame(t, lc); frame != 1 {
		t.Fatalf("want frame numbering to restart at 1, got %d", frame)
	}
}
