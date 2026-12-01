package task

import (
	"errors"
	"math"
	"sync"
)

var (
	// ErrInvalidConfig 表示采样率、声速、通道上限或延迟上限不合法。
	ErrInvalidConfig = errors.New("invalid aligner config")
	// ErrInvalidPosition 表示阵元坐标不是有限数或落在参考线左侧。
	ErrInvalidPosition = errors.New("invalid mic position")
	// ErrChannelLimit 表示阵元数量超过上限。
	ErrChannelLimit = errors.New("channel limit reached")
	// ErrDelayOutOfRange 表示该阵元在可达方位上的延迟超过上限。
	ErrDelayOutOfRange = errors.New("delay out of range")
	// ErrInvalidSteer 表示指向方位不是有限数或超出正负九十度。
	ErrInvalidSteer = errors.New("invalid steer angle")
	// ErrNotSteered 表示还没有设置指向方位。
	ErrNotSteered = errors.New("steer not set")
	// ErrInvalidChannel 表示通道下标越界。
	ErrInvalidChannel = errors.New("invalid channel")
	// ErrChannelMismatch 表示输入块与阵元数量或块长不一致。
	ErrChannelMismatch = errors.New("channel mismatch")
	// ErrInvalidWeights 表示求和权重长度不符或取值不合法。
	ErrInvalidWeights = errors.New("invalid weights")
	// ErrInvalidSample 表示输入样本不是有限数。
	ErrInvalidSample = errors.New("invalid sample")
	// ErrSnapshotMismatch 表示快照版本或配置与当前实例不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

// MicPosition 是阵元在米制平面上的坐标。
type MicPosition struct {
	X, Y float64
}

// AlignerConfig 是阵列与采样参数。
type AlignerConfig struct {
	SampleRate      int
	SoundSpeed      float64
	MaxChannels     int
	MaxDelaySamples int
}

// DelayInfo 是一个通道的延迟分解。
type DelayInfo struct {
	Channel  int
	Integer  int
	Fraction float64
	Total    float64
}

// AlignerStats 汇总对齐与拒绝计数。
type AlignerStats struct {
	Blocks   int
	Samples  int
	Rejected int
}

// AlignerSnapshot 是阵元、指向、权重、延迟线与计数的快照。
type AlignerSnapshot struct {
	Version    int
	Config     AlignerConfig
	Mics       []MicPosition
	HasSteer   bool
	AzimuthDeg float64
	Weights    []float64
	History    [][]float64
	Stats      AlignerStats
}

// MicDelayAligner 负责按声源方位对齐各通道并求和。
type MicDelayAligner struct {
	mu sync.Mutex

	cfg  AlignerConfig
	mics []MicPosition

	hasSteer   bool
	azimuthDeg float64
	hasWeights bool
	weights    []float64
	history    [][]float64

	stats AlignerStats
}

// NewMicDelayAligner 按配置创建对齐器。
func NewMicDelayAligner(cfg AlignerConfig) *MicDelayAligner {
	return &MicDelayAligner{cfg: cfg}
}

// Config 返回当前配置。
func (a *MicDelayAligner) Config() AlignerConfig {
	return a.cfg
}

// AddMic 登记一个阵元并返回通道下标。
func (a *MicDelayAligner) AddMic(pos MicPosition) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !micDelayConfigValid(a.cfg) {
		a.rejectLocked()
		return 0, ErrInvalidConfig
	}
	if !micDelayFinite(pos.X) || !micDelayFinite(pos.Y) || pos.X < 0 {
		a.rejectLocked()
		return 0, ErrInvalidPosition
	}
	if len(a.mics) >= a.cfg.MaxChannels {
		a.rejectLocked()
		return 0, ErrChannelLimit
	}

	maxDelay := pos.X / a.cfg.SoundSpeed * float64(a.cfg.SampleRate)
	if maxDelay > float64(a.cfg.MaxDelaySamples) {
		a.rejectLocked()
		return 0, ErrDelayOutOfRange
	}

	channel := len(a.mics)
	a.mics = append(a.mics, pos)
	a.history = append(a.history, nil)
	if a.hasWeights {
		a.hasWeights = false
		a.weights = nil
	}
	return channel, nil
}

// Mics 返回阵元坐标副本。
func (a *MicDelayAligner) Mics() []MicPosition {
	a.mu.Lock()
	defer a.mu.Unlock()

	out := make([]MicPosition, len(a.mics))
	copy(out, a.mics)
	return out
}

// SetSteer 设置声源方位角，单位为度。
func (a *MicDelayAligner) SetSteer(azimuthDeg float64) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !micDelayConfigValid(a.cfg) {
		a.rejectLocked()
		return ErrInvalidConfig
	}
	if !micDelayFinite(azimuthDeg) || azimuthDeg < -90 || azimuthDeg > 90 {
		a.rejectLocked()
		return ErrInvalidSteer
	}

	a.hasSteer = true
	a.azimuthDeg = azimuthDeg
	return nil
}

