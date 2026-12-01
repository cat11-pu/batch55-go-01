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
	return nil, errNotImplemented
}

// EnterStealth 在服务器时间 now 进入潜行。
func (g *StealthGuard) EnterStealth(now time.Time) error {
	return errNotImplemented
}

// ExitStealth 主动解除潜行。
func (g *StealthGuard) ExitStealth(reason string) error {
	return errNotImplemented
}

// Stealthed 报告当前是否处于潜行。
func (g *StealthGuard) Stealthed() bool {
	return false
}

// DetectionRadius 按观察者与目标的等级差返回探测半径。
func (g *StealthGuard) DetectionRadius(observerLevel, targetLevel int) float64 {
	return 0
}

// CanDetect 判断观察者能否在给定距离上发现目标。
func (g *StealthGuard) CanDetect(observerLevel, targetLevel int, distance float64) bool {
	return false
}

// ApplyDamage 处理一次伤害事件。
func (g *StealthGuard) ApplyDamage(damage int, now time.Time) error {
	return errNotImplemented
}

// EnterCombat 让目标进入战斗。
func (g *StealthGuard) EnterCombat(now time.Time) error {
	return errNotImplemented
}

// ExitCombat 结束战斗并按服务器时间起算重新潜行冷却。
func (g *StealthGuard) ExitCombat(now time.Time) error {
	return errNotImplemented
}

// InCombat 报告当前是否在战斗中。
func (g *StealthGuard) InCombat() bool {
	return false
}

// CooldownRemaining 返回在 now 时刻剩余的重新潜行冷却。
func (g *StealthGuard) CooldownRemaining(now time.Time) time.Duration {
	return 0
}

// SpeedMultiplier 返回当前移动速度倍率。
func (g *StealthGuard) SpeedMultiplier() float64 {
	return 0
}

// Snapshot 导出一份潜行状态快照。
func (g *StealthGuard) Snapshot() StealthSnapshot {
	return StealthSnapshot{}
}

// Restore 用快照替换当前潜行状态。
func (g *StealthGuard) Restore(snap StealthSnapshot) error {
	return errNotImplemented
}
