package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch55-go-av-05"
)

func nonUniformTable() impl.LutTable {
	axis := []float64{0, 0.25, 0.6, 1}
	nodes := make([]impl.RGB, 64)
	for ri := 0; ri < 4; ri++ {
		for gi := 0; gi < 4; gi++ {
			for bi := 0; bi < 4; bi++ {
				nodes[ri*16+gi*4+bi] = impl.RGB{
					R: axis[ri] * axis[ri],
					G: axis[gi],
					B: axis[bi],
				}
			}
		}
	}
	return impl.LutTable{
		Size:  4,
		AxisR: append([]float64(nil), axis...),
		AxisG: append([]float64(nil), axis...),
		AxisB: append([]float64(nil), axis...),
		Nodes: nodes,
	}
}

func identityNonUniformTable() impl.LutTable {
	axis := []float64{0, 0.25, 0.6, 1}
	nodes := make([]impl.RGB, 64)
	for ri := 0; ri < 4; ri++ {
		for gi := 0; gi < 4; gi++ {
			for bi := 0; bi < 4; bi++ {
				nodes[ri*16+gi*4+bi] = impl.RGB{
					R: axis[ri],
					G: axis[gi],
					B: axis[bi],
				}
			}
		}
	}
	return impl.LutTable{
		Size:  4,
		AxisR: append([]float64(nil), axis...),
		AxisG: append([]float64(nil), axis...),
		AxisB: append([]float64(nil), axis...),
		Nodes: nodes,
	}
}

func TestNonUniformSegmentsUseActualAxisCoordinates(t *testing.T) {
	m := newMapper()
	if err := m.Load(nonUniformTable()); err != nil {
		t.Fatalf("load: %v", err)
	}

	for _, tc := range []struct {
		index    int
		expected impl.RGB
	}{
		{0, impl.RGB{R: 0, G: 0, B: 0}},
		{1, impl.RGB{R: 0.0625, G: 0.25, B: 0.25}},
		{2, impl.RGB{R: 0.36, G: 0.6, B: 0.6}},
	} {
		node, err := m.Node(tc.index, tc.index, tc.index)
		if err != nil {
			t.Fatalf("node %d: %v", tc.index, err)
		}
		assertColor(t, "non-uniform node", node, tc.expected)
	}
	axis := []float64{0, 0.25, 0.6, 1}
	for ri := 0; ri < len(axis); ri++ {
		for gi := 0; gi < len(axis); gi++ {
			for bi := 0; bi < len(axis); bi++ {
				input := impl.RGB{R: axis[ri], G: axis[gi], B: axis[bi]}
				want, err := m.Node(ri, gi, bi)
				if err != nil {
					t.Fatalf("node %d,%d,%d: %v", ri, gi, bi, err)
				}
				got, err := m.Evaluate(input)
				if err != nil {
					t.Fatalf("evaluate node %d,%d,%d: %v", ri, gi, bi, err)
				}
				assertColor(t, "evaluate at node", got, want)
			}
		}
	}

	for _, tc := range []struct {
		input    impl.RGB
		expected impl.RGB
	}{
		{impl.RGB{R: 0.03, G: 0.02, B: 0.01}, impl.RGB{R: 0.0075, G: 0.02, B: 0.01}},
		{impl.RGB{R: 0.1, G: 0.05, B: 0.02}, impl.RGB{R: 0.025, G: 0.05, B: 0.02}},
		{impl.RGB{R: 0.15, G: 0.1, B: 0.05}, impl.RGB{R: 0.0375, G: 0.1, B: 0.05}},
	} {
		dark, err := m.Evaluate(tc.input)
		if err != nil {
			t.Fatalf("dark evaluate %+v: %v", tc.input, err)
		}
		assertColor(t, "dark segment", dark, tc.expected)
	}

	bright, err := m.Evaluate(impl.RGB{R: 0.7, G: 0.9, B: 0.8})
	if err != nil {
		t.Fatalf("bright evaluate: %v", err)
	}
	assertColor(t, "bright segment", bright, impl.RGB{R: 0.52, G: 0.9, B: 0.8})
}

func TestSixTetrahedronBranches(t *testing.T) {
	m := newMapper()
	if err := m.Load(identityNonUniformTable()); err != nil {
		t.Fatalf("load: %v", err)
	}

	inputs := []impl.RGB{
		{R: 0.15, G: 0.1, B: 0.05},
		{R: 0.15, G: 0.05, B: 0.1},
		{R: 0.1, G: 0.05, B: 0.15},
		{R: 0.05, G: 0.1, B: 0.15},
		{R: 0.05, G: 0.15, B: 0.1},
		{R: 0.1, G: 0.15, B: 0.05},
	}
	for _, in := range inputs {
		got, err := m.Evaluate(in)
		if err != nil {
			t.Fatalf("evaluate %+v: %v", in, err)
		}
		assertColor(t, "identity tetrahedron", got, in)
	}
}

func TestClampingMatchesBoundaryEvaluation(t *testing.T) {
	m := newMapper()
	if err := m.Load(nonUniformTable()); err != nil {
		t.Fatalf("load: %v", err)
	}

	clamped, err := m.Evaluate(impl.RGB{R: -0.5, G: 1.5, B: 0.3})
	if err != nil {
		t.Fatalf("clamped evaluate: %v", err)
	}
	boundary, err := m.Evaluate(impl.RGB{R: 0, G: 1, B: 0.3})
	if err != nil {
		t.Fatalf("boundary evaluate: %v", err)
	}
	assertColor(t, "clamped boundary", clamped, boundary)
	if clamped == (impl.RGB{}) {
		t.Fatal("clamped evaluation must not collapse to zero")
	}
	if stats := m.Stats(); stats.Clamped != 1 {
		t.Fatalf("want one clamped sample, got %+v", stats)
	}
}