// SteerDeg 返回当前方位角以及是否已设置。
func (a *MicDelayAligner) SteerDeg() (float64, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.azimuthDeg, a.hasSteer
}

// SetWeights 设置各通道求和权重。
func (a *MicDelayAligner) SetWeights(weights []float64) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if len(weights) != len(a.mics) {
		a.rejectLocked()
		return ErrInvalidWeights
	}

	sum := 0.0
	for _, weight := range weights {
		if !micDelayFinite(weight) || weight < 0 {
			a.rejectLocked()
			return ErrInvalidWeights
		}
		sum += weight
	}
	if !(sum > 0) {
		a.rejectLocked()
		return ErrInvalidWeights
	}

	a.weights = append([]float64(nil), weights...)
	a.hasWeights = true
	return nil
}

// Weights 返回实际生效的求和权重。
func (a *MicDelayAligner) Weights() []float64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.effectiveWeightsLocked()
}

// DelayFor 返回一个通道的整数与小数延迟。
func (a *MicDelayAligner) DelayFor(channel int) (DelayInfo, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !micDelayConfigValid(a.cfg) {
		a.rejectLocked()
		return DelayInfo{}, ErrInvalidConfig
	}
	if !a.hasSteer {
		a.rejectLocked()
		return DelayInfo{}, ErrNotSteered
	}
	if channel < 0 || channel >= len(a.mics) {
		a.rejectLocked()
		return DelayInfo{}, ErrInvalidChannel
	}
	return a.delayForLocked(channel), nil
}

// AlignBlock 按当前方位对齐一个块并求和。
func (a *MicDelayAligner) AlignBlock(block [][]float64) ([]float64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !micDelayConfigValid(a.cfg) {
		a.rejectLocked()
		return nil, ErrInvalidConfig
	}
	if !a.hasSteer {
		a.rejectLocked()
		return nil, ErrNotSteered
	}
	if len(block) != len(a.mics) {
		a.rejectLocked()
		return nil, ErrChannelMismatch
	}
	if len(a.mics) == 0 {
		a.rejectLocked()
		return nil, ErrChannelMismatch
	}

	blockLen := len(block[0])
	if blockLen <= 0 {
		a.rejectLocked()
		return nil, ErrChannelMismatch
	}
	for _, samples := range block {
		if len(samples) != blockLen {
			a.rejectLocked()
			return nil, ErrChannelMismatch
		}
	}

	if a.hasWeights && len(a.weights) != len(a.mics) {
		a.rejectLocked()
		return nil, ErrInvalidWeights
	}
	weights := a.effectiveWeightsLocked()

	for _, samples := range block {
		for _, sample := range samples {
			if !micDelayFinite(sample) {
				a.rejectLocked()
				return nil, ErrInvalidSample
			}
		}
	}

	out := make([]float64, blockLen)
	for channel, samples := range block {
		delay := a.delayForLocked(channel)
		// For d = integer + fraction, the delayed sample is
		// (1-fraction)*x[n-integer] + fraction*x[n-integer-1].
		highWeight := 1 - delay.Fraction
		for n := range samples {
			highIndex := n - delay.Integer
			lowIndex := highIndex - 1
			delayed := highWeight*sampleAtDelayIndex(a.history[channel], samples, highIndex) +
				delay.Fraction*sampleAtDelayIndex(a.history[channel], samples, lowIndex)
			out[n] += weights[channel] * delayed
		}
	}

	historyLen := a.historyCapacityLocked()
	for channel, samples := range block {
		a.history[channel] = appendDelayTail(a.history[channel], samples, historyLen)
	}

	a.stats.Blocks++
	a.stats.Samples += blockLen
	return out, nil
}

// HistoryLen 返回延迟线当前保留的尾部样本数。
func (a *MicDelayAligner) HistoryLen() int {
	a.mu.Lock()
	defer a.mu.Unlock()

	longest := 0
	for _, samples := range a.history {
		if len(samples) > longest {
			longest = len(samples)
		}
	}
	return longest
}

// Reset 清空指向、权重、延迟线与计数，保留阵元。
func (a *MicDelayAligner) Reset() error {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.hasSteer = false
	a.azimuthDeg = 0
	a.hasWeights = false
	a.weights = nil
	a.history = make([][]float64, len(a.mics))
	a.stats = AlignerStats{}
	return nil
}

// Snapshot 导出阵元、指向、权重、延迟线与计数。
func (a *MicDelayAligner) Snapshot() AlignerSnapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.snapshotLocked()
}

