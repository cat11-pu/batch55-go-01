package task

import (
	"errors"
	"math"
	"sync"
)

var (
	// ErrInvalidConfig 表示缓冲配置不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidClip 表示追加的片段为空。
	ErrInvalidClip = errors.New("invalid clip")
	// ErrInvalidRequest 表示取值长度或预卷深度不合法。
	ErrInvalidRequest = errors.New("invalid request")
	// ErrInvalidCurve 表示淡化曲线取值不合法。
	ErrInvalidCurve = errors.New("invalid curve")
	// ErrCapacityExceeded 表示追加后会超出缓冲上限。
	ErrCapacityExceeded = errors.New("capacity exceeded")
	// ErrUnderrun 表示尚可输出的样本不足本次请求。
	ErrUnderrun = errors.New("underrun")
	// ErrSnapshotMismatch 表示快照版本或配置与当前实例不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

const snapshotVersion = 1

// FadeCurve 是交叠区的淡化曲线。
type FadeCurve int

const (
	// CurveEqualPower 是平方和恒为一的等功率曲线。
	CurveEqualPower FadeCurve = iota
	// CurveSqrtRamp 是开方斜坡曲线，同样保持功率互补。
	CurveSqrtRamp
)

// SpliceConfig 是拼接缓冲的静态配置。
type SpliceConfig struct {
	// Capacity 是未输出样本数的上限。
	Capacity int
	// PreRoll 是拼接点之前的预卷深度。
	PreRoll int
	// Curve 是初始交叠区淡化曲线。
	Curve FadeCurve
}

// ClipState 是一个片段在快照里的状态。
type ClipState struct {
	// Samples 是片段的原始样本。
	Samples []float64
	// Overlap 是该片段与后一片段的交叠长度。
	Overlap int
	// Curve 是该片段与后一片段排定接缝时使用的曲线。
	Curve FadeCurve
}

// SpliceStats 汇总追加、取值与交叠计数。
type SpliceStats struct {
	AppendedClips   int
	AppendedSamples int
	PulledSamples   int
	ConsumedClips   int
	OverlapSamples  int
	Underruns       int
	CapacityRejects int
	Rejects         int
}

// SpliceSnapshot 是拼接缓冲的可持久化快照。
type SpliceSnapshot struct {
	Version  int
	Config   SpliceConfig
	Curve    FadeCurve
	Queue    []ClipState
	Position int
	Consumed int
	Stats    SpliceStats
}

type queuedClip struct {
	samples []float64
	overlap int
	curve   FadeCurve
}

// ClipSpliceBuffer 缓冲片段序列并连续输出样本。
type ClipSpliceBuffer struct {
	mu sync.Mutex

	cfg      SpliceConfig
	curve    FadeCurve
	clips    []*queuedClip
	position int
	stats    SpliceStats
}

func validCurve(curve FadeCurve) bool {
	return curve == CurveEqualPower || curve == CurveSqrtRamp
}

func cloneSamples(samples []float64) []float64 {
	if len(samples) == 0 {
		return nil
	}
	return append(make([]float64, 0, len(samples)), samples...)
}

// seamGains returns the complementary gains at overlap point index. The ratio
// uses the overlap length as the discrete ramp denominator so point zero is
// the incoming block's full gain and every overlap point has a defined ratio.
func seamGains(curve FadeCurve, index, overlap int) (float64, float64) {
	ratio := float64(index) / float64(overlap)
	switch curve {
	case CurveSqrtRamp:
		return math.Sqrt(1 - ratio), math.Sqrt(ratio)
	default:
		angle := ratio * math.Pi / 2
		return math.Cos(angle), math.Sin(angle)
	}
}

// NewClipSpliceBuffer 按配置创建拼接缓冲。
func NewClipSpliceBuffer(cfg SpliceConfig) (*ClipSpliceBuffer, error) {
	if cfg.Capacity <= 0 || cfg.PreRoll < 0 || cfg.PreRoll > cfg.Capacity || !validCurve(cfg.Curve) {
		return nil, ErrInvalidConfig
	}
	return &ClipSpliceBuffer{
		cfg:   cfg,
		curve: cfg.Curve,
	}, nil
}

// Append 把一个新片段接到缓冲队列尾部。
func (b *ClipSpliceBuffer) Append(samples []float64) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if len(samples) == 0 {
		b.stats.Rejects++
		return ErrInvalidClip
	}

	if b.availableLocked()+len(samples) > b.cfg.Capacity {
		b.stats.CapacityRejects++
		return ErrCapacityExceeded
	}

	copied := cloneSamples(samples)
	clip := &queuedClip{samples: copied}

	if lastIndex := len(b.clips) - 1; lastIndex >= 0 {
		previous := b.clips[lastIndex]
		availablePrevious := len(previous.samples)
		if lastIndex == 0 {
			availablePrevious -= b.position
			if availablePrevious < 0 {
				availablePrevious = 0
			}
		}

		overlap := b.cfg.PreRoll
		if overlap > availablePrevious {
			overlap = availablePrevious
		}
		if overlap > len(copied) {
			overlap = len(copied)
		}
		if overlap < 0 {
			overlap = 0
		}

		previous.overlap = overlap
		previous.curve = b.curve
	}

	b.clips = append(b.clips, clip)
	b.stats.AppendedClips++
	b.stats.AppendedSamples += len(copied)
	return nil
}

