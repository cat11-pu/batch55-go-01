package task

import (
	"errors"
	"sync"
)

var (
	// ErrInvalidConfig 表示称号表或赛季配置不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidInput 表示荣誉点数量不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownTitle 表示称号不在配置表里。
	ErrUnknownTitle = errors.New("unknown title")
	// ErrAlreadyUnlocked 表示该称号已经解锁过。
	ErrAlreadyUnlocked = errors.New("already unlocked")
	// ErrConditionNotMet 表示解锁条件没有达成。
	ErrConditionNotMet = errors.New("condition not met")
	// ErrNotUnlocked 表示称号还没有解锁。
	ErrNotUnlocked = errors.New("not unlocked")
	// ErrAlreadyEquipped 表示该称号已经在佩戴中。
	ErrAlreadyEquipped = errors.New("already equipped")
	// ErrNotEquipped 表示当前没有佩戴称号。
	ErrNotEquipped = errors.New("not equipped")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// UnlockCondition 是称号的解锁条件。
type UnlockCondition struct {
	MinKills      int
	MinReputation int
}

// TitleDef 是一个称号的配置。
type TitleDef struct {
	ID        string
	Name      string
	Condition UnlockCondition
	Attack    int
	Defense   int
	CostHonor int
	Reward    string
}

// RegistryConfig 是称号台账的静态配置。
type RegistryConfig struct {
	Season int
	Titles []TitleDef
}

// PlayerStats 是玩家当前的战绩。
type PlayerStats struct {
	Kills      int
	Reputation int
}

// UnlockResult 是一次解锁的结算结果。
type UnlockResult struct {
	ID            string
	Reward        string
	RewardGranted bool
	HonorSpent    int
}

// UnlockRecord 是一条解锁记录。
type UnlockRecord struct {
	ID            string
	Season        int
	RewardGranted bool
	Order         int
}

// TitleBonus 是当前佩戴称号提供的属性加成。
type TitleBonus struct {
	Attack  int
	Defense int
}

// RegistryStats 是累计统计。
type RegistryStats struct {
	Unlocks  int
	Recycles int
	Equips   int
	Rewards  int
}

// TitleState 是快照里的称号状态。
type TitleState struct {
	Season   int
	Honor    int
	Unlocked []UnlockRecord
	Equipped string
	Attack   int
	Defense  int
	Rewards  []string
}

// TitleSnapshot 是一份称号台账快照。
type TitleSnapshot struct {
	Version int
	State   TitleState
	Stats   RegistryStats
}

// TitleRegistry 记录称号解锁、佩戴与赛季回收。
type TitleRegistry struct {
	mu sync.Mutex

	season      int
	titles      []TitleDef
	titleByID   map[string]TitleDef
	rewardTexts map[string]struct{}

	honor     int
	records   []UnlockRecord
	rewards   []string
	equipped  string
	attack    int
	defense   int
	nextOrder int

	stats RegistryStats
}

// snapshotVersion 是当前快照格式的固定版本号。
const snapshotVersion = 1

// recordIndexLocked 返回称号在解锁记录中的下标，未解锁返回 -1。
// 调用方必须持有 r.mu。
func (r *TitleRegistry) recordIndexLocked(id string) int {
	for i, rec := range r.records {
		if rec.ID == id {
			return i
		}
	}
	return -1
}

// NewTitleRegistry 校验称号表并建立台账。
func NewTitleRegistry(cfg RegistryConfig) (*TitleRegistry, error) {
	if cfg.Season < 1 {
		return nil, ErrInvalidConfig
	}
	if len(cfg.Titles) == 0 {
		return nil, ErrInvalidConfig
	}

	titles := make([]TitleDef, len(cfg.Titles))
	titleByID := make(map[string]TitleDef, len(cfg.Titles))
	rewardTexts := make(map[string]struct{}, len(cfg.Titles))
	seenIDs := make(map[string]struct{}, len(cfg.Titles))

	for i, def := range cfg.Titles {
		if def.ID == "" || def.Name == "" || def.Reward == "" {
			return nil, ErrInvalidConfig
		}
		if _, exists := seenIDs[def.ID]; exists {
			return nil, ErrInvalidConfig
		}
		if def.Attack < 0 || def.Defense < 0 || def.CostHonor < 0 {
			return nil, ErrInvalidConfig
		}
		if def.Condition.MinKills < 0 || def.Condition.MinReputation < 0 {
			return nil, ErrInvalidConfig
		}

		seenIDs[def.ID] = struct{}{}
		titles[i] = def
		titleByID[def.ID] = def
		rewardTexts[def.Reward] = struct{}{}
	}

	return &TitleRegistry{
		season:      cfg.Season,
		titles:      titles,
		titleByID:   titleByID,
		rewardTexts: rewardTexts,
	}, nil
}

// Titles 返回称号配置副本。
func (r *TitleRegistry) Titles() []TitleDef {
	r.mu.Lock()
	defer r.mu.Unlock()

	out := make([]TitleDef, len(r.titles))
	copy(out, r.titles)
	return out
}

// Title 查询单个称号配置。
func (r *TitleRegistry) Title(id string) (TitleDef, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	def, ok := r.titleByID[id]
	return def, ok
}

// Season 返回当前赛季号。
func (r *TitleRegistry) Season() int {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.season
}

// GrantHonor 增加可支配荣誉点。
func (r *TitleRegistry) GrantHonor(amount int) error {
	if amount <= 0 {
		return ErrInvalidInput
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.honor += amount
	return nil
}

// Honor 返回可支配荣誉点。
func (r *TitleRegistry) Honor() int {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.honor
}

// Unlock 按条件解锁称号并发放奖励。
func (r *TitleRegistry) Unlock(id string, stats PlayerStats) (UnlockResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	def, ok := r.titleByID[id]
	if !ok {
		return UnlockResult{}, ErrUnknownTitle
	}
	if r.recordIndexLocked(id) >= 0 {
		return UnlockResult{}, ErrAlreadyUnlocked
	}
	if stats.Kills < def.Condition.MinKills ||
		stats.Reputation < def.Condition.MinReputation ||
		r.honor < def.CostHonor {
		return UnlockResult{}, ErrConditionNotMet
	}

	// 扣费、写记录与发奖励在同一把锁内一次提交，不存在扣了费用却没有记录的半截状态。
	r.honor -= def.CostHonor
	r.nextOrder++
	r.records = append(r.records, UnlockRecord{
		ID:            def.ID,
		Season:        r.season,
		RewardGranted: true,
		Order:         r.nextOrder,
	})
	r.rewards = append(r.rewards, def.Reward)
	r.stats.Unlocks++
	r.stats.Rewards++

	return UnlockResult{
		ID:            def.ID,
		Reward:        def.Reward,
		RewardGranted: true,
		HonorSpent:    def.CostHonor,
	}, nil
}

// IsUnlocked 判断称号是否已经解锁。
func (r *TitleRegistry) IsUnlocked(id string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.titleByID[id]; !ok {
		return false, ErrUnknownTitle
	}
	return r.recordIndexLocked(id) >= 0, nil
}

// UnlockedCount 返回已解锁称号数量。
func (r *TitleRegistry) UnlockedCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()

	return len(r.records)
}

// Records 返回解锁记录副本。
func (r *TitleRegistry) Records() []UnlockRecord {
	r.mu.Lock()
	defer r.mu.Unlock()

	out := make([]UnlockRecord, len(r.records))
	copy(out, r.records)
	return out
}

// Rewards 返回已经发放的奖励文本。
func (r *TitleRegistry) Rewards() []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	out := make([]string, len(r.rewards))
	copy(out, r.rewards)
	return out
}

