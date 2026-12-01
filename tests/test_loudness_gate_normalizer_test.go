package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch55-go-av-13"
)

func baseConfig() impl.LoudnessConfig {
	return impl.LoudnessConfig{
		AbsoluteGateLUFS:  -70,
		RelativeOffsetLU:  10,
		TargetLUFS:        -23,
		TruePeakLimitDBTP: -1,
		MaxBlocks:         16,
	}
}

func TestConfigValidatesGates(t *testing.T) {
	bad := []impl.LoudnessConfig{
		{AbsoluteGateLUFS: 5, RelativeOffsetLU: 10, TargetLUFS: -23, TruePeakLimitDBTP: -1, MaxBlocks: 16},
		{AbsoluteGateLUFS: -70, RelativeOffsetLU: 0, TargetLUFS: -23, TruePeakLimitDBTP: -1, MaxBlocks: 16},
		{AbsoluteGateLUFS: -70, RelativeOffsetLU: 40, TargetLUFS: -23, TruePeakLimitDBTP: -1, MaxBlocks: 16},
		{AbsoluteGateLUFS: -70, RelativeOffsetLU: 10, TargetLUFS: 10, TruePeakLimitDBTP: -1, MaxBlocks: 16},
		{AbsoluteGateLUFS: -70, RelativeOffsetLU: 10, TargetLUFS: -23, TruePeakLimitDBTP: -30, MaxBlocks: 16},
		{AbsoluteGateLUFS: -70, RelativeOffsetLU: 10, TargetLUFS: -23, TruePeakLimitDBTP: -1, MaxBlocks: 0},
	}
	for _, cfg := range bad {
		n := impl.NewLoudnessGateNormalizer(cfg)
		if err := n.AddBlock(-20, -10); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("config %+v: want ErrInvalidConfig, got %v", cfg, err)
		}
	}
}

func TestAddBlockRejectsNonFinite(t *testing.T) {
	n := impl.NewLoudnessGateNormalizer(baseConfig())
	cases := [][2]float64{
		{math.NaN(), -10},
		{-20, math.NaN()},
		{-20, math.Inf(1)},
		{math.Inf(-1), -10},
	}
	for _, c := range cases {
		if err := n.AddBlock(c[0], c[1]); !errors.Is(err, impl.ErrInvalidBlock) {
			t.Fatalf("block (%v,%v): want ErrInvalidBlock, got %v", c[0], c[1], err)
		}
	}
	if got := n.Stats().Rejected; got != len(cases) {
		t.Fatalf("want %d rejected blocks, got %d", len(cases), got)
	}
}

func TestAddBlockLimit(t *testing.T) {
	cfg := baseConfig()
	cfg.MaxBlocks = 2
	n := impl.NewLoudnessGateNormalizer(cfg)
	if err := n.AddBlock(-20, -10); err != nil {
		t.Fatalf("first block: %v", err)
	}
	if err := n.AddBlock(-22, -12); err != nil {
		t.Fatalf("second block: %v", err)
	}
	if err := n.AddBlock(-24, -14); !errors.Is(err, impl.ErrBlockLimit) {
		t.Fatalf("want ErrBlockLimit, got %v", err)
	}
	if got := n.BlockCount(); got != 2 {
		t.Fatalf("want 2 blocks, got %d", got)
	}
}

func TestSingleBlockIntegrated(t *testing.T) {
	n := impl.NewLoudnessGateNormalizer(baseConfig())
	if err := n.AddBlock(-20, -10); err != nil {
		t.Fatalf("add block: %v", err)
	}
	got, err := n.IntegratedLUFS()
	if err != nil {
		t.Fatalf("integrated: %v", err)
	}
	if math.Abs(got-(-20)) > 1e-9 {
		t.Fatalf("want -20 LUFS, got %.6f", got)
	}
}

