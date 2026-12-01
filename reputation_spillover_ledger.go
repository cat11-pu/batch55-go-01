package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	// ErrInvalidInput 表示入参为空或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidAmount 表示发放数量不是正数。
	ErrInvalidAmount = errors.New("invalid amount")
	// ErrDuplicateFaction 表示阵营已经登记过。
	ErrDuplicateFaction = errors.New("duplicate faction")
	// ErrUnknownFaction 表示阵营没有登记。
	ErrUnknownFaction = errors.New("unknown faction")
	// ErrUnknownCharacter 表示角色没有任何声望记录。
	ErrUnknownCharacter = errors.New("unknown character")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

const (
	// TierNeutral 是中立档。
	TierNeutral = 0
	// TierFriendly 是友好档。
	TierFriendly = 1
	// TierHonored 是尊敬档。
	TierHonored = 2
	// TierRevered 是崇敬档。
	TierRevered = 3

	// FriendlyAt 是友好档的累计门槛。
	FriendlyAt int64 = 2000
	// HonoredAt 是尊敬档的累计门槛。
	HonoredAt int64 = 6000
	// ReveredAt 是崇敬档的累计门槛。
	ReveredAt int64 = 12000
)

// RepConfig 保存声望结算的静态配置。
type RepConfig struct{}

// Allocation 是一个阵营本次实际入账的声望。
type Allocation struct {
	Faction string
	Amount  int64
}

// AwardResult 是一次声望结算的结果。
type AwardResult struct {
	Character   string
	Faction     string
	MainGain    int64
	Overflow    int64
	Allocations []Allocation
	Promotions  []string
	TotalGain   int64
}

// RepStats 是累计统计。
type RepStats struct {
	Characters int
	Awards     int64
	Promotions int64
}

// RepState 是单个角色的可持久化声望状态。
type RepState struct {
	Version   int
	Standings map[string]int64
	Weekly    map[string]int64
	Tiers     map[string]int
}

// snapshotVersion 是当前快照格式版本。
const snapshotVersion = 1

// charState 是单个角色的声望账本。
type charState struct {
	standings map[string]int64
	weekly    map[string]int64
	tiers     map[string]int
}

func newCharState() *charState {
	return &charState{
		standings: make(map[string]int64),
		weekly:    make(map[string]int64),
		tiers:     make(map[string]int),
	}
}

// ReputationTrack 维护每个角色对各阵营的声望、周额度与档位。
type ReputationTrack struct {
	mu         sync.Mutex
	cfg        RepConfig
	factions   map[string]int64
	allies     map[string]map[string]int
	chars      map[string]*charState
	awards     int64
	promotions int64
}

// NewReputationTrack 创建一张空的声望账本。
func NewReputationTrack(cfg RepConfig) *ReputationTrack {
	return &ReputationTrack{
		cfg:      cfg,
		factions: make(map[string]int64),
		allies:   make(map[string]map[string]int),
		chars:    make(map[string]*charState),
	}
}

// RegisterFaction 登记一个阵营及其每周额度。
func (t *ReputationTrack) RegisterFaction(id string, weeklyCap int64) error {
	if id == "" || weeklyCap < 0 {
		return ErrInvalidInput
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.factions[id]; ok {
		return ErrDuplicateFaction
	}
	t.factions[id] = weeklyCap
	return nil
}

// SetAllies 设置主阵营的盟友权重。
func (t *ReputationTrack) SetAllies(faction string, weights map[string]int) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.factions[faction]; !ok {
		return ErrUnknownFaction
	}
	for ally, weight := range weights {
		if _, ok := t.factions[ally]; !ok {
			return ErrUnknownFaction
		}
		if ally == faction || weight <= 0 {
			return ErrInvalidInput
		}
	}
	table := make(map[string]int, len(weights))
	for ally, weight := range weights {
		table[ally] = weight
	}
	t.allies[faction] = table
	return nil
}

