package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-vuln-07"
)

func mustSource(t *testing.T, tr *impl.TemplateTaint, id, value string) impl.Tainted {
	t.Helper()
	v, err := tr.Source(id, value)
	if err != nil {
		t.Fatalf("source %q: %v", id, err)
	}
	return v
}

func TestSourceReturnsLabelledValue(t *testing.T) {
	tr := impl.NewTracker(impl.TaintConfig{})
	v := mustSource(t, tr, "u1", "<b>hi</b>")
	if v.Value != "<b>hi</b>" || v.Label != "u1" || v.Count != 1 {
		t.Fatalf("unexpected tainted value: %+v", v)
	}
	if st := tr.Stats(); st.Sources != 1 {
		t.Fatalf("want one source, got %d", st.Sources)
	}
}

func TestSourceRejectsEmptyID(t *testing.T) {
	tr := impl.NewTracker(impl.TaintConfig{})
	if _, err := tr.Source("", "x"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
	if _, err := tr.Source("  ", "x"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for blank id, got %v", err)
	}
}

func TestConstantIsClean(t *testing.T) {
	tr := impl.NewTracker(impl.TaintConfig{})
	v := tr.Constant("Hello {{.name}}")
	if v.Value != "Hello {{.name}}" {
		t.Fatalf("unexpected value: %q", v.Value)
	}
	if v.Label != "" || v.Count != 0 {
		t.Fatalf("constant must carry no taint: %+v", v)
	}
}

func TestConcatJoinsConstants(t *testing.T) {
	tr := impl.NewTracker(impl.TaintConfig{})
	v := tr.Concat(tr.Constant("ab"), tr.Constant("cd"))
	if v.Value != "abcd" {
		t.Fatalf("want abcd, got %q", v.Value)
	}
	if v.Label != "" {
		t.Fatalf("want clean label, got %q", v.Label)
	}
}

func TestConcatKeepsSingleLabel(t *testing.T) {
	tr := impl.NewTracker(impl.TaintConfig{})
	src := mustSource(t, tr, "u1", "payload")
	v := tr.Concat(tr.Constant("prefix-"), src, tr.Constant("-suffix"))
	if v.Value != "prefix-payload-suffix" {
		t.Fatalf("unexpected value: %q", v.Value)
	}
	if v.Label != "u1" {
		t.Fatalf("want label u1, got %q", v.Label)
	}
}

func TestSprintfFormatsValues(t *testing.T) {
	tr := impl.NewTracker(impl.TaintConfig{})
	v, err := tr.Sprintf("Hello, %s!", tr.Constant("world"))
	if err != nil {
		t.Fatalf("sprintf: %v", err)
	}
	if v.Value != "Hello, world!" {
		t.Fatalf("unexpected value: %q", v.Value)
	}
	if v.Label != "" {
		t.Fatalf("want clean label, got %q", v.Label)
	}
}

func TestSprintfRejectsEmptyFormat(t *testing.T) {
	tr := impl.NewTracker(impl.TaintConfig{})
	if _, err := tr.Sprintf("", tr.Constant("x")); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestCompileRejectsTaintedSource(t *testing.T) {
	tr := impl.NewTracker(impl.TaintConfig{})
	src := mustSource(t, tr, "u1", "{{7*7}}")
	if err := tr.Compile("tpl1", src); !errors.Is(err, impl.ErrTaintedTemplateSource) {
		t.Fatalf("want ErrTaintedTemplateSource, got %v", err)
	}
	flows := tr.Report()
	if len(flows) != 1 {
		t.Fatalf("want one flow, got %d", len(flows))
	}
	if flows[0].Template != "tpl1" || flows[0].ID != "u1" || flows[0].Occurrences != 1 {
		t.Fatalf("unexpected flow: %+v", flows[0])
	}
}

func TestCompileAcceptsConstantSource(t *testing.T) {
	tr := impl.NewTracker(impl.TaintConfig{})
	if err := tr.Compile("tpl1", tr.Constant("Hello {{.name}}")); err != nil {
		t.Fatalf("compile constant: %v", err)
	}
	if flows := tr.Report(); len(flows) != 0 {
		t.Fatalf("want empty report, got %+v", flows)
	}
}

func TestReportSortsByID(t *testing.T) {
	tr := impl.NewTracker(impl.TaintConfig{})
	if err := tr.Compile("tpl1", mustSource(t, tr, "u2", "b")); !errors.Is(err, impl.ErrTaintedTemplateSource) {
		t.Fatalf("want rejection, got %v", err)
	}
	if err := tr.Compile("tpl1", mustSource(t, tr, "u1", "a")); !errors.Is(err, impl.ErrTaintedTemplateSource) {
		t.Fatalf("want rejection, got %v", err)
	}
	flows := tr.Report()
	if len(flows) != 2 {
		t.Fatalf("want two flows, got %d", len(flows))
	}
	if flows[0].ID != "u1" || flows[1].ID != "u2" {
		t.Fatalf("want ids u1,u2 in order, got %q,%q", flows[0].ID, flows[1].ID)
	}
}

func TestReportSeparatesTemplates(t *testing.T) {
	tr := impl.NewTracker(impl.TaintConfig{})
	if err := tr.Compile("tpl1", mustSource(t, tr, "u1", "a")); !errors.Is(err, impl.ErrTaintedTemplateSource) {
		t.Fatalf("want rejection, got %v", err)
	}
	if err := tr.Compile("tpl2", mustSource(t, tr, "u1", "b")); !errors.Is(err, impl.ErrTaintedTemplateSource) {
		t.Fatalf("want rejection, got %v", err)
	}
	flows := tr.Report()
	if len(flows) != 2 {
		t.Fatalf("want two flows, got %d", len(flows))
	}
	if flows[0].Template != "tpl1" || flows[1].Template != "tpl2" {
		t.Fatalf("want tpl1,tpl2 in order, got %q,%q", flows[0].Template, flows[1].Template)
	}
}

func TestBindCountsAndAccepts(t *testing.T) {
	tr := impl.NewTracker(impl.TaintConfig{})
	src := mustSource(t, tr, "u1", "value")
	if err := tr.Bind("tpl1", "name", src); err != nil {
		t.Fatalf("bind: %v", err)
	}
	if st := tr.Stats(); st.Binds != 1 {
		t.Fatalf("want one bind, got %d", st.Binds)
	}
}

func TestBindRejectsEmptyNames(t *testing.T) {
	tr := impl.NewTracker(impl.TaintConfig{})
	src := mustSource(t, tr, "u1", "value")
	if err := tr.Bind("", "name", src); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for empty template, got %v", err)
	}
	if err := tr.Bind("tpl1", "", src); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for empty name, got %v", err)
	}
}

