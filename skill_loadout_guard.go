package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	// ErrInvalidInput 表示配置或参数不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidSlot 表示槽位超出 1..SlotCount。
	ErrInvalidSlot = errors.New("invalid slot")
	// ErrSkillEquipped 表示同一技能已经占用了别的槽位。
	ErrSkillEquipped = errors.New("skill already equipped")
	// ErrSlotOccupied 表示目标槽位已经有别的技能。
	ErrSlotOccupied = errors.New("slot occupied")
	// ErrExclusionConflict 表示互斥组里的技能已经在出战。
	ErrExclusionConflict = errors.New("exclusion conflict")
	// ErrUnknownSkill 表示技能没有出战。
	ErrUnknownSkill = errors.New("unknown skill")
	// ErrRuneBound 表示符文已经绑定在别的技能上。
	ErrRuneBound = errors.New("rune bound")
	// ErrRuneLimit 表示符文槽已经用满。
	ErrRuneLimit = errors.New("rune limit")
	// ErrUnknownRune 表示符文没有挂载。
	ErrUnknownRune = errors.New("unknown rune")
	// ErrCombatLocked 表示战斗中整表只读。
	ErrCombatLocked = errors.New("combat locked")
	// ErrUnknownPreset 表示预设没有登记。
	ErrUnknownPreset = errors.New("unknown preset")
	// ErrDuplicatePreset 表示预设名字已经存在。
	ErrDuplicatePreset = errors.New("preset exists")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// LoadoutConfig 是技能栏与符文槽的容量和互斥组配置。
type LoadoutConfig struct {
	SlotCount       int
	RuneSlotCount   int
	ExclusiveGroups [][]string
}

// SlotSpec 描述一格技能栏里的技能。
type SlotSpec struct {
	Slot  int
	Skill string
}

// RuneBinding 描述一枚符文绑定的技能。
type RuneBinding struct {
	Rune  string
	Skill string
}

// LoadoutSnapshot 是一份配装快照。
type LoadoutSnapshot struct {
	Version  int
	Slots    []SlotSpec
	Runes    []RuneBinding
	InCombat bool
}

// Loadout 维护技能槽、符文槽、互斥组与预设。
type Loadout struct {
	mu       sync.Mutex
	cfg      LoadoutConfig
	slots    map[int]string
	runes    map[string]string
	presets  map[string][]SlotSpec
	inCombat bool
}

// NewLoadout 按配置建立一份空配装。
func NewLoadout(cfg LoadoutConfig) (*Loadout, error) {
	if cfg.SlotCount <= 0 || cfg.RuneSlotCount <= 0 {
		return nil, ErrInvalidInput
	}

	seenMember := make(map[string]struct{})
	groups := make([][]string, 0, len(cfg.ExclusiveGroups))
	for _, group := range cfg.ExclusiveGroups {
		if len(group) < 2 {
			return nil, ErrInvalidInput
		}
		members := make([]string, 0, len(group))
		inGroup := make(map[string]struct{}, len(group))
		for _, member := range group {
			if member == "" {
				return nil, ErrInvalidInput
			}
			if _, duplicate := inGroup[member]; duplicate {
				return nil, ErrInvalidInput
			}
			if _, duplicate := seenMember[member]; duplicate {
				return nil, ErrInvalidInput
			}
			inGroup[member] = struct{}{}
			seenMember[member] = struct{}{}
			members = append(members, member)
		}
		groups = append(groups, members)
	}
	cfg.ExclusiveGroups = groups

	return &Loadout{
		cfg:     cfg,
		slots:   make(map[int]string),
		runes:   make(map[string]string),
		presets: make(map[string][]SlotSpec),
	}, nil
}

// slotOfLocked 返回技能当前占用的槽位；调用方必须持有 l.mu。
func (l *Loadout) slotOfLocked(skill string) (int, bool) {
	for slot, equipped := range l.slots {
		if equipped == skill {
			return slot, true
		}
	}
	return 0, false
}

// equippedLocked 判断技能是否已经出战；调用方必须持有 l.mu。
func (l *Loadout) equippedLocked(skill string) bool {
	_, ok := l.slotOfLocked(skill)
	return ok
}

// exclusiveLocked 判断两个技能是否同属一个互斥组；调用方必须持有 l.mu。
func (l *Loadout) exclusiveLocked(skillA, skillB string) bool {
	for _, group := range l.cfg.ExclusiveGroups {
		hasA, hasB := false, false
		for _, member := range group {
			if member == skillA {
				hasA = true
			}
			if member == skillB {
				hasB = true
			}
		}
		if hasA && hasB {
			return true
		}
	}
	return false
}