func TestTwoCloseBlocksMean(t *testing.T) {
	n := impl.NewLoudnessGateNormalizer(baseConfig())
	for _, l := range []float64{-20, -22} {
		if err := n.AddBlock(l, -10); err != nil {
			t.Fatalf("add block %.0f: %v", l, err)
		}
	}
	got, err := n.IntegratedLUFS()
	if err != nil {
		t.Fatalf("integrated: %v", err)
	}
	if math.Abs(got-(-20.886)) > 0.01 {
		t.Fatalf("want about -20.886 LUFS, got %.6f", got)
	}
}

func TestAbsoluteGateExcludesQuietBlock(t *testing.T) {
	n := impl.NewLoudnessGateNormalizer(baseConfig())
	if err := n.AddBlock(-10, -8); err != nil {
		t.Fatalf("loud block: %v", err)
	}
	if err := n.AddBlock(-90, -80); err != nil {
		t.Fatalf("quiet block: %v", err)
	}
	got, err := n.IntegratedLUFS()
	if err != nil {
		t.Fatalf("integrated: %v", err)
	}
	if math.Abs(got-(-10)) > 1e-9 {
		t.Fatalf("want -10 LUFS after gating, got %.6f", got)
	}
	if gate := n.AbsoluteGate(); gate != -70 {
		t.Fatalf("want absolute gate -70, got %.1f", gate)
	}
}

func TestIntegratedWithoutBlocks(t *testing.T) {
	n := impl.NewLoudnessGateNormalizer(baseConfig())
	if _, err := n.IntegratedLUFS(); !errors.Is(err, impl.ErrNoGatedBlocks) {
		t.Fatalf("want ErrNoGatedBlocks, got %v", err)
	}
	if _, err := n.TargetGainDB(); !errors.Is(err, impl.ErrNoGatedBlocks) {
		t.Fatalf("target gain: want ErrNoGatedBlocks, got %v", err)
	}
	if _, err := n.GainDB(); !errors.Is(err, impl.ErrNoGatedBlocks) {
		t.Fatalf("gain: want ErrNoGatedBlocks, got %v", err)
	}
}

func TestAllBlocksBelowGate(t *testing.T) {
	n := impl.NewLoudnessGateNormalizer(baseConfig())
	if err := n.AddBlock(-80, -60); err != nil {
		t.Fatalf("add -80: %v", err)
	}
	if err := n.AddBlock(-95, -70); err != nil {
		t.Fatalf("add -95: %v", err)
	}
	if _, err := n.IntegratedLUFS(); !errors.Is(err, impl.ErrNoGatedBlocks) {
		t.Fatalf("want ErrNoGatedBlocks, got %v", err)
	}
}

func TestTargetGain(t *testing.T) {
	n := impl.NewLoudnessGateNormalizer(baseConfig())
	if err := n.AddBlock(-20, -10); err != nil {
		t.Fatalf("add block: %v", err)
	}
	got, err := n.TargetGainDB()
	if err != nil {
		t.Fatalf("target gain: %v", err)
	}
	if math.Abs(got-(-3)) > 1e-9 {
		t.Fatalf("want -3 dB, got %.6f", got)
	}
}

func TestGainWithoutPeakLimit(t *testing.T) {
	n := impl.NewLoudnessGateNormalizer(baseConfig())
	if err := n.AddBlock(-20, -10); err != nil {
		t.Fatalf("add block: %v", err)
	}
	target, err := n.TargetGainDB()
	if err != nil {
		t.Fatalf("target gain: %v", err)
	}
	gain, err := n.GainDB()
	if err != nil {
		t.Fatalf("gain: %v", err)
	}
	if math.Abs(gain-target) > 1e-9 {
		t.Fatalf("gain %.6f must equal target gain %.6f when peak headroom is enough", gain, target)
	}
	if n.PeakLimited() {
		t.Fatal("peak limiting must not be reported when headroom is sufficient")
	}
}

