package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-vuln-18"
)

func newFoldAudit() *impl.FoldAudit {
	return impl.NewFoldAudit(impl.FoldConfig{MaxExpanded: 64})
}

func TestDefaultStageOrder(t *testing.T) {
	a := newFoldAudit()
	want := []string{impl.StageMarks, impl.StageWidth, impl.StageLower, impl.StageSkeleton}
	if got := a.StageOrder(); !reflect.DeepEqual(got, want) {
		t.Fatalf("want %v, got %v", want, got)
	}
}

func TestSetStageUnknown(t *testing.T) {
	a := newFoldAudit()
	if err := a.SetStage("nope", true); !errors.Is(err, impl.ErrUnknownStage) {
		t.Fatalf("want ErrUnknownStage, got %v", err)
	}
}

func TestDisableMarksStage(t *testing.T) {
	a := newFoldAudit()
	if got := a.Fold("e\u0301").Skeleton; got != "e" {
		t.Fatalf("default fold: want e, got %q", got)
	}
	if err := a.SetStage(impl.StageMarks, false); err != nil {
		t.Fatalf("set stage: %v", err)
	}
	if got := a.Fold("e\u0301").Skeleton; got != "e\u0301" {
		t.Fatalf("marks disabled: want e+mark, got %q", got)
	}
}

func TestFoldWidth(t *testing.T) {
	a := newFoldAudit()
	if got := a.Fold("ＡＢＣ１２３").Skeleton; got != "abc123" {
		t.Fatalf("want abc123, got %q", got)
	}
}

func TestFoldSkeletonMap(t *testing.T) {
	a := newFoldAudit()
	if got := a.Fold("〇").Skeleton; got != "o" {
		t.Fatalf("want o, got %q", got)
	}
}

func TestFoldTraceChangedFlags(t *testing.T) {
	a := newFoldAudit()
	trace := a.Fold("Ａ")
	if trace.Skeleton != "a" {
		t.Fatalf("want skeleton a, got %q", trace.Skeleton)
	}
	foundWidth := false
	for _, st := range trace.Stages {
		if st.Stage == impl.StageWidth {
			foundWidth = true
			if !st.Changed || st.In != "Ａ" || st.Out != "A" {
				t.Fatalf("width stage unexpected: %+v", st)
			}
		}
		if st.Stage == impl.StageMarks && st.Changed {
			t.Fatalf("marks stage should not change: %+v", st)
		}
	}
	if !foundWidth {
		t.Fatalf("width stage missing in %+v", trace.Stages)
	}
}

func TestLoadDenylistInvalidKeepsOld(t *testing.T) {
	a := newFoldAudit()
	if err := a.LoadDenylist([]impl.DenyEntry{{Pattern: "admin", Kind: "exact"}}); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := a.LoadDenylist([]impl.DenyEntry{{Pattern: "x", Kind: "regex"}}); !errors.Is(err, impl.ErrInvalidEntry) {
		t.Fatalf("want ErrInvalidEntry, got %v", err)
	}
	v, err := a.Check("admin")
	if err != nil || !v.Hit {
		t.Fatalf("old list must survive: v=%+v err=%v", v, err)
	}
}

func TestCheckExactHit(t *testing.T) {
	a := newFoldAudit()
	if err := a.LoadDenylist([]impl.DenyEntry{{Pattern: "admin", Kind: "exact"}}); err != nil {
		t.Fatalf("load: %v", err)
	}
	v, err := a.Check("admin")
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if !v.Hit || v.Pattern != "admin" || v.Kind != "exact" || v.Skeleton != "admin" || v.Stage != "" {
		t.Fatalf("unexpected verdict %+v", v)
	}
}

func TestCheckExactMiss(t *testing.T) {
	a := newFoldAudit()
	if err := a.LoadDenylist([]impl.DenyEntry{{Pattern: "admin", Kind: "exact"}}); err != nil {
		t.Fatalf("load: %v", err)
	}
	v, err := a.Check("root")
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if v.Hit || v.Skeleton != "root" {
		t.Fatalf("unexpected verdict %+v", v)
	}
}

func TestCheckSuffixHit(t *testing.T) {
	a := newFoldAudit()
	if err := a.LoadDenylist([]impl.DenyEntry{{Pattern: "min", Kind: "suffix"}}); err != nil {
		t.Fatalf("load: %v", err)
	}
	v, err := a.Check("admin")
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if !v.Hit || v.Kind != "suffix" {
		t.Fatalf("unexpected verdict %+v", v)
	}
}

func TestCheckFullwidthPipeline(t *testing.T) {
	a := newFoldAudit()
	if err := a.LoadDenylist([]impl.DenyEntry{{Pattern: "admin", Kind: "exact"}}); err != nil {
		t.Fatalf("load: %v", err)
	}
	v, err := a.Check("ＡＤＭＩＮ")
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if !v.Hit || v.Skeleton != "admin" || v.Stage != impl.StageLower {
		t.Fatalf("unexpected verdict %+v", v)
	}
}

func TestExplainChangedStages(t *testing.T) {
	a := newFoldAudit()
	got := a.Explain("〇")
	if len(got) != 1 || got[0].Stage != impl.StageSkeleton {
		t.Fatalf("want only skeleton change, got %+v", got)
	}
	got = a.Explain("Ａ")
	if len(got) != 2 || got[0].Stage != impl.StageWidth || got[1].Stage != impl.StageLower {
		t.Fatalf("want [width lower], got %+v", got)
	}
}

func TestStatsCounters(t *testing.T) {
	a := newFoldAudit()
	if err := a.LoadDenylist([]impl.DenyEntry{{Pattern: "admin", Kind: "exact"}}); err != nil {
		t.Fatalf("load: %v", err)
	}
	if _, err := a.Check("admin"); err != nil {
		t.Fatalf("check hit: %v", err)
	}
	if _, err := a.Check("root"); err != nil {
		t.Fatalf("check miss: %v", err)
	}
	a.Fold("anything")
	st := a.Stats()
	want := impl.FoldStats{Folds: 1, Checks: 2, Hits: 1, Rejected: 0}
	if st != want {
		t.Fatalf("want %+v, got %+v", want, st)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	a := newFoldAudit()
	if err := a.SetStage(impl.StageMarks, false); err != nil {
		t.Fatalf("set stage: %v", err)
	}
	if err := a.LoadDenylist([]impl.DenyEntry{{Pattern: "admin", Kind: "exact"}}); err != nil {
		t.Fatalf("load: %v", err)
	}
	st, err := a.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if st.Version != 1 {
		t.Fatalf("want version 1, got %d", st.Version)
	}
	restored := impl.NewFoldAudit(impl.FoldConfig{})
	if err := restored.Restore(st); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.StageOrder(); !reflect.DeepEqual(got, a.StageOrder()) {
		t.Fatalf("stage order changed: %v vs %v", a.StageOrder(), got)
	}
	if got := restored.Fold("e\u0301").Skeleton; got != "e\u0301" {
		t.Fatalf("marks toggle lost: got %q", got)
	}
	v, err := restored.Check("admin")
	if err != nil || !v.Hit {
		t.Fatalf("denylist lost: v=%+v err=%v", v, err)
	}
}

func TestRestoreRejectsVersionMismatch(t *testing.T) {
	a := newFoldAudit()
	if err := a.Restore(impl.FoldState{Version: 2}); !errors.Is(err, impl.ErrStateMismatch) {
		t.Fatalf("want ErrStateMismatch, got %v", err)
	}
}
