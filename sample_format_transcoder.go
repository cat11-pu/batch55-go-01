package task

import (
	"errors"
	"math"
	"sync"
)

var (
	// ErrInvalidChannels 表示通道数不合法或源目标不一致。
	ErrInvalidChannels = errors.New("invalid channel count")
	// ErrInvalidFormat 表示采样格式或布局不受支持。
	ErrInvalidFormat = errors.New("invalid sample format")
	// ErrFormatConflict 表示已有声明与新的声明不一致。
	ErrFormatConflict = errors.New("format conflict")
	// ErrNoFormat 表示还没有声明转换格式。
	ErrNoFormat = errors.New("no declared format")
	// ErrFormatMismatch 表示调用的转换方向与声明不一致。
	ErrFormatMismatch = errors.New("format direction mismatch")
	// ErrBlockTooLarge 表示单次输入样本数超过上限。
	ErrBlockTooLarge = errors.New("block too large")
	// ErrSnapshotMismatch 表示快照版本或配置与当前实例不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

// SampleKind 是采样值的存储类型。
type SampleKind int

const (
	// KindInt16 是 16 位有符号整型采样。
	KindInt16 SampleKind = iota
	// KindInt32 是 32 位有符号整型采样。
	KindInt32
	// KindFloat32 是 32 位浮点采样。
	KindFloat32
)

// SampleLayout 是通道在样本序列中的排列方式。
type SampleLayout int

const (
	// LayoutPlanar 是每个通道连续存放的平面布局。
	LayoutPlanar SampleLayout = iota
	// LayoutInterleaved 是逐帧交错存放的布局。
	LayoutInterleaved
)

// FormatSpec 描述一种采样格式、布局与通道数。
type FormatSpec struct {
	Kind     SampleKind
	Layout   SampleLayout
	Channels int
}

// TranscoderConfig 是转换器的静态配置。
type TranscoderConfig struct {
	Dither          bool
	MaxChannels     int
	MaxBlockSamples int
}

// TranscoderStats 汇总转换与拒绝计数。
type TranscoderStats struct {
	Blocks       int
	Samples      int
	Declarations int
	Rejected     int
}

// TranscoderSnapshot 是格式声明、补偿序列与残留样本的快照。
type TranscoderSnapshot struct {
	Version     int
	Config      TranscoderConfig
	Source      FormatSpec
	Target      FormatSpec
	HasFormat   bool
	DitherState uint16
	Leftover16  []int16
	Leftover32  []float32
	Stats       TranscoderStats
}

// SampleFormatTranscoder 负责在平面与交错布局、整型与浮点格式之间转换。
type SampleFormatTranscoder struct {
	mu sync.Mutex

	cfg       TranscoderConfig
	source    FormatSpec
	target    FormatSpec
	hasFormat bool

	ditherState uint16
	leftover16  []int16
	leftover32  []float32

	stats TranscoderStats
}

// NewSampleFormatTranscoder 按配置创建转换器。
func NewSampleFormatTranscoder(cfg TranscoderConfig) *SampleFormatTranscoder {
	return &SampleFormatTranscoder{cfg: cfg}
}

const (
	snapshotVersion = 1
	ditherSeed      = uint16(0xACE1)
	// x^16 + x^14 + x^13 + x^11 + 1，Galois 形式的 16 位最大长度 LFSR。
	ditherPolynomial = uint16(0xB400)
)

// Config 返回实际生效的配置。
func (t *SampleFormatTranscoder) Config() TranscoderConfig {
	return t.cfg
}

// Declare 声明源与目标格式；重复声明相同格式必须幂等。
func (t *SampleFormatTranscoder) Declare(src, dst FormatSpec) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if !t.validChannels(src, dst) {
		t.stats.Rejected++
		return ErrInvalidChannels
	}
	if !validDirection(src, dst) {
		t.stats.Rejected++
		return ErrInvalidFormat
	}

	if t.hasFormat {
		if t.source == src && t.target == dst {
			return nil
		}
		t.stats.Rejected++
		return ErrFormatConflict
	}

	t.source = src
	t.target = dst
	t.hasFormat = true
	t.stats.Declarations++
	return nil
}

