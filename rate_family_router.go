package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	// ErrInvalidRate 表示采样率不是正整数。
	ErrInvalidRate = errors.New("invalid rate")
	// ErrInvalidConfig 表示跳数上限或分母上限不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrRateFamilyUnsupported 表示两端之间不存在满足限制的转换路径。
	ErrRateFamilyUnsupported = errors.New("rate family unsupported")
	// ErrNoActivePath 表示还没有选中任何转换路径。
	ErrNoActivePath = errors.New("no active path")
	// ErrInvalidBlock 表示本块输入样本数不合法。
	ErrInvalidBlock = errors.New("invalid block")
	// ErrSnapshotMismatch 表示快照版本或配置与当前实例不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

// RouterConfig 是换轨器的静态配置。
type RouterConfig struct {
	// Bases 是允许作为中间落点的基率表。
	Bases []int
	// MaxHops 是路径允许的最大跳数。
	MaxHops int
	// MaxDenominator 是单跳有理数比值的分母上限。
	MaxDenominator int
}

// RateHop 是一跳有理数换算，比值等于 Num/Den。
type RateHop struct {
	From int
	To   int
	Num  int
	Den  int
}

// RoutePlan 是一条从源率到目标率的完整路径。
type RoutePlan struct {
	From     int
	To       int
	Hops     []RateHop
	TotalNum int
	TotalDen int
}

// BlockAdvance 是一次按块推进的结果。
type BlockAdvance struct {
	InputSamples  int
	OutputSamples int
	PhaseResidue  int
	TotalIn       int
	TotalOut      int
}

// RouterStats 汇总选路与推进计数。
type RouterStats struct {
	Plans         int
	Rejected      int
	Blocks        int
	InputSamples  int
	OutputSamples int
}

// RouterSnapshot 是路径与推进状态的可持久化快照。
type RouterSnapshot struct {
	Version      int
	Config       RouterConfig
	Active       RoutePlan
	HasActive    bool
	PhaseResidue int
	TotalIn      int
	TotalOut     int
}

// RateFamilyRouter 负责选路并按块推进采样率换算。
type RateFamilyRouter struct {
	mu sync.Mutex

	cfg RouterConfig

	active    RoutePlan
	hasActive bool

	residue int
	totalIn int

	totalOut int

	stats RouterStats
}

// NewRateFamilyRouter 按配置创建换轨器。
func NewRateFamilyRouter(cfg RouterConfig) *RateFamilyRouter {
	cfg.Bases = normalizeBases(cfg.Bases)
	return &RateFamilyRouter{cfg: cfg}
}

// Bases 返回规范化后的中间基率表。
func (r *RateFamilyRouter) Bases() []int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return cloneInts(r.cfg.Bases)
}

// Limits 返回跳数上限与分母上限。
func (r *RateFamilyRouter) Limits() (maxHops, maxDen int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg.MaxHops, r.cfg.MaxDenominator
}

// Plan 计算一条源率到目标率的路径，不改动实例状态。
func (r *RateFamilyRouter) Plan(fromRate, toRate int) (RoutePlan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.planLocked(fromRate, toRate, true)
}

// FamilySupported 判断两端之间是否存在可行路径。
func (r *RateFamilyRouter) FamilySupported(fromRate, toRate int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err := r.planLocked(fromRate, toRate, false)
	return err == nil
}

// Select 计算并选中一条路径，同时复位累计量。
func (r *RateFamilyRouter) Select(fromRate, toRate int) (RoutePlan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	plan, err := r.planLocked(fromRate, toRate, true)
	if err != nil {
		return RoutePlan{}, err
	}

	r.active = clonePlan(plan)
	r.hasActive = true
	r.residue = 0
	r.totalIn = 0
	r.totalOut = 0
	return plan, nil
}

// Advance 按输入样本数推进一块。
func (r *RateFamilyRouter) Advance(inSamples int) (BlockAdvance, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !r.hasActive {
		return BlockAdvance{}, ErrNoActivePath
	}
	if inSamples <= 0 {
		return BlockAdvance{}, ErrInvalidBlock
	}
	if r.active.TotalNum <= 0 || r.active.TotalDen <= 0 {
		return BlockAdvance{}, ErrNoActivePath
	}

	accumulated := r.residue + inSamples*r.active.TotalNum
	outputSamples := accumulated / r.active.TotalDen
	residue := accumulated % r.active.TotalDen

	r.residue = residue
	r.totalIn += inSamples
	r.totalOut += outputSamples
	r.stats.Blocks++
	r.stats.InputSamples += inSamples
	r.stats.OutputSamples += outputSamples

	return BlockAdvance{
		InputSamples:  inSamples,
		OutputSamples: outputSamples,
		PhaseResidue:  residue,
		TotalIn:       r.totalIn,
		TotalOut:      r.totalOut,
	}, nil
}

