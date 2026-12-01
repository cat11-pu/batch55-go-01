package task

import (
	"errors"
	"math"
	"sort"
	"sync"
)

var (
	// ErrInvalidConfig 表示门限、目标或块上限配置不合法。
	ErrInvalidConfig = errors.New("invalid loudness config")
	// ErrInvalidBlock 表示块响度或真峰值不是有限数。
	ErrInvalidBlock = errors.New("invalid loudness block")
	// ErrBlockLimit 表示登记块数超过上限。
	ErrBlockLimit = errors.New("block limit reached")
	// ErrNoGatedBlocks 表示没有任何块通过门限。
	ErrNoGatedBlocks = errors.New("no gated blocks")
	// ErrSnapshotMismatch 表示快照版本或配置与当前实例不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

// LoudnessConfig 是响度统计与归一化的全部参数。
type LoudnessConfig struct {
	AbsoluteGateLUFS  float64
	RelativeOffsetLU  float64
	TargetLUFS        float64
	TruePeakLimitDBTP float64
	MaxBlocks         int
}

// LoudnessBlock 是一块音频的响度与真峰值观测。
type LoudnessBlock struct {
	LoudnessLUFS float64
	TruePeakDBFS float64
}

// LoudnessStats 汇总登记与拒绝计数。
type LoudnessStats struct {
	Blocks   int
	Rejected int
}

// LoudnessSnapshot 是配置与块列表的可持久化快照。
type LoudnessSnapshot struct {
	Version int
	Config  LoudnessConfig
	Blocks  []LoudnessBlock
	Stats   LoudnessStats
}

// LoudnessGateNormalizer 负责两级门限的积分响度统计与增益配平。
type LoudnessGateNormalizer struct {
	mu sync.Mutex

	cfg    LoudnessConfig
	blocks []LoudnessBlock
	stats  LoudnessStats
}

// NewLoudnessGateNormalizer 按配置创建归一化器。
func NewLoudnessGateNormalizer(cfg LoudnessConfig) *LoudnessGateNormalizer {
	return &LoudnessGateNormalizer{cfg: cfg}
}

// Config 返回当前配置。
func (n *LoudnessGateNormalizer) Config() LoudnessConfig {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.cfg
}

// AddBlock 登记一块响度与真峰值。
func (n *LoudnessGateNormalizer) AddBlock(lufs, truePeak float64) error {
	n.mu.Lock()
	defer n.mu.Unlock()

	if !validLoudnessConfig(n.cfg) {
		return ErrInvalidConfig
	}
	if !isFinite(lufs) || !isFinite(truePeak) {
		n.stats.Rejected++
		return ErrInvalidBlock
	}
	if len(n.blocks) >= n.cfg.MaxBlocks {
		n.stats.Rejected++
		return ErrBlockLimit
	}

	n.blocks = append(n.blocks, LoudnessBlock{
		LoudnessLUFS: lufs,
		TruePeakDBFS: truePeak,
	})
	n.stats.Blocks++
	return nil
}

// Blocks 返回块列表副本。
func (n *LoudnessGateNormalizer) Blocks() []LoudnessBlock {
	n.mu.Lock()
	defer n.mu.Unlock()
	return copyBlocks(n.blocks)
}

// BlockCount 返回已登记块数。
func (n *LoudnessGateNormalizer) BlockCount() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.blocks)
}

// AbsoluteGate 返回绝对门限。
func (n *LoudnessGateNormalizer) AbsoluteGate() float64 {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.cfg.AbsoluteGateLUFS
}

// RelativeGate 返回相对门限的分贝值。
func (n *LoudnessGateNormalizer) RelativeGate() (float64, error) {
	n.mu.Lock()
	defer n.mu.Unlock()

	_, _, relativeGate, err := n.gatedLocked()
	if err != nil {
		return 0, err
	}
	return relativeGate, nil
}

// IntegratedLUFS 返回两级门限后的积分响度。
func (n *LoudnessGateNormalizer) IntegratedLUFS() (float64, error) {
	n.mu.Lock()
	defer n.mu.Unlock()

	_, integrated, _, err := n.gatedLocked()
	if err != nil {
		return 0, err
	}
	return energyMeanDB(integrated), nil
}

// TargetGainDB 返回达到目标响度所需的增益。
func (n *LoudnessGateNormalizer) TargetGainDB() (float64, error) {
	n.mu.Lock()
	defer n.mu.Unlock()

	integrated, err := n.integratedLocked()
	if err != nil {
		return 0, err
	}
	return n.cfg.TargetLUFS - integrated, nil
}

// GainDB 返回受真峰值上限约束后的最终增益。
func (n *LoudnessGateNormalizer) GainDB() (float64, error) {
	n.mu.Lock()
	defer n.mu.Unlock()

	_, finalGain, _, err := n.gainStateLocked()
	if err != nil {
		return 0, err
	}
	return finalGain, nil
}

// PeakLimited 报告最终增益是否因真峰值上限被下调。
func (n *LoudnessGateNormalizer) PeakLimited() bool {
	n.mu.Lock()
	defer n.mu.Unlock()

	_, _, limited, err := n.gainStateLocked()
	return err == nil && limited
}

// SetTarget 替换目标响度。
func (n *LoudnessGateNormalizer) SetTarget(target float64) error {
	n.mu.Lock()
	defer n.mu.Unlock()

	if !validTargetLUFS(target) {
		return ErrInvalidConfig
	}
	n.cfg.TargetLUFS = target
	return nil
}