// SourceFormat 返回已声明的源格式以及是否存在声明。
func (t *SampleFormatTranscoder) SourceFormat() (FormatSpec, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.source, t.hasFormat
}

// TargetFormat 返回已声明的目标格式以及是否存在声明。
func (t *SampleFormatTranscoder) TargetFormat() (FormatSpec, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.target, t.hasFormat
}

// ConvertInt16 把整型样本转换成浮点样本。
func (t *SampleFormatTranscoder) ConvertInt16(in []int16) ([]float32, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if !t.hasFormat {
		return nil, ErrNoFormat
	}
	if t.source.Kind != KindInt16 || t.target.Kind != KindFloat32 {
		return nil, ErrFormatMismatch
	}
	if len(in) > 0 && len(in) > t.cfg.MaxBlockSamples {
		t.stats.Rejected++
		return nil, ErrBlockTooLarge
	}
	if len(in) == 0 {
		return []float32{}, nil
	}

	samples := make([]int16, 0, len(t.leftover16)+len(in))
	samples = append(samples, t.leftover16...)
	samples = append(samples, in...)

	frames := len(samples) / t.source.Channels
	t.leftover16 = append(t.leftover16[:0], samples[frames*t.source.Channels:]...)
	if frames == 0 {
		return []float32{}, nil
	}

	out := make([]float32, frames*t.source.Channels)
	for frame := 0; frame < frames; frame++ {
		for channel := 0; channel < t.source.Channels; channel++ {
			srcIndex := sampleIndex(t.source.Layout, frame, channel, frames, t.source.Channels)
			dstIndex := sampleIndex(t.target.Layout, frame, channel, frames, t.target.Channels)
			out[dstIndex] = float32(samples[srcIndex]) / 32768.0
		}
	}

	t.stats.Blocks++
	t.stats.Samples += len(out)
	return out, nil
}

// ConvertToInt16 把浮点样本转换成整型样本并叠加量化补偿。
func (t *SampleFormatTranscoder) ConvertToInt16(in []float32) ([]int16, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if !t.hasFormat {
		return nil, ErrNoFormat
	}
	if t.source.Kind != KindFloat32 || t.target.Kind != KindInt16 {
		return nil, ErrFormatMismatch
	}
	if len(in) > 0 && len(in) > t.cfg.MaxBlockSamples {
		t.stats.Rejected++
		return nil, ErrBlockTooLarge
	}
	if len(in) == 0 {
		return []int16{}, nil
	}

	samples := make([]float32, 0, len(t.leftover32)+len(in))
	samples = append(samples, t.leftover32...)
	samples = append(samples, in...)

	frames := len(samples) / t.source.Channels
	t.leftover32 = append(t.leftover32[:0], samples[frames*t.source.Channels:]...)
	if frames == 0 {
		return []int16{}, nil
	}

	out := make([]int16, frames*t.source.Channels)
	for frame := 0; frame < frames; frame++ {
		for channel := 0; channel < t.source.Channels; channel++ {
			srcIndex := sampleIndex(t.source.Layout, frame, channel, frames, t.source.Channels)
			dstIndex := sampleIndex(t.target.Layout, frame, channel, frames, t.target.Channels)
			out[dstIndex] = t.quantize(samples[srcIndex])
		}
	}

	t.stats.Blocks++
	t.stats.Samples += len(out)
	return out, nil
}

// RemainingSamples 返回尚未凑齐一帧而暂存的样本数。
func (t *SampleFormatTranscoder) RemainingSamples() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.leftover16) + len(t.leftover32)
}

// DitherState 返回量化补偿移位寄存器的当前值。
func (t *SampleFormatTranscoder) DitherState() uint16 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.ditherState
}

