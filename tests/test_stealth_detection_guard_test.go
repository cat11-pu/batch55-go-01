package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-game-08"
)

var stealthBase = time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)

func newGuard(t *testing.T) *impl.StealthGuard {
	t.Helper()
	g, err := impl.NewStealthGuard(impl.StealthConfig{
		BaseRadius:        10,
		LevelGap:          3,
		RadiusMultiplier:  2,
		ReStealthCooldown: 6 * time.Second,
		MoveMultiplier:    0.7,
	})
	if err != nil {
		t.Fatalf("new guard: %v", err)
	}
	return g
}

func TestNewValidatesConfig(t *testing.T) {
	bad := []impl.StealthConfig{
		{BaseRadius: 0, LevelGap: 3, RadiusMultiplier: 2, ReStealthCooldown: time.Second, MoveMultiplier: 0.7},
		{BaseRadius: 10, LevelGap: 0, RadiusMultiplier: 2, ReStealthCooldown: time.Second, MoveMultiplier: 0.7},
		{BaseRadius: 10, LevelGap: 3, RadiusMultiplier: 1, ReStealthCooldown: time.Second, MoveMultiplier: 0.7},
		{BaseRadius: 10, LevelGap: 3, RadiusMultiplier: 2, ReStealthCooldown: 0, MoveMultiplier: 0.7},
		{BaseRadius: 10, LevelGap: 3, RadiusMultiplier: 2, ReStealthCooldown: time.Second, MoveMultiplier: 0},
		{BaseRadius: 10, LevelGap: 3, RadiusMultiplier: 2, ReStealthCooldown: time.Second, MoveMultiplier: 1.5},
	}
	for _, cfg := range bad {
		if _, err := impl.NewStealthGuard(cfg); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("cfg %+v: want ErrInvalidInput, got %v", cfg, err)
		}
	}
	if _, err := impl.NewStealthGuard(impl.StealthConfig{BaseRadius: 10, LevelGap: 3, RadiusMultiplier: 2, ReStealthCooldown: time.Second, MoveMultiplier: 1}); err != nil {
		t.Fatalf("valid config: %v", err)
	}
}

func TestEnterStealth(t *testing.T) {
	g := newGuard(t)
	if err := g.EnterStealth(stealthBase); err != nil {
		t.Fatalf("enter: %v", err)
	}
	if !g.Stealthed() {
		t.Fatal("want stealthed")
	}
}

func TestSpeedMultiplierTracksStealth(t *testing.T) {
	g := newGuard(t)
	if got := g.SpeedMultiplier(); got != 1 {
		t.Fatalf("base speed: want 1, got %v", got)
	}
	if err := g.EnterStealth(stealthBase); err != nil {
		t.Fatalf("enter: %v", err)
	}
	if got := g.SpeedMultiplier(); got != 0.7 {
		t.Fatalf("stealth speed: want 0.7, got %v", got)
	}
	if err := g.ExitStealth("manual"); err != nil {
		t.Fatalf("exit: %v", err)
	}
	if got := g.SpeedMultiplier(); got != 1 {
		t.Fatalf("speed after exit: want 1, got %v", got)
	}
}

func TestEnterStealthIdempotent(t *testing.T) {
	g := newGuard(t)
	if err := g.EnterStealth(stealthBase); err != nil {
		t.Fatalf("first enter: %v", err)
	}
	if err := g.EnterStealth(stealthBase.Add(time.Second)); err != nil {
		t.Fatalf("second enter must be idempotent: %v", err)
	}
	if !g.Stealthed() {
		t.Fatal("want stealthed")
	}
}

func TestExitStealth(t *testing.T) {
	g := newGuard(t)
	if err := g.EnterStealth(stealthBase); err != nil {
		t.Fatalf("enter: %v", err)
	}
	if err := g.ExitStealth("manual"); err != nil {
		t.Fatalf("exit: %v", err)
	}
	if g.Stealthed() {
		t.Fatal("want not stealthed")
	}
	if err := g.ExitStealth("manual"); !errors.Is(err, impl.ErrNotStealthed) {
		t.Fatalf("second exit: want ErrNotStealthed, got %v", err)
	}
}

func TestDetectionRadiusBase(t *testing.T) {
	g := newGuard(t)
	if got := g.DetectionRadius(10, 10); got != 10 {
		t.Fatalf("same level: want 10, got %v", got)
	}
	if got := g.DetectionRadius(8, 10); got != 10 {
		t.Fatalf("lower observer: want 10, got %v", got)
	}
}

