package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	// ErrInvalidConfig 表示拾取规则配置不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidInput 表示名单或掉落参数不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDuplicateDrop 表示掉落编号重复。
	ErrDuplicateDrop = errors.New("duplicate drop")
	// ErrUnknownDrop 表示掉落编号不存在。
	ErrUnknownDrop = errors.New("unknown drop")
	// ErrNoEligible 表示没有任何成员具备资格。
	ErrNoEligible = errors.New("no eligible member")
	// ErrDropResolved 表示该掉落已经结算过。
	ErrDropResolved = errors.New("drop already resolved")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// LootConfig 是拾取资格筛选项。
type LootConfig struct {
	MaxDistance  int
	MaxLevelDiff int
}

// RosterMember 是队伍名单里的一名成员，顺序即加入序。
type RosterMember struct {
	ID       string
	Level    int
	Distance int
}

// Drop 是一件待分配的掉落。
type Drop struct {
	ID      string
	Dungeon string
	Level   int
	Count   int
	Unique  string
	Slot    string
}

// Item 是成员背包里的物品。
type Item struct {
	ID   string
	Slot string
}

// Award 是一名成员分到的数量。
type Award struct {
	MemberID string
	Quantity int
}

// AssignResult 描述一次掉落的分配结果。
type AssignResult struct {
	DropID    string
	Awards    []Award
	Shortfall int
}

// Lockout 是成员在一个副本里的锁定记录。
type Lockout struct {
	Dungeon string
	Drops   int
}

// LootState 是一份资格与分配状态快照。
type LootState struct {
	Version  int
	Roster   []RosterMember
	Rotation int
	Held     map[string][]Item
	Lockouts map[string][]Lockout
	Drops    []Drop
	Resolved []string
	Awards   int
}

// LootStats 是拾取台账的汇总指标。
type LootStats struct {
	RosterSize    int
	Drops         int
	Resolved      int
	Awards        int
	LockedMembers int
}

const snapshotVersion = 1

// LootEligibility 维护队伍名单、掉落与轮转分配。
type LootEligibility struct {
	mu         sync.Mutex
	cfg        LootConfig
	roster     []RosterMember
	rotation   int
	lockouts   map[string]map[string]int
	held       map[string][]Item
	drops      map[string]Drop
	dropOrder  []string
	resolved   map[string]bool
	resOrder   []string
	awardTotal int
}

// NewLootEligibility 校验配置并建立拾取台账。
func NewLootEligibility(cfg LootConfig) (*LootEligibility, error) {
	if cfg.MaxDistance <= 0 || cfg.MaxLevelDiff < 0 {
		return nil, ErrInvalidConfig
	}
	return &LootEligibility{
		cfg:      cfg,
		lockouts: make(map[string]map[string]int),
		held:     make(map[string][]Item),
		drops:    make(map[string]Drop),
		resolved: make(map[string]bool),
	}, nil
}

// SetRoster 用加入序重新设置队伍名单。
func (l *LootEligibility) SetRoster(members []RosterMember) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(members) == 0 {
		return ErrInvalidInput
	}
	seen := make(map[string]bool, len(members))
	for _, m := range members {
		if seen[m.ID] {
			return ErrInvalidInput
		}
		seen[m.ID] = true
		if m.Level <= 0 || m.Distance < 0 {
			return ErrInvalidInput
		}
	}
	l.roster = append([]RosterMember(nil), members...)
	l.rotation = 0
	return nil
}

// AddDrop 登记一件待分配的掉落。
func (l *LootEligibility) AddDrop(d Drop) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.drops[d.ID]; ok {
		return ErrDuplicateDrop
	}
	if d.Level <= 0 || d.Count <= 0 {
		return ErrInvalidInput
	}
	l.drops[d.ID] = d
	l.dropOrder = append(l.dropOrder, d.ID)
	return nil
}

// basicEligible 校验距离与等级差，调用方必须持有锁。
func (l *LootEligibility) basicEligible(m RosterMember, d Drop) bool {
	if m.Distance > l.cfg.MaxDistance {
		return false
	}
	diff := m.Level - d.Level
	if diff < 0 {
		diff = -diff
	}
	if diff > l.cfg.MaxLevelDiff {
		return false
	}
	return true
}

// holdsUnique 报告成员是否已持有该唯一物品，调用方必须持有锁。
func (l *LootEligibility) holdsUnique(m RosterMember, d Drop) bool {
	if d.Unique != "" {
		for _, it := range l.held[m.ID] {
			if it.ID == d.Unique {
				return true
			}
		}
	}
	return false
}

// Eligible 返回某件掉落在当前状态下的候选成员。
func (l *LootEligibility) Eligible(dropID string) ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	d, ok := l.drops[dropID]
	if !ok {
		return nil, ErrUnknownDrop
	}
	var out []string
	for _, m := range l.roster {
		if l.basicEligible(m, d) && l.lockouts[m.ID][d.Dungeon] == 0 && !l.holdsUnique(m, d) {
			out = append(out, m.ID)
		}
	}
	return out, nil
}

