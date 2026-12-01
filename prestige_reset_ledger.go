package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	// ErrInvalidConfig 表示转生分段表不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidInput 表示请求号、角色号或数值不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownCharacter 表示角色尚未登记。
	ErrUnknownCharacter = errors.New("unknown character")
	// ErrDuplicateCharacter 表示角色号重复登记。
	ErrDuplicateCharacter = errors.New("duplicate character")
	// ErrRequestConflict 表示请求号已经结算在别的角色上。
	ErrRequestConflict = errors.New("request conflict")
	// ErrFrozen 表示角色正在转生，暂时不接受成长写入。
	ErrFrozen = errors.New("character frozen")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// PrestigeSegment 是一段等级的转生点换算规则。
type PrestigeSegment struct {
	MinLevel       int64
	MaxLevel       int64
	PointsPerLevel int64
}

// PrestigeConfig 是转生换算的分段表。
type PrestigeConfig struct {
	Segments []PrestigeSegment
}

// PrestigeResult 是一次转生结算的结果。
type PrestigeResult struct {
	ReqID       string
	CharacterID string
	Points      int64
	TotalPoints int64
	Level       int64
	ClearedKeys []string
	KeptKeys    []string
}

// PrestigeState 是快照里的角色转生状态。
type PrestigeState struct {
	Version     int
	Level       int64
	Exp         int64
	Points      int64
	Wallet      map[string]int64
	Settlements map[string]PrestigeResult
}

// PrestigeStats 是转生台账的汇总指标。
type PrestigeStats struct {
	Characters  int
	Settlements int
	TotalPoints int64
	Frozen      int
}

// PrestigeRun 维护角色等级、转生点与保留白名单。
type PrestigeRun struct {
	mu        sync.RWMutex
	cfg       PrestigeConfig
	valid     bool
	whitelist map[string]bool
	chars     map[string]*character
	requests  map[string]string
}

type character struct {
	mu          sync.Mutex
	id          string
	level       int64
	exp         int64
	points      int64
	wallet      map[string]int64
	settlements map[string]PrestigeResult
	frozen      bool
}

// NewPrestigeRun 按分段表建立转生台账。
func NewPrestigeRun(cfg PrestigeConfig) *PrestigeRun {
	run := &PrestigeRun{
		cfg:       cfg,
		whitelist: map[string]bool{},
		chars:     map[string]*character{},
		requests:  map[string]string{},
	}
	run.valid = validateConfig(cfg) == nil
	return run
}

func validateConfig(cfg PrestigeConfig) error {
	if len(cfg.Segments) == 0 {
		return ErrInvalidConfig
	}
	nextMin := int64(1)
	for _, seg := range cfg.Segments {
		if seg.MinLevel != nextMin || seg.MaxLevel < seg.MinLevel || seg.PointsPerLevel <= 0 {
			return ErrInvalidConfig
		}
		nextMin = seg.MaxLevel + 1
	}
	return nil
}

