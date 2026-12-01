package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch55-go-av-15"
)

func alignerConfig() impl.AlignerConfig {
	return impl.AlignerConfig{SampleRate: 48000, SoundSpeed: 343, MaxChannels: 8, MaxDelaySamples: 4096}
}

func newAlignerWithMics(t *testing.T, xs ...float64) *impl.MicDelayAligner {
	t.Helper()
	a := impl.NewMicDelayAligner(alignerConfig())
	for _, x := range xs {
		if _, err := a.AddMic(impl.MicPosition{X: x}); err != nil {
			t.Fatalf("add mic at %.3f: %v", x, err)
		}
	}
	return a
}

func TestInvalidConfig(t *testing.T) {
	cases := []impl.AlignerConfig{
		{SampleRate: 0, SoundSpeed: 343, MaxChannels: 8, MaxDelaySamples: 4096},
		{SampleRate: 48000, SoundSpeed: 0, MaxChannels: 8, MaxDelaySamples: 4096},
		{SampleRate: 48000, SoundSpeed: 343, MaxChannels: 0, MaxDelaySamples: 4096},
		{SampleRate: 48000, SoundSpeed: 343, MaxChannels: 8, MaxDelaySamples: 0},
	}
	for _, cfg := range cases {
		a := impl.NewMicDelayAligner(cfg)
		if _, err := a.AddMic(impl.MicPosition{}); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("config %+v: want ErrInvalidConfig, got %v", cfg, err)
		}
	}
}

func TestAddMicValidates(t *testing.T) {
	a := impl.NewMicDelayAligner(alignerConfig())
	bad := []impl.MicPosition{
		{X: math.NaN()},
		{X: math.Inf(1)},
		{X: -0.01},
		{X: 100},
	}
	for _, pos := range bad {
		if _, err := a.AddMic(pos); err == nil {
			t.Fatalf("position %+v must be rejected", pos)
		}
	}
	if _, err := a.AddMic(impl.MicPosition{X: math.NaN()}); !errors.Is(err, impl.ErrInvalidPosition) {
		t.Fatalf("want ErrInvalidPosition, got %v", err)
	}
	if _, err := a.AddMic(impl.MicPosition{X: 100}); !errors.Is(err, impl.ErrDelayOutOfRange) {
		t.Fatalf("want ErrDelayOutOfRange, got %v", err)
	}
}

func TestAddMicChannelLimit(t *testing.T) {
	cfg := alignerConfig()
	cfg.MaxChannels = 2
	a := impl.NewMicDelayAligner(cfg)
	if _, err := a.AddMic(impl.MicPosition{}); err != nil {
		t.Fatalf("first: %v", err)
	}
	if _, err := a.AddMic(impl.MicPosition{X: 0.05}); err != nil {
		t.Fatalf("second: %v", err)
	}
	if _, err := a.AddMic(impl.MicPosition{X: 0.10}); !errors.Is(err, impl.ErrChannelLimit) {
		t.Fatalf("want ErrChannelLimit, got %v", err)
	}
}

func TestAddMicIndicesAndCopy(t *testing.T) {
	a := newAlignerWithMics(t, 0, 0.05)
	mics := a.Mics()
	if len(mics) != 2 || mics[0].X != 0 || mics[1].X != 0.05 {
		t.Fatalf("unexpected mics: %+v", mics)
	}
	mics[0].X = 9
	if got := a.Mics()[0].X; got != 0 {
		t.Fatalf("Mics must return a copy, got %.3f", got)
	}
}

func TestSetSteerValidates(t *testing.T) {
	a := newAlignerWithMics(t, 0)
	for _, deg := range []float64{math.NaN(), math.Inf(1), 91, -91} {
		if err := a.SetSteer(deg); !errors.Is(err, impl.ErrInvalidSteer) {
			t.Fatalf("SetSteer(%v): want ErrInvalidSteer, got %v", deg, err)
		}
	}
	if deg, ok := a.SteerDeg(); ok {
		t.Fatalf("steer must stay unset after rejects, got %.3f", deg)
	}
	if err := a.SetSteer(30); err != nil {
		t.Fatalf("valid steer: %v", err)
	}
	if deg, ok := a.SteerDeg(); !ok || deg != 30 {
		t.Fatalf("want steer 30 set, got %.3f ok=%v", deg, ok)
	}
}