// Restore 从快照恢复阵元、指向、权重与延迟线。
func (a *MicDelayAligner) Restore(snap AlignerSnapshot) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if snap.Version != 1 || snap.Config != a.cfg {
		a.rejectLocked()
		return ErrSnapshotMismatch
	}

	mics := append([]MicPosition(nil), snap.Mics...)
	if len(mics) > a.cfg.MaxChannels {
		a.rejectLocked()
		return ErrSnapshotMismatch
	}
	for _, mic := range mics {
		if !micDelayFinite(mic.X) || !micDelayFinite(mic.Y) || mic.X < 0 {
			a.rejectLocked()
			return ErrSnapshotMismatch
		}
	}

	if snap.HasSteer && (!micDelayFinite(snap.AzimuthDeg) || snap.AzimuthDeg < -90 || snap.AzimuthDeg > 90) {
		a.rejectLocked()
		return ErrSnapshotMismatch
	}

	hasWeights := len(snap.Weights) > 0
	if hasWeights {
		if len(snap.Weights) != len(mics) {
			a.rejectLocked()
			return ErrSnapshotMismatch
		}
		sum := 0.0
		for _, weight := range snap.Weights {
			if !micDelayFinite(weight) || weight < 0 {
				a.rejectLocked()
				return ErrSnapshotMismatch
			}
			sum += weight
		}
		if !(sum > 0) {
			a.rejectLocked()
			return ErrSnapshotMismatch
		}
	}

	if len(snap.History) > len(mics) {
		a.rejectLocked()
		return ErrSnapshotMismatch
	}
	maxHistory := a.cfg.MaxDelaySamples
	if maxHistory < int(^uint(0)>>1) {
		maxHistory++
	}
	history := make([][]float64, len(mics))
	for channel := range history {
		if channel >= len(snap.History) {
			continue
		}
		if len(snap.History[channel]) > maxHistory {
			a.rejectLocked()
			return ErrSnapshotMismatch
		}
		for _, sample := range snap.History[channel] {
			if !micDelayFinite(sample) {
				a.rejectLocked()
				return ErrSnapshotMismatch
			}
		}
		history[channel] = append([]float64(nil), snap.History[channel]...)
	}

	a.mics = mics
	a.hasSteer = snap.HasSteer
	a.azimuthDeg = 0
	if snap.HasSteer {
		a.azimuthDeg = snap.AzimuthDeg
	}
	a.hasWeights = hasWeights
	a.weights = append([]float64(nil), snap.Weights...)
	if !hasWeights {
		a.weights = nil
	}
	a.history = history
	a.stats = snap.Stats
	return nil
}

// Stats 返回对齐与拒绝计数。
func (a *MicDelayAligner) Stats() AlignerStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stats
}

func micDelayConfigValid(cfg AlignerConfig) bool {
	return cfg.SampleRate > 0 &&
		cfg.SoundSpeed > 0 &&
		micDelayFinite(cfg.SoundSpeed) &&
		cfg.MaxChannels >= 1 &&
		cfg.MaxChannels <= 32 &&
		cfg.MaxDelaySamples > 0
}

func micDelayFinite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func (a *MicDelayAligner) rejectLocked() {
	a.stats.Rejected++
}

func (a *MicDelayAligner) delayForLocked(channel int) DelayInfo {
	total := a.mics[channel].X * math.Sin(a.azimuthDeg*math.Pi/180) /
		a.cfg.SoundSpeed * float64(a.cfg.SampleRate)
	integer := int(math.Floor(total))
	return DelayInfo{
		Channel:  channel,
		Integer:  integer,
		Fraction: total - float64(integer),
		Total:    total,
	}
}

func (a *MicDelayAligner) effectiveWeightsLocked() []float64 {
	if a.hasWeights && len(a.weights) == len(a.mics) {
		out := make([]float64, len(a.weights))
		copy(out, a.weights)
		return out
	}

	out := make([]float64, len(a.mics))
	for channel := range out {
		out[channel] = 1
	}
	return out
}

func (a *MicDelayAligner) historyCapacityLocked() int {
	longest := 0
	for channel := range a.mics {
		integer := a.delayForLocked(channel).Integer
		if integer > longest {
			longest = integer
		}
	}
	return longest + 1
}

func (a *MicDelayAligner) snapshotLocked() AlignerSnapshot {
	mics := make([]MicPosition, len(a.mics))
	copy(mics, a.mics)

	history := make([][]float64, len(a.history))
	for channel, samples := range a.history {
		history[channel] = append([]float64(nil), samples...)
	}

	return AlignerSnapshot{
		Version:    1,
		Config:     a.cfg,
		Mics:       mics,
		HasSteer:   a.hasSteer,
		AzimuthDeg: a.azimuthDeg,
		Weights:    a.effectiveWeightsLocked(),
		History:    history,
		Stats:      a.stats,
	}
}

func sampleAtDelayIndex(history, block []float64, index int) float64 {
	if index < 0 {
		historyIndex := len(history) + index
		if historyIndex < 0 {
			return 0
		}
		return history[historyIndex]
	}
	if index >= len(block) {
		return 0
	}
	return block[index]
}

func appendDelayTail(history, block []float64, capacity int) []float64 {
	total := len(history) + len(block)
	kept := total
	if kept > capacity {
		kept = capacity
	}
	if kept <= 0 {
		return nil
	}

	start := total - kept
	out := make([]float64, kept)
	for i := 0; i < kept; i++ {
		source := start + i
		if source < len(history) {
			out[i] = history[source]
		} else {
			out[i] = block[source-len(history)]
		}
	}
	return out
}