// Pull 取走接下来的 n 个输出样本。
func (b *ClipSpliceBuffer) Pull(n int) ([]float64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if n <= 0 {
		return nil, ErrInvalidRequest
	}
	if b.availableLocked() < n {
		b.stats.Underruns++
		return nil, ErrUnderrun
	}

	output := make([]float64, 0, n)
	wanted := n
	for wanted > 0 {
		front := b.clips[0]
		frontLength := len(front.samples)

		if front.overlap == 0 || len(b.clips) == 1 {
			take := min(wanted, frontLength-b.position)
			output = append(output, front.samples[b.position:b.position+take]...)
			b.position += take
			wanted -= take

			if b.position == frontLength {
				b.stats.ConsumedClips++
				b.clips = b.clips[1:]
				b.position = 0
			}
			continue
		}

		overlap := front.overlap
		overlapStart := frontLength - overlap
		next := b.clips[1]

		if b.position < overlapStart {
			take := min(wanted, overlapStart-b.position)
			output = append(output, front.samples[b.position:b.position+take]...)
			b.position += take
			wanted -= take
			continue
		}

		overlapDone := b.position - overlapStart
		overlapRemaining := overlap - overlapDone
		take := min(wanted, overlapRemaining)
		for offset := 0; offset < take; offset++ {
			overlapIndex := overlapDone + offset
			frontIndex := overlapStart + overlapIndex
			previousGain, nextGain := seamGains(front.curve, overlapIndex, overlap)
			mixed := previousGain*front.samples[frontIndex] + nextGain*next.samples[overlapIndex]
			output = append(output, mixed)
		}

		b.position += take
		b.stats.OverlapSamples += take
		wanted -= take

		if b.position == frontLength {
			b.stats.ConsumedClips++
			b.clips = b.clips[1:]
			b.position = overlap
		}
	}

	b.stats.PulledSamples += n
	return output, nil
}

// Available 返回当前还可输出的样本数。
func (b *ClipSpliceBuffer) Available() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.availableLocked()
}

// SetPreRoll 设置后续拼接点的预卷深度。
func (b *ClipSpliceBuffer) SetPreRoll(n int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n < 0 || n > b.cfg.Capacity {
		return ErrInvalidRequest
	}
	b.cfg.PreRoll = n
	return nil
}

