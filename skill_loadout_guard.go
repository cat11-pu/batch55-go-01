package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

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
	return nil, errNotImplemented
}

// Equip 把技能装进指定槽位。
func (l *Loadout) Equip(slot int, skill string) error {
	return errNotImplemented
}

// Unequip 卸下指定技能。
func (l *Loadout) Unequip(skill string) error {
	return errNotImplemented
}

// AttachRune 把符文挂到已经出战的技能上。
func (l *Loadout) AttachRune(skill, rune string) error {
	return errNotImplemented
}

// DetachRune 卸下指定符文。
func (l *Loadout) DetachRune(rune string) error {
	return errNotImplemented
}

// EnterCombat 锁定整张配装表。
func (l *Loadout) EnterCombat() {}

// ExitCombat 解除战斗锁定。
func (l *Loadout) ExitCombat() {}

// InCombat 报告当前是否处于战斗锁定。
func (l *Loadout) InCombat() bool {
	return false
}

// Slot 返回指定槽位的技能。
func (l *Loadout) Slot(index int) (string, bool) {
	return "", false
}

// RunesOf 返回挂在指定技能上的符文。
func (l *Loadout) RunesOf(skill string) ([]string, error) {
	return nil, errNotImplemented
}

// RuneOwner 返回绑定指定符文的技能。
func (l *Loadout) RuneOwner(rune string) (string, bool) {
	return "", false
}

// DefinePreset 登记一套预设。
func (l *Loadout) DefinePreset(name string, entries []SlotSpec) error {
	return errNotImplemented
}

// ApplyPreset 整套替换当前技能栏。
func (l *Loadout) ApplyPreset(name string) error {
	return errNotImplemented
}

// Preset 返回一套已经登记的预设。
func (l *Loadout) Preset(name string) ([]SlotSpec, bool) {
	return nil, false
}

// Validate 检查整张配装表是否自洽。
func (l *Loadout) Validate() error {
	return errNotImplemented
}

// Snapshot 导出一份配装快照。
func (l *Loadout) Snapshot() LoadoutSnapshot {
	return LoadoutSnapshot{}
}

// Restore 用快照替换整张配装表。
func (l *Loadout) Restore(snap LoadoutSnapshot) error {
	return errNotImplemented
}