// Reset 清空格式声明、残留样本与补偿序列。
func (t *SampleFormatTranscoder) Reset() error {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.source = FormatSpec{}
	t.target = FormatSpec{}
	t.hasFormat = false
	t.ditherState = 0
	t.leftover16 = nil
	t.leftover32 = nil
	t.stats = TranscoderStats{}
	return nil
}

// Snapshot 导出格式声明、补偿序列状态与残留样本。
func (t *SampleFormatTranscoder) Snapshot() TranscoderSnapshot {
	t.mu.Lock()
	defer t.mu.Unlock()

	return TranscoderSnapshot{
		Version:     snapshotVersion,
		Config:      t.cfg,
		Source:      t.source,
		Target:      t.target,
		HasFormat:   t.hasFormat,
		DitherState: t.ditherState,
		Leftover16:  append([]int16(nil), t.leftover16...),
		Leftover32:  append([]float32(nil), t.leftover32...),
		Stats:       t.stats,
	}
}

// Restore 从快照恢复格式声明与补偿序列状态。
func (t *SampleFormatTranscoder) Restore(snap TranscoderSnapshot) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if snap.Version != snapshotVersion || snap.Config != t.cfg {
		return ErrSnapshotMismatch
	}
	if snap.HasFormat {
		if !t.validChannels(snap.Source, snap.Target) || !validDirection(snap.Source, snap.Target) {
			return ErrSnapshotMismatch
		}
		if snap.Source.Kind == KindInt16 {
			if len(snap.Leftover32) != 0 {
				return ErrSnapshotMismatch
			}
		} else if len(snap.Leftover16) != 0 {
			return ErrSnapshotMismatch
		}
		if len(snap.Leftover16) >= snap.Source.Channels || len(snap.Leftover32) >= snap.Source.Channels {
			return ErrSnapshotMismatch
		}
	}

	t.source = snap.Source
	t.target = snap.Target
	t.hasFormat = snap.HasFormat
	t.ditherState = snap.DitherState
	t.leftover16 = append([]int16(nil), snap.Leftover16...)
	t.leftover32 = append([]float32(nil), snap.Leftover32...)
	t.stats = snap.Stats
	return nil
}

// Stats 返回转换与拒绝计数。
func (t *SampleFormatTranscoder) Stats() TranscoderStats {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.stats
}

func (t *SampleFormatTranscoder) validChannels(src, dst FormatSpec) bool {
	return src.Channels > 0 &&
		src.Channels == dst.Channels &&
		src.Channels <= t.cfg.MaxChannels
}

func validDirection(src, dst FormatSpec) bool {
	if !validLayout(src.Layout) || !validLayout(dst.Layout) {
		return false
	}
	return (src.Kind == KindInt16 && dst.Kind == KindFloat32) ||
		(src.Kind == KindFloat32 && dst.Kind == KindInt16)
}

func validLayout(layout SampleLayout) bool {
	return layout == LayoutPlanar || layout == LayoutInterleaved
}

func sampleIndex(layout SampleLayout, frame, channel, frames, channels int) int {
	if layout == LayoutPlanar {
		return channel*frames + frame
	}
	return frame*channels + channel
}

func (t *SampleFormatTranscoder) quantize(sample float32) int16 {
	scaled := float64(sample) * 32768.0
	if t.cfg.Dither {
		scaled += t.nextDither()
	}
	if math.IsNaN(scaled) {
		return 0
	}

	rounded := math.Round(scaled)
	switch {
	case rounded > 32767:
		return 32767
	case rounded < -32768:
		return -32768
	default:
		return int16(rounded)
	}
}

func (t *SampleFormatTranscoder) nextDither() float64 {
	if t.ditherState == 0 {
		t.ditherState = ditherSeed
	}
	feedback := t.ditherState & 1
	t.ditherState >>= 1
	if feedback != 0 {
		t.ditherState ^= ditherPolynomial
	}

	// 把 16 位状态映射到 [-0.5, 0.5) 个 int16 LSB。
	return float64(t.ditherState)/65536.0 - 0.5
}