// buildSlotTableLocked 把一组槽位描述整体校验成一张新槽位表；
// 任一约束不满足都返回错误，且不触碰接收者现有表。调用方必须持有 l.mu。
func (l *Loadout) buildSlotTableLocked(entries []SlotSpec) (map[int]string, error) {
	next := make(map[int]string, len(entries))
	for _, entry := range entries {
		if entry.Slot < 1 || entry.Slot > l.cfg.SlotCount {
			return nil, ErrInvalidSlot
		}
		if entry.Skill == "" {
			return nil, ErrInvalidInput
		}
		if _, duplicateSlot := next[entry.Slot]; duplicateSlot {
			return nil, ErrSlotOccupied
		}
		for _, other := range next {
			if other == entry.Skill {
				return nil, ErrSkillEquipped
			}
			if l.exclusiveLocked(entry.Skill, other) {
				return nil, ErrExclusionConflict
			}
		}
		next[entry.Slot] = entry.Skill
	}
	return next, nil
}

// pruneOrphanRunesLocked 卸掉指向已不在技能栏中的技能的符文；调用方必须持有 l.mu。
func (l *Loadout) pruneOrphanRunesLocked() {
	for rune, owner := range l.runes {
		if !l.equippedLocked(owner) {
			delete(l.runes, rune)
		}
	}
}

// skillInSlotTable 判断技能是否出现在候选槽位表中。
func skillInSlotTable(skill string, slots map[int]string) bool {
	for _, equipped := range slots {
		if equipped == skill {
			return true
		}
	}
	return false
}

// Equip 把技能装进指定槽位。
func (l *Loadout) Equip(slot int, skill string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	// 战斗锁定优先；判定与写入同在一个临界区内完成。
	if l.inCombat {
		return ErrCombatLocked
	}
	if slot < 1 || slot > l.cfg.SlotCount {
		return ErrInvalidSlot
	}
	if skill == "" {
		return ErrInvalidInput
	}
	if current, occupied := l.slots[slot]; occupied {
		if current == skill {
			return nil
		}
		return ErrSlotOccupied
	}
	if _, equipped := l.slotOfLocked(skill); equipped {
		return ErrSkillEquipped
	}
	for _, equipped := range l.slots {
		if l.exclusiveLocked(skill, equipped) {
			return ErrExclusionConflict
		}
	}
	l.slots[slot] = skill
	return nil
}

// Unequip 卸下指定技能。
func (l *Loadout) Unequip(skill string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.inCombat {
		return ErrCombatLocked
	}
	slot, ok := l.slotOfLocked(skill)
	if !ok {
		return ErrUnknownSkill
	}
	delete(l.slots, slot)
	// 技能离场时一并清除其全部符文，不留孤立符文。
	for rune, owner := range l.runes {
		if owner == skill {
			delete(l.runes, rune)
		}
	}
	return nil
}

// AttachRune 把符文挂到已经出战的技能上。
func (l *Loadout) AttachRune(skill, rune string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.inCombat {
		return ErrCombatLocked
	}
	if rune == "" {
		return ErrInvalidInput
	}
	if !l.equippedLocked(skill) {
		return ErrUnknownSkill
	}
	if owner, bound := l.runes[rune]; bound {
		if owner == skill {
			return nil
		}
		return ErrRuneBound
	}
	if len(l.runes) >= l.cfg.RuneSlotCount {
		return ErrRuneLimit
	}
	l.runes[rune] = skill
	return nil
}

// DetachRune 卸下指定符文。
func (l *Loadout) DetachRune(rune string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.inCombat {
		return ErrCombatLocked
	}
	if _, ok := l.runes[rune]; !ok {
		return ErrUnknownRune
	}
	delete(l.runes, rune)
	return nil
}

// EnterCombat 锁定整张配装表。
func (l *Loadout) EnterCombat() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.inCombat = true
}

// ExitCombat 解除战斗锁定。
func (l *Loadout) ExitCombat() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.inCombat = false
}

// InCombat 报告当前是否处于战斗锁定。
func (l *Loadout) InCombat() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.inCombat
}

// Slot 返回指定槽位的技能。
func (l *Loadout) Slot(index int) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	skill, ok := l.slots[index]
	return skill, ok
}

// RunesOf 返回挂在指定技能上的符文（按符文名升序）。
func (l *Loadout) RunesOf(skill string) ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if !l.equippedLocked(skill) {
		return nil, ErrUnknownSkill
	}
	runes := make([]string, 0, len(l.runes))
	for rune, owner := range l.runes {
		if owner == skill {
			runes = append(runes, rune)
		}
	}
	sort.Strings(runes)
	return runes, nil
}