// PhaseResidue 返回当前相位余量。
func (r *RateFamilyRouter) PhaseResidue() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.residue
}

// Totals 返回累计输入与输出样本数。
func (r *RateFamilyRouter) Totals() (inSamples, outSamples int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.totalIn, r.totalOut
}

// CurrentPath 返回当前选中路径的跳列表。
func (r *RateFamilyRouter) CurrentPath() []RateHop {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.hasActive {
		return nil
	}
	return cloneHops(r.active.Hops)
}

// Reset 清空当前路径与累计量。
func (r *RateFamilyRouter) Reset() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.active = RoutePlan{}
	r.hasActive = false
	r.residue = 0
	r.totalIn = 0
	r.totalOut = 0
	return nil
}

// Snapshot 导出配置、路径与推进状态。
func (r *RateFamilyRouter) Snapshot() RouterSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()

	return RouterSnapshot{
		Version:      1,
		Config:       cloneConfig(r.cfg),
		Active:       clonePlan(r.active),
		HasActive:    r.hasActive,
		PhaseResidue: r.residue,
		TotalIn:      r.totalIn,
		TotalOut:     r.totalOut,
	}
}

// Restore 从快照恢复路径与推进状态。
func (r *RateFamilyRouter) Restore(snap RouterSnapshot) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if snap.Version != 1 || !sameConfig(r.cfg, snap.Config) {
		return ErrSnapshotMismatch
	}

	r.active = clonePlan(snap.Active)
	r.hasActive = snap.HasActive
	r.residue = snap.PhaseResidue
	r.totalIn = snap.TotalIn
	r.totalOut = snap.TotalOut
	return nil
}

// Stats 返回选路与推进计数。
func (r *RateFamilyRouter) Stats() RouterStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stats
}

type partialPath struct {
	nodes []int
	hops  []RateHop
	cost  int
}

func (r *RateFamilyRouter) planLocked(fromRate, toRate int, record bool) (RoutePlan, error) {
	if fromRate <= 0 || toRate <= 0 {
		if record {
			r.stats.Rejected++
		}
		return RoutePlan{}, ErrInvalidRate
	}
	if r.cfg.MaxHops < 1 || r.cfg.MaxDenominator < 1 {
		if record {
			r.stats.Rejected++
		}
		return RoutePlan{}, ErrInvalidConfig
	}

	g := gcd(fromRate, toRate)
	totalNum := toRate / g
	totalDen := fromRate / g

	if hop, ok := r.makeHop(fromRate, toRate); ok {
		plan := RoutePlan{
			From:     fromRate,
			To:       toRate,
			Hops:     []RateHop{hop},
			TotalNum: totalNum,
			TotalDen: totalDen,
		}
		if record {
			r.stats.Plans++
		}
		return plan, nil
	}

	if r.cfg.MaxHops > 1 {
		if path, ok := r.searchPath(fromRate, toRate); ok {
			plan := RoutePlan{
				From:     fromRate,
				To:       toRate,
				Hops:     cloneHops(path.hops),
				TotalNum: totalNum,
				TotalDen: totalDen,
			}
			if record {
				r.stats.Plans++
			}
			return plan, nil
		}
	}

	if record {
		r.stats.Rejected++
	}
	return RoutePlan{}, ErrRateFamilyUnsupported
}

func (r *RateFamilyRouter) makeHop(fromRate, toRate int) (RateHop, bool) {
	g := gcd(fromRate, toRate)
	hop := RateHop{
		From: fromRate,
		To:   toRate,
		Num:  toRate / g,
		Den:  fromRate / g,
	}
	if hop.Num == 1 || hop.Den == 1 || hop.Den <= r.cfg.MaxDenominator {
		return hop, true
	}
	return RateHop{}, false
}

