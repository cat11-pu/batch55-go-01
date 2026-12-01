package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-av-01"
)

func newTestRouter(cfg impl.RouterConfig) *impl.RateFamilyRouter {
	return impl.NewRateFamilyRouter(cfg)
}

func hopRatios(hops []impl.RateHop) [][2]int {
	out := make([][2]int, len(hops))
	for i, h := range hops {
		out[i] = [2]int{h.Num, h.Den}
	}
	return out
}

func TestPlanRejectsInvalidRates(t *testing.T) {
	r := newTestRouter(impl.RouterConfig{Bases: []int{300}, MaxHops: 2, MaxDenominator: 100})
	cases := [][2]int{{0, 48000}, {48000, 0}, {-44100, 48000}, {48000, -1}}
	for _, c := range cases {
		if _, err := r.Plan(c[0], c[1]); !errors.Is(err, impl.ErrInvalidRate) {
			t.Fatalf("Plan(%d,%d): want ErrInvalidRate, got %v", c[0], c[1], err)
		}
	}
	if got := r.Stats().Rejected; got != len(cases) {
		t.Fatalf("want %d rejected plans, got %d", len(cases), got)
	}
}

func TestPlanRejectsInvalidConfig(t *testing.T) {
	noHops := newTestRouter(impl.RouterConfig{Bases: []int{300}, MaxHops: 0, MaxDenominator: 100})
	if _, err := noHops.Plan(44100, 48000); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("MaxHops=0: want ErrInvalidConfig, got %v", err)
	}
	noDen := newTestRouter(impl.RouterConfig{Bases: []int{300}, MaxHops: 2, MaxDenominator: 0})
	if _, err := noDen.Plan(44100, 48000); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("MaxDenominator=0: want ErrInvalidConfig, got %v", err)
	}
}

func TestBasesSortedAndDeduped(t *testing.T) {
	r := newTestRouter(impl.RouterConfig{Bases: []int{48000, 300, 300, 0, -5}, MaxHops: 3, MaxDenominator: 100})
	if got := r.Bases(); !reflect.DeepEqual(got, []int{300, 48000}) {
		t.Fatalf("want [300 48000], got %v", got)
	}
	maxHops, maxDen := r.Limits()
	if maxHops != 3 || maxDen != 100 {
		t.Fatalf("want limits (3,100), got (%d,%d)", maxHops, maxDen)
	}
	if s := r.Stats(); s.Plans != 0 || s.Blocks != 0 || s.Rejected != 0 {
		t.Fatalf("fresh router stats must be zero, got %+v", s)
	}
}

func TestPlanDirectReduction(t *testing.T) {
	r := newTestRouter(impl.RouterConfig{MaxHops: 1, MaxDenominator: 1000})
	p, err := r.Plan(48000, 44100)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if p.From != 48000 || p.To != 44100 {
		t.Fatalf("want endpoints 48000->44100, got %d->%d", p.From, p.To)
	}
	if len(p.Hops) != 1 {
		t.Fatalf("want 1 hop, got %d", len(p.Hops))
	}
	h := p.Hops[0]
	if h.From != 48000 || h.To != 44100 || h.Num != 147 || h.Den != 160 {
		t.Fatalf("want hop 48000->44100 = 147/160, got %d->%d = %d/%d", h.From, h.To, h.Num, h.Den)
	}
	if p.TotalNum != 147 || p.TotalDen != 160 {
		t.Fatalf("want total 147/160, got %d/%d", p.TotalNum, p.TotalDen)
	}
	if got := r.Stats().Plans; got != 1 {
		t.Fatalf("want 1 planned route, got %d", got)
	}
}

func TestPlanIntegerRunSingleHop(t *testing.T) {
	r := newTestRouter(impl.RouterConfig{Bases: []int{48000}, MaxHops: 2, MaxDenominator: 10})
	p, err := r.Plan(44100, 88200)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(p.Hops) != 1 || p.Hops[0].Num != 2 || p.Hops[0].Den != 1 {
		t.Fatalf("want single hop 2/1, got %v", hopRatios(p.Hops))
	}
	down, err := r.Plan(88200, 44100)
	if err != nil {
		t.Fatalf("plan down: %v", err)
	}
	if len(down.Hops) != 1 || down.Hops[0].Num != 1 || down.Hops[0].Den != 2 {
		t.Fatalf("want single hop 1/2, got %v", hopRatios(down.Hops))
	}
	if !r.FamilySupported(44100, 88200) {
		t.Fatal("44100->88200 must be supported")
	}
}