// Equip 佩戴称号。
func (r *TitleRegistry) Equip(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	def, ok := r.titleByID[id]
	if !ok {
		return ErrUnknownTitle
	}
	if r.recordIndexLocked(id) < 0 {
		return ErrNotUnlocked
	}
	if r.equipped == id {
		return ErrAlreadyEquipped
	}

	// 佩戴互斥：同一临界区内先回退旧称号加成，再挂上新称号加成，外部看不到中间态。
	if r.equipped != "" {
		old := r.titleByID[r.equipped]
		r.attack -= old.Attack
		r.defense -= old.Defense
	}
	r.attack += def.Attack
	r.defense += def.Defense
	r.equipped = id
	r.stats.Equips++
	return nil
}

// Unequip 卸下当前称号。
func (r *TitleRegistry) Unequip() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.equipped == "" {
		return ErrNotEquipped
	}

	def := r.titleByID[r.equipped]
	r.attack -= def.Attack
	r.defense -= def.Defense
	r.equipped = ""
	return nil
}

// Equipped 返回当前佩戴的称号。
func (r *TitleRegistry) Equipped() (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.equipped == "" {
		return "", false
	}
	return r.equipped, true
}

// Attack 返回当前攻击加成。
func (r *TitleRegistry) Attack() int {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.attack
}