func TestDelayForRequiresSteer(t *testing.T) {
	a := newAlignerWithMics(t, 0)
	if _, err := a.DelayFor(0); !errors.Is(err, impl.ErrNotSteered) {
		t.Fatalf("want ErrNotSteered, got %v", err)
	}
}

func TestDelayForBounds(t *testing.T) {
	a := newAlignerWithMics(t, 0, 0.05)
	if err := a.SetSteer(30); err != nil {
		t.Fatalf("steer: %v", err)
	}
	for _, ch := range []int{-1, 2} {
		if _, err := a.DelayFor(ch); !errors.Is(err, impl.ErrInvalidChannel) {
			t.Fatalf("DelayFor(%d): want ErrInvalidChannel, got %v", ch, err)
		}
	}
}

func TestDelayForBaseline(t *testing.T) {
	a := newAlignerWithMics(t, 0, 0.05)
	if err := a.SetSteer(30); err != nil {
		t.Fatalf("steer: %v", err)
	}
	first, err := a.DelayFor(0)
	if err != nil {
		t.Fatalf("delay 0: %v", err)
	}
	if first.Total != 0 || first.Integer != 0 || first.Fraction != 0 {
		t.Fatalf("reference mic must have zero delay, got %+v", first)
	}
	second, err := a.DelayFor(1)
	if err != nil {
		t.Fatalf("delay 1: %v", err)
	}
	want := 0.05 * math.Sin(math.Pi/6) / 343 * 48000
	if math.Abs(second.Total-want) > 1e-6 {
		t.Fatalf("want total %.9f, got %.9f", want, second.Total)
	}
	if second.Integer != 3 || math.Abs(second.Fraction-0.4985) > 1e-3 {
		t.Fatalf("want integer 3 and fraction about 0.4985, got %+v", second)
	}
}

func TestDelayMonotonic(t *testing.T) {
	a := newAlignerWithMics(t, 0, 0.02, 0.05)
	if err := a.SetSteer(30); err != nil {
		t.Fatalf("steer: %v", err)
	}
	prev := -1.0
	for ch := 0; ch < 3; ch++ {
		info, err := a.DelayFor(ch)
		if err != nil {
			t.Fatalf("delay %d: %v", ch, err)
		}
		if info.Total <= prev {
			t.Fatalf("delays must increase with distance: channel %d total %.6f after %.6f", ch, info.Total, prev)
		}
		prev = info.Total
	}
}

func TestZeroSteerDelays(t *testing.T) {
	a := newAlignerWithMics(t, 0, 0.02, 0.05)
	if err := a.SetSteer(0); err != nil {
		t.Fatalf("steer: %v", err)
	}
	for ch := 0; ch < 3; ch++ {
		info, err := a.DelayFor(ch)
		if err != nil {
			t.Fatalf("delay %d: %v", ch, err)
		}
		if info.Total != 0 {
			t.Fatalf("broadside delay must be zero, channel %d got %.6f", ch, info.Total)
		}
	}
}

func TestAlignRequiresSteer(t *testing.T) {
	a := newAlignerWithMics(t, 0, 0.05)
	block := [][]float64{make([]float64, 8), make([]float64, 8)}
	if _, err := a.AlignBlock(block); !errors.Is(err, impl.ErrNotSteered) {
		t.Fatalf("want ErrNotSteered, got %v", err)
	}
}

func TestAlignChannelMismatch(t *testing.T) {
	a := newAlignerWithMics(t, 0, 0.05)
	if err := a.SetSteer(0); err != nil {
		t.Fatalf("steer: %v", err)
	}
	oneChannel := [][]float64{make([]float64, 8)}
	if _, err := a.AlignBlock(oneChannel); !errors.Is(err, impl.ErrChannelMismatch) {
		t.Fatalf("one channel: want ErrChannelMismatch, got %v", err)
	}
	unequal := [][]float64{make([]float64, 8), make([]float64, 7)}
	if _, err := a.AlignBlock(unequal); !errors.Is(err, impl.ErrChannelMismatch) {
		t.Fatalf("unequal lengths: want ErrChannelMismatch, got %v", err)
	}
	empty := [][]float64{{}, {}}
	if _, err := a.AlignBlock(empty); !errors.Is(err, impl.ErrChannelMismatch) {
		t.Fatalf("empty block: want ErrChannelMismatch, got %v", err)
	}
}

