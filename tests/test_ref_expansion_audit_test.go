package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-vuln-15"
)

func chainNodes() []impl.Node {
	return []impl.Node{
		{ID: "A", Refs: []string{"B"}},
		{ID: "B", Refs: []string{"C"}},
		{ID: "C"},
	}
}

func loadChain(t *testing.T, cfg impl.AuditConfig) *impl.RefExpansionAudit {
	t.Helper()
	a := impl.NewRefExpansionAudit(cfg)
	if err := a.Load("g1", "A", chainNodes()); err != nil {
		t.Fatalf("load: %v", err)
	}
	return a
}

func TestLoadRejectsInvalidInput(t *testing.T) {
	a := impl.NewRefExpansionAudit(impl.AuditConfig{})
	if err := a.Load("", "A", chainNodes()); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty graph: want ErrInvalidInput, got %v", err)
	}
	if err := a.Load("g1", "", chainNodes()); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty root: want ErrInvalidInput, got %v", err)
	}
	if err := a.Load("g1", "A", nil); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("nil nodes: want ErrInvalidInput, got %v", err)
	}
}

func TestLoadRejectsDuplicateNode(t *testing.T) {
	a := impl.NewRefExpansionAudit(impl.AuditConfig{})
	nodes := []impl.Node{
		{ID: "A", Refs: []string{"B"}},
		{ID: "A", Refs: []string{"C"}},
		{ID: "B"},
	}
	if err := a.Load("g1", "A", nodes); !errors.Is(err, impl.ErrDuplicateNode) {
		t.Fatalf("duplicate node: want ErrDuplicateNode, got %v", err)
	}
}

func TestLoadRejectsUnknownRef(t *testing.T) {
	a := impl.NewRefExpansionAudit(impl.AuditConfig{})
	nodes := []impl.Node{{ID: "A", Refs: []string{"ghost"}}}
	if err := a.Load("g1", "A", nodes); !errors.Is(err, impl.ErrUnknownRef) {
		t.Fatalf("unknown ref: want ErrUnknownRef, got %v", err)
	}
}

func TestLoadRejectsMissingRoot(t *testing.T) {
	a := impl.NewRefExpansionAudit(impl.AuditConfig{})
	if err := a.Load("g1", "Z", chainNodes()); !errors.Is(err, impl.ErrMissingRoot) {
		t.Fatalf("missing root: want ErrMissingRoot, got %v", err)
	}
}

func TestLoadRejectsDuplicateGraph(t *testing.T) {
	a := impl.NewRefExpansionAudit(impl.AuditConfig{})
	if err := a.Load("g1", "A", chainNodes()); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := a.Load("g1", "A", chainNodes()); !errors.Is(err, impl.ErrDuplicateGraph) {
		t.Fatalf("duplicate graph: want ErrDuplicateGraph, got %v", err)
	}
	if graphs := a.Graphs(); len(graphs) != 1 || graphs[0] != "g1" {
		t.Fatalf("graphs = %v, want [g1]", graphs)
	}
}

func TestGraphsListsLoadedGraph(t *testing.T) {
	a := impl.NewRefExpansionAudit(impl.AuditConfig{})
	if err := a.Load("g1", "A", chainNodes()); err != nil {
		t.Fatalf("load g1: %v", err)
	}
	if err := a.Load("g2", "A", chainNodes()); err != nil {
		t.Fatalf("load g2: %v", err)
	}
	graphs := a.Graphs()
	if len(graphs) != 2 || graphs[0] != "g1" || graphs[1] != "g2" {
		t.Fatalf("graphs = %v", graphs)
	}
}

func TestExpandChainCounts(t *testing.T) {
	a := loadChain(t, impl.AuditConfig{})
	report, err := a.Expand("g1")
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	if report.NaiveCount != "3" {
		t.Fatalf("naive = %q, want 3", report.NaiveCount)
	}
	if report.DistinctCount != 3 || report.NodeCount != 3 {
		t.Fatalf("distinct = %d nodes = %d, want 3 and 3", report.DistinctCount, report.NodeCount)
	}
	if report.MaxDepth != 3 {
		t.Fatalf("max depth = %d, want 3", report.MaxDepth)
	}
	if report.Ratio != "1" {
		t.Fatalf("ratio = %q, want 1", report.Ratio)
	}
	if len(report.Cycle) != 0 || report.Amplified {
		t.Fatalf("cycle = %v amplified = %v", report.Cycle, report.Amplified)
	}
}

