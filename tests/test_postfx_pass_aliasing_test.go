package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-gfx-15"
)

func add(t *testing.T, g *impl.PassGraph, name string, reads, writes []string) {
	t.Helper()
	if err := g.AddPass(impl.PassDecl{Name: name, Reads: reads, Writes: writes}); err != nil {
		t.Fatalf("add %s: %v", name, err)
	}
}

func TestAddPassRequiresName(t *testing.T) {
	g := impl.NewPassGraph()
	if err := g.AddPass(impl.PassDecl{Name: "", Writes: []string{"t1"}}); !errors.Is(err, impl.ErrInvalidPass) {
		t.Fatalf("want ErrInvalidPass, got %v", err)
	}
}

func TestAddPassRequiresWrite(t *testing.T) {
	g := impl.NewPassGraph()
	if err := g.AddPass(impl.PassDecl{Name: "blur", Reads: []string{"t1"}}); !errors.Is(err, impl.ErrInvalidPass) {
		t.Fatalf("want ErrInvalidPass, got %v", err)
	}
	if err := g.AddPass(impl.PassDecl{Name: "blur", Writes: []string{""}}); !errors.Is(err, impl.ErrInvalidPass) {
		t.Fatalf("empty resource: want ErrInvalidPass, got %v", err)
	}
}

func TestAddPassDuplicateName(t *testing.T) {
	g := impl.NewPassGraph()
	add(t, g, "bloom", nil, []string{"t1"})
	if err := g.AddPass(impl.PassDecl{Name: "bloom", Writes: []string{"t2"}}); !errors.Is(err, impl.ErrDuplicatePass) {
		t.Fatalf("want ErrDuplicatePass, got %v", err)
	}
}

func TestRemovePass(t *testing.T) {
	g := impl.NewPassGraph()
	add(t, g, "a", nil, []string{"t1"})
	add(t, g, "b", []string{"t1"}, []string{"t2"})
	if err := g.RemovePass("nope"); !errors.Is(err, impl.ErrUnknownPass) {
		t.Fatalf("want ErrUnknownPass, got %v", err)
	}
	if err := g.RemovePass("b"); err != nil {
		t.Fatalf("remove b: %v", err)
	}
	if got := len(g.Passes()); got != 1 {
		t.Fatalf("passes = %d, want 1", got)
	}
}

func TestSetExternalValidation(t *testing.T) {
	g := impl.NewPassGraph()
	if err := g.SetExternal([]string{""}); !errors.Is(err, impl.ErrInvalidResource) {
		t.Fatalf("want ErrInvalidResource, got %v", err)
	}
	if err := g.SetExternal([]string{"scene", "history"}); err != nil {
		t.Fatalf("set external: %v", err)
	}
	if got := g.External(); !reflect.DeepEqual(got, []string{"history", "scene"}) {
		t.Fatalf("external = %v, want [history scene]", got)
	}
}

func TestCompileLinearChain(t *testing.T) {
	g := impl.NewPassGraph()
	add(t, g, "A", nil, []string{"t1"})
	add(t, g, "B", []string{"t1"}, []string{"t2"})
	add(t, g, "C", []string{"t2"}, []string{"t3"})
	if err := g.Compile(); err != nil {
		t.Fatalf("compile: %v", err)
	}
	if got := g.ExecuteOrder(); !reflect.DeepEqual(got, []string{"A", "B", "C"}) {
		t.Fatalf("order = %v, want [A B C]", got)
	}
}

func TestCompileDeterministicTieBreak(t *testing.T) {
	g := impl.NewPassGraph()
	add(t, g, "beta", nil, []string{"t2"})
	add(t, g, "alpha", nil, []string{"t1"})
	add(t, g, "gamma", nil, []string{"t3"})
	if err := g.Compile(); err != nil {
		t.Fatalf("compile: %v", err)
	}
	if got := g.ExecuteOrder(); !reflect.DeepEqual(got, []string{"alpha", "beta", "gamma"}) {
		t.Fatalf("order = %v, want [alpha beta gamma]", got)
	}
}

func TestExecuteOrderEmptyBeforeCompile(t *testing.T) {
	g := impl.NewPassGraph()
	add(t, g, "a", nil, []string{"t1"})
	if got := g.ExecuteOrder(); len(got) != 0 {
		t.Fatalf("order before compile = %v, want empty", got)
	}
}