// Award 给角色结算一笔主阵营声望，溢出按盟友权重分摊。
func (t *ReputationTrack) Award(charID, faction string, amount int64) (AwardResult, error) {
	if amount <= 0 {
		return AwardResult{}, ErrInvalidAmount
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	weeklyCap, ok := t.factions[faction]
	if !ok {
		return AwardResult{}, ErrUnknownFaction
	}
	state, ok := t.chars[charID]
	if !ok {
		state = newCharState()
		t.chars[charID] = state
	}

	left := weeklyCap - state.weekly[faction]
	if left < 0 {
		left = 0
	}
	mainGain := amount
	if mainGain > left {
		mainGain = left
	}
	overflow := amount - mainGain

	gains := map[string]int64{faction: mainGain}

	weights := t.allies[faction]
	if overflow > 0 && len(weights) > 0 {
		totalWeight := 0
		for _, weight := range weights {
			totalWeight += weight
		}
		shares := make(map[string]int64, len(weights))
		var distributed int64
		bestAlly := ""
		bestWeight := 0
		for ally, weight := range weights {
			share := overflow * int64(weight) / int64(totalWeight)
			shares[ally] = share
			distributed += share
			if weight > bestWeight || (weight == bestWeight && ally < bestAlly) {
				bestAlly, bestWeight = ally, weight
			}
		}
		shares[bestAlly] += overflow - distributed

		for ally, share := range shares {
			if share <= 0 {
				continue
			}
			allyLeft := t.factions[ally] - state.weekly[ally]
			if allyLeft < 0 {
				allyLeft = 0
			}
			if share > allyLeft {
				share = allyLeft
			}
			if share > 0 {
				gains[ally] = share
			}
		}
	}

	result := AwardResult{
		Character: charID,
		Faction:   faction,
		MainGain:  mainGain,
		Overflow:  overflow,
	}

	factionIDs := make([]string, 0, len(gains))
	for id := range gains {
		factionIDs = append(factionIDs, id)
	}
	sort.Strings(factionIDs)

	for _, id := range factionIDs {
		gain := gains[id]
		if gain <= 0 {
			continue
		}
		before := tierFor(state.standings[id])
		state.standings[id] += gain
		state.weekly[id] += gain
		after := tierFor(state.standings[id])
		state.tiers[id] = after
		result.Allocations = append(result.Allocations, Allocation{Faction: id, Amount: gain})
		result.TotalGain += gain
		if after > before {
			result.Promotions = append(result.Promotions, id)
		}
	}

	t.awards++
	t.promotions += int64(len(result.Promotions))
	return result, nil
}

// Standing 返回角色在阵营的累计声望。
func (t *ReputationTrack) Standing(charID, faction string) int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	if state, ok := t.chars[charID]; ok {
		return state.standings[faction]
	}
	return 0
}

// Tier 返回角色在阵营的档位。
func (t *ReputationTrack) Tier(charID, faction string) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	if state, ok := t.chars[charID]; ok {
		return tierFor(state.standings[faction])
	}
	return TierNeutral
}

// WeeklyLeft 返回角色在阵营本周剩余的额度。
func (t *ReputationTrack) WeeklyLeft(charID, faction string) int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	weeklyCap, ok := t.factions[faction]
	if !ok {
		return 0
	}
	left := weeklyCap
	if state, ok := t.chars[charID]; ok {
		left = weeklyCap - state.weekly[faction]
		if left < 0 {
			left = 0
		}
	}
	return left
}

// ResetWeek 清空所有角色的本周已得，返回涉及的角色数。
func (t *ReputationTrack) ResetWeek() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	involved := 0
	for _, state := range t.chars {
		if len(state.weekly) == 0 {
			continue
		}
		state.weekly = make(map[string]int64)
		involved++
	}
	return involved
}

// Snapshot 导出单个角色的声望状态。
func (t *ReputationTrack) Snapshot(charID string) (RepState, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	state, ok := t.chars[charID]
	if !ok {
		return RepState{}, ErrUnknownCharacter
	}
	return RepState{
		Version:   snapshotVersion,
		Standings: copyInt64Map(state.standings),
		Weekly:    copyInt64Map(state.weekly),
		Tiers:     copyIntMap(state.tiers),
	}, nil
}

// Restore 用快照替换单个角色的声望状态。
func (t *ReputationTrack) Restore(charID string, st RepState) error {
	if st.Version != snapshotVersion {
		return ErrInvalidSnapshot
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	state := &charState{
		standings: copyInt64Map(st.Standings),
		weekly:    copyInt64Map(st.Weekly),
		tiers:     copyIntMap(st.Tiers),
	}
	t.chars[charID] = state
	return nil
}

// Stats 返回角色、结算与晋升计数。
func (t *ReputationTrack) Stats() RepStats {
	t.mu.Lock()
	defer t.mu.Unlock()
	return RepStats{
		Characters: len(t.chars),
		Awards:     t.awards,
		Promotions: t.promotions,
	}
}

// tierFor 按累计声望计算档位。
func tierFor(standing int64) int {
	switch {
	case standing >= ReveredAt:
		return TierRevered
	case standing >= HonoredAt:
		return TierHonored
	case standing >= FriendlyAt:
		return TierFriendly
	default:
		return TierNeutral
	}
}

func copyInt64Map(src map[string]int64) map[string]int64 {
	dst := make(map[string]int64, len(src))
	for key, value := range src {
		dst[key] = value
	}
	return dst
}

func copyIntMap(src map[string]int) map[string]int {
	dst := make(map[string]int, len(src))
	for key, value := range src {
		dst[key] = value
	}
	return dst
}
