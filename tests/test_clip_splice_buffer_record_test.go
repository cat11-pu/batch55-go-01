package task

import (
	"math"
	"testing"

	impl "gsb/batch55-go-av-06"
)

func auditRecordGain(t *testing.T, curve impl.FadeCurve, overlapIndex int, previousImpulse bool) float64 {
	t.Helper()
	buffer, err := impl.NewClipSpliceBuffer(impl.SpliceConfig{
		Capacity: 2000,
		PreRoll:  240,
		Curve:    curve,
	})
	if err != nil {
		t.Fatalf("create gain probe: %v", err)
	}

	previous := make([]float64, 480)
	next := make([]float64, 480)
	if previousImpulse {
		previous[240+overlapIndex] = 1
	} else {
		next[overlapIndex] = 1
	}
	if err := buffer.Append(previous); err != nil {
		t.Fatalf("append previous impulse: %v", err)
	}
	if err := buffer.Append(next); err != nil {
		t.Fatalf("append next impulse: %v", err)
	}

	output, err := buffer.Pull(240 + overlapIndex + 1)
	if err != nil {
		t.Fatalf("pull gain probe: %v", err)
	}
	return output[240+overlapIndex]
}

func TestClipSpliceAuditRecord(t *testing.T) {
	previous := ramp(480, 0, 0.001)
	next := ramp(480, 1, 0.001)
	buffer := newBuffer(t, 2000, 240)
	if err := buffer.Append(previous); err != nil {
		t.Fatalf("append previous: %v", err)
	}
	if err := buffer.Append(next); err != nil {
		t.Fatalf("append next: %v", err)
	}

	head, err := buffer.Pull(240)
	if err != nil {
		t.Fatalf("pull head: %v", err)
	}
	if len(head) != 240 {
		t.Fatalf("head length=%d want 240", len(head))
	}
	for i := range previous[:240] {
		if head[i] != previous[i] {
			t.Fatalf("head sample %d: got %v want %v", i, head[i], previous[i])
		}
	}
	t.Logf("head 240 samples verified; first=%v last=%v", head[0], head[239])

	const probeIndex = 220
	previousGain := auditRecordGain(t, impl.CurveEqualPower, probeIndex, true)
	nextGain := auditRecordGain(t, impl.CurveEqualPower, probeIndex, false)
	wantPrevious := math.Cos(float64(probeIndex) / 240 * math.Pi / 2)
	wantNext := math.Sin(float64(probeIndex) / 240 * math.Pi / 2)
	if math.Abs(previousGain-wantPrevious) > 1e-15 {
		t.Fatalf("equal previous gain=%v want %v", previousGain, wantPrevious)
	}
	if math.Abs(nextGain-wantNext) > 1e-15 {
		t.Fatalf("equal next gain=%v want %v", nextGain, wantNext)
	}
	powerSum := previousGain*previousGain + nextGain*nextGain
	if math.Abs(powerSum-1) > 1e-12 {
		t.Fatalf("equal power sum=%v", powerSum)
	}
	t.Logf("equal-power k=220: prevGain=%.17g nextGain=%.17g sum=%.17g",
		previousGain, nextGain, powerSum)

	sqrtPrevious := auditRecordGain(t, impl.CurveSqrtRamp, probeIndex, true)
	sqrtNext := auditRecordGain(t, impl.CurveSqrtRamp, probeIndex, false)
	wantSqrtPrevious := math.Sqrt(1 - float64(probeIndex)/240)
	wantSqrtNext := math.Sqrt(float64(probeIndex) / 240)
	if math.Abs(sqrtPrevious-wantSqrtPrevious) > 1e-15 ||
		math.Abs(sqrtNext-wantSqrtNext) > 1e-15 {
		t.Fatalf("sqrt gains=(%v,%v) want=(%v,%v)",
			sqrtPrevious, sqrtNext, wantSqrtPrevious, wantSqrtNext)
	}
	if sum := sqrtPrevious*sqrtPrevious + sqrtNext*sqrtNext; math.Abs(sum-1) > 1e-12 {
		t.Fatalf("sqrt power sum=%v", sum)
	}

	shortBuffer := newBuffer(t, 2000, 240)
	shortPrevious := ramp(100, 0, 0.001)
	shortNext := ramp(480, 1, 0.001)
	if err := shortBuffer.Append(shortPrevious); err != nil {
		t.Fatalf("append short previous: %v", err)
	}
	if err := shortBuffer.Append(shortNext); err != nil {
		t.Fatalf("append long next: %v", err)
	}
	if available := shortBuffer.Available(); available != 480 {
		t.Fatalf("short available=%d want 480", available)
	}
	shortOutput, err := shortBuffer.Pull(480)
	if err != nil {
		t.Fatalf("pull short splice: %v", err)
	}
	if len(shortOutput) != 480 {
		t.Fatalf("short output length=%d want 480", len(shortOutput))
	}
	for i := 0; i < 380; i++ {
		if shortOutput[100+i] != shortNext[100+i] {
			t.Fatalf("short tail sample %d: got %v want %v",
				100+i, shortOutput[100+i], shortNext[100+i])
		}
	}
	stats := shortBuffer.Stats()
	if stats.OverlapSamples != 100 || stats.ConsumedClips != 2 {
		t.Fatalf("short stats overlap=%d consumed=%d want 100/2",
			stats.OverlapSamples, stats.ConsumedClips)
	}
	t.Logf("short previous=100 preroll=240: output total=%d overlap=%d",
		len(shortOutput), stats.OverlapSamples)
}
