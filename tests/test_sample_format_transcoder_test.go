package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch55-go-av-14"
)

func testConfig(dither bool) impl.TranscoderConfig {
	return impl.TranscoderConfig{Dither: dither, MaxChannels: 8, MaxBlockSamples: 4096}
}

func near(got, want, tol float64) bool {
	return math.Abs(got-want) <= tol
}

func declareIntToFloat(t *testing.T, tr *impl.SampleFormatTranscoder, src, dst impl.SampleLayout, channels int) {
	t.Helper()
	srcSpec := impl.FormatSpec{Kind: impl.KindInt16, Layout: src, Channels: channels}
	dstSpec := impl.FormatSpec{Kind: impl.KindFloat32, Layout: dst, Channels: channels}
	if err := tr.Declare(srcSpec, dstSpec); err != nil {
		t.Fatalf("declare int16->float32: %v", err)
	}
}

func declareFloatToInt(t *testing.T, tr *impl.SampleFormatTranscoder, src, dst impl.SampleLayout, channels int) {
	t.Helper()
	srcSpec := impl.FormatSpec{Kind: impl.KindFloat32, Layout: src, Channels: channels}
	dstSpec := impl.FormatSpec{Kind: impl.KindInt16, Layout: dst, Channels: channels}
	if err := tr.Declare(srcSpec, dstSpec); err != nil {
		t.Fatalf("declare float32->int16: %v", err)
	}
}

func TestDeclareValidatesChannels(t *testing.T) {
	tr := impl.NewSampleFormatTranscoder(testConfig(false))
	bad := [][2]impl.FormatSpec{
		{{Kind: impl.KindInt16, Channels: 0}, {Kind: impl.KindFloat32, Channels: 0}},
		{{Kind: impl.KindInt16, Channels: 9}, {Kind: impl.KindFloat32, Channels: 9}},
		{{Kind: impl.KindInt16, Channels: 2}, {Kind: impl.KindFloat32, Channels: 1}},
	}
	for _, pair := range bad {
		if err := tr.Declare(pair[0], pair[1]); !errors.Is(err, impl.ErrInvalidChannels) {
			t.Fatalf("declare %+v -> %+v: want ErrInvalidChannels, got %v", pair[0], pair[1], err)
		}
	}
	if got := tr.Stats().Rejected; got != len(bad) {
		t.Fatalf("want %d rejected declarations, got %d", len(bad), got)
	}
}

func TestDeclareValidatesFormats(t *testing.T) {
	tr := impl.NewSampleFormatTranscoder(testConfig(false))
	bad := [][2]impl.FormatSpec{
		{{Kind: impl.KindInt16, Layout: impl.LayoutPlanar, Channels: 2}, {Kind: impl.KindInt16, Layout: impl.LayoutPlanar, Channels: 2}},
		{{Kind: impl.KindInt16, Layout: impl.LayoutPlanar, Channels: 2}, {Kind: impl.KindInt32, Layout: impl.LayoutPlanar, Channels: 2}},
		{{Kind: impl.KindFloat32, Layout: impl.LayoutPlanar, Channels: 2}, {Kind: impl.KindInt32, Layout: impl.LayoutPlanar, Channels: 2}},
		{{Kind: impl.KindInt16, Layout: impl.SampleLayout(7), Channels: 2}, {Kind: impl.KindFloat32, Layout: impl.LayoutPlanar, Channels: 2}},
	}
	for _, pair := range bad {
		if err := tr.Declare(pair[0], pair[1]); !errors.Is(err, impl.ErrInvalidFormat) {
			t.Fatalf("declare %+v -> %+v: want ErrInvalidFormat, got %v", pair[0], pair[1], err)
		}
	}
}

func TestConvertRequiresFormat(t *testing.T) {
	tr := impl.NewSampleFormatTranscoder(testConfig(false))
	if _, err := tr.ConvertInt16([]int16{1}); !errors.Is(err, impl.ErrNoFormat) {
		t.Fatalf("ConvertInt16: want ErrNoFormat, got %v", err)
	}
	if _, err := tr.ConvertToInt16([]float32{0.1}); !errors.Is(err, impl.ErrNoFormat) {
		t.Fatalf("ConvertToInt16: want ErrNoFormat, got %v", err)
	}
}

func TestConvertDirectionMismatch(t *testing.T) {
	tr := impl.NewSampleFormatTranscoder(testConfig(false))
	declareIntToFloat(t, tr, impl.LayoutPlanar, impl.LayoutPlanar, 1)
	if _, err := tr.ConvertToInt16([]float32{0.1}); !errors.Is(err, impl.ErrFormatMismatch) {
		t.Fatalf("want ErrFormatMismatch, got %v", err)
	}
}