func TestPlanTwoHopViaBase(t *testing.T) {
	r := newTestRouter(impl.RouterConfig{Bases: []int{300}, MaxHops: 2, MaxDenominator: 50})
	p, err := r.Plan(44100, 48000)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(p.Hops) != 2 {
		t.Fatalf("want 2 hops, got %v", hopRatios(p.Hops))
	}
	if p.Hops[0].From != 44100 || p.Hops[0].To != 300 || p.Hops[0].Num != 1 || p.Hops[0].Den != 147 {
		t.Fatalf("want first hop 44100->300 = 1/147, got %d->%d = %d/%d",
			p.Hops[0].From, p.Hops[0].To, p.Hops[0].Num, p.Hops[0].Den)
	}
	if p.Hops[1].From != 300 || p.Hops[1].To != 48000 || p.Hops[1].Num != 160 || p.Hops[1].Den != 1 {
		t.Fatalf("want second hop 300->48000 = 160/1, got %d->%d = %d/%d",
			p.Hops[1].From, p.Hops[1].To, p.Hops[1].Num, p.Hops[1].Den)
	}
	if p.TotalNum != 160 || p.TotalDen != 147 {
		t.Fatalf("want total 160/147, got %d/%d", p.TotalNum, p.TotalDen)
	}
}

func TestPlanPrefersCheapestBase(t *testing.T) {
	r := newTestRouter(impl.RouterConfig{Bases: []int{300, 900}, MaxHops: 2, MaxDenominator: 50})
	p, err := r.Plan(44100, 48000)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(p.Hops) != 2 || p.Hops[0].To != 900 || p.Hops[1].From != 900 {
		t.Fatalf("want route through 900, got %+v", p.Hops)
	}
	if p.Hops[0].Num != 1 || p.Hops[0].Den != 49 || p.Hops[1].Num != 160 || p.Hops[1].Den != 3 {
		t.Fatalf("want hops 1/49 and 160/3, got %v", hopRatios(p.Hops))
	}
}

func TestPlanHonorsHopBudget(t *testing.T) {
	r := newTestRouter(impl.RouterConfig{Bases: []int{300}, MaxHops: 1, MaxDenominator: 50})
	p, err := r.Plan(48000, 32000)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(p.Hops) != 1 || p.Hops[0].Num != 2 || p.Hops[0].Den != 3 {
		t.Fatalf("want direct hop 2/3, got %v", hopRatios(p.Hops))
	}
	if _, err := r.Plan(44100, 48000); err == nil {
		t.Fatal("44100->48000 exceeds the denominator limit with a single hop, want error")
	}
}

func TestSelectActivatesPlan(t *testing.T) {
	r := newTestRouter(impl.RouterConfig{MaxHops: 1, MaxDenominator: 1000})
	p, err := r.Select(48000, 44100)
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	if !reflect.DeepEqual(r.CurrentPath(), p.Hops) {
		t.Fatalf("current path %+v does not match selected plan %+v", r.CurrentPath(), p.Hops)
	}
	in, out := r.Totals()
	if in != 0 || out != 0 || r.PhaseResidue() != 0 {
		t.Fatalf("select must reset counters, got in=%d out=%d residue=%d", in, out, r.PhaseResidue())
	}
	if _, err := r.Advance(160); err != nil {
		t.Fatalf("advance: %v", err)
	}
	if _, err := r.Select(48000, 44100); err != nil {
		t.Fatalf("reselect: %v", err)
	}
	in, out = r.Totals()
	if in != 0 || out != 0 {
		t.Fatalf("reselect must reset totals, got in=%d out=%d", in, out)
	}
}

func TestAdvanceRequiresActivePath(t *testing.T) {
	r := newTestRouter(impl.RouterConfig{MaxHops: 1, MaxDenominator: 1000})
	if _, err := r.Advance(16); !errors.Is(err, impl.ErrNoActivePath) {
		t.Fatalf("want ErrNoActivePath, got %v", err)
	}
	if r.PhaseResidue() != 0 {
		t.Fatalf("want zero residue, got %d", r.PhaseResidue())
	}
}

func TestAdvanceRejectsNonPositiveBlocks(t *testing.T) {
	r := newTestRouter(impl.RouterConfig{MaxHops: 1, MaxDenominator: 1000})
	if _, err := r.Select(48000, 44100); err != nil {
		t.Fatalf("select: %v", err)
	}
	for _, n := range []int{0, -1, -480} {
		if _, err := r.Advance(n); !errors.Is(err, impl.ErrInvalidBlock) {
			t.Fatalf("Advance(%d): want ErrInvalidBlock, got %v", n, err)
		}
	}
	if in, out := r.Totals(); in != 0 || out != 0 {
		t.Fatalf("rejected blocks must not move counters, got in=%d out=%d", in, out)
	}
	if got := r.Stats().Blocks; got != 0 {
		t.Fatalf("want 0 counted blocks, got %d", got)
	}
}

