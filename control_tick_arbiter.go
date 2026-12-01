package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

var (
	// ErrInvalidConfig 表示递减链参数不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidEvent 表示控制事件字段不合法。
	ErrInvalidEvent = errors.New("invalid event")
	// ErrInvalidSnapshot 表示快照内容无法还原。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// ControlCategory 是受控状态的类别。
type ControlCategory int

// 控制类别枚举，三类各有一条独立的递减链。
const (
	ControlStun ControlCategory = iota
	ControlRoot
	ControlFear
)

// String 返回类别的英文短名。
func (c ControlCategory) String() string {
	switch c {
	case ControlStun:
		return "stun"
	case ControlRoot:
		return "root"
	case ControlFear:
		return "fear"
	default:
		return "unknown"
	}
}

// AttemptOutcome 是一次控制尝试的结算结果。
type AttemptOutcome int

// 尝试结果枚举。
const (
	AttemptApplied AttemptOutcome = iota
	AttemptResisted
	AttemptImmune
)

// ControlConfig 是递减链的基础时长与续窗长度。
type ControlConfig struct {
	StunBase    int
	RootBase    int
	FearBase    int
	WindowTicks int
}

// ControlEvent 是一条按 tick 结算的控制事件。
type ControlEvent struct {
	Tick     int
	Seq      int
	Target   string
	Category ControlCategory
	Outcome  AttemptOutcome
}

// ControlResult 是一条事件的结算明细。
type ControlResult struct {
	Tick       int
	Seq        int
	Target     string
	Category   ControlCategory
	Tier       int
	Duration   int
	ExpireTick int
	Ignored    bool
}

// ControlStatus 是某个目标某一类控制在查询刻的状态。
type ControlStatus struct {
	Target          string
	Category        ControlCategory
	Tier            int
	ExpireTick      int
	Remaining       int
	LastAttemptTick int
	WindowEndTick   int
}

// ControlStats 是累计计数。
type ControlStats struct {
	Attempts int
	Applied  int
	Resisted int
	Immune   int
	Ignored  int
}

// chainState 是单个目标单条控制链的全部刻度，必须整组读写。
type chainState struct {
	Tier            int `json:"tier"`
	LastAttemptTick int `json:"last_attempt_tick"`
	WindowEndTick   int `json:"window_end_tick"`
	ExpireTick      int `json:"expire_tick"`
}

// snapshotEnvelope 是快照的完整线格式，恢复时整体替换状态。
type snapshotEnvelope struct {
	Config  ControlConfig            `json:"config"`
	Stats   ControlStats             `json:"stats"`
	Seen    []int                    `json:"seen"`
	Targets map[string][3]chainState `json:"targets"`
}

// ControlArbiter 按 tick 结算控制事件的档位、剩余时长与续窗刻度。
type ControlArbiter struct {
	mu      sync.Mutex
	cfg     ControlConfig
	targets map[string]*[3]chainState
	seen    map[int]struct{}
	stats   ControlStats
}

// NewControlArbiter 校验参数并创建结算器。
func NewControlArbiter(cfg ControlConfig) (*ControlArbiter, error) {
	if cfg.StunBase <= 0 || cfg.RootBase <= 0 || cfg.FearBase <= 0 || cfg.WindowTicks <= 0 {
		return nil, ErrInvalidConfig
	}
	return &ControlArbiter{
		cfg:     cfg,
		targets: make(map[string]*[3]chainState),
		seen:    make(map[int]struct{}),
	}, nil
}

// Submit 按 tick 与序号排序后逐条结算一批事件。
func (a *ControlArbiter) Submit(events []ControlEvent) ([]ControlResult, error) {
	ordered := make([]ControlEvent, len(events))
	copy(ordered, events)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Tick != ordered[j].Tick {
			return ordered[i].Tick < ordered[j].Tick
		}
		return ordered[i].Seq < ordered[j].Seq
	})
	for i := range ordered {
		if err := validateEvent(ordered[i]); err != nil {
			return nil, err
		}
	}

	results := make([]ControlResult, len(ordered))
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range ordered {
		results[i] = a.applyLocked(ordered[i])
	}
	return results, nil
}