func TestCanDetectWithinRadius(t *testing.T) {
	g := newGuard(t)
	if err := g.EnterStealth(stealthBase); err != nil {
		t.Fatalf("enter: %v", err)
	}
	if !g.CanDetect(10, 10, 9.9) {
		t.Fatal("target inside radius must be detected")
	}
	if !g.CanDetect(10, 10, 10) {
		t.Fatal("target on the radius edge must be detected")
	}
}

func TestCanDetectOutsideRadius(t *testing.T) {
	g := newGuard(t)
	if err := g.EnterStealth(stealthBase); err != nil {
		t.Fatalf("enter: %v", err)
	}
	if g.CanDetect(10, 10, 10.1) {
		t.Fatal("target outside radius must stay hidden")
	}
}

func TestCanDetectVisibleWhenNotStealthed(t *testing.T) {
	g := newGuard(t)
	if !g.CanDetect(10, 10, 100) {
		t.Fatal("non-stealthed unit must be visible at any distance")
	}
}

func TestDamageBreaksStealth(t *testing.T) {
	g := newGuard(t)
	if err := g.EnterStealth(stealthBase); err != nil {
		t.Fatalf("enter: %v", err)
	}
	if err := g.ApplyDamage(1, stealthBase.Add(time.Second)); err != nil {
		t.Fatalf("damage: %v", err)
	}
	if g.Stealthed() {
		t.Fatal("real damage must break stealth")
	}
}

func TestDamageWhenNotStealthed(t *testing.T) {
	g := newGuard(t)
	if err := g.ApplyDamage(5, stealthBase); err != nil {
		t.Fatalf("damage: %v", err)
	}
	if g.Stealthed() {
		t.Fatal("damage outside stealth must not set the flag")
	}
	if err := g.EnterStealth(stealthBase.Add(time.Second)); err != nil {
		t.Fatalf("enter after damage: %v", err)
	}
}

func TestEnterCombatBreaksStealth(t *testing.T) {
	g := newGuard(t)
	if err := g.EnterStealth(stealthBase); err != nil {
		t.Fatalf("enter: %v", err)
	}
	if err := g.EnterCombat(stealthBase.Add(time.Second)); err != nil {
		t.Fatalf("combat: %v", err)
	}
	if !g.InCombat() {
		t.Fatal("want in combat")
	}
	if g.Stealthed() {
		t.Fatal("entering combat must break stealth")
	}
}

func TestEnterStealthBlockedInCombat(t *testing.T) {
	g := newGuard(t)
	if err := g.EnterCombat(stealthBase); err != nil {
		t.Fatalf("combat: %v", err)
	}
	if err := g.EnterStealth(stealthBase.Add(time.Second)); !errors.Is(err, impl.ErrInCombat) {
		t.Fatalf("want ErrInCombat, got %v", err)
	}
	if g.Stealthed() {
		t.Fatal("rejected enter must not set stealth")
	}
}

func TestSnapshotRestore(t *testing.T) {
	g := newGuard(t)
	if err := g.EnterStealth(stealthBase); err != nil {
		t.Fatalf("enter: %v", err)
	}
	snap := g.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("version: want 1, got %d", snap.Version)
	}
	if !snap.Stealthed || snap.InCombat {
		t.Fatalf("snapshot flags: %+v", snap)
	}
	m := newGuard(t)
	if err := m.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !m.Stealthed() {
		t.Fatal("restored guard must be stealthed")
	}
	if got := m.SpeedMultiplier(); got != 0.7 {
		t.Fatalf("restored speed: want 0.7, got %v", got)
	}
}

func TestRestoreRejectsInvalid(t *testing.T) {
	g := newGuard(t)
	if err := g.EnterStealth(stealthBase); err != nil {
		t.Fatalf("enter: %v", err)
	}
	if err := g.Restore(impl.StealthSnapshot{Version: 2}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("bad version: want ErrInvalidSnapshot, got %v", err)
	}
	contradiction := impl.StealthSnapshot{Version: 1, Stealthed: true, InCombat: true}
	if err := g.Restore(contradiction); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("stealth in combat: want ErrInvalidSnapshot, got %v", err)
	}
	if !g.Stealthed() {
		t.Fatal("failed restore must keep the old state")
	}
}
