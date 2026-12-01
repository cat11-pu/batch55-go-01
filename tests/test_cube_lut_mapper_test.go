package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch55-go-av-05"
)

func newMapper() *impl.CubeLutMapper {
	return impl.NewCubeLutMapper(impl.LutConfig{MaxSize: 65})
}

// identity2 是 2x2x2 的单位表：节点值等于该节点三通道坐标。
func identity2() impl.LutTable {
	nodes := make([]impl.RGB, 8)
	for ri := 0; ri < 2; ri++ {
		for gi := 0; gi < 2; gi++ {
			for bi := 0; bi < 2; bi++ {
				nodes[ri*4+gi*2+bi] = impl.RGB{R: float64(ri), G: float64(gi), B: float64(bi)}
			}
		}
	}
	axis := []float64{0, 1}
	return impl.LutTable{Size: 2, AxisR: axis, AxisG: axis, AxisB: axis, Nodes: nodes}
}

// square3 是 3x3x3 的平方表：R 通道存 x 的平方，G/B 通道存节点坐标。
func square3() impl.LutTable {
	axis := []float64{0, 0.5, 1}
	nodes := make([]impl.RGB, 27)
	for ri := 0; ri < 3; ri++ {
		for gi := 0; gi < 3; gi++ {
			for bi := 0; bi < 3; bi++ {
				nodes[ri*9+gi*3+bi] = impl.RGB{R: axis[ri] * axis[ri], G: axis[gi], B: axis[bi]}
			}
		}
	}
	return impl.LutTable{Size: 3, AxisR: axis, AxisG: axis, AxisB: axis, Nodes: nodes}
}

func assertColor(t *testing.T, label string, got, want impl.RGB) {
	t.Helper()
	if math.Abs(got.R-want.R) > 1e-9 || math.Abs(got.G-want.G) > 1e-9 || math.Abs(got.B-want.B) > 1e-9 {
		t.Fatalf("%s: want %+v, got %+v", label, want, got)
	}
}

func TestLoadRejectsInvalidConfig(t *testing.T) {
	m := impl.NewCubeLutMapper(impl.LutConfig{MaxSize: 1})
	if err := m.Load(identity2()); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("want ErrInvalidConfig, got %v", err)
	}
	if info := m.Current(); info.Loaded {
		t.Fatalf("failed load must not activate a table, got %+v", info)
	}
}

func TestLoadRejectsInvalidGrid(t *testing.T) {
	m := newMapper()
	base := identity2()

	tooSmall := base
	tooSmall.Size = 1
	tooSmall.Nodes = base.Nodes[:1]
	badAxisLen := base
	badAxisLen.AxisR = []float64{0, 0.5, 1}
	notAscending := base
	notAscending.AxisG = []float64{0, 0.5}
	badStart := base
	badStart.AxisB = []float64{0.1, 1}
	badEnd := base
	badEnd.AxisR = []float64{0, 0.9}
	badNodes := base
	badNodes.Nodes = base.Nodes[:7]

	for name, table := range map[string]impl.LutTable{
		"too small":     tooSmall,
		"axis length":   badAxisLen,
		"not ascending": notAscending,
		"bad start":     badStart,
		"bad end":       badEnd,
		"node count":    badNodes,
	} {
		if err := m.Load(table); !errors.Is(err, impl.ErrInvalidGrid) {
			t.Fatalf("%s: want ErrInvalidGrid, got %v", name, err)
		}
	}
	big := identity2()
	big.Size = 66
	if err := m.Load(big); !errors.Is(err, impl.ErrInvalidGrid) {
		t.Fatalf("size above MaxSize: want ErrInvalidGrid, got %v", err)
	}
}

func TestEvaluateBeforeLoad(t *testing.T) {
	m := newMapper()
	if _, err := m.Evaluate(impl.RGB{R: 0.5, G: 0.5, B: 0.5}); !errors.Is(err, impl.ErrNoTable) {
		t.Fatalf("want ErrNoTable, got %v", err)
	}
	if _, err := m.EvaluateFrame([]impl.RGB{{R: 0.5}}); !errors.Is(err, impl.ErrNoTable) {
		t.Fatalf("frame: want ErrNoTable, got %v", err)
	}
	if _, err := m.Node(0, 0, 0); !errors.Is(err, impl.ErrNoTable) {
		t.Fatalf("node: want ErrNoTable, got %v", err)
	}
}