func TestAliasesDisjointLifetimes(t *testing.T) {
	g := impl.NewPassGraph()
	add(t, g, "A", nil, []string{"t1"})
	add(t, g, "B", []string{"t1"}, []string{"s1"})
	add(t, g, "C", nil, []string{"t2"})
	add(t, g, "D", []string{"t2"}, []string{"s2"})
	add(t, g, "E", nil, []string{"t3"})
	add(t, g, "F", []string{"t3"}, []string{"s3"})
	if err := g.Compile(); err != nil {
		t.Fatalf("compile: %v", err)
	}
	targets := make(map[string]string)
	for _, a := range g.Aliases() {
		targets[a.Resource] = a.Target
	}
	if len(targets) < 2 {
		t.Fatalf("aliases = %v, want several resources sharing physical targets", g.Aliases())
	}
	t2, ok2 := targets["t2"]
	t3, ok3 := targets["t3"]
	if !ok2 || !ok3 || t2 != t3 {
		t.Fatalf("t2 target = %q ok=%v, t3 target = %q ok=%v, want the same target", t2, ok2, t3, ok3)
	}
}

func TestAliasesOverlappingLifetimes(t *testing.T) {
	g := impl.NewPassGraph()
	add(t, g, "A", nil, []string{"t1"})
	add(t, g, "B", []string{"t1"}, []string{"t2"})
	if err := g.Compile(); err != nil {
		t.Fatalf("compile: %v", err)
	}
	if got := g.Aliases(); len(got) != 0 {
		t.Fatalf("aliases = %v, want none because t1 and t2 touch at pass B", got)
	}
}

func TestCompileCycleReturnsErrCycle(t *testing.T) {
	g := impl.NewPassGraph()
	add(t, g, "A", []string{"t2"}, []string{"t1"})
	add(t, g, "B", []string{"t1"}, []string{"t2"})
	if err := g.Compile(); !errors.Is(err, impl.ErrCycle) {
		t.Fatalf("want ErrCycle, got %v", err)
	}
	if got := g.Stats().Cycles; got != 1 {
		t.Fatalf("cycles = %d, want 1", got)
	}
}

func TestStatsCounters(t *testing.T) {
	g := impl.NewPassGraph()
	add(t, g, "A", nil, []string{"t1"})
	add(t, g, "B", []string{"t1"}, []string{"t2"})
	if err := g.Compile(); err != nil {
		t.Fatalf("compile: %v", err)
	}
	if err := g.Compile(); err != nil {
		t.Fatalf("recompile: %v", err)
	}
	st := g.Stats()
	if st.Passes != 2 || st.Compiles != 2 {
		t.Fatalf("stats = %+v, want passes 2 compiles 2", st)
	}
	if st.Resources != 2 {
		t.Fatalf("resources = %d, want 2", st.Resources)
	}
}

func TestSnapshotRestore(t *testing.T) {
	g := impl.NewPassGraph()
	add(t, g, "A", nil, []string{"t1"})
	add(t, g, "B", []string{"t1"}, []string{"t2"})
	if err := g.Compile(); err != nil {
		t.Fatalf("compile: %v", err)
	}
	snap := g.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	g.Reset()
	if got := len(g.Passes()); got != 0 {
		t.Fatalf("passes after reset = %d, want 0", got)
	}
	if err := g.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := g.ExecuteOrder(); !reflect.DeepEqual(got, []string{"A", "B"}) {
		t.Fatalf("order after restore = %v, want [A B]", got)
	}
}

func TestRestoreRejectsBadVersion(t *testing.T) {
	g := impl.NewPassGraph()
	snap := impl.GraphSnapshot{Version: 4, Passes: []impl.PassDecl{{Name: "A", Writes: []string{"t1"}}}}
	if err := g.Restore(snap); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot, got %v", err)
	}
	if got := len(g.Passes()); got != 0 {
		t.Fatalf("passes after rejected restore = %d, want 0", got)
	}
}

func TestReset(t *testing.T) {
	g := impl.NewPassGraph()
	add(t, g, "A", nil, []string{"t1"})
	if err := g.SetExternal([]string{"scene"}); err != nil {
		t.Fatalf("set external: %v", err)
	}
	if err := g.Compile(); err != nil {
		t.Fatalf("compile: %v", err)
	}
	g.Reset()
	if len(g.Passes()) != 0 || len(g.ExecuteOrder()) != 0 || len(g.Aliases()) != 0 || len(g.External()) != 0 {
		t.Fatal("reset should clear passes, order, aliases and external resources")
	}
	if got := g.Stats().Compiles; got != 0 {
		t.Fatalf("compiles after reset = %d, want 0", got)
	}
}