// ApplyOne 结算单条事件，不做排序。
func (a *ControlArbiter) ApplyOne(ev ControlEvent) (ControlResult, error) {
	if err := validateEvent(ev); err != nil {
		return ControlResult{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.applyLocked(ev), nil
}

// Status 返回目标某一类控制在查询刻的状态。
func (a *ControlArbiter) Status(target string, cat ControlCategory, tick int) (ControlStatus, bool) {
	if cat < ControlStun || cat > ControlFear {
		return ControlStatus{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	chains, ok := a.targets[target]
	if !ok {
		return ControlStatus{}, false
	}
	chain := chains[cat]
	remaining := 0
	if chain.ExpireTick > tick {
		remaining = chain.ExpireTick - tick
	}
	return ControlStatus{
		Target:          target,
		Category:        cat,
		Tier:            chain.Tier,
		ExpireTick:      chain.ExpireTick,
		Remaining:       remaining,
		LastAttemptTick: chain.LastAttemptTick,
		WindowEndTick:   chain.WindowEndTick,
	}, true
}

// Active 返回查询刻仍然生效的控制，按类别顺序排列。
func (a *ControlArbiter) Active(target string, tick int) []ControlStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	chains, ok := a.targets[target]
	if !ok {
		return nil
	}
	var active []ControlStatus
	for cat := ControlStun; cat <= ControlFear; cat++ {
		chain := chains[cat]
		if chain.ExpireTick > tick {
			active = append(active, ControlStatus{
				Target:          target,
				Category:        cat,
				Tier:            chain.Tier,
				ExpireTick:      chain.ExpireTick,
				Remaining:       chain.ExpireTick - tick,
				LastAttemptTick: chain.LastAttemptTick,
				WindowEndTick:   chain.WindowEndTick,
			})
		}
	}
	return active
}

// BaseDuration 返回某一档的基础时长。
func (a *ControlArbiter) BaseDuration(cat ControlCategory, tier int) int {
	if tier < 1 || tier >= 4 {
		return 0
	}
	var base int
	switch cat {
	case ControlStun:
		base = a.cfg.StunBase
	case ControlRoot:
		base = a.cfg.RootBase
	case ControlFear:
		base = a.cfg.FearBase
	default:
		return 0
	}
	return base >> (tier - 1)
}

// Snapshot 导出一份可还原的状态快照。
func (a *ControlArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	envelope := snapshotEnvelope{
		Config:  a.cfg,
		Stats:   a.stats,
		Seen:    make([]int, 0, len(a.seen)),
		Targets: make(map[string][3]chainState, len(a.targets)),
	}
	for seq := range a.seen {
		envelope.Seen = append(envelope.Seen, seq)
	}
	sort.Ints(envelope.Seen)
	for target, chains := range a.targets {
		envelope.Targets[target] = *chains
	}
	data, err := json.Marshal(&envelope)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore 从快照还原档位、续窗刻度与到期 tick。
func (a *ControlArbiter) Restore(data []byte) error {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrInvalidSnapshot
	}
	if envelope.Config.StunBase <= 0 || envelope.Config.RootBase <= 0 ||
		envelope.Config.FearBase <= 0 || envelope.Config.WindowTicks <= 0 {
		return ErrInvalidSnapshot
	}
	for target, chains := range envelope.Targets {
		if target == "" {
			return ErrInvalidSnapshot
		}
		for _, chain := range chains {
			if chain.Tier < 0 || chain.Tier > 4 ||
				chain.LastAttemptTick < 0 || chain.WindowEndTick < 0 || chain.ExpireTick < 0 {
				return ErrInvalidSnapshot
			}
		}
	}

	targets := make(map[string]*[3]chainState, len(envelope.Targets))
	for target, chains := range envelope.Targets {
		chainsCopy := chains
		targets[target] = &chainsCopy
	}
	seen := make(map[int]struct{}, len(envelope.Seen))
	for _, seq := range envelope.Seen {
		if seq <= 0 {
			return ErrInvalidSnapshot
		}
		seen[seq] = struct{}{}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg = envelope.Config
	a.targets = targets
	a.seen = seen
	a.stats = envelope.Stats
	return nil
}

// Digest 返回当前状态摘要。
func (a *ControlArbiter) Digest() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	envelope := snapshotEnvelope{
		Config:  a.cfg,
		Stats:   a.stats,
		Seen:    make([]int, 0, len(a.seen)),
		Targets: make(map[string][3]chainState, len(a.targets)),
	}
	for seq := range a.seen {
		envelope.Seen = append(envelope.Seen, seq)
	}
	sort.Ints(envelope.Seen)
	for target, chains := range a.targets {
		envelope.Targets[target] = *chains
	}
	return a.digestLocked(envelope)
}

// Stats 返回累计计数。
func (a *ControlArbiter) Stats() ControlStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stats
}

// Reset 清空所有目标状态与计数。
func (a *ControlArbiter) Reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.targets = make(map[string]*[3]chainState)
	a.seen = make(map[int]struct{})
	a.stats = ControlStats{}
}

// validateEvent 校验单条事件字段，任何字段越界都拒绝整批。
func validateEvent(ev ControlEvent) error {
	if ev.Tick < 0 || ev.Seq <= 0 || ev.Target == "" {
		return ErrInvalidEvent
	}
	if ev.Category < ControlStun || ev.Category > ControlFear {
		return ErrInvalidEvent
	}
	if ev.Outcome < AttemptApplied || ev.Outcome > AttemptImmune {
		return ErrInvalidEvent
	}
	return nil
}

// applyLocked 结算单条事件，调用方必须持有 mu。
func (a *ControlArbiter) applyLocked(ev ControlEvent) ControlResult {
	result := ControlResult{
		Tick:     ev.Tick,
		Seq:      ev.Seq,
		Target:   ev.Target,
		Category: ev.Category,
	}
	if _, dup := a.seen[ev.Seq]; dup {
		result.Ignored = true
		if chains, ok := a.targets[ev.Target]; ok {
			chain := chains[ev.Category]
			result.Tier = chain.Tier
			result.ExpireTick = chain.ExpireTick
		}
		a.stats.Ignored++
		return result
	}
	a.seen[ev.Seq] = struct{}{}

	chains, ok := a.targets[ev.Target]
	if !ok {
		chains = &[3]chainState{}
		a.targets[ev.Target] = chains
	}
	chain := &chains[ev.Category]

	a.stats.Attempts++
	if chain.Tier == 0 || ev.Tick >= chain.WindowEndTick {
		chain.Tier = 1
	} else if chain.Tier < 4 {
		chain.Tier++
	}
	chain.LastAttemptTick = ev.Tick
	chain.WindowEndTick = ev.Tick + a.cfg.WindowTicks

	result.Tier = chain.Tier
	switch ev.Outcome {
	case AttemptResisted:
		a.stats.Resisted++
	case AttemptImmune:
		a.stats.Immune++
	default:
		if chain.Tier < 4 {
			duration := a.BaseDuration(ev.Category, chain.Tier)
			expire := ev.Tick + duration
			if expire > chain.ExpireTick {
				chain.ExpireTick = expire
			}
			result.Duration = duration
			a.stats.Applied++
		} else {
			a.stats.Immune++
		}
	}
	result.ExpireTick = chain.ExpireTick
	return result
}

// digestLocked 生成确定性摘要，调用方必须持有 mu。
func (a *ControlArbiter) digestLocked(envelope snapshotEnvelope) string {
	data, err := json.Marshal(&envelope)
	if err != nil {
		return ""
	}
	return string(data)
}