// Assign 按轮转把掉落的数量分给候选成员并写回锁定与持有。
func (l *LootEligibility) Assign(dropID string) (AssignResult, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	d, ok := l.drops[dropID]
	if !ok {
		return AssignResult{}, ErrUnknownDrop
	}
	if l.resolved[dropID] {
		return AssignResult{}, ErrDropResolved
	}
	lockedAtStart := make(map[string]bool, len(l.roster))
	for _, m := range l.roster {
		if l.lockouts[m.ID][d.Dungeon] > 0 {
			lockedAtStart[m.ID] = true
		}
	}
	n := len(l.roster)
	remaining := d.Count
	var awards []Award
	awardPos := make(map[string]int)
	for remaining > 0 {
		hit := -1
		for i := 0; i < n; i++ {
			idx := (l.rotation + i) % n
			m := l.roster[idx]
			if l.basicEligible(m, d) && !lockedAtStart[m.ID] && !l.holdsUnique(m, d) {
				hit = idx
				break
			}
		}
		if hit < 0 {
			break
		}
		m := l.roster[hit]
		if l.lockouts[m.ID] == nil {
			l.lockouts[m.ID] = make(map[string]int)
		}
		l.lockouts[m.ID][d.Dungeon]++
		if d.Unique != "" {
			l.held[m.ID] = append(l.held[m.ID], Item{ID: d.Unique, Slot: d.Slot})
		}
		if pos, ok := awardPos[m.ID]; ok {
			awards[pos].Quantity++
		} else {
			awardPos[m.ID] = len(awards)
			awards = append(awards, Award{MemberID: m.ID, Quantity: 1})
		}
		l.rotation = (hit + 1) % n
		remaining--
		l.awardTotal++
	}
	if len(awards) == 0 {
		return AssignResult{}, ErrNoEligible
	}
	l.resolved[dropID] = true
	l.resOrder = append(l.resOrder, dropID)
	return AssignResult{DropID: dropID, Awards: awards, Shortfall: remaining}, nil
}

// lockoutList 把副本锁定表转成按副本号排序的清单。
func lockoutList(byDungeon map[string]int) []Lockout {
	if len(byDungeon) == 0 {
		return nil
	}
	out := make([]Lockout, 0, len(byDungeon))
	for dungeon, count := range byDungeon {
		out = append(out, Lockout{Dungeon: dungeon, Drops: count})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Dungeon < out[j].Dungeon })
	return out
}

// Lockouts 返回成员的副本锁定记录。
func (l *LootEligibility) Lockouts(memberID string) []Lockout {
	l.mu.Lock()
	defer l.mu.Unlock()
	return lockoutList(l.lockouts[memberID])
}

// Held 返回成员持有的唯一物品。
func (l *LootEligibility) Held(memberID string) []Item {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Item(nil), l.held[memberID]...)
}

// Snapshot 导出一份拾取状态快照。
func (l *LootEligibility) Snapshot() LootState {
	l.mu.Lock()
	defer l.mu.Unlock()
	st := LootState{
		Version:  snapshotVersion,
		Roster:   append([]RosterMember(nil), l.roster...),
		Rotation: l.rotation,
		Held:     make(map[string][]Item, len(l.held)),
		Lockouts: make(map[string][]Lockout, len(l.lockouts)),
		Resolved: append([]string(nil), l.resOrder...),
		Awards:   l.awardTotal,
	}
	for id, items := range l.held {
		st.Held[id] = append([]Item(nil), items...)
	}
	for id, byDungeon := range l.lockouts {
		st.Lockouts[id] = lockoutList(byDungeon)
	}
	for _, id := range l.dropOrder {
		st.Drops = append(st.Drops, l.drops[id])
	}
	return st
}

// Restore 从快照恢复拾取状态。
func (l *LootEligibility) Restore(st LootState) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if st.Version != snapshotVersion {
		return ErrInvalidSnapshot
	}
	if st.Rotation < 0 ||
		(len(st.Roster) == 0 && st.Rotation != 0) ||
		(len(st.Roster) > 0 && st.Rotation >= len(st.Roster)) {
		return ErrInvalidSnapshot
	}
	members := make(map[string]bool, len(st.Roster))
	for _, m := range st.Roster {
		if members[m.ID] {
			return ErrInvalidSnapshot
		}
		members[m.ID] = true
	}
	drops := make(map[string]Drop, len(st.Drops))
	for _, d := range st.Drops {
		if _, ok := drops[d.ID]; ok {
			return ErrInvalidSnapshot
		}
		drops[d.ID] = d
	}
	for id := range st.Held {
		if !members[id] {
			return ErrInvalidSnapshot
		}
	}
	for id := range st.Lockouts {
		if !members[id] {
			return ErrInvalidSnapshot
		}
	}
	l.roster = append([]RosterMember(nil), st.Roster...)
	l.rotation = st.Rotation
	l.held = make(map[string][]Item, len(st.Held))
	for id, items := range st.Held {
		l.held[id] = append([]Item(nil), items...)
	}
	l.lockouts = make(map[string]map[string]int, len(st.Lockouts))
	for id, locks := range st.Lockouts {
		byDungeon := make(map[string]int, len(locks))
		for _, lk := range locks {
			byDungeon[lk.Dungeon] += lk.Drops
		}
		l.lockouts[id] = byDungeon
	}
	l.drops = drops
	l.dropOrder = l.dropOrder[:0]
	for _, d := range st.Drops {
		l.dropOrder = append(l.dropOrder, d.ID)
	}
	l.resolved = make(map[string]bool, len(st.Resolved))
	l.resOrder = append([]string(nil), st.Resolved...)
	for _, id := range st.Resolved {
		l.resolved[id] = true
	}
	l.awardTotal = st.Awards
	return nil
}

// Stats 返回拾取台账汇总指标。
func (l *LootEligibility) Stats() LootStats {
	l.mu.Lock()
	defer l.mu.Unlock()
	return LootStats{
		RosterSize:    len(l.roster),
		Drops:         len(l.drops),
		Resolved:      len(l.resolved),
		Awards:        l.awardTotal,
		LockedMembers: len(l.lockouts),
	}
}