func TestRelativeGateValue(t *testing.T) {
	n := impl.NewLoudnessGateNormalizer(baseConfig())
	for _, l := range []float64{-20, -22} {
		if err := n.AddBlock(l, -10); err != nil {
			t.Fatalf("add block %.0f: %v", l, err)
		}
	}
	gate, err := n.RelativeGate()
	if err != nil {
		t.Fatalf("relative gate: %v", err)
	}
	if math.Abs(gate-(-30.886)) > 0.01 {
		t.Fatalf("want relative gate about -30.886, got %.6f", gate)
	}
}

func TestBlocksCopyAndCount(t *testing.T) {
	n := impl.NewLoudnessGateNormalizer(baseConfig())
	if err := n.AddBlock(-20, -10); err != nil {
		t.Fatalf("first: %v", err)
	}
	if err := n.AddBlock(-22, -12); err != nil {
		t.Fatalf("second: %v", err)
	}
	if got := n.BlockCount(); got != 2 {
		t.Fatalf("want 2 blocks, got %d", got)
	}
	blocks := n.Blocks()
	if len(blocks) != 2 || blocks[0].LoudnessLUFS != -20 || blocks[1].TruePeakDBFS != -12 {
		t.Fatalf("unexpected blocks: %+v", blocks)
	}
	blocks[0].LoudnessLUFS = 0
	if got := n.Blocks()[0].LoudnessLUFS; got != -20 {
		t.Fatalf("Blocks must return a copy, got %.1f", got)
	}
}

func TestSetTargetValidates(t *testing.T) {
	n := impl.NewLoudnessGateNormalizer(baseConfig())
	for _, target := range []float64{-70, 5, math.NaN()} {
		if err := n.SetTarget(target); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("SetTarget(%v): want ErrInvalidConfig, got %v", target, err)
		}
	}
	if err := n.SetTarget(-20); err != nil {
		t.Fatalf("valid target: %v", err)
	}
	if err := n.AddBlock(-20, -10); err != nil {
		t.Fatalf("add block: %v", err)
	}
	got, err := n.TargetGainDB()
	if err != nil {
		t.Fatalf("target gain: %v", err)
	}
	if math.Abs(got) > 1e-9 {
		t.Fatalf("want 0 dB after retarget, got %.6f", got)
	}
}

func TestSetTruePeakLimitValidates(t *testing.T) {
	n := impl.NewLoudnessGateNormalizer(baseConfig())
	for _, limit := range []float64{-30, 3, math.NaN()} {
		if err := n.SetTruePeakLimit(limit); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("SetTruePeakLimit(%v): want ErrInvalidConfig, got %v", limit, err)
		}
	}
	if err := n.SetTruePeakLimit(-2); err != nil {
		t.Fatalf("valid limit: %v", err)
	}
	if got := n.Config().TruePeakLimitDBTP; got != -2 {
		t.Fatalf("want updated limit -2, got %.1f", got)
	}
}

func TestSnapshotRestore(t *testing.T) {
	n := impl.NewLoudnessGateNormalizer(baseConfig())
	if err := n.AddBlock(-20, -3); err != nil {
		t.Fatalf("add block: %v", err)
	}
	snap := n.Snapshot()
	if snap.Version != 1 || len(snap.Blocks) != 1 {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	next := impl.NewLoudnessGateNormalizer(baseConfig())
	if err := next.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if next.BlockCount() != 1 {
		t.Fatalf("want 1 block after restore, got %d", next.BlockCount())
	}
	got, err := next.IntegratedLUFS()
	if err != nil || math.Abs(got-(-20)) > 1e-9 {
		t.Fatalf("integrated after restore: %.6f err=%v", got, err)
	}
	bad := snap
	bad.Version = 2
	if err := next.Restore(bad); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("bad version: want ErrSnapshotMismatch, got %v", err)
	}
	otherCfg := baseConfig()
	otherCfg.TargetLUFS = -24
	other := impl.NewLoudnessGateNormalizer(otherCfg)
	if err := other.Restore(snap); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("config mismatch: want ErrSnapshotMismatch, got %v", err)
	}
}
