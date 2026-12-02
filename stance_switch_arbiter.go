package task

import (
	"errors"
	"sort"
	"sync"
)

var (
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

// stanceSnapshotVersion 是当前快照格式版本，恢复时只接受该版本。
const stanceSnapshotVersion = 1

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
	if cfg.GCDSeconds <= 0 || cfg.DefaultStance == "" {
		return nil, ErrInvalidInput
	}
	return &StanceArbiter{
		cfg:     cfg,
		current: cfg.DefaultStance,
		stances: map[string]struct{}{cfg.DefaultStance: {}},
		skills:  make(map[string]string),
	}, nil
}

// RegisterStance 登记一个可用姿态。
func (a *StanceArbiter) RegisterStance(name string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if name == "" {
		return ErrInvalidInput
	}
	if _, exists := a.stances[name]; exists {
		return ErrDuplicateStance
	}
	a.stances[name] = struct{}{}
	return nil
}

// RegisterSkill 把一个技能绑定到指定姿态。
func (a *StanceArbiter) RegisterSkill(skill, stance string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if skill == "" || stance == "" {
		return ErrInvalidInput
	}
	if _, exists := a.stances[stance]; !exists {
		return ErrUnknownStance
	}
	if _, exists := a.skills[skill]; exists {
		return ErrDuplicateSkill
	}
	a.skills[skill] = stance
	return nil
}

// Switch 切换当前姿态。
func (a *StanceArbiter) Switch(stance string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	// 姿态不存在是第一种结论：先于冷却判定，且不产生任何状态改动。
	if _, exists := a.stances[stance]; !exists {
		return ErrUnknownStance
	}
	// 目标即当前姿态：幂等成功，不启动也不重置公共冷却。
	if stance == a.current {
		return nil
	}
	// 冷却中是第二种结论：零副作用，剩余冷却原样保留。
	if a.cooldown > 0 {
		return ErrStanceCooldown
	}
	// 姿态与冷却在同一次加锁内一起提交，不存在中间态。
	a.current = stance
	a.cooldown = a.cfg.GCDSeconds
	return nil
}

// Current 返回当前姿态。
func (a *StanceArbiter) Current() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.current
}

// Cooldown 返回公共冷却剩余秒数。
func (a *StanceArbiter) Cooldown() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cooldown
}

// Advance 推进公共冷却。
func (a *StanceArbiter) Advance(seconds int) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if seconds < 0 {
		return ErrInvalidInput
	}
	if seconds >= a.cooldown {
		a.cooldown = 0
	} else {
		a.cooldown -= seconds
	}
	return nil
}

// SkillStance 返回技能要求的姿态。
func (a *StanceArbiter) SkillStance(skill string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	stance, exists := a.skills[skill]
	if !exists {
		return "", ErrUnknownSkill
	}
	return stance, nil
}

// UseSkill 在姿态门禁下使用技能。
func (a *StanceArbiter) UseSkill(skill string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	stance, exists := a.skills[skill]
	if !exists {
		return ErrUnknownSkill
	}
	// 只做门禁：归属姿态不一致时拒绝，绝不暗中切换姿态，也不触碰冷却。
	if stance != a.current {
		return ErrWrongStance
	}
	return nil
}

// Die 标记角色死亡。
func (a *StanceArbiter) Die() error {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.dead = true
	return nil
}

// Respawn 让角色复活。
func (a *StanceArbiter) Respawn() error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !a.dead {
		return ErrNotDead
	}
	// 复活落脚默认姿态并清零公共冷却；姿态集合与技能绑定保持不变。
	a.dead = false
	a.current = a.cfg.DefaultStance
	a.cooldown = 0
	return nil
}

// Dead 返回角色是否处于死亡状态。
func (a *StanceArbiter) Dead() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.dead
}

// Snapshot 输出一份姿态与技能绑定快照。
func (a *StanceArbiter) Snapshot() StanceSnapshot {
	a.mu.Lock()
	defer a.mu.Unlock()

	stances := make([]string, 0, len(a.stances))
	for stance := range a.stances {
		stances = append(stances, stance)
	}
	sort.Strings(stances)

	skills := make([]SkillBinding, 0, len(a.skills))
	for skill, stance := range a.skills {
		skills = append(skills, SkillBinding{Skill: skill, Stance: stance})
	}
	sort.Slice(skills, func(i, j int) bool {
		return skills[i].Skill < skills[j].Skill
	})

	return StanceSnapshot{
		Version:  stanceSnapshotVersion,
		Current:  a.current,
		Cooldown: a.cooldown,
		Dead:     a.dead,
		Stances:  stances,
		Skills:   skills,
	}
}

// Restore 用快照替换当前状态。
func (a *StanceArbiter) Restore(snap StanceSnapshot) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	// 先全量校验并构造新表，任何一项不合法都在提交前返回，旧状态保持不变。
	if snap.Version != stanceSnapshotVersion || snap.Cooldown < 0 || snap.Current == "" {
		return ErrInvalidSnapshot
	}

	stances := make(map[string]struct{}, len(snap.Stances))
	for _, stance := range snap.Stances {
		if stance == "" {
			return ErrInvalidSnapshot
		}
		if _, duplicated := stances[stance]; duplicated {
			return ErrInvalidSnapshot
		}
		stances[stance] = struct{}{}
	}
	if _, ok := stances[snap.Current]; !ok {
		return ErrInvalidSnapshot
	}
	// 配置的默认姿态必须仍在集合内，否则复活复位将无处落脚。
	if _, ok := stances[a.cfg.DefaultStance]; !ok {
		return ErrInvalidSnapshot
	}

	skills := make(map[string]string, len(snap.Skills))
	for _, binding := range snap.Skills {
		if binding.Skill == "" || binding.Stance == "" {
			return ErrInvalidSnapshot
		}
		if _, ok := stances[binding.Stance]; !ok {
			return ErrInvalidSnapshot
		}
		if _, duplicated := skills[binding.Skill]; duplicated {
			return ErrInvalidSnapshot
		}
		skills[binding.Skill] = binding.Stance
	}

	// 校验全部通过后，在同一次加锁内原子替换全部状态。
	a.current = snap.Current
	a.cooldown = snap.Cooldown
	a.dead = snap.Dead
	a.stances = stances
	a.skills = skills
	return nil
}
