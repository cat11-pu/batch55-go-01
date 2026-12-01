package task

import (
	"errors"
	"math"
	"sort"
	"sync"
)

var (
	// ErrInvalidConfig 表示死区、单步上限或锁定参数不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidFrame 表示帧号非法或同一帧重复上报。
	ErrInvalidFrame = errors.New("invalid frame")
	// ErrDuplicateFrame 表示同一帧已经被裁决过。
	ErrDuplicateFrame = errors.New("duplicate frame")
	// ErrSnapshotMismatch 表示快照版本或配置与当前实例不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

// DriftAction 是本帧建议的纠正动作。
type DriftAction int

const (
	// ActionNone 表示不动作。
	ActionNone DriftAction = iota
	// ActionDropFrame 表示丢一帧。
	ActionDropFrame
	// ActionRepeatFrame 表示重复一帧。
	ActionRepeatFrame
	// ActionAudioAdjust 表示对音频做微调。
	ActionAudioAdjust
)

// DriftConfig 是偏差纠正裁决器的静态配置。
type DriftConfig struct {
	// DeadbandMicros 是死区宽度。
	DeadbandMicros int
	// MaxStepMicros 是单步纠正量上限。
	MaxStepMicros int
	// AudioLimitMicros 是走音频微调的偏差上限。
	AudioLimitMicros int
	// LockAfter 是连续同向纠正后进入锁定的次数。
	LockAfter int
	// LockFrames 是锁定的持续帧数。
	LockFrames int
}

// Decision 是一帧的裁决结果。
type Decision struct {
	Frame           int
	DriftMicros     int
	Action          DriftAction
	AmountMicros    int
	RemainingMicros int
	Locked          bool
}

// DriftStats 汇总上报、动作与锁定计数。
type DriftStats struct {
	Reports      int
	NoAction     int
	Drops        int
	Repeats      int
	AudioAdjusts int
	DeadbandHits int
	Duplicates   int
	LockEngages  int
}

// DriftSnapshot 是裁决状态的可持久化快照。
type DriftSnapshot struct {
	Version   int
	Config    DriftConfig
	Current   int
	Remaining int
	LastAbs   int
	Direction int
	SameDir   int
	LockLeft  int
	Decided   []int
	History   []Decision
	Stats     DriftStats
}

// DriftCorrectionGovernor 按死区与单步上限裁决音视频偏差纠正动作。
type DriftCorrectionGovernor struct {
	mu sync.Mutex

	cfg       DriftConfig
	current   int
	remaining int
	lastAbs   int
	direction int
	sameDir   int
	lockLeft  int
	decided   map[int]struct{}
	history   []Decision
	stats     DriftStats
}

// NewDriftCorrectionGovernor 按配置创建裁决器。
func NewDriftCorrectionGovernor(cfg DriftConfig) (*DriftCorrectionGovernor, error) {
	if cfg.DeadbandMicros < 0 ||
		cfg.MaxStepMicros <= 0 ||
		cfg.AudioLimitMicros < cfg.DeadbandMicros ||
		cfg.LockAfter < 0 ||
		cfg.LockFrames < 0 {
		return nil, ErrInvalidConfig
	}
	return &DriftCorrectionGovernor{
		cfg:     cfg,
		decided: make(map[int]struct{}),
	}, nil
}

// Report 上报一帧的偏差并返回本帧裁决。
func (g *DriftCorrectionGovernor) Report(frame, driftMicros int) (Decision, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if frame < 0 {
		return Decision{}, ErrInvalidFrame
	}
	if _, ok := g.decided[frame]; ok {
		g.stats.Duplicates++
		return Decision{}, ErrDuplicateFrame
	}
	g.decided[frame] = struct{}{}
	g.stats.Reports++
	g.current = driftMicros

	abs := absInt(driftMicros)
	dir := directionOf(driftMicros)
	locked := g.lockLeft > 0

	if abs <= g.cfg.DeadbandMicros {
		g.remaining = 0
		g.lastAbs = abs
		g.direction = 0
		g.sameDir = 0
	} else if g.direction != dir {
		g.remaining = abs
		g.lastAbs = abs
		g.direction = dir
		g.sameDir = 0
	} else {
		if abs > g.lastAbs {
			g.remaining += abs - g.lastAbs
		}
		g.lastAbs = abs
	}

	d := Decision{
		Frame:           frame,
		DriftMicros:     driftMicros,
		Action:          ActionNone,
		RemainingMicros: g.remaining,
		Locked:          locked,
	}

	if locked {
		g.stats.NoAction++
		if abs <= g.cfg.DeadbandMicros {
			g.stats.DeadbandHits++
		}
		g.lockLeft--
		g.history = append(g.history, d)
		return d, nil
	}

	if abs <= g.cfg.DeadbandMicros {
		g.stats.NoAction++
		g.stats.DeadbandHits++
		g.history = append(g.history, d)
		return d, nil
	}

	action := actionFor(abs, dir, g.cfg)
	amount := g.remaining
	if amount > g.cfg.MaxStepMicros {
		amount = g.cfg.MaxStepMicros
	}
	if amount < 0 {
		amount = 0
	}
	if amount == 0 {
		g.stats.NoAction++
		g.history = append(g.history, d)
		return d, nil
	}

	g.remaining -= amount
	d.Action = action
	d.AmountMicros = amount
	d.RemainingMicros = g.remaining
	switch action {
	case ActionDropFrame:
		g.stats.Drops++
	case ActionRepeatFrame:
		g.stats.Repeats++
	case ActionAudioAdjust:
		g.stats.AudioAdjusts++
	}

	g.sameDir++
	if g.sameDir >= g.cfg.LockAfter {
		g.sameDir = 0
		if g.cfg.LockFrames > 0 {
			g.lockLeft = g.cfg.LockFrames
			g.stats.LockEngages++
		}
	}

	g.history = append(g.history, d)
	return d, nil
}

// CurrentDrift 返回最近一次上报的偏差。
func (g *DriftCorrectionGovernor) CurrentDrift() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.current
}