// SetTruePeakLimit 替换真峰值上限。
func (n *LoudnessGateNormalizer) SetTruePeakLimit(limit float64) error {
	n.mu.Lock()
	defer n.mu.Unlock()

	if !validTruePeakLimit(limit) {
		return ErrInvalidConfig
	}
	n.cfg.TruePeakLimitDBTP = limit
	return nil
}

// Reset 清空块与计数，保留配置。
func (n *LoudnessGateNormalizer) Reset() error {
	n.mu.Lock()
	defer n.mu.Unlock()

	n.blocks = nil
	n.stats = LoudnessStats{}
	return nil
}

// Snapshot 导出配置、块列表与计数。
func (n *LoudnessGateNormalizer) Snapshot() LoudnessSnapshot {
	n.mu.Lock()
	defer n.mu.Unlock()

	return LoudnessSnapshot{
		Version: 1,
		Config:  n.cfg,
		Blocks:  copyBlocks(n.blocks),
		Stats:   n.stats,
	}
}

// Restore 从快照恢复配置与块列表。
func (n *LoudnessGateNormalizer) Restore(snap LoudnessSnapshot) error {
	n.mu.Lock()
	defer n.mu.Unlock()

	if snap.Version != 1 || snap.Config != n.cfg {
		return ErrSnapshotMismatch
	}
	if !validLoudnessConfig(snap.Config) ||
		len(snap.Blocks) > snap.Config.MaxBlocks ||
		snap.Stats.Blocks != len(snap.Blocks) ||
		snap.Stats.Rejected < 0 {
		return ErrSnapshotMismatch
	}
	for _, block := range snap.Blocks {
		if !isFinite(block.LoudnessLUFS) || !isFinite(block.TruePeakDBFS) {
			return ErrSnapshotMismatch
		}
	}

	n.blocks = copyBlocks(snap.Blocks)
	n.stats = snap.Stats
	return nil
}

// Stats 返回登记与拒绝计数。
func (n *LoudnessGateNormalizer) Stats() LoudnessStats {
	n.mu.Lock()
	defer n.mu.Unlock()

	stats := n.stats
	stats.Blocks = len(n.blocks)
	return stats
}

func validLoudnessConfig(cfg LoudnessConfig) bool {
	return cfg.AbsoluteGateLUFS > -200 && cfg.AbsoluteGateLUFS <= 0 &&
		cfg.RelativeOffsetLU > 0 && cfg.RelativeOffsetLU <= 30 &&
		validTargetLUFS(cfg.TargetLUFS) &&
		validTruePeakLimit(cfg.TruePeakLimitDBTP) &&
		cfg.MaxBlocks > 0
}

func validTargetLUFS(target float64) bool {
	return target >= -60 && target <= 0
}

func validTruePeakLimit(limit float64) bool {
	return limit >= -20 && limit <= 0
}

func isFinite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func copyBlocks(blocks []LoudnessBlock) []LoudnessBlock {
	if len(blocks) == 0 {
		return nil
	}
	copied := make([]LoudnessBlock, len(blocks))
	copy(copied, blocks)
	return copied
}

func (n *LoudnessGateNormalizer) gatedLocked() (absolutePassed, integrated []float64, relativeGate float64, err error) {
	absolutePassed = make([]float64, 0, len(n.blocks))
	for _, block := range n.blocks {
		if block.LoudnessLUFS > n.cfg.AbsoluteGateLUFS {
			absolutePassed = append(absolutePassed, block.LoudnessLUFS)
		}
	}
	if len(absolutePassed) == 0 {
		return nil, nil, 0, ErrNoGatedBlocks
	}

	relativeGate = energyMeanDB(absolutePassed) - n.cfg.RelativeOffsetLU
	integrated = make([]float64, 0, len(absolutePassed))
	for _, loudness := range absolutePassed {
		if loudness > relativeGate {
			integrated = append(integrated, loudness)
		}
	}
	if len(integrated) == 0 {
		return nil, nil, 0, ErrNoGatedBlocks
	}
	return absolutePassed, integrated, relativeGate, nil
}

func (n *LoudnessGateNormalizer) integratedLocked() (float64, error) {
	_, integrated, _, err := n.gatedLocked()
	if err != nil {
		return 0, err
	}
	return energyMeanDB(integrated), nil
}

func (n *LoudnessGateNormalizer) gainStateLocked() (targetGain, finalGain float64, limited bool, err error) {
	integrated, err := n.integratedLocked()
	if err != nil {
		return 0, 0, false, err
	}

	targetGain = n.cfg.TargetLUFS - integrated
	finalGain = targetGain

	maxTruePeak := math.Inf(-1)
	for _, block := range n.blocks {
		if block.TruePeakDBFS > maxTruePeak {
			maxTruePeak = block.TruePeakDBFS
		}
	}
	peakLimitedGain := n.cfg.TruePeakLimitDBTP - maxTruePeak
	if targetGain > peakLimitedGain {
		finalGain = peakLimitedGain
		limited = true
	}
	return targetGain, finalGain, limited, nil
}

func energyMeanDB(levels []float64) float64 {
	if len(levels) == 0 {
		return math.NaN()
	}
	if len(levels) == 1 {
		return levels[0]
	}

	sorted := append([]float64(nil), levels...)
	sort.Float64s(sorted)
	maxLevel := sorted[len(sorted)-1]

	sum := 0.0
	for _, level := range sorted {
		sum += math.Pow(10, (level-maxLevel)/10)
	}
	return maxLevel + 10*math.Log10(sum/float64(len(sorted)))
}