// RuneOwner 返回绑定指定符文的技能。
func (l *Loadout) RuneOwner(rune string) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	owner, ok := l.runes[rune]
	return owner, ok
}

// DefinePreset 登记一套预设。
func (l *Loadout) DefinePreset(name string, entries []SlotSpec) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if name == "" || len(entries) == 0 {
		return ErrInvalidInput
	}
	if _, exists := l.presets[name]; exists {
		return ErrDuplicatePreset
	}
	copied := make([]SlotSpec, len(entries))
	copy(copied, entries)
	l.presets[name] = copied
	return nil
}

// ApplyPreset 整套替换当前技能栏。
func (l *Loadout) ApplyPreset(name string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.inCombat {
		return ErrCombatLocked
	}
	entries, ok := l.presets[name]
	if !ok {
		return ErrUnknownPreset
	}
	// 先在局部表上完成整套校验，全部通过后才一次性替换：
	// 要么整套生效，要么当前六格一格不动。
	next, err := l.buildSlotTableLocked(entries)
	if err != nil {
		return err
	}
	l.slots = next
	l.pruneOrphanRunesLocked()
	return nil
}

// Preset 返回一套已经登记的预设。
func (l *Loadout) Preset(name string) ([]SlotSpec, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entries, ok := l.presets[name]
	if !ok {
		return nil, false
	}
	copied := make([]SlotSpec, len(entries))
	copy(copied, entries)
	return copied, true
}

// Validate 检查整张配装表是否自洽。
func (l *Loadout) Validate() error {
	l.mu.Lock()
	defer l.mu.Unlock()

	seenSkill := make(map[string]struct{}, len(l.slots))
	for slot, skill := range l.slots {
		if slot < 1 || slot > l.cfg.SlotCount || skill == "" {
			return ErrInvalidInput
		}
		if _, duplicate := seenSkill[skill]; duplicate {
			return ErrInvalidInput
		}
		seenSkill[skill] = struct{}{}
		for otherSlot, other := range l.slots {
			if otherSlot != slot && l.exclusiveLocked(skill, other) {
				return ErrInvalidInput
			}
		}
	}
	if len(l.runes) > l.cfg.RuneSlotCount {
		return ErrInvalidInput
	}
	for _, owner := range l.runes {
		if !l.equippedLocked(owner) {
			return ErrInvalidInput
		}
	}
	return nil
}

// Snapshot 导出一份配装快照；槽位按格号升序、符文按名字升序。
func (l *Loadout) Snapshot() LoadoutSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()

	snap := LoadoutSnapshot{Version: 1, InCombat: l.inCombat}
	snap.Slots = make([]SlotSpec, 0, len(l.slots))
	for slot, skill := range l.slots {
		snap.Slots = append(snap.Slots, SlotSpec{Slot: slot, Skill: skill})
	}
	sort.Slice(snap.Slots, func(i, j int) bool {
		return snap.Slots[i].Slot < snap.Slots[j].Slot
	})
	snap.Runes = make([]RuneBinding, 0, len(l.runes))
	for rune, owner := range l.runes {
		snap.Runes = append(snap.Runes, RuneBinding{Rune: rune, Skill: owner})
	}
	sort.Slice(snap.Runes, func(i, j int) bool {
		return snap.Runes[i].Rune < snap.Runes[j].Rune
	})
	return snap
}

// Restore 用快照替换整张配装表；校验失败时旧表保持原样。
func (l *Loadout) Restore(snap LoadoutSnapshot) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if snap.Version != 1 {
		return ErrInvalidSnapshot
	}
	// 所有校验都在局部新表上进行，任一失败都直接返回，不触碰旧表。
	nextSlots, err := l.buildSlotTableLocked(snap.Slots)
	if err != nil {
		return ErrInvalidSnapshot
	}
	nextRunes := make(map[string]string, len(snap.Runes))
	for _, binding := range snap.Runes {
		if binding.Rune == "" || binding.Skill == "" {
			return ErrInvalidSnapshot
		}
		if _, duplicate := nextRunes[binding.Rune]; duplicate {
			return ErrInvalidSnapshot
		}
		if !skillInSlotTable(binding.Skill, nextSlots) {
			return ErrInvalidSnapshot
		}
		nextRunes[binding.Rune] = binding.Skill
	}
	if len(nextRunes) > l.cfg.RuneSlotCount {
		return ErrInvalidSnapshot
	}

	// 全部通过后在同一临界区内一次性提交槽位表与符文表，保证两者同一时刻。
	l.slots = nextSlots
	l.runes = nextRunes
	l.inCombat = snap.InCombat
	return nil
}
