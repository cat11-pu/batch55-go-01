package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch55-go-av-15"
)

func extraAlignerConfig() impl.AlignerConfig {
	return impl.AlignerConfig{SampleRate: 48000, SoundSpeed: 343, MaxChannels: 8, MaxDelaySamples: 4096}
}

func newExtraAlignerWithMics(t *testing.T, xs ...float64) *impl.MicDelayAligner {
	t.Helper()
	a := impl.NewMicDelayAligner(extraAlignerConfig())
	for _, x := range xs {
		if _, err := a.AddMic(impl.MicPosition{X: x}); err != nil {
			t.Fatalf("add mic at %.3f: %v", x, err)
		}
	}
	return a
}

func TestFractionalDelayUsesTwoTaps(t *testing.T) {
	cfg := impl.AlignerConfig{
		SampleRate:      1000,
		SoundSpeed:      100,
		MaxChannels:     1,
		MaxDelaySamples: 10,
	}
	a := impl.NewMicDelayAligner(cfg)
	if _, err := a.AddMic(impl.MicPosition{X: 0.34985}); err != nil {
		t.Fatalf("add mic: %v", err)
	}
	if err := a.SetSteer(90); err != nil {
		t.Fatalf("steer: %v", err)
	}
	info, err := a.DelayFor(0)
	if err != nil {
		t.Fatalf("delay: %v", err)
	}
	if info.Integer != 3 || math.Abs(info.Fraction-0.4985) > 1e-9 {
		t.Fatalf("unexpected delay split: %+v", info)
	}

	block := []float64{1, 2, 3, 4, 5, 6}
	out, err := a.AlignBlock([][]float64{block})
	if err != nil {
		t.Fatalf("align: %v", err)
	}
	want := []float64{
		0,
		0,
		0,
		(1 - 0.4985) * block[0],
		(1-0.4985)*block[1] + 0.4985*block[0],
		(1-0.4985)*block[2] + 0.4985*block[1],
	}
	for i := range want {
		if math.Abs(out[i]-want[i]) > 1e-12 {
			t.Fatalf("sample %d: want %.12f, got %.12f", i, want[i], out[i])
		}
	}
	if got := a.HistoryLen(); got != 4 {
		t.Fatalf("history length: want 4, got %d", got)
	}
}

func TestChunkedAlignmentMatchesOneShot(t *testing.T) {
	xs := []float64{0, 0.02, 0.05}
	steer := 30.0

	const total = 257
	channels := make([][]float64, len(xs))
	for channel := range channels {
		channels[channel] = make([]float64, total)
		for n := range channels[channel] {
			channels[channel][n] = math.Sin(float64(n)*0.13 + float64(channel))
		}
	}

	oneShot := newExtraAlignerWithMics(t, xs...)
	if err := oneShot.SetSteer(steer); err != nil {
		t.Fatalf("steer: %v", err)
	}
	want, err := oneShot.AlignBlock(channels)
	if err != nil {
		t.Fatalf("one shot: %v", err)
	}

	for _, chunkLen := range []int{1, 2, 3, 5, 17, 64} {
		chunked := newExtraAlignerWithMics(t, xs...)
		if err := chunked.SetSteer(steer); err != nil {
			t.Fatalf("steer: %v", err)
		}
		var got []float64
		for start := 0; start < total; start += chunkLen {
			end := start + chunkLen
			if end > total {
				end = total
			}
			block := make([][]float64, len(channels))
			for channel := range channels {
				block[channel] = channels[channel][start:end]
			}
			out, err := chunked.AlignBlock(block)
			if err != nil {
				t.Fatalf("chunk len %d at %d: %v", chunkLen, start, err)
			}
			got = append(got, out...)
		}
		if len(got) != len(want) {
			t.Fatalf("chunk len %d: output length %d, want %d", chunkLen, len(got), len(want))
		}
		for i := range want {
			if math.Abs(got[i]-want[i]) > 1e-12 {
				t.Fatalf("chunk len %d sample %d: want %.12f, got %.12f", chunkLen, i, want[i], got[i])
			}
		}
	}
}

func TestSnapshotRestoreContinuesExactly(t *testing.T) {
	cfg := extraAlignerConfig()
	xs := []float64{0, 0.02, 0.05}
	continuous := newExtraAlignerWithMics(t, xs...)
	if err := continuous.SetSteer(35); err != nil {
		t.Fatalf("steer: %v", err)
	}
	if err := continuous.SetWeights([]float64{0.5, 1, 1.5}); err != nil {
		t.Fatalf("weights: %v", err)
	}

	makeBlock := func(start, n int) [][]float64 {
		block := make([][]float64, len(xs))
		for channel := range block {
			block[channel] = make([]float64, n)
			for i := range block[channel] {
				block[channel][i] = math.Cos(float64(start+i)*0.07 + float64(channel))
			}
		}
		return block
	}

	if _, err := continuous.AlignBlock(makeBlock(0, 37)); err != nil {
		t.Fatalf("first block: %v", err)
	}
	snap := continuous.Snapshot()

	restored := impl.NewMicDelayAligner(cfg)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	want, err := continuous.AlignBlock(makeBlock(37, 43))
	if err != nil {
		t.Fatalf("continuous next: %v", err)
	}
	got, err := restored.AlignBlock(makeBlock(37, 43))
	if err != nil {
		t.Fatalf("restored next: %v", err)
	}
	for i := range want {
		if math.Abs(got[i]-want[i]) > 1e-12 {
			t.Fatalf("sample %d: want %.12f, got %.12f", i, want[i], got[i])
		}
	}
}

func TestInvalidSampleDoesNotAdvanceHistory(t *testing.T) {
	a := newExtraAlignerWithMics(t, 0, 0.05)
	b := newExtraAlignerWithMics(t, 0, 0.05)
	for _, aligner := range []*impl.MicDelayAligner{a, b} {
		if err := aligner.SetSteer(30); err != nil {
			t.Fatalf("steer: %v", err)
		}
	}

	first := [][]float64{{1, 2, 3, 4, 5}, {5, 4, 3, 2, 1}}
	if _, err := a.AlignBlock(first); err != nil {
		t.Fatalf("a first: %v", err)
	}
	if _, err := b.AlignBlock(first); err != nil {
		t.Fatalf("b first: %v", err)
	}
	bad := [][]float64{{1, math.NaN()}, {1, 2}}
	if _, err := a.AlignBlock(bad); !errors.Is(err, impl.ErrInvalidSample) {
		t.Fatalf("want ErrInvalidSample, got %v", err)
	}

	next := [][]float64{{6, 7, 8}, {3, 2, 1}}
	want, err := b.AlignBlock(next)
	if err != nil {
		t.Fatalf("b next: %v", err)
	}
	got, err := a.AlignBlock(next)
	if err != nil {
		t.Fatalf("a next: %v", err)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sample %d: want %.12f, got %.12f", i, want[i], got[i])
		}
	}
	if a.HistoryLen() != b.HistoryLen() {
		t.Fatalf("history advanced on rejected block: %d vs %d", a.HistoryLen(), b.HistoryLen())
	}
}