func (r *RateFamilyRouter) searchPath(fromRate, toRate int) (partialPath, bool) {
	maxDepth := r.cfg.MaxHops
	if simpleLimit := len(r.cfg.Bases) + 1; maxDepth > simpleLimit {
		maxDepth = simpleLimit
	}

	current := map[int]partialPath{
		fromRate: {nodes: []int{fromRate}},
	}
	for depth := 1; depth <= maxDepth; depth++ {
		next := make(map[int]partialPath)
		var best *partialPath

		for _, basePath := range current {
			cur := basePath.nodes[len(basePath.nodes)-1]
			for _, candidate := range r.searchCandidates(toRate) {
				if candidate == cur || candidate == fromRate {
					continue
				}

				hop, ok := r.makeHop(cur, candidate)
				if !ok {
					continue
				}
				if candidate == toRate {
					candidatePath := extendPath(basePath, hop)
					if best == nil || comparePaths(candidatePath, *best) < 0 {
						best = &candidatePath
					}
					continue
				}

				candidatePath := extendPath(basePath, hop)
				if existing, exists := next[candidate]; !exists || comparePaths(candidatePath, existing) < 0 {
					next[candidate] = candidatePath
				}
			}
		}

		if best != nil {
			return *best, true
		}
		if len(next) == 0 {
			break
		}
		current = next
	}

	return partialPath{}, false
}

func (r *RateFamilyRouter) searchCandidates(toRate int) []int {
	candidates := make([]int, 0, len(r.cfg.Bases)+1)
	candidates = append(candidates, r.cfg.Bases...)
	if !containsInt(r.cfg.Bases, toRate) {
		candidates = append(candidates, toRate)
	}
	return candidates
}

func extendPath(path partialPath, hop RateHop) partialPath {
	nodes := make([]int, len(path.nodes), len(path.nodes)+1)
	copy(nodes, path.nodes)
	nodes = append(nodes, hop.To)

	hops := make([]RateHop, len(path.hops), len(path.hops)+1)
	copy(hops, path.hops)
	hops = append(hops, hop)

	return partialPath{
		nodes: nodes,
		hops:  hops,
		cost:  addCost(path.cost, hopCost(hop)),
	}
}

func comparePaths(a, b partialPath) int {
	if a.cost != b.cost {
		if a.cost < b.cost {
			return -1
		}
		return 1
	}

	for i := 1; i < len(a.nodes)-1 && i < len(b.nodes)-1; i++ {
		if a.nodes[i] != b.nodes[i] {
			if a.nodes[i] < b.nodes[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func hopCost(hop RateHop) int {
	if hop.Num > maxInt-hop.Den {
		return maxInt
	}
	return hop.Num + hop.Den
}

func addCost(a, b int) int {
	if a > maxInt-b {
		return maxInt
	}
	return a + b
}

func normalizeBases(bases []int) []int {
	positive := make([]int, 0, len(bases))
	for _, base := range bases {
		if base > 0 {
			positive = append(positive, base)
		}
	}
	if len(positive) == 0 {
		return nil
	}

	sort.Ints(positive)
	out := positive[:1]
	for _, base := range positive[1:] {
		if base != out[len(out)-1] {
			out = append(out, base)
		}
	}
	return out
}

func cloneConfig(cfg RouterConfig) RouterConfig {
	cfg.Bases = cloneInts(cfg.Bases)
	return cfg
}

func clonePlan(plan RoutePlan) RoutePlan {
	plan.Hops = cloneHops(plan.Hops)
	return plan
}

func cloneHops(hops []RateHop) []RateHop {
	if hops == nil {
		return nil
	}
	out := make([]RateHop, len(hops))
	copy(out, hops)
	return out
}

func cloneInts(values []int) []int {
	if values == nil {
		return nil
	}
	out := make([]int, len(values))
	copy(out, values)
	return out
}

func sameConfig(a, b RouterConfig) bool {
	if a.MaxHops != b.MaxHops || a.MaxDenominator != b.MaxDenominator {
		return false
	}
	if (a.Bases == nil) != (b.Bases == nil) || len(a.Bases) != len(b.Bases) {
		return false
	}
	for i := range a.Bases {
		if a.Bases[i] != b.Bases[i] {
			return false
		}
	}
	return true
}

func containsInt(values []int, target int) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	if a < 0 {
		return -a
	}
	return a
}

const maxInt = int(^uint(0) >> 1)