func TestAdvanceExactBlocks(t *testing.T) {
	r := newTestRouter(impl.RouterConfig{MaxHops: 1, MaxDenominator: 1000})
	if _, err := r.Select(48000, 44100); err != nil {
		t.Fatalf("select: %v", err)
	}
	for block := 0; block < 2; block++ {
		res, err := r.Advance(160)
		if err != nil {
			t.Fatalf("advance %d: %v", block, err)
		}
		if res.InputSamples != 160 || res.OutputSamples != 147 {
			t.Fatalf("block %d: want 160 in / 147 out, got %d / %d", block, res.InputSamples, res.OutputSamples)
		}
		if res.PhaseResidue != 0 {
			t.Fatalf("block %d: want zero residue at exact multiple, got %d", block, res.PhaseResidue)
		}
	}
	in, out := r.Totals()
	if in != 320 || out != 294 {
		t.Fatalf("want totals 320/294, got %d/%d", in, out)
	}
	if s := r.Stats(); s.Blocks != 2 || s.InputSamples != 320 || s.OutputSamples != 294 {
		t.Fatalf("unexpected stats %+v", s)
	}
}

func TestAdvanceTwoHopAccumulates(t *testing.T) {
	r := newTestRouter(impl.RouterConfig{Bases: []int{300}, MaxHops: 2, MaxDenominator: 50})
	if _, err := r.Select(44100, 48000); err != nil {
		t.Fatalf("select: %v", err)
	}
	res, err := r.Advance(320)
	if err != nil {
		t.Fatalf("advance: %v", err)
	}
	if res.OutputSamples != 348 {
		t.Fatalf("want 348 output samples, got %d", res.OutputSamples)
	}
	if res.PhaseResidue != 44 {
		t.Fatalf("want residue 44, got %d", res.PhaseResidue)
	}
	if res.TotalIn != 320 || res.TotalOut != 348 {
		t.Fatalf("want totals 320/348, got %d/%d", res.TotalIn, res.TotalOut)
	}
}

func TestResetClearsRun(t *testing.T) {
	r := newTestRouter(impl.RouterConfig{MaxHops: 1, MaxDenominator: 1000})
	if _, err := r.Select(48000, 44100); err != nil {
		t.Fatalf("select: %v", err)
	}
	if _, err := r.Advance(80); err != nil {
		t.Fatalf("advance: %v", err)
	}
	if err := r.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if len(r.CurrentPath()) != 0 {
		t.Fatalf("want empty path after reset, got %+v", r.CurrentPath())
	}
	if in, out := r.Totals(); in != 0 || out != 0 {
		t.Fatalf("want zero totals after reset, got %d/%d", in, out)
	}
	if _, err := r.Advance(16); !errors.Is(err, impl.ErrNoActivePath) {
		t.Fatalf("want ErrNoActivePath after reset, got %v", err)
	}
}

func TestSnapshotRestoreKeepsRun(t *testing.T) {
	r := newTestRouter(impl.RouterConfig{Bases: []int{300}, MaxHops: 2, MaxDenominator: 50})
	if _, err := r.Select(44100, 48000); err != nil {
		t.Fatalf("select: %v", err)
	}
	if _, err := r.Advance(97); err != nil {
		t.Fatalf("advance: %v", err)
	}
	snap := r.Snapshot()
	if snap.Version != 1 || !snap.HasActive {
		t.Fatalf("unexpected snapshot header: %+v", snap)
	}
	next := newTestRouter(impl.RouterConfig{Bases: []int{300}, MaxHops: 2, MaxDenominator: 50})
	if err := next.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !reflect.DeepEqual(next.CurrentPath(), r.CurrentPath()) {
		t.Fatalf("path mismatch after restore: %+v vs %+v", next.CurrentPath(), r.CurrentPath())
	}
	if next.PhaseResidue() != r.PhaseResidue() {
		t.Fatalf("residue mismatch: %d vs %d", next.PhaseResidue(), r.PhaseResidue())
	}
	other := newTestRouter(impl.RouterConfig{Bases: []int{300}, MaxHops: 3, MaxDenominator: 50})
	if err := other.Restore(snap); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("config mismatch: want ErrSnapshotMismatch, got %v", err)
	}
	badVersion := snap
	badVersion.Version = 2
	if err := next.Restore(badVersion); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("bad version: want ErrSnapshotMismatch, got %v", err)
	}
	after, err := next.Advance(320)
	if err != nil {
		t.Fatalf("advance after restore: %v", err)
	}
	// 97 + 320 = 417 input samples; the restored run must continue, not restart.
	if after.TotalIn != 417 || after.TotalOut != 453 || after.OutputSamples != 348 {
		t.Fatalf("want continue at 417 in / 453 out (+348), got %d in / %d out (+%d)",
			after.TotalIn, after.TotalOut, after.OutputSamples)
	}
}