func TestNodeQueryAndBounds(t *testing.T) {
	m := newMapper()
	if err := m.Load(identity2()); err != nil {
		t.Fatalf("load: %v", err)
	}
	info := m.Current()
	if !info.Loaded || info.Size != 2 || info.Version != 1 || info.HasPending {
		t.Fatalf("unexpected current info: %+v", info)
	}
	got, err := m.Node(1, 0, 1)
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	assertColor(t, "node 1,0,1", got, impl.RGB{R: 1, G: 0, B: 1})
	for _, bad := range [][3]int{{-1, 0, 0}, {2, 0, 0}, {0, -1, 0}, {0, 2, 0}, {0, 0, -1}, {0, 0, 2}} {
		if _, err := m.Node(bad[0], bad[1], bad[2]); !errors.Is(err, impl.ErrInvalidIndex) {
			t.Fatalf("node %v: want ErrInvalidIndex, got %v", bad, err)
		}
	}
}

func TestEvaluateGridNodes(t *testing.T) {
	m := newMapper()
	if err := m.Load(identity2()); err != nil {
		t.Fatalf("load: %v", err)
	}
	cases := []impl.RGB{{R: 0, G: 0, B: 0}, {R: 1, G: 1, B: 1}, {R: 1, G: 0, B: 0}, {R: 0, G: 1, B: 0}, {R: 0, G: 0, B: 1}}
	for _, c := range cases {
		got, err := m.Evaluate(c)
		if err != nil {
			t.Fatalf("evaluate %+v: %v", c, err)
		}
		assertColor(t, "grid node", got, c)
	}
}

func TestEvaluateIdentityMidpoint(t *testing.T) {
	m := newMapper()
	if err := m.Load(identity2()); err != nil {
		t.Fatalf("load: %v", err)
	}
	in := impl.RGB{R: 0.5, G: 0.25, B: 0.75}
	got, err := m.Evaluate(in)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	assertColor(t, "identity midpoint", got, in)
}

func TestEvaluateNonlinearCell(t *testing.T) {
	m := newMapper()
	if err := m.Load(square3()); err != nil {
		t.Fatalf("load: %v", err)
	}
	in := impl.RGB{R: 0.25, G: 0.25, B: 0.25}
	got, err := m.Evaluate(in)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	assertColor(t, "square cell", got, impl.RGB{R: 0.125, G: 0.25, B: 0.25})
}