func TestSnapshotRestoreKeepsFlows(t *testing.T) {
	tr := impl.NewTracker(impl.TaintConfig{})
	if err := tr.Compile("tpl1", mustSource(t, tr, "u1", "a")); !errors.Is(err, impl.ErrTaintedTemplateSource) {
		t.Fatalf("want rejection, got %v", err)
	}
	snap, err := tr.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 || len(snap.Flows) != 1 {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if err := tr.Compile("tpl2", mustSource(t, tr, "u2", "b")); !errors.Is(err, impl.ErrTaintedTemplateSource) {
		t.Fatalf("want rejection, got %v", err)
	}
	if err := tr.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if flows := tr.Report(); len(flows) != 1 || flows[0].Template != "tpl1" {
		t.Fatalf("want only tpl1 after restore, got %+v", flows)
	}
}

func TestStatsCountsCompilesAndRejections(t *testing.T) {
	tr := impl.NewTracker(impl.TaintConfig{})
	if err := tr.Compile("tpl1", tr.Constant("ok")); err != nil {
		t.Fatalf("compile clean: %v", err)
	}
	if err := tr.Compile("tpl1", mustSource(t, tr, "u1", "bad")); !errors.Is(err, impl.ErrTaintedTemplateSource) {
		t.Fatalf("want rejection, got %v", err)
	}
	st := tr.Stats()
	if st.Compiles != 2 || st.Rejections != 1 {
		t.Fatalf("want 2 compiles and 1 rejection, got %+v", st)
	}
}