// RegisterCharacter 登记一个角色的等级、经验与钱包。
func (p *PrestigeRun) RegisterCharacter(id string, level, exp int64, wallet map[string]int64) error {
	p.mu.RLock()
	if !p.valid {
		p.mu.RUnlock()
		return ErrInvalidConfig
	}
	p.mu.RUnlock()

	if id == "" || level <= 0 || exp < 0 {
		return ErrInvalidInput
	}
	walletCopy := make(map[string]int64, len(wallet))
	for key, amount := range wallet {
		if key == "" || amount < 0 {
			return ErrInvalidInput
		}
		walletCopy[key] = amount
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.chars[id]; exists {
		return ErrDuplicateCharacter
	}
	p.chars[id] = &character{
		id:          id,
		level:       level,
		exp:         exp,
		wallet:      walletCopy,
		settlements: map[string]PrestigeResult{},
	}
	return nil
}

// Preview 只换算转生点，不改变任何状态。
func (p *PrestigeRun) Preview(level int64) (int64, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if !p.valid {
		return 0, ErrInvalidConfig
	}
	if level < 1 {
		return 0, ErrInvalidInput
	}

	var total int64
	for _, seg := range p.cfg.Segments {
		if level < seg.MinLevel {
			break
		}
		capped := level
		if capped > seg.MaxLevel {
			capped = seg.MaxLevel
		}
		total += (capped - seg.MinLevel + 1) * seg.PointsPerLevel
	}
	return total, nil
}

// Commit 用请求号发起一次转生结算。
func (p *PrestigeRun) Commit(reqID, charID string) (PrestigeResult, error) {
	p.mu.RLock()
	if !p.valid {
		p.mu.RUnlock()
		return PrestigeResult{}, ErrInvalidConfig
	}
	if reqID == "" {
		p.mu.RUnlock()
		return PrestigeResult{}, ErrInvalidInput
	}
	if owner, exists := p.requests[reqID]; exists {
		p.mu.RUnlock()
		if owner != charID {
			return PrestigeResult{}, ErrRequestConflict
		}
		ch := p.character(charID)
		if ch == nil {
			return PrestigeResult{}, ErrUnknownCharacter
		}
		ch.mu.Lock()
		defer ch.mu.Unlock()
		if res, ok := ch.settlements[reqID]; ok {
			return res, nil
		}
		return PrestigeResult{}, ErrUnknownCharacter
	}
	ch, exists := p.chars[charID]
	p.mu.RUnlock()
	if !exists {
		return PrestigeResult{}, ErrUnknownCharacter
	}

	// 并发提交同一角色：拿不到角色锁的一方直接失败，不排队补算。
	if !ch.mu.TryLock() {
		return PrestigeResult{}, ErrFrozen
	}
	defer ch.mu.Unlock()
	ch.frozen = true

	p.mu.Lock()
	defer p.mu.Unlock()

	if owner, exists := p.requests[reqID]; exists {
		ch.frozen = false
		if owner != charID {
			return PrestigeResult{}, ErrRequestConflict
		}
		if res, ok := ch.settlements[reqID]; ok {
			return res, nil
		}
		return PrestigeResult{}, ErrUnknownCharacter
	}

	// 请求号占位先于任何状态清零，保证重复提交只会返回首次结果。
	p.requests[reqID] = charID

	points, err := p.previewLocked(ch.level)
	if err != nil {
		delete(p.requests, reqID)
		ch.frozen = false
		return PrestigeResult{}, err
	}

	whitelist := make(map[string]bool, len(p.whitelist))
	for key := range p.whitelist {
		whitelist[key] = true
	}

	kept := make(map[string]int64)
	var clearedKeys, keptKeys []string
	for key, amount := range ch.wallet {
		if whitelist[key] {
			kept[key] = amount
			keptKeys = append(keptKeys, key)
		} else {
			clearedKeys = append(clearedKeys, key)
		}
	}
	sort.Strings(clearedKeys)
	sort.Strings(keptKeys)

	ch.points += points
	ch.level = 1
	ch.exp = 0
	ch.wallet = kept

	res := PrestigeResult{
		ReqID:       reqID,
		CharacterID: charID,
		Points:      points,
		TotalPoints: ch.points,
		Level:       ch.level,
		ClearedKeys: clearedKeys,
		KeptKeys:    keptKeys,
	}
	ch.settlements[reqID] = res
	ch.frozen = false
	return res, nil
}

// Status 按请求号回查结算结果。
func (p *PrestigeRun) Status(reqID string) (PrestigeResult, bool) {
	p.mu.RLock()
	charID, ok := p.requests[reqID]
	if !ok {
		p.mu.RUnlock()
		return PrestigeResult{}, false
	}
	ch, ok := p.chars[charID]
	p.mu.RUnlock()
	if !ok {
		return PrestigeResult{}, false
	}
	ch.mu.Lock()
	defer ch.mu.Unlock()
	res, ok := ch.settlements[reqID]
	return res, ok
}

// Points 返回角色累计的转生点。
func (p *PrestigeRun) Points(charID string) int64 {
	ch := p.character(charID)
	if ch == nil {
		return 0
	}
	ch.mu.Lock()
	defer ch.mu.Unlock()
	return ch.points
}

// Wallet 返回角色当前钱包的副本。
func (p *PrestigeRun) Wallet(charID string) map[string]int64 {
	ch := p.character(charID)
	if ch == nil {
		return nil
	}
	ch.mu.Lock()
	defer ch.mu.Unlock()
	out := make(map[string]int64, len(ch.wallet))
	for key, amount := range ch.wallet {
		out[key] = amount
	}
	return out
}

// SetWhitelist 设置重置时保留的货币键。
func (p *PrestigeRun) SetWhitelist(keys []string) error {
	seen := make(map[string]bool, len(keys))
	for _, key := range keys {
		if key == "" || seen[key] {
			return ErrInvalidInput
		}
		seen[key] = true
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.whitelist = seen
	return nil
}

// GainExp 给角色增加经验。
func (p *PrestigeRun) GainExp(charID string, amount int64) (int64, error) {
	if charID == "" || amount < 0 {
		return 0, ErrInvalidInput
	}
	ch := p.character(charID)
	if ch == nil {
		return 0, ErrUnknownCharacter
	}
	ch.mu.Lock()
	defer ch.mu.Unlock()
	if ch.frozen {
		return 0, ErrFrozen
	}
	ch.exp += amount
	return ch.exp, nil
}

// Snapshot 导出一个角色的转生状态。
func (p *PrestigeRun) Snapshot(charID string) (PrestigeState, error) {
	ch := p.character(charID)
	if ch == nil {
		return PrestigeState{}, ErrUnknownCharacter
	}
	ch.mu.Lock()
	defer ch.mu.Unlock()

	wallet := make(map[string]int64, len(ch.wallet))
	for key, amount := range ch.wallet {
		wallet[key] = amount
	}
	settlements := make(map[string]PrestigeResult, len(ch.settlements))
	for reqID, res := range ch.settlements {
		settlements[reqID] = res
	}
	return PrestigeState{
		Version:     1,
		Level:       ch.level,
		Exp:         ch.exp,
		Points:      ch.points,
		Wallet:      wallet,
		Settlements: settlements,
	}, nil
}

// Restore 用一个角色的转生状态覆盖台账。
func (p *PrestigeRun) Restore(charID string, st PrestigeState) error {
	if charID == "" {
		return ErrInvalidInput
	}
	if st.Version != 1 || st.Level <= 0 || st.Exp < 0 || st.Points < 0 {
		return ErrInvalidSnapshot
	}
	for key, amount := range st.Wallet {
		if key == "" || amount < 0 {
			return ErrInvalidSnapshot
		}
	}
	for reqID, res := range st.Settlements {
		if reqID == "" || res.ReqID != reqID || res.CharacterID != charID ||
			res.Points < 0 || res.TotalPoints < 0 || res.Level < 1 {
			return ErrInvalidSnapshot
		}
	}

	p.mu.Lock()
	ch, exists := p.chars[charID]
	if !exists {
		p.mu.Unlock()
		return ErrUnknownCharacter
	}
	p.mu.Unlock()

	ch.mu.Lock()
	defer ch.mu.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()

	wallet := make(map[string]int64, len(st.Wallet))
	for key, amount := range st.Wallet {
		wallet[key] = amount
	}
	settlements := make(map[string]PrestigeResult, len(st.Settlements))
	for reqID, res := range st.Settlements {
		settlements[reqID] = res
	}

	ch.level = st.Level
	ch.exp = st.Exp
	ch.points = st.Points
	ch.wallet = wallet
	ch.settlements = settlements
	ch.frozen = false

	for reqID := range st.Settlements {
		p.requests[reqID] = charID
	}
	return nil
}

// Stats 返回转生台账汇总指标。
func (p *PrestigeRun) Stats() PrestigeStats {
	p.mu.RLock()
	chars := make([]*character, 0, len(p.chars))
	for _, ch := range p.chars {
		chars = append(chars, ch)
	}
	p.mu.RUnlock()

	stats := PrestigeStats{Characters: len(chars)}
	for _, ch := range chars {
		ch.mu.Lock()
		stats.Settlements += len(ch.settlements)
		stats.TotalPoints += ch.points
		if ch.frozen {
			stats.Frozen++
		}
		ch.mu.Unlock()
	}
	return stats
}

func (p *PrestigeRun) character(id string) *character {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.chars[id]
}

func (p *PrestigeRun) previewLocked(level int64) (int64, error) {
	if !p.valid {
		return 0, ErrInvalidConfig
	}
	if level < 1 {
		return 0, ErrInvalidInput
	}
	var total int64
	for _, seg := range p.cfg.Segments {
		if level < seg.MinLevel {
			break
		}
		capped := level
		if capped > seg.MaxLevel {
			capped = seg.MaxLevel
		}
		total += (capped - seg.MinLevel + 1) * seg.PointsPerLevel
	}
	return total, nil
}