func TestEvaluateFrameMatchesEvaluate(t *testing.T) {
	m := newMapper()
	if err := m.Load(square3()); err != nil {
		t.Fatalf("load: %v", err)
	}
	pixels := []impl.RGB{
		{R: 0, G: 0, B: 0},
		{R: 0.25, G: 0.25, B: 0.25},
		{R: 0.75, G: 0.5, B: 0.1},
	}
	frame, err := m.EvaluateFrame(pixels)
	if err != nil {
		t.Fatalf("frame: %v", err)
	}
	if len(frame) != len(pixels) {
		t.Fatalf("want %d samples, got %d", len(pixels), len(frame))
	}
	for i, p := range pixels {
		want, err := m.Evaluate(p)
		if err != nil {
			t.Fatalf("evaluate %d: %v", i, err)
		}
		assertColor(t, "frame sample", frame[i], want)
	}
	empty, err := m.EvaluateFrame(nil)
	if err != nil {
		t.Fatalf("empty frame: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("want empty frame, got %d", len(empty))
	}
}

func TestSwapStagesWithoutChangingActive(t *testing.T) {
	m := newMapper()
	if err := m.Load(identity2()); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := m.Swap(square3()); err != nil {
		t.Fatalf("swap: %v", err)
	}
	info := m.Current()
	if !info.HasPending || info.Version != 1 || info.Size != 2 {
		t.Fatalf("swap must only stage, got %+v", info)
	}
	got, err := m.Evaluate(impl.RGB{R: 0.25, G: 0.25, B: 0.25})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	assertColor(t, "active table unchanged", got, impl.RGB{R: 0.25, G: 0.25, B: 0.25})
}

func TestCommitAppliesPending(t *testing.T) {
	m := newMapper()
	if err := m.Load(identity2()); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := m.Swap(square3()); err != nil {
		t.Fatalf("swap: %v", err)
	}
	version, err := m.Commit()
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if version != 2 {
		t.Fatalf("want table version 2, got %d", version)
	}
	info := m.Current()
	if info.Size != 3 || info.HasPending || info.Version != 2 {
		t.Fatalf("unexpected info after commit: %+v", info)
	}
	got, err := m.Evaluate(impl.RGB{R: 0.25, G: 0.25, B: 0.25})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	assertColor(t, "new table active", got, impl.RGB{R: 0.125, G: 0.25, B: 0.25})
	if _, err := m.Commit(); !errors.Is(err, impl.ErrNoPendingSwap) {
		t.Fatalf("second commit: want ErrNoPendingSwap, got %v", err)
	}
}

func TestSwapRejectsInvalidGrid(t *testing.T) {
	m := newMapper()
	if err := m.Load(identity2()); err != nil {
		t.Fatalf("load: %v", err)
	}
	bad := identity2()
	bad.AxisR = []float64{0, 0.5}
	if err := m.Swap(bad); !errors.Is(err, impl.ErrInvalidGrid) {
		t.Fatalf("want ErrInvalidGrid, got %v", err)
	}
	if info := m.Current(); info.HasPending {
		t.Fatalf("rejected swap must not stage a table, got %+v", info)
	}
	got, err := m.Evaluate(impl.RGB{R: 0.5, G: 0.5, B: 0.5})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	assertColor(t, "active table", got, impl.RGB{R: 0.5, G: 0.5, B: 0.5})
}

func TestLoadBumpsVersionAndReplacesTable(t *testing.T) {
	m := newMapper()
	if err := m.Load(identity2()); err != nil {
		t.Fatalf("first load: %v", err)
	}
	if got := m.Current().Version; got != 1 {
		t.Fatalf("want version 1, got %d", got)
	}
	if err := m.Load(square3()); err != nil {
		t.Fatalf("second load: %v", err)
	}
	info := m.Current()
	if info.Version != 2 || info.Size != 3 {
		t.Fatalf("want version 2 size 3, got %+v", info)
	}
	got, err := m.Evaluate(impl.RGB{R: 0.25, G: 0.25, B: 0.25})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	assertColor(t, "replaced table", got, impl.RGB{R: 0.125, G: 0.25, B: 0.25})
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	m := newMapper()
	if err := m.Load(identity2()); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := m.Swap(square3()); err != nil {
		t.Fatalf("swap: %v", err)
	}
	snap := m.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("want snapshot version 1, got %d", snap.Version)
	}
	restored := newMapper()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	info := restored.Current()
	if info.Version != 1 || !info.HasPending || info.Size != 2 {
		t.Fatalf("unexpected restored info: %+v", info)
	}
	got, err := restored.Evaluate(impl.RGB{R: 0.25, G: 0.25, B: 0.25})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	assertColor(t, "restored active table", got, impl.RGB{R: 0.25, G: 0.25, B: 0.25})
	if _, err := restored.Commit(); err != nil {
		t.Fatalf("commit after restore: %v", err)
	}
	after, err := restored.Evaluate(impl.RGB{R: 0.25, G: 0.25, B: 0.25})
	if err != nil {
		t.Fatalf("evaluate after commit: %v", err)
	}
	assertColor(t, "committed table", after, impl.RGB{R: 0.125, G: 0.25, B: 0.25})
	other := impl.NewCubeLutMapper(impl.LutConfig{MaxSize: 32})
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
	m := newMapper()
	if err := m.Load(identity2()); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := m.Swap(square3()); err != nil {
		t.Fatalf("swap: %v", err)
	}
	if err := m.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if info := m.Current(); info.Loaded || info.HasPending {
		t.Fatalf("reset must clear tables, got %+v", info)
	}
	if _, err := m.Evaluate(impl.RGB{}); !errors.Is(err, impl.ErrNoTable) {
		t.Fatalf("want ErrNoTable after reset, got %v", err)
	}
	if stats := m.Stats(); stats.Loads != 0 || stats.Swaps != 0 {
		t.Fatalf("reset must clear stats, got %+v", stats)
	}
	if err := m.Load(identity2()); err != nil {
		t.Fatalf("load after reset: %v", err)
	}
}

func TestStatsCountsLoadsAndEvaluations(t *testing.T) {
	m := newMapper()
	if err := m.Load(identity2()); err != nil {
		t.Fatalf("load: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := m.Evaluate(impl.RGB{R: 0.5, G: 0.5, B: 0.5}); err != nil {
			t.Fatalf("evaluate: %v", err)
		}
	}
	if err := m.Swap(square3()); err != nil {
		t.Fatalf("swap: %v", err)
	}
	if _, err := m.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	stats := m.Stats()
	if stats.Loads != 1 || stats.Swaps != 1 || stats.Commits != 1 {
		t.Fatalf("unexpected counters: %+v", stats)
	}
	if stats.Evaluations != 2 || stats.Samples != 2 || stats.Clamped != 0 {
		t.Fatalf("unexpected evaluation counters: %+v", stats)
	}
}
