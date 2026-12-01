package task

import (
	"errors"
	"math"
	"sort"
	"sync"
)

var (
	// ErrInvalidInput 表示入参为空或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDuplicateUnit 表示单位已经登记过。
	ErrDuplicateUnit = errors.New("duplicate unit")
	// ErrUnknownUnit 表示单位没有登记。
	ErrUnknownUnit = errors.New("unknown unit")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// DefaultWindowMS 是反伤额度窗口的固定长度。
const DefaultWindowMS int64 = 1000

// ThornConfig 保存反伤结算的静态配置。
type ThornConfig struct {
	WindowMS int64
}

// ThornUnit 描述一个单位的反伤比例与每秒额度。
type ThornUnit struct {
	ID        string
	Ratio     float64
	CapPerSec int64
}

// ThornWindow 是一个受击目标与伤害来源二元组的窗口状态。
type ThornWindow struct {
	Target     string
	Source     string
	Start      int64
	Used       int64
	Suppressed int64
}

// ThornState 是可持久化的反伤状态。
type ThornState struct {
	Version int
	Units   map[string]ThornUnit
	Windows []ThornWindow
	Stats   ThornStats
}

// ThornStats 是累计统计。
type ThornStats struct {
	Hits       int64
	Reflected  int64
	Suppressed int64
	Windows    int
}

// ReflectResult 是一次受击的反伤结果。
type ReflectResult struct {
	Target         string
	Source         string
	Damage         int64
	Reflect        int64
	Suppressed     int64
	Depth          int
	WindowStart    int64
	WindowUsed     int64
	WindowSuppress int64
}

// ThornBudget 维护反伤额度并按受击目标与来源二元组记账。
type ThornBudget struct {
	mu       sync.Mutex
	windowMS int64
	units    map[string]ThornUnit
	windows  map[pairKey]*windowState
	stats    ThornStats
}

type pairKey struct {
	target string
	source string
}

type windowState struct {
	start      int64
	used       int64
	suppressed int64
}

// NewThornBudget 创建一张空的反伤额度表。
func NewThornBudget(cfg ThornConfig) *ThornBudget {
	windowMS := cfg.WindowMS
	if windowMS <= 0 {
		windowMS = DefaultWindowMS
	}
	return &ThornBudget{
		windowMS: windowMS,
		units:    make(map[string]ThornUnit),
		windows:  make(map[pairKey]*windowState),
	}
}

// RegisterUnit 登记单位的反伤比例与每秒额度。
func (b *ThornBudget) RegisterUnit(id string, ratio float64, capPerSec int64) error {
	if id == "" || ratio < 0 || ratio > 100 || capPerSec < 0 || math.IsNaN(ratio) {
		return ErrInvalidInput
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.units[id]; ok {
		return ErrDuplicateUnit
	}
	b.units[id] = ThornUnit{ID: id, Ratio: ratio, CapPerSec: capPerSec}
	return nil
}

// SetCap 修改单位每秒额度，窗口内已用额度保持不变。
func (b *ThornBudget) SetCap(unitID string, capPerSec int64) error {
	if capPerSec < 0 {
		return ErrInvalidInput
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	unit, ok := b.units[unitID]
	if !ok {
		return ErrUnknownUnit
	}
	unit.CapPerSec = capPerSec
	b.units[unitID] = unit
	return nil
}

// RemoveUnit 移除单位及其作为受击目标的窗口。
func (b *ThornBudget) RemoveUnit(unitID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.units[unitID]; !ok {
		return ErrUnknownUnit
	}
	delete(b.units, unitID)
	for key := range b.windows {
		if key.target == unitID {
			delete(b.windows, key)
		}
	}
	return nil
}

// Hit 结算一次受击产生的反伤。
func (b *ThornBudget) Hit(target, source string, damage, now int64) (ReflectResult, error) {
	if damage <= 0 || source == "" || now < 0 {
		return ReflectResult{}, ErrInvalidInput
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	unit, ok := b.units[target]
	if !ok {
		return ReflectResult{}, ErrUnknownUnit
	}

	key := pairKey{target: target, source: source}
	window, exists := b.windows[key]
	if !exists {
		window = &windowState{start: now}
		b.windows[key] = window
		b.stats.Windows++
	} else if now-window.start >= b.windowMS {
		window.start = now
		window.used = 0
		window.suppressed = 0
		b.stats.Windows++
	}

	raw := int64(math.Floor(float64(damage) * unit.Ratio))
	available := unit.CapPerSec - window.used
	if available < 0 {
		available = 0
	}
	reflected := raw
	if reflected > available {
		reflected = available
	}
	suppressed := raw - reflected

	window.used += reflected
	window.suppressed += suppressed
	b.stats.Hits++
	b.stats.Reflected += reflected
	b.stats.Suppressed += suppressed

	return ReflectResult{
		Target:         target,
		Source:         source,
		Damage:         damage,
		Reflect:        reflected,
		Suppressed:     suppressed,
		Depth:          1,
		WindowStart:    window.start,
		WindowUsed:     window.used,
		WindowSuppress: window.suppressed,
	}, nil
}

// WindowUsed 返回二元组在窗口内已用的反伤额度。
func (b *ThornBudget) WindowUsed(target, source string) int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	if window, ok := b.windows[pairKey{target: target, source: source}]; ok {
		return window.used
	}
	return 0
}

// Suppressed 返回二元组累计被削掉的反伤量。
func (b *ThornBudget) Suppressed(target, source string) int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	if window, ok := b.windows[pairKey{target: target, source: source}]; ok {
		return window.suppressed
	}
	return 0
}

// ResetWindow 清空一个二元组的窗口。
func (b *ThornBudget) ResetWindow(target, source string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.units[target]; !ok {
		return ErrUnknownUnit
	}
	delete(b.windows, pairKey{target: target, source: source})
	return nil
}

// Snapshot 导出单位、窗口与统计。
func (b *ThornBudget) Snapshot() (ThornState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	units := make(map[string]ThornUnit, len(b.units))
	for id, unit := range b.units {
		units[id] = unit
	}

	windows := make([]ThornWindow, 0, len(b.windows))
	for key, window := range b.windows {
		windows = append(windows, ThornWindow{
			Target:     key.target,
			Source:     key.source,
			Start:      window.start,
			Used:       window.used,
			Suppressed: window.suppressed,
		})
	}
	sort.Slice(windows, func(i, j int) bool {
		if windows[i].Target != windows[j].Target {
			return windows[i].Target < windows[j].Target
		}
		return windows[i].Source < windows[j].Source
	})

	return ThornState{
		Version: 1,
		Units:   units,
		Windows: windows,
		Stats:   b.stats,
	}, nil
}

// Restore 从快照恢复单位、窗口与统计。
func (b *ThornBudget) Restore(st ThornState) error {
	if st.Version != 1 {
		return ErrInvalidSnapshot
	}
	for _, window := range st.Windows {
		if window.Start < 0 || window.Used < 0 || window.Suppressed < 0 {
			return ErrInvalidSnapshot
		}
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	units := make(map[string]ThornUnit, len(st.Units))
	for id, unit := range st.Units {
		units[id] = unit
	}
	windows := make(map[pairKey]*windowState, len(st.Windows))
	for _, window := range st.Windows {
		windows[pairKey{target: window.Target, source: window.Source}] = &windowState{
			start:      window.Start,
			used:       window.Used,
			suppressed: window.Suppressed,
		}
	}

	b.units = units
	b.windows = windows
	b.stats = st.Stats
	return nil
}

// Stats 返回累计统计。
func (b *ThornBudget) Stats() ThornStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.stats
}