func TestDeclareIdempotentAndConflict(t *testing.T) {
	tr := impl.NewSampleFormatTranscoder(testConfig(false))
	src := impl.FormatSpec{Kind: impl.KindInt16, Layout: impl.LayoutPlanar, Channels: 2}
	dst := impl.FormatSpec{Kind: impl.KindFloat32, Layout: impl.LayoutPlanar, Channels: 2}
	if err := tr.Declare(src, dst); err != nil {
		t.Fatalf("first declare: %v", err)
	}
	if err := tr.Declare(src, dst); err != nil {
		t.Fatalf("idempotent declare: %v", err)
	}
	if got := tr.Stats().Declarations; got != 1 {
		t.Fatalf("idempotent declare must not count twice, got %d", got)
	}
	other := dst
	other.Layout = impl.LayoutInterleaved
	if err := tr.Declare(src, other); !errors.Is(err, impl.ErrFormatConflict) {
		t.Fatalf("want ErrFormatConflict, got %v", err)
	}
}

func TestPlanarToInterleaved(t *testing.T) {
	tr := impl.NewSampleFormatTranscoder(testConfig(false))
	declareIntToFloat(t, tr, impl.LayoutPlanar, impl.LayoutInterleaved, 2)
	out, err := tr.ConvertInt16([]int16{1000, 2000, 3000, 4000})
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	want := []float64{1000, 3000, 2000, 4000}
	if len(out) != len(want) {
		t.Fatalf("want %d samples, got %d", len(want), len(out))
	}
	for i, w := range want {
		if !near(float64(out[i]), w/32768.0, 1e-3) {
			t.Fatalf("sample %d: want %.6f, got %.6f", i, w/32768.0, out[i])
		}
	}
}

func TestInterleavedToPlanar(t *testing.T) {
	tr := impl.NewSampleFormatTranscoder(testConfig(false))
	declareIntToFloat(t, tr, impl.LayoutInterleaved, impl.LayoutPlanar, 2)
	out, err := tr.ConvertInt16([]int16{100, 200, 300, 400})
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	want := []float64{100, 300, 200, 400}
	if len(out) != len(want) {
		t.Fatalf("want %d samples, got %d", len(want), len(out))
	}
	for i, w := range want {
		if !near(float64(out[i]), w/32768.0, 1e-3) {
			t.Fatalf("sample %d: want %.6f, got %.6f", i, w/32768.0, out[i])
		}
	}
}

func TestPositiveScale(t *testing.T) {
	tr := impl.NewSampleFormatTranscoder(testConfig(false))
	declareIntToFloat(t, tr, impl.LayoutPlanar, impl.LayoutPlanar, 1)
	out, err := tr.ConvertInt16([]int16{0, 16384, 32767})
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if out[0] != 0 {
		t.Fatalf("0 must map to 0, got %.9f", out[0])
	}
	if !near(float64(out[1]), 0.5, 1e-3) {
		t.Fatalf("16384 must map near 0.5, got %.9f", out[1])
	}
	if !near(float64(out[2]), 0.99997, 1e-3) {
		t.Fatalf("32767 must map near 0.99997, got %.9f", out[2])
	}
}

func TestNegativeScale(t *testing.T) {
	tr := impl.NewSampleFormatTranscoder(testConfig(false))
	declareIntToFloat(t, tr, impl.LayoutPlanar, impl.LayoutPlanar, 1)
	out, err := tr.ConvertInt16([]int16{-16384, -1000})
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if !near(float64(out[0]), -0.5, 1e-3) {
		t.Fatalf("-16384 must map near -0.5, got %.9f", out[0])
	}
	if !near(float64(out[1]), -1000.0/32768.0, 1e-3) {
		t.Fatalf("-1000 must map near %.9f, got %.9f", -1000.0/32768.0, out[1])
	}
}

func TestFloatToIntNoDither(t *testing.T) {
	tr := impl.NewSampleFormatTranscoder(testConfig(false))
	declareFloatToInt(t, tr, impl.LayoutPlanar, impl.LayoutPlanar, 1)
	out, err := tr.ConvertToInt16([]float32{0.5, -0.5, 0.25})
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	want := []int16{16384, -16384, 8192}
	for i, w := range want {
		if out[i] != w {
			t.Fatalf("sample %d: want %d, got %d", i, w, out[i])
		}
	}
}