// RemainingMicros 返回当前纠正 episode 尚未执行的量。
func (g *DriftCorrectionGovernor) RemainingMicros() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.remaining
}

// Locked 返回当前是否处于锁定。
func (g *DriftCorrectionGovernor) Locked() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.lockLeft > 0
}

// SetDeadband 修改死区宽度。
func (g *DriftCorrectionGovernor) SetDeadband(micros int) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if micros < 0 || micros > g.cfg.AudioLimitMicros {
		return ErrInvalidConfig
	}
	g.cfg.DeadbandMicros = micros
	return nil
}

// History 返回已经产生的裁决序列。
func (g *DriftCorrectionGovernor) History() []Decision {
	g.mu.Lock()
	defer g.mu.Unlock()
	return cloneHistory(g.history)
}

// LastDecision 返回最近一条裁决。
func (g *DriftCorrectionGovernor) LastDecision() Decision {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.history) == 0 {
		return Decision{}
	}
	return g.history[len(g.history)-1]
}

// Snapshot 导出偏差、锁定与计数状态。
func (g *DriftCorrectionGovernor) Snapshot() DriftSnapshot {
	g.mu.Lock()
	defer g.mu.Unlock()

	decided := make([]int, 0, len(g.decided))
	for frame := range g.decided {
		decided = append(decided, frame)
	}
	sort.Ints(decided)

	return DriftSnapshot{
		Version:   1,
		Config:    g.cfg,
		Current:   g.current,
		Remaining: g.remaining,
		LastAbs:   g.lastAbs,
		Direction: g.direction,
		SameDir:   g.sameDir,
		LockLeft:  g.lockLeft,
		Decided:   decided,
		History:   cloneHistory(g.history),
		Stats:     g.stats,
	}
}

// Restore 从快照恢复偏差、锁定与计数状态。
func (g *DriftCorrectionGovernor) Restore(snap DriftSnapshot) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if snap.Version != 1 || snap.Config != g.cfg {
		return ErrSnapshotMismatch
	}

	decided := make(map[int]struct{}, len(snap.Decided)+len(snap.History))
	for _, frame := range snap.Decided {
		decided[frame] = struct{}{}
	}
	for _, d := range snap.History {
		decided[d.Frame] = struct{}{}
	}

	g.current = snap.Current
	g.remaining = snap.Remaining
	g.lastAbs = snap.LastAbs
	g.direction = snap.Direction
	g.sameDir = snap.SameDir
	g.lockLeft = snap.LockLeft
	g.decided = decided
	g.history = cloneHistory(snap.History)
	g.stats = snap.Stats
	return nil
}

// Stats 返回上报、动作与锁定计数。
func (g *DriftCorrectionGovernor) Stats() DriftStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stats
}

// Reset 清空偏差、裁决历史与计数。
func (g *DriftCorrectionGovernor) Reset() error {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.current = 0
	g.remaining = 0
	g.lastAbs = 0
	g.direction = 0
	g.sameDir = 0
	g.lockLeft = 0
	g.decided = make(map[int]struct{})
	g.history = nil
	g.stats = DriftStats{}
	return nil
}

func absInt(v int) int {
	if v == math.MinInt {
		return math.MaxInt
	}
	if v < 0 {
		return -v
	}
	return v
}

func directionOf(v int) int {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	default:
		return 0
	}
}

func actionFor(abs, direction int, cfg DriftConfig) DriftAction {
	if abs > cfg.AudioLimitMicros {
		if direction > 0 {
			return ActionDropFrame
		}
		return ActionRepeatFrame
	}
	return ActionAudioAdjust
}

func cloneHistory(history []Decision) []Decision {
	if history == nil {
		return nil
	}
	return append([]Decision(nil), history...)
}