func TestNaiveLeafCount(t *testing.T) {
	a := impl.NewRefExpansionAudit(impl.AuditConfig{})
	if err := a.Load("g1", "A", []impl.Node{{ID: "A"}}); err != nil {
		t.Fatalf("load: %v", err)
	}
	naive, err := a.Naive("g1")
	if err != nil {
		t.Fatalf("naive: %v", err)
	}
	if naive != "1" {
		t.Fatalf("naive = %q, want 1", naive)
	}
}

func TestDistinctChainCount(t *testing.T) {
	a := loadChain(t, impl.AuditConfig{})
	distinct, err := a.Distinct("g1")
	if err != nil {
		t.Fatalf("distinct: %v", err)
	}
	if distinct != 3 {
		t.Fatalf("distinct = %d, want 3", distinct)
	}
}

func TestCycleEmptyForChain(t *testing.T) {
	a := loadChain(t, impl.AuditConfig{})
	cycle, err := a.Cycle("g1")
	if err != nil {
		t.Fatalf("cycle: %v", err)
	}
	if len(cycle) != 0 {
		t.Fatalf("cycle = %v, want empty", cycle)
	}
}

func TestAmplifiedOverThreshold(t *testing.T) {
	a := loadChain(t, impl.AuditConfig{Threshold: 2, MaxInputBytes: 4096})
	report, err := a.Expand("g1")
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	if !report.Amplified {
		t.Fatalf("amplified = false, report = %+v", report)
	}
	if report.FirstOverflow != "A" {
		t.Fatalf("first overflow = %q, want A", report.FirstOverflow)
	}
}

func TestRatioForChain(t *testing.T) {
	a := loadChain(t, impl.AuditConfig{})
	report, err := a.Expand("g1")
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	if report.Ratio != "1" {
		t.Fatalf("ratio = %q, want 1", report.Ratio)
	}
}

func TestInputBytesBudget(t *testing.T) {
	a := loadChain(t, impl.AuditConfig{})
	report, err := a.Expand("g1")
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	if report.InputBytes <= 0 || report.InputBytes >= 4096 {
		t.Fatalf("input bytes = %d, want within (0,4096)", report.InputBytes)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	a := loadChain(t, impl.AuditConfig{})
	if _, err := a.Expand("g1"); err != nil {
		t.Fatalf("expand: %v", err)
	}
	snap, err := a.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("version = %d, want 1", snap.Version)
	}
	restored := impl.NewRefExpansionAudit(impl.AuditConfig{})
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if graphs := restored.Graphs(); len(graphs) != 1 || graphs[0] != "g1" {
		t.Fatalf("graphs = %v", graphs)
	}
	report, err := restored.Expand("g1")
	if err != nil {
		t.Fatalf("restored expand: %v", err)
	}
	if report.NaiveCount != "3" {
		t.Fatalf("restored naive = %q, want 3", report.NaiveCount)
	}
	if err := restored.Restore(impl.AuditState{Version: 2}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 2: want ErrInvalidInput, got %v", err)
	}
	dup := impl.AuditState{
		Version: 1,
		Graphs: []impl.GraphState{
			{ID: "g1", Root: "A", Nodes: []impl.Node{{ID: "A"}}},
			{ID: "g1", Root: "A", Nodes: []impl.Node{{ID: "A"}}},
		},
	}
	if err := restored.Restore(dup); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("duplicate graphs: want ErrInvalidInput, got %v", err)
	}
}

func TestStatsCounters(t *testing.T) {
	a := loadChain(t, impl.AuditConfig{})
	if _, err := a.Expand("g1"); err != nil {
		t.Fatalf("expand: %v", err)
	}
	stats := a.Stats()
	if stats.Graphs != 1 || stats.Audits != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.Amplified != 0 || stats.Cycles != 0 {
		t.Fatalf("stats = %+v", stats)
	}
}
