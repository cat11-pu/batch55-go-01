package task

import (
	"errors"
	"sync"
)

var (
	// ErrInvalidConfig 表示护盾配置不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidInput 表示目标、来源或数值不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownTarget 表示目标尚未登记。
	ErrUnknownTarget = errors.New("unknown target")
	// ErrDuplicateTarget 表示目标重复登记。
	ErrDuplicateTarget = errors.New("duplicate target")
	// ErrExpired 表示要挂的层已经过期。
	ErrExpired = errors.New("layer expired")
	// ErrLayerLimit 表示层数超过配置上限。
	ErrLayerLimit = errors.New("layer limit reached")
	// ErrInvalidSnapshot 表示快照行不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// ShieldConfig 是多层护盾的静态配置。
type ShieldConfig struct {
	MaxLayers int
}

// LayerView 是描述一层护盾的只读视图。
type LayerView struct {
	Source   string
	Amount   int64
	ExpireAt int64
	Seq      int64
}

// ShieldRow 是快照里的一层护盾。
type ShieldRow struct {
	Source   string
	Amount   int64
	ExpireAt int64
	Seq      int64
}

// LayerConsume 是一层护盾本次被扣掉的量。
type LayerConsume struct {
	Source string
	Amount int64
}

// AbsorbResult 是一次受击的逐层消耗与溢出。
type AbsorbResult struct {
	Absorbed int64
	Overflow int64
	Consumed []LayerConsume
}

// ShieldStats 是多层护盾台账的汇总指标。
type ShieldStats struct {
	Targets       int
	Layers        int
	TotalAbsorbed int64
	Purged        int
}

// defaultMaxLayers 是配置上限为 0 时采用的默认层数。
const defaultMaxLayers = 16

// layer 是一层护盾的内部表示，layers 始终按消耗顺序排列。
type layer struct {
	source   string
	amount   int64
	expireAt int64
	seq      int64
}

// targetState 是单个目标身上的护盾层与汇总数据。
type targetState struct {
	layers        []layer
	totalAbsorbed int64
}

// ShieldLayers 维护每个目标身上的多层护盾。
type ShieldLayers struct {
	mu          sync.Mutex
	cfg         ShieldConfig
	maxLayers   int
	initErr     error
	targets     map[string]*targetState
	nextSeq     int64
	totalPurged int
}

// NewShieldLayers 按配置建立多层护盾台账。
func NewShieldLayers(cfg ShieldConfig) *ShieldLayers {
	s := &ShieldLayers{
		cfg:       cfg,
		maxLayers: cfg.MaxLayers,
		targets:   make(map[string]*targetState),
		nextSeq:   1,
	}
	if cfg.MaxLayers < 0 {
		s.initErr = ErrInvalidConfig
		return s
	}
	if cfg.MaxLayers == 0 {
		s.maxLayers = defaultMaxLayers
	}
	return s
}

// Register 登记一个受击目标。
func (s *ShieldLayers) Register(target string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.initErr != nil {
		return s.initErr
	}
	if target == "" {
		return ErrInvalidInput
	}
	if _, ok := s.targets[target]; ok {
		return ErrDuplicateTarget
	}
	s.targets[target] = &targetState{}
	return nil
}

// Add 给目标挂一层护盾。
func (s *ShieldLayers) Add(target, source string, amount, expireAt, now int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.initErr != nil {
		return s.initErr
	}
	state, ok := s.targets[target]
	if !ok {
		return ErrUnknownTarget
	}
	if source == "" || amount <= 0 {
		return ErrInvalidInput
	}
	if expireAt < now {
		return ErrExpired
	}
	s.purgeLocked(state, now)
	if len(state.layers) >= s.maxLayers {
		return ErrLayerLimit
	}
	newLayer := layer{
		source:   source,
		amount:   amount,
		expireAt: expireAt,
		seq:      s.nextSeq,
	}
	s.nextSeq++
	pos := len(state.layers)
	for i := range state.layers {
		if state.layers[i].expireAt > expireAt {
			pos = i
			break
		}
	}
	state.layers = append(state.layers, layer{})
	copy(state.layers[pos+1:], state.layers[pos:])
	state.layers[pos] = newLayer
	return nil
}

// Absorb 结算一次受击。
func (s *ShieldLayers) Absorb(target string, damage, now int64) (AbsorbResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.initErr != nil {
		return AbsorbResult{}, s.initErr
	}
	state, ok := s.targets[target]
	if !ok {
		return AbsorbResult{}, ErrUnknownTarget
	}
	if damage < 0 {
		return AbsorbResult{}, ErrInvalidInput
	}
	s.purgeLocked(state, now)
	result := AbsorbResult{}
	if damage == 0 {
		return result, nil
	}
	remaining := damage
	kept := state.layers[:0]
	for _, current := range state.layers {
		if remaining <= 0 {
			kept = append(kept, current)
			continue
		}
		take := current.amount
		if take > remaining {
			take = remaining
		}
		result.Absorbed += take
		result.Consumed = append(result.Consumed, LayerConsume{
			Source: current.source,
			Amount: take,
		})
		remaining -= take
		current.amount -= take
		if current.amount > 0 {
			kept = append(kept, current)
		}
	}
	state.layers = kept
	result.Overflow = remaining
	state.totalAbsorbed += result.Absorbed
	return result, nil
}

// Remaining 返回目标当前护盾总量。
func (s *ShieldLayers) Remaining(target string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.targets[target]
	if !ok {
		return 0
	}
	var total int64
	for _, current := range state.layers {
		total += current.amount
	}
	return total
}

// Layers 按消耗顺序返回目标当前各层。
func (s *ShieldLayers) Layers(target string) []LayerView {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.targets[target]
	if !ok {
		return nil
	}
	views := make([]LayerView, len(state.layers))
	for i, current := range state.layers {
		views[i] = LayerView{
			Source:   current.source,
			Amount:   current.amount,
			ExpireAt: current.expireAt,
			Seq:      current.seq,
		}
	}
	return views
}

// Purge 清理所有严格早于 now 的层。
func (s *ShieldLayers) Purge(now int64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := 0
	for _, state := range s.targets {
		removed += s.purgeLocked(state, now)
	}
	return removed
}

// RemoveSource 移除目标身上某个来源的全部层。
func (s *ShieldLayers) RemoveSource(target, source string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.targets[target]
	if !ok {
		return 0
	}
	removed := 0
	kept := state.layers[:0]
	for _, current := range state.layers {
		if current.source == source {
			removed++
			continue
		}
		kept = append(kept, current)
	}
	state.layers = kept
	return removed
}

// Snapshot 按层序导出目标的护盾行。
func (s *ShieldLayers) Snapshot(target string) ([]ShieldRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.initErr != nil {
		return nil, s.initErr
	}
	state, ok := s.targets[target]
	if !ok {
		return nil, ErrUnknownTarget
	}
	rows := make([]ShieldRow, len(state.layers))
	for i, current := range state.layers {
		rows[i] = ShieldRow{
			Source:   current.source,
			Amount:   current.amount,
			ExpireAt: current.expireAt,
			Seq:      current.seq,
		}
	}
	return rows, nil
}

// Restore 用快照行恢复目标的护盾层。
func (s *ShieldLayers) Restore(target string, rows []ShieldRow) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.initErr != nil {
		return s.initErr
	}
	if _, ok := s.targets[target]; !ok {
		return ErrInvalidSnapshot
	}
	if len(rows) > s.maxLayers {
		return ErrInvalidSnapshot
	}
	restored := make([]layer, len(rows))
	seenSeq := make(map[int64]struct{}, len(rows))
	for i, row := range rows {
		if row.Source == "" || row.Amount <= 0 {
			return ErrInvalidSnapshot
		}
		if _, dup := seenSeq[row.Seq]; dup {
			return ErrInvalidSnapshot
		}
		seenSeq[row.Seq] = struct{}{}
		restored[i] = layer{
			source:   row.Source,
			amount:   row.Amount,
			expireAt: row.ExpireAt,
			seq:      row.Seq,
		}
	}
	state := s.targets[target]
	state.layers = restored
	for _, row := range rows {
		if row.Seq >= s.nextSeq {
			s.nextSeq = row.Seq + 1
		}
	}
	return nil
}

// Stats 返回台账汇总指标。
func (s *ShieldLayers) Stats() ShieldStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	stats := ShieldStats{
		Targets: len(s.targets),
		Purged:  s.totalPurged,
	}
	for _, state := range s.targets {
		stats.Layers += len(state.layers)
		stats.TotalAbsorbed += state.totalAbsorbed
	}
	return stats
}

// purgeLocked 清理目标身上严格早于 now 的层，返回清理层数。调用方必须持有 s.mu。
func (s *ShieldLayers) purgeLocked(state *targetState, now int64) int {
	removed := 0
	kept := state.layers[:0]
	for _, current := range state.layers {
		if current.expireAt < now {
			removed++
			continue
		}
		kept = append(kept, current)
	}
	state.layers = kept
	if removed > 0 {
		s.totalPurged += removed
	}
	return removed
}