// Defense 返回当前防御加成。
func (r *TitleRegistry) Defense() int {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.defense
}

// Bonus 返回当前属性加成。
func (r *TitleRegistry) Bonus() TitleBonus {
	r.mu.Lock()
	defer r.mu.Unlock()

	return TitleBonus{Attack: r.attack, Defense: r.defense}
}

// Recycle 回收单个称号。
func (r *TitleRegistry) Recycle(id string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.titleByID[id]; !ok {
		return false, ErrUnknownTitle
	}
	index := r.recordIndexLocked(id)
	if index < 0 {
		return false, ErrNotUnlocked
	}

	// 佩戴中的称号被回收时强制卸下并回退加成，不留悬空加成。
	if r.equipped == id {
		def := r.titleByID[id]
		r.attack -= def.Attack
		r.defense -= def.Defense
		r.equipped = ""
	}

	r.records = append(r.records[:index], r.records[index+1:]...)
	r.stats.Recycles++
	return true, nil
}

// RecycleSeason 回收本赛季全部已解锁称号。
func (r *TitleRegistry) RecycleSeason() ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	recycled := make([]string, 0)
	kept := make([]UnlockRecord, 0, len(r.records))
	for _, rec := range r.records {
		if rec.Season != r.season {
			kept = append(kept, rec)
			continue
		}

		recycled = append(recycled, rec.ID)
		if r.equipped == rec.ID {
			def := r.titleByID[rec.ID]
			r.attack -= def.Attack
			r.defense -= def.Defense
			r.equipped = ""
		}
		r.stats.Recycles++
	}
	r.records = kept
	return recycled, nil
}

// Stats 返回累计统计副本。
func (r *TitleRegistry) Stats() RegistryStats {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.stats
}

// Snapshot 输出一份称号台账快照。
func (r *TitleRegistry) Snapshot() TitleSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()

	records := make([]UnlockRecord, len(r.records))
	copy(records, r.records)
	rewards := make([]string, len(r.rewards))
	copy(rewards, r.rewards)

	return TitleSnapshot{
		Version: snapshotVersion,
		State: TitleState{
			Season:   r.season,
			Honor:    r.honor,
			Unlocked: records,
			Equipped: r.equipped,
			Attack:   r.attack,
			Defense:  r.defense,
			Rewards:  rewards,
		},
		Stats: r.stats,
	}
}

// Restore 用快照替换称号台账状态。
func (r *TitleRegistry) Restore(snap TitleSnapshot) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if snap.Version != snapshotVersion {
		return ErrInvalidSnapshot
	}
	state := snap.State
	if state.Season < 1 || state.Honor < 0 {
		return ErrInvalidSnapshot
	}

	recordIDs := make(map[string]struct{}, len(state.Unlocked))
	lastOrder := 0
	for _, rec := range state.Unlocked {
		if _, ok := r.titleByID[rec.ID]; !ok {
			return ErrInvalidSnapshot
		}
		if _, duplicated := recordIDs[rec.ID]; duplicated {
			return ErrInvalidSnapshot
		}
		// 序号必须从 1 起且沿解锁顺序严格递增。
		if rec.Order <= lastOrder {
			return ErrInvalidSnapshot
		}
		lastOrder = rec.Order
		recordIDs[rec.ID] = struct{}{}
	}

	if state.Equipped != "" {
		if _, ok := recordIDs[state.Equipped]; !ok {
			return ErrInvalidSnapshot
		}
		def := r.titleByID[state.Equipped]
		if state.Attack != def.Attack || state.Defense != def.Defense {
			return ErrInvalidSnapshot
		}
	} else if state.Attack != 0 || state.Defense != 0 {
		return ErrInvalidSnapshot
	}

	for _, reward := range state.Rewards {
		if _, ok := r.rewardTexts[reward]; !ok {
			return ErrInvalidSnapshot
		}
	}

	// 所有校验通过后才整体替换状态，任何一步失败都保持台账原样。
	r.season = state.Season
	r.honor = state.Honor
	r.records = append([]UnlockRecord(nil), state.Unlocked...)
	r.rewards = append([]string(nil), state.Rewards...)
	r.equipped = state.Equipped
	r.attack = state.Attack
	r.defense = state.Defense
	r.stats = snap.Stats
	r.nextOrder = lastOrder
	return nil
}
