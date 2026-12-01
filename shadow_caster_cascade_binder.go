package task

import (
	"errors"
	"math/bits"
	"sort"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidCascade 表示级联编号、顺序或区间不合法。
	ErrInvalidCascade = errors.New("invalid cascade")
	// ErrInvalidCaster 表示投影体键为空或包围盒区间不合法。
	ErrInvalidCaster = errors.New("invalid caster")
	// ErrNotCovered 表示投影体没有落在任何级联范围内。
	ErrNotCovered = errors.New("caster not covered")
	// ErrUnknownCaster 表示投影体键没有登记。
	ErrUnknownCaster = errors.New("unknown caster")
	// ErrInvalidBudget 表示每级预算为负。
	ErrInvalidBudget = errors.New("invalid budget")
	// ErrInvalidSnapshot 表示快照版本或字段不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// Span 是一个闭区间。
type Span struct {
	Min, Max float64
}

// Box3 是光源空间的三轴包围盒。
type Box3 struct {
	X, Y, Depth Span
}

// Cascade 是一级级联的正交范围。
type Cascade struct {
	Index int
	X     Span
	Y     Span
	Depth Span
}

// Caster 是一个投影体。
type Caster struct {
	Key string
	Box Box3
}

// CascadeBinding 是一级级联上的投影体键列表。
type CascadeBinding struct {
	Cascade int
	Keys    []string
}

// PlanEntry 是一条提交计划。
type PlanEntry struct {
	Cascade  int
	Key      string
	DepthMax float64
}

// CascadeStats 是当前登记统计。
type CascadeStats struct {
	Cascades int
	Casters  int
	Bound    int
}

// BinderState 是级联、投影体与预算的快照。
type BinderState struct {
	Version  int
	Cascades []Cascade
	Casters  []Caster
	Budget   int
}

// CasterCascadeMap 计算投影体到级联的归属并生成提交计划。
type CasterCascadeMap struct {
	mu       sync.Mutex
	cascades []Cascade
	casters  map[string]Box3
	order    []string
	budget   int
	plan     []PlanEntry
	dropped  []string
}

// NewCasterCascadeMap 构造一个空绑定表。
func NewCasterCascadeMap() *CasterCascadeMap {
	return &CasterCascadeMap{casters: make(map[string]Box3)}
}

const maxCascades = 64

// validSpan 判断三轴区间是否满足 Min <= Max。
func validSpan(s Span) bool { return s.Min <= s.Max }

// validBox 判断包围盒三轴区间是否都满足 Min <= Max。
func validBox(b Box3) bool {
	return validSpan(b.X) && validSpan(b.Y) && validSpan(b.Depth)
}

// overlaps 按闭区间判断两个区间是否相交，端点相贴也算相交。
func overlaps(a, b Span) bool { return a.Min <= b.Max && b.Min <= a.Max }

// boxInCascade 按三轴闭区间判断包围盒是否与级联相交。
func boxInCascade(b Box3, c Cascade) bool {
	return overlaps(b.X, c.X) && overlaps(b.Y, c.Y) && overlaps(b.Depth, c.Depth)
}

// coverageMask 计算投影体对各级联的覆盖位图，第 i 位对应第 i 级。
func coverageMask(b Box3, cascades []Cascade) uint64 {
	var mask uint64
	for i, c := range cascades {
		if boxInCascade(b, c) {
			mask |= 1 << uint(i)
		}
	}
	return mask
}

// validateCascades 校验级联顺序与区间，调用方不得持有锁或先于任何状态变更调用。
func validateCascades(cs []Cascade) bool {
	if len(cs) > maxCascades {
		return false
	}
	for i, c := range cs {
		if c.Index != i || !validSpan(c.X) || !validSpan(c.Y) || !validSpan(c.Depth) {
			return false
		}
	}
	return true
}

func cloneCascades(cs []Cascade) []Cascade {
	if len(cs) == 0 {
		return []Cascade{}
	}
	out := make([]Cascade, len(cs))
	copy(out, cs)
	return out
}

// SetCascades 替换级联范围。
func (m *CasterCascadeMap) SetCascades(cs []Cascade) error {
	if !validateCascades(cs) {
		return ErrInvalidCascade
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cascades = cloneCascades(cs)
	m.clearPlanLocked()
	return nil
}

// Cascades 返回当前级联范围。
func (m *CasterCascadeMap) Cascades() []Cascade {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cloneCascades(m.cascades)
}

// SubmitCaster 登记或更新一个投影体，返回覆盖位图。
func (m *CasterCascadeMap) SubmitCaster(c Caster) (uint64, error) {
	if c.Key == "" || !validBox(c.Box) {
		return 0, ErrInvalidCaster
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	mask := coverageMask(c.Box, m.cascades)
	if mask == 0 {
		return 0, ErrNotCovered
	}
	if _, exists := m.casters[c.Key]; !exists {
		m.order = append(m.order, c.Key)
	}
	m.casters[c.Key] = c.Box
	m.clearPlanLocked()
	return mask, nil
}

// Unregister 移除一个投影体。
func (m *CasterCascadeMap) Unregister(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.casters[key]; !exists {
		return ErrUnknownCaster
	}
	delete(m.casters, key)
	for i, k := range m.order {
		if k == key {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	m.clearPlanLocked()
	return nil
}

// Bindings 返回每级级联上的投影体键列表。
func (m *CasterCascadeMap) Bindings() []CascadeBinding {
	m.mu.Lock()
	defer m.mu.Unlock()
	bindings := make([]CascadeBinding, len(m.cascades))
	for i := range m.cascades {
		bindings[i] = CascadeBinding{Cascade: i, Keys: []string{}}
	}
	for _, key := range m.order {
		box := m.casters[key]
		mask := coverageMask(box, m.cascades)
		for i := range m.cascades {
			if mask&(1<<uint(i)) != 0 {
				bindings[i].Keys = append(bindings[i].Keys, key)
			}
		}
	}
	for i := range bindings {
		sort.Strings(bindings[i].Keys)
	}
	return bindings
}

// Plan 生成按级联号、深度上界与键排序的提交计划。
func (m *CasterCascadeMap) Plan() ([]PlanEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	plan, dropped := m.computePlanLocked()
	m.plan = plan
	m.dropped = dropped
	if len(plan) == 0 {
		return []PlanEntry{}, nil
	}
	out := make([]PlanEntry, len(plan))
	copy(out, plan)
	return out, nil
}

type planCandidate struct {
	key      string
	depthMax float64
}

// computePlanLocked 在锁内一次性算出计划与丢弃列表，保证读取到的是一致状态。
func (m *CasterCascadeMap) computePlanLocked() ([]PlanEntry, []string) {
	perCascade := make([][]planCandidate, len(m.cascades))
	droppedSet := make(map[string]struct{})
	for _, key := range m.order {
		box := m.casters[key]
		mask := coverageMask(box, m.cascades)
		for i := range m.cascades {
			if mask&(1<<uint(i)) == 0 {
				continue
			}
			perCascade[i] = append(perCascade[i], planCandidate{key: key, depthMax: box.Depth.Max})
		}
	}

	var plan []PlanEntry
	for i := range m.cascades {
		candidates := perCascade[i]
		if m.budget > 0 && len(candidates) > m.budget {
			evict := append([]planCandidate(nil), candidates...)
			sort.SliceStable(evict, func(a, b int) bool {
				if evict[a].depthMax != evict[b].depthMax {
					return evict[a].depthMax > evict[b].depthMax
				}
				return evict[a].key < evict[b].key
			})
			for _, c := range evict[:len(candidates)-m.budget] {
				droppedSet[c.key] = struct{}{}
			}
			evictKeys := make(map[string]struct{}, len(candidates)-m.budget)
			for _, c := range evict[:len(candidates)-m.budget] {
				evictKeys[c.key] = struct{}{}
			}
			kept := candidates[:0]
			for _, c := range candidates {
				if _, gone := evictKeys[c.key]; !gone {
					kept = append(kept, c)
				}
			}
			candidates = kept
		}
		sort.SliceStable(candidates, func(a, b int) bool {
			if candidates[a].depthMax != candidates[b].depthMax {
				return candidates[a].depthMax < candidates[b].depthMax
			}
			return candidates[a].key < candidates[b].key
		})
		for _, c := range candidates {
			plan = append(plan, PlanEntry{Cascade: i, Key: c.key, DepthMax: c.depthMax})
		}
	}

	dropped := make([]string, 0, len(droppedSet))
	for key := range droppedSet {
		dropped = append(dropped, key)
	}
	sort.Strings(dropped)
	return plan, dropped
}

// SetBudget 设置每级预算，0 表示不设上限。
func (m *CasterCascadeMap) SetBudget(n int) error {
	if n < 0 {
		return ErrInvalidBudget
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.budget = n
	m.clearPlanLocked()
	return nil
}

// Dropped 返回最近一次计划里被丢弃的键。
func (m *CasterCascadeMap) Dropped() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.dropped) == 0 {
		return []string{}
	}
	out := make([]string, len(m.dropped))
	copy(out, m.dropped)
	return out
}

// Invalidate 清空最近一次计划结果。
func (m *CasterCascadeMap) Invalidate() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.clearPlanLocked()
}

// clearPlanLocked 丢弃缓存的计划与丢弃列表，调用方需持有锁。
func (m *CasterCascadeMap) clearPlanLocked() {
	m.plan = nil
	m.dropped = nil
}

// Snapshot 导出绑定表快照。
func (m *CasterCascadeMap) Snapshot() (BinderState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	casters := make([]Caster, 0, len(m.order))
	for _, key := range m.order {
		casters = append(casters, Caster{Key: key, Box: m.casters[key]})
	}
	return BinderState{
		Version:  1,
		Cascades: cloneCascades(m.cascades),
		Casters:  casters,
		Budget:   m.budget,
	}, nil
}

// Restore 从快照恢复绑定表。
func (m *CasterCascadeMap) Restore(st BinderState) error {
	if st.Version != 1 || !validateCascades(st.Cascades) || st.Budget < 0 {
		return ErrInvalidSnapshot
	}
	casters := make(map[string]Box3, len(st.Casters))
	order := make([]string, 0, len(st.Casters))
	for _, c := range st.Casters {
		if c.Key == "" || !validBox(c.Box) {
			return ErrInvalidSnapshot
		}
		if _, dup := casters[c.Key]; dup {
			return ErrInvalidSnapshot
		}
		casters[c.Key] = c.Box
		order = append(order, c.Key)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.cascades = cloneCascades(st.Cascades)
	m.casters = casters
	m.order = order
	m.budget = st.Budget
	m.clearPlanLocked()
	return nil
}

// Stats 返回当前登记统计。
func (m *CasterCascadeMap) Stats() CascadeStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	bound := 0
	for _, key := range m.order {
		bound += bits.OnesCount64(coverageMask(m.casters[key], m.cascades))
	}
	return CascadeStats{
		Cascades: len(m.cascades),
		Casters:  len(m.casters),
		Bound:    bound,
	}
}
