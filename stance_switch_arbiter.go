package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数为空或取值越界。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownStance 表示姿态没有登记。
	ErrUnknownStance = errors.New("unknown stance")
	// ErrDuplicateStance 表示姿态已经登记过。
	ErrDuplicateStance = errors.New("stance exists")
	// ErrStanceCooldown 表示公共冷却还没有结束。
	ErrStanceCooldown = errors.New("stance cooldown")
	// ErrUnknownSkill 表示技能没有登记归属姿态。
	ErrUnknownSkill = errors.New("unknown skill")
	// ErrDuplicateSkill 表示技能已经登记过。
	ErrDuplicateSkill = errors.New("skill exists")
	// ErrWrongStance 表示当前姿态与技能要求的姿态不一致。
	ErrWrongStance = errors.New("wrong stance")
	// ErrNotDead 表示角色没有处于死亡状态。
	ErrNotDead = errors.New("not dead")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// StanceConfig 是姿态仲裁的静态配置。
type StanceConfig struct {
	// GCDSeconds 是切换姿态后共享的冷却秒数。
	GCDSeconds int
	// DefaultStance 是初始姿态与复活后的落脚姿态。
	DefaultStance string
}

// SkillBinding 记录一个技能绑定到哪个姿态。
type SkillBinding struct {
	Skill  string
	Stance string
}

// StanceSnapshot 是一份姿态仲裁快照。
type StanceSnapshot struct {
	Version  int
	Current  string
	Cooldown int
	Dead     bool
	Stances  []string
	Skills   []SkillBinding
}

// StanceArbiter 负责姿态互斥、公共冷却与姿态技能门禁。
type StanceArbiter struct {
	mu       sync.Mutex
	cfg      StanceConfig
	current  string
	cooldown int
	dead     bool
	stances  map[string]struct{}
	skills   map[string]string
}

// NewStanceArbiter 建立仲裁实例。
func NewStanceArbiter(cfg StanceConfig) (*StanceArbiter, error) {
	return nil, errNotImplemented
}

// RegisterStance 登记一个可用姿态。
func (a *StanceArbiter) RegisterStance(name string) error {
	return errNotImplemented
}

// RegisterSkill 把一个技能绑定到指定姿态。
func (a *StanceArbiter) RegisterSkill(skill, stance string) error {
	return errNotImplemented
}

// Switch 切换当前姿态。
func (a *StanceArbiter) Switch(stance string) error {
	return errNotImplemented
}

// Current 返回当前姿态。
func (a *StanceArbiter) Current() string {
	return ""
}

// Cooldown 返回公共冷却剩余秒数。
func (a *StanceArbiter) Cooldown() int {
	return 0
}

// Advance 推进公共冷却。
func (a *StanceArbiter) Advance(seconds int) error {
	return errNotImplemented
}

// SkillStance 返回技能要求的姿态。
func (a *StanceArbiter) SkillStance(skill string) (string, error) {
	return "", errNotImplemented
}

// UseSkill 在姿态门禁下使用技能。
func (a *StanceArbiter) UseSkill(skill string) error {
	return errNotImplemented
}

// Die 标记角色死亡。
func (a *StanceArbiter) Die() error {
	return errNotImplemented
}

// Respawn 让角色复活。
func (a *StanceArbiter) Respawn() error {
	return errNotImplemented
}

// Dead 返回角色是否处于死亡状态。
func (a *StanceArbiter) Dead() bool {
	return false
}

// Snapshot 输出一份姿态与技能绑定快照。
func (a *StanceArbiter) Snapshot() StanceSnapshot {
	return StanceSnapshot{}
}

// Restore 用快照替换当前状态。
func (a *StanceArbiter) Restore(snap StanceSnapshot) error {
	return errNotImplemented
}