func TestAlignOutputLength(t *testing.T) {
	a := newAlignerWithMics(t, 0, 0.05)
	if err := a.SetSteer(0); err != nil {
		t.Fatalf("steer: %v", err)
	}
	block := [][]float64{make([]float64, 100), make([]float64, 100)}
	for i := range block[0] {
		block[0][i] = 0.1
		block[1][i] = -0.1
	}
	out, err := a.AlignBlock(block)
	if err != nil {
		t.Fatalf("align: %v", err)
	}
	if len(out) != 100 {
		t.Fatalf("want 100 output samples, got %d", len(out))
	}
	if got := a.Stats().Blocks; got != 1 {
		t.Fatalf("want 1 block counted, got %d", got)
	}
}

func TestAlignWeightedSumAndWeightsValidation(t *testing.T) {
	a := newAlignerWithMics(t, 0, 0.05)
	if err := a.SetSteer(0); err != nil {
		t.Fatalf("steer: %v", err)
	}
	for _, weights := range [][]float64{{1}, {1, -1}, {0, 0}, {math.NaN(), 1}} {
		if err := a.SetWeights(weights); !errors.Is(err, impl.ErrInvalidWeights) {
			t.Fatalf("weights %v: want ErrInvalidWeights, got %v", weights, err)
		}
	}
	if err := a.SetWeights([]float64{0.25, 0.75}); err != nil {
		t.Fatalf("valid weights: %v", err)
	}
	block := [][]float64{make([]float64, 4), make([]float64, 4)}
	for i := range block[0] {
		block[0][i] = 1
		block[1][i] = 2
	}
	out, err := a.AlignBlock(block)
	if err != nil {
		t.Fatalf("align: %v", err)
	}
	for i, v := range out {
		if math.Abs(v-1.75) > 1e-12 {
			t.Fatalf("sample %d: want 1.75, got %.9f", i, v)
		}
	}
}

func TestSnapshotRestore(t *testing.T) {
	a := newAlignerWithMics(t, 0, 0.05)
	if err := a.SetSteer(30); err != nil {
		t.Fatalf("steer: %v", err)
	}
	if err := a.SetWeights([]float64{0.5, 0.5}); err != nil {
		t.Fatalf("weights: %v", err)
	}
	block := [][]float64{make([]float64, 8), make([]float64, 8)}
	for i := range block[0] {
		block[0][i] = float64(i)
		block[1][i] = float64(i) * 2
	}
	if _, err := a.AlignBlock(block); err != nil {
		t.Fatalf("align: %v", err)
	}
	snap := a.Snapshot()
	if snap.Version != 1 || len(snap.Mics) != 2 {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	next := impl.NewMicDelayAligner(alignerConfig())
	if err := next.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	deg, ok := next.SteerDeg()
	if !ok || deg != 30 {
		t.Fatalf("steer not restored: %.3f ok=%v", deg, ok)
	}
	if len(next.Mics()) != 2 || len(next.Weights()) != 2 {
		t.Fatalf("mics or weights not restored: mics=%+v weights=%+v", next.Mics(), next.Weights())
	}
	if next.HistoryLen() != a.HistoryLen() {
		t.Fatalf("history not restored: %d vs %d", next.HistoryLen(), a.HistoryLen())
	}
	out, err := next.AlignBlock(block)
	if err != nil || len(out) != 8 {
		t.Fatalf("align after restore: len=%d err=%v", len(out), err)
	}
	bad := snap
	bad.Version = 2
	if err := next.Restore(bad); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("bad version: want ErrSnapshotMismatch, got %v", err)
	}
	other := impl.NewMicDelayAligner(impl.AlignerConfig{SampleRate: 44100, SoundSpeed: 343, MaxChannels: 8, MaxDelaySamples: 4096})
	if err := other.Restore(snap); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("config mismatch: want ErrSnapshotMismatch, got %v", err)
	}
}