func TestSwapCommitComparisonOnSameInput(t *testing.T) {
	m := newMapper()
	if err := m.Load(nonUniformTable()); err != nil {
		t.Fatalf("load: %v", err)
	}
	input := impl.RGB{R: 0.15, G: 0.1, B: 0.05}

	before, err := m.Evaluate(input)
	if err != nil {
		t.Fatalf("before evaluate: %v", err)
	}
	if err := m.Swap(identityNonUniformTable()); err != nil {
		t.Fatalf("swap: %v", err)
	}
	staged, err := m.Evaluate(input)
	if err != nil {
		t.Fatalf("staged evaluate: %v", err)
	}
	assertColor(t, "swap keeps active table", staged, before)

	version, err := m.Commit()
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	after, err := m.Evaluate(input)
	if err != nil {
		t.Fatalf("after evaluate: %v", err)
	}
	assertColor(t, "committed table", after, impl.RGB{R: 0.15, G: 0.1, B: 0.05})
	if version != 2 {
		t.Fatalf("want version 2, got %d", version)
	}
	if math.Abs(before.R-after.R) < 1e-12 {
		t.Fatalf("replacement did not change the comparison: before=%+v after=%+v", before, after)
	}
}

func TestInvalidLoadAndSwapPreserveActiveState(t *testing.T) {
	m := newMapper()
	if err := m.Load(nonUniformTable()); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := m.Swap(identityNonUniformTable()); err != nil {
		t.Fatalf("swap: %v", err)
	}
	bad := identityNonUniformTable()
	bad.AxisB = []float64{0, 0.2, 0.6, 0.9}

	if err := m.Load(bad); !errors.Is(err, impl.ErrInvalidGrid) {
		t.Fatalf("invalid load: want ErrInvalidGrid, got %v", err)
	}
	if info := m.Current(); info.Version != 1 || info.Size != 4 || !info.HasPending {
		t.Fatalf("failed load changed state: %+v", info)
	}
	if err := m.Swap(bad); !errors.Is(err, impl.ErrInvalidGrid) {
		t.Fatalf("invalid swap: want ErrInvalidGrid, got %v", err)
	}
	if info := m.Current(); info.Version != 1 || info.Size != 4 || !info.HasPending {
		t.Fatalf("failed swap changed state: %+v", info)
	}
}

func TestNoTableErrorsAndEmptyFrame(t *testing.T) {
	m := newMapper()
	if err := m.Swap(nonUniformTable()); !errors.Is(err, impl.ErrNoTable) {
		t.Fatalf("swap: want ErrNoTable, got %v", err)
	}
	if _, err := m.Commit(); !errors.Is(err, impl.ErrNoTable) {
		t.Fatalf("commit: want ErrNoTable, got %v", err)
	}
	if err := m.Reset(); !errors.Is(err, impl.ErrNoTable) {
		t.Fatalf("reset: want ErrNoTable, got %v", err)
	}

	frame, err := m.EvaluateFrame(nil)
	if err != nil {
		t.Fatalf("empty frame: %v", err)
	}
	if frame == nil || len(frame) != 0 {
		t.Fatalf("empty frame must be a non-nil empty slice, got %#v", frame)
	}
}

func TestStatsCountsFramesSamplesAndClamps(t *testing.T) {
	m := newMapper()
	if err := m.Load(nonUniformTable()); err != nil {
		t.Fatalf("load: %v", err)
	}
	if _, err := m.Evaluate(impl.RGB{R: 0.15, G: 0.1, B: 0.05}); err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if _, err := m.Evaluate(impl.RGB{R: -1, G: 0.5, B: 2}); err != nil {
		t.Fatalf("clamped evaluate: %v", err)
	}
	if _, err := m.EvaluateFrame([]impl.RGB{
		{R: 0.1, G: 0.1, B: 0.1},
		{R: -1, G: 0.1, B: 0.1},
		{R: 0.1, G: 2, B: 0.1},
	}); err != nil {
		t.Fatalf("frame: %v", err)
	}

	stats := m.Stats()
	if stats.Evaluations != 3 || stats.Samples != 5 || stats.Clamped != 3 {
		t.Fatalf("unexpected evaluation stats: %+v", stats)
	}
	if _, err := m.Node(9, 0, 0); !errors.Is(err, impl.ErrInvalidIndex) {
		t.Fatalf("node: want ErrInvalidIndex, got %v", err)
	}
	if got := m.Stats(); got != stats {
		t.Fatalf("node query changed stats: before=%+v after=%+v", stats, got)
	}

	if err := m.Swap(identityNonUniformTable()); err != nil {
		t.Fatalf("swap: %v", err)
	}
	if _, err := m.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	bad := identityNonUniformTable()
	bad.Size = 5
	if err := m.Load(bad); !errors.Is(err, impl.ErrInvalidGrid) {
		t.Fatalf("invalid load: want ErrInvalidGrid, got %v", err)
	}
	stats = m.Stats()
	if stats.Loads != 1 || stats.Swaps != 1 || stats.Commits != 1 || stats.Rejected != 1 {
		t.Fatalf("unexpected lifecycle stats: %+v", stats)
	}
}