// SetCurve 设置后续接缝使用的淡化曲线。
func (b *ClipSpliceBuffer) SetCurve(curve FadeCurve) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !validCurve(curve) {
		return ErrInvalidCurve
	}
	b.curve = curve
	return nil
}

// PendingClips 返回尚未消费完的片段数。
func (b *ClipSpliceBuffer) PendingClips() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.clips)
}

// ConsumedClips 返回已经完全输出的片段数。
func (b *ClipSpliceBuffer) ConsumedClips() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.stats.ConsumedClips
}

// Snapshot 导出队列、位置与计数。
func (b *ClipSpliceBuffer) Snapshot() SpliceSnapshot {
	b.mu.Lock()
	defer b.mu.Unlock()

	queue := make([]ClipState, 0, len(b.clips))
	for _, clip := range b.clips {
		queue = append(queue, ClipState{
			Samples: cloneSamples(clip.samples),
			Overlap: clip.overlap,
			Curve:   clip.curve,
		})
	}

	return SpliceSnapshot{
		Version:  snapshotVersion,
		Config:   b.cfg,
		Curve:    b.curve,
		Queue:    queue,
		Position: b.position,
		Consumed: b.stats.ConsumedClips,
		Stats:    b.stats,
	}
}

// Restore 从快照恢复队列与位置。
func (b *ClipSpliceBuffer) Restore(snapshot SpliceSnapshot) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if snapshot.Version != snapshotVersion ||
		snapshot.Config.Capacity != b.cfg.Capacity ||
		snapshot.Config.PreRoll != b.cfg.PreRoll ||
		!validCurve(snapshot.Curve) {
		return ErrSnapshotMismatch
	}

	restoredClips := make([]*queuedClip, 0, len(snapshot.Queue))
	for index, state := range snapshot.Queue {
		if state.Overlap < 0 || state.Overlap > len(state.Samples) {
			return ErrSnapshotMismatch
		}
		if state.Overlap > 0 && (index+1 >= len(snapshot.Queue) || state.Overlap > len(snapshot.Queue[index+1].Samples)) {
			return ErrSnapshotMismatch
		}

		curve := state.Curve
		if !validCurve(curve) {
			curve = snapshot.Curve
		}
		restoredClips = append(restoredClips, &queuedClip{
			samples: cloneSamples(state.Samples),
			overlap: state.Overlap,
			curve:   curve,
		})
	}

	position := snapshot.Position
	if len(restoredClips) == 0 {
		if position != 0 {
			return ErrSnapshotMismatch
		}
	} else if position < 0 || position > len(restoredClips[0].samples) {
		return ErrSnapshotMismatch
	}

	b.clips = restoredClips
	b.position = position
	b.curve = snapshot.Curve
	b.stats = snapshot.Stats
	b.stats.ConsumedClips = snapshot.Consumed
	return nil
}

// Stats 返回追加、取值与交叠计数。
func (b *ClipSpliceBuffer) Stats() SpliceStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.stats
}

// Reset 清空队列、位置与计数。
func (b *ClipSpliceBuffer) Reset() error {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.clips = nil
	b.position = 0
	b.stats = SpliceStats{}
	b.curve = b.cfg.Curve
	return nil
}

func (b *ClipSpliceBuffer) availableLocked() int {
	if len(b.clips) == 0 {
		return 0
	}

	total := 0
	for index, clip := range b.clips {
		usedHead := b.position
		if index > 0 {
			usedHead = b.clips[index-1].overlap
		}
		if usedHead > len(clip.samples) {
			usedHead = len(clip.samples)
		}

		if clip.overlap == 0 || index == len(b.clips)-1 {
			total += len(clip.samples) - usedHead
			continue
		}

		overlapStart := len(clip.samples) - clip.overlap
		if usedHead < overlapStart {
			total += overlapStart - usedHead
			total += clip.overlap
		} else {
			total += len(clip.samples) - usedHead
		}
	}
	return total
}