func TestFloatToIntClamps(t *testing.T) {
	tr := impl.NewSampleFormatTranscoder(testConfig(false))
	declareFloatToInt(t, tr, impl.LayoutPlanar, impl.LayoutPlanar, 1)
	out, err := tr.ConvertToInt16([]float32{1.5, -1.5})
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if out[0] != 32767 || out[1] != -32768 {
		t.Fatalf("want [32767 -32768], got %v", out)
	}
}

func TestDitherAmplitude(t *testing.T) {
	tr := impl.NewSampleFormatTranscoder(testConfig(true))
	declareFloatToInt(t, tr, impl.LayoutPlanar, impl.LayoutPlanar, 1)
	in := make([]float32, 8)
	for i := range in {
		in[i] = 0.2500152587890625
	}
	out, err := tr.ConvertToInt16(in)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	for i, v := range out {
		if v < 8191 || v > 8194 {
			t.Fatalf("sample %d out of dither range: %d", i, v)
		}
	}
	if tr.DitherState() == 0 {
		t.Fatal("dither state must advance after conversion")
	}
}

func TestRemainingSamples(t *testing.T) {
	tr := impl.NewSampleFormatTranscoder(testConfig(false))
	declareIntToFloat(t, tr, impl.LayoutPlanar, impl.LayoutPlanar, 2)
	out, err := tr.ConvertInt16([]int16{1, 2, 3, 4, 5})
	if err != nil {
		t.Fatalf("first convert: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("want 2 frames = 4 samples, got %d", len(out))
	}
	if got := tr.RemainingSamples(); got != 1 {
		t.Fatalf("want 1 remaining sample, got %d", got)
	}
	out, err = tr.ConvertInt16([]int16{7})
	if err != nil {
		t.Fatalf("second convert: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("want 1 frame = 2 samples, got %d", len(out))
	}
	if got := tr.RemainingSamples(); got != 0 {
		t.Fatalf("want 0 remaining samples, got %d", got)
	}
}

func TestReset(t *testing.T) {
	tr := impl.NewSampleFormatTranscoder(testConfig(false))
	declareIntToFloat(t, tr, impl.LayoutPlanar, impl.LayoutPlanar, 1)
	if _, err := tr.ConvertInt16([]int16{1000}); err != nil {
		t.Fatalf("convert: %v", err)
	}
	if err := tr.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if _, ok := tr.SourceFormat(); ok {
		t.Fatal("reset must clear the format declaration")
	}
	if got := tr.RemainingSamples(); got != 0 {
		t.Fatalf("reset must clear leftovers, got %d", got)
	}
	if _, err := tr.ConvertInt16([]int16{1}); !errors.Is(err, impl.ErrNoFormat) {
		t.Fatalf("want ErrNoFormat after reset, got %v", err)
	}
	if s := tr.Stats(); s.Samples != 0 || s.Blocks != 0 {
		t.Fatalf("reset must clear stats, got %+v", s)
	}
}

func TestSnapshotRestore(t *testing.T) {
	tr := impl.NewSampleFormatTranscoder(testConfig(true))
	declareFloatToInt(t, tr, impl.LayoutInterleaved, impl.LayoutPlanar, 2)
	if _, err := tr.ConvertToInt16([]float32{0.1, 0.2, 0.3, 0.4}); err != nil {
		t.Fatalf("convert: %v", err)
	}
	snap := tr.Snapshot()
	if snap.Version != 1 || !snap.HasFormat || snap.Stats.Samples != 4 {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	next := impl.NewSampleFormatTranscoder(testConfig(true))
	if err := next.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	src, ok := next.SourceFormat()
	if !ok || src.Kind != impl.KindFloat32 || src.Channels != 2 {
		t.Fatalf("source not restored: %+v ok=%v", src, ok)
	}
	if next.RemainingSamples() != 0 || next.DitherState() != tr.DitherState() {
		t.Fatalf("state not restored: remaining=%d state=%d", next.RemainingSamples(), next.DitherState())
	}
	out, err := next.ConvertToInt16([]float32{0.3, 0.4})
	if err != nil {
		t.Fatalf("convert after restore: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("want 2 samples after restore, got %d", len(out))
	}
	bad := snap
	bad.Version = 2
	if err := next.Restore(bad); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("bad version: want ErrSnapshotMismatch, got %v", err)
	}
	other := impl.NewSampleFormatTranscoder(impl.TranscoderConfig{Dither: false, MaxChannels: 8, MaxBlockSamples: 4096})
	if err := other.Restore(snap); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("config mismatch: want ErrSnapshotMismatch, got %v", err)
	}
}
