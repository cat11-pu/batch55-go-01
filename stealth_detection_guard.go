package task

import (
	"errors"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示配置参数不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInCombat 表示战斗中不能进入潜行。
	ErrInCombat = errors.New("in combat")
	// ErrCooldown 表示重新潜行的冷却还没走完。
	ErrCooldown = errors.New("restealth cooldown")
	// ErrNotStealthed 表示当前并不在潜行状态。
	ErrNotStealthed = errors.New("not stealthed")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// StealthConfig 是潜行探测与冷却参数。
type StealthConfig struct {
	BaseRadius        float64
	LevelGap          int
	RadiusMultiplier  float64
	ReStealthCooldown time.Duration
	MoveMultiplier    float64
}

// StealthSnapshot 是一份潜行状态快照。
type StealthSnapshot struct {
	Version       int
	Stealthed     bool
	InCombat      bool
	CooldownUntil time.Time
}

// StealthGuard 维护潜行状态、探测半径与重新潜行冷却。
type StealthGuard struct {
	mu            sync.Mutex
	cfg           StealthConfig
	stealthed     bool
	inCombat      bool
	cooldownUntil time.Time
}

// NewStealthGuard 按配置建立一份初始不在潜行的守卫。
func NewStealthGuard(cfg StealthConfig) (*StealthGuard, error) {
	if !(cfg.BaseRadius > 0) ||
		!(cfg.LevelGap > 0) ||
		!(cfg.RadiusMultiplier > 1) ||
		!(cfg.ReStealthCooldown > 0) ||
		!(cfg.MoveMultiplier > 0 && cfg.MoveMultiplier <= 1) {
		return nil, ErrInvalidInput
	}
	return &StealthGuard{cfg: cfg}, nil
}

// EnterStealth 在服务器时间 now 进入潜行。
func (g *StealthGuard) EnterStealth(now time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.inCombat {
		return ErrInCombat
	}
	if g.stealthed {
		return nil
	}
	if !g.cooldownUntil.IsZero() && now.Before(g.cooldownUntil) {
		return ErrCooldown
	}
	g.stealthed = true
	return nil
}

// ExitStealth 主动解除潜行。
func (g *StealthGuard) ExitStealth(reason string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !g.stealthed {
		return ErrNotStealthed
	}
	g.stealthed = false
	return nil
}

// Stealthed 报告当前是否处于潜行。
func (g *StealthGuard) Stealthed() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stealthed
}

// detectionRadiusLocked 在持有 g.mu 时按等级差计算探测半径。
func (g *StealthGuard) detectionRadiusLocked(observerLevel, targetLevel int) float64 {
	radius := g.cfg.BaseRadius
	if observerLevel-targetLevel >= g.cfg.LevelGap {
		radius *= g.cfg.RadiusMultiplier
	}
	return radius
}

// DetectionRadius 按观察者与目标的等级差返回探测半径。
func (g *StealthGuard) DetectionRadius(observerLevel, targetLevel int) float64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.detectionRadiusLocked(observerLevel, targetLevel)
}

// CanDetect 判断观察者能否在给定距离上发现目标。
func (g *StealthGuard) CanDetect(observerLevel, targetLevel int, distance float64) bool {
	g.mu.Lock()
	defer g.mu.Unlock()

	// 潜行标记与探测半径在同一个临界区内成对读取，
	// 不会出现破隐之后半径仍按潜行计算的中间态。
	if !g.stealthed {
		return true
	}
	return distance <= g.detectionRadiusLocked(observerLevel, targetLevel)
}

// ApplyDamage 处理一次伤害事件。
func (g *StealthGuard) ApplyDamage(damage int, now time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	// 目标本来就不在潜行时，伤害事件不改变任何状态。
	if !g.stealthed {
		return nil
	}
	// 只有真正造成伤害（damage > 0）才破隐；
	// 未命中或被闪避的零伤害保持潜行。
	if damage > 0 {
		g.stealthed = false
	}
	return nil
}

// EnterCombat 让目标进入战斗。
func (g *StealthGuard) EnterCombat(now time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.inCombat = true
	g.stealthed = false
	return nil
}

// ExitCombat 结束战斗并按服务器时间起算重新潜行冷却。
func (g *StealthGuard) ExitCombat(now time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.inCombat = false
	g.cooldownUntil = now.Add(g.cfg.ReStealthCooldown)
	return nil
}

// InCombat 报告当前是否在战斗中。
func (g *StealthGuard) InCombat() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.inCombat
}

// CooldownRemaining 返回在 now 时刻剩余的重新潜行冷却。
func (g *StealthGuard) CooldownRemaining(now time.Time) time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.cooldownUntil.IsZero() {
		return 0
	}
	remaining := g.cooldownUntil.Sub(now)
	if remaining < 0 {
		return 0
	}
	return remaining
}

// SpeedMultiplier 返回当前移动速度倍率。
func (g *StealthGuard) SpeedMultiplier() float64 {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.stealthed {
		return g.cfg.MoveMultiplier
	}
	return 1
}

// Snapshot 导出一份潜行状态快照。
func (g *StealthGuard) Snapshot() StealthSnapshot {
	g.mu.Lock()
	defer g.mu.Unlock()

	return StealthSnapshot{
		Version:       1,
		Stealthed:     g.stealthed,
		InCombat:      g.inCombat,
		CooldownUntil: g.cooldownUntil,
	}
}

// Restore 用快照替换当前潜行状态。
func (g *StealthGuard) Restore(snap StealthSnapshot) error {
	if snap.Version != 1 || (snap.Stealthed && snap.InCombat) {
		return ErrInvalidSnapshot
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	// 三个状态字段在同一个临界区内整体替换，失败时不会触碰旧状态。
	g.stealthed = snap.Stealthed
	g.inCombat = snap.InCombat
	g.cooldownUntil = snap.CooldownUntil
	return nil
}
