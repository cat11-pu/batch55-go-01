package task

import (
	"errors"
	"sync"
)

var (
	// ErrInvalidSpec 表示滤镜描述不完整或宽高不合法。
	ErrInvalidSpec = errors.New("invalid filter spec")
	// ErrDuplicateFilter 表示同名滤镜已经登记。
	ErrDuplicateFilter = errors.New("duplicate filter")
	// ErrFilterLimit 表示登记数量超过上限。
	ErrFilterLimit = errors.New("filter limit reached")
	// ErrEmptyChain 表示链描述为空。
	ErrEmptyChain = errors.New("empty chain")
	// ErrUnknownFilter 表示链描述引用了未登记的滤镜。
	ErrUnknownFilter = errors.New("unknown filter")
	// ErrChainTooLong 表示插入转换节点后的总节点数超过上限。
	ErrChainTooLong = errors.New("chain too long")
	// ErrNoPlan 表示当前没有已编译的链。
	ErrNoPlan = errors.New("no compiled chain")
	// ErrNotInChain 表示目标滤镜不在当前链内。
	ErrNotInChain = errors.New("filter not in chain")
	// ErrInvalidSize 表示宽高不是正数。
	ErrInvalidSize = errors.New("invalid size")
	// ErrSnapshotMismatch 表示快照版本或配置与当前实例不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

// PixelFormat 是滤镜节点之间传递的像素格式标识。
type PixelFormat string

const (
	// PixelRGB24 是打包的 8 位三通道格式。
	PixelRGB24 PixelFormat = "rgb24"
	// PixelYUV420P 是平面 8 位 YUV 格式。
	PixelYUV420P PixelFormat = "yuv420p"
	// PixelYUV444P 是平面 8 位 YUV 全采样格式。
	PixelYUV444P PixelFormat = "yuv444p"
)

// NodeKind 区分滤镜节点与自动补入的转换节点。
type NodeKind string

const (
	// NodeFilter 是用户登记的滤镜节点。
	NodeFilter NodeKind = "filter"
	// NodeConverter 是格式断点处补入的转换节点。
	NodeConverter NodeKind = "converter"
)

// FilterSpec 描述一个滤镜的输入输出格式与初始尺寸。
type FilterSpec struct {
	ID            string
	In            PixelFormat
	Out           PixelFormat
	Width, Height int
}

// ChainNode 是执行序列中的一个节点。
type ChainNode struct {
	Position   int
	Kind       NodeKind
	FilterID   string
	InstanceID int
	In, Out    PixelFormat
	Width      int
	Height     int
}

// ChainPlan 是一次编译产出的执行序列。
type ChainPlan struct {
	Revision int
	Nodes    []ChainNode
}

// RebuildResult 是一次局部重建的结果。
type RebuildResult struct {
	Revision     int
	RebuiltID    string
	Nodes        []ChainNode
	KeptInstance int
}

// PlannerConfig 是编译器的静态配置。
type PlannerConfig struct {
	MaxFilters    int
	MaxChainNodes int
	Width, Height int
}

// PlannerStats 汇总编译与重建计数。
type PlannerStats struct {
	Compiles           int
	Rebuilds           int
	Rejected           int
	ConvertersInserted int
}

// PlannerSnapshot 是登记表与当前链的可持久化快照。
type PlannerSnapshot struct {
	Version      int
	Config       PlannerConfig
	Filters      []FilterSpec
	Plan         ChainPlan
	HasPlan      bool
	NextInstance int
	Stats        PlannerStats
}

// FilterChainPlanner 负责登记滤镜、编译执行序列并做局部重建。
type FilterChainPlanner struct {
	mu sync.Mutex

	cfg     PlannerConfig
	filters []FilterSpec

	plan     ChainPlan
	hasPlan  bool
	nextID   int
	revision int
	stats    PlannerStats
}

// NewFilterChainPlanner 按配置创建编译器。
func NewFilterChainPlanner(cfg PlannerConfig) *FilterChainPlanner {
	return &FilterChainPlanner{cfg: cfg, nextID: 1}
}

// Config 返回实际生效的配置。
func (p *FilterChainPlanner) Config() PlannerConfig {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cfg
}

// validateSpec 校验滤镜描述的标识、格式与尺寸是否合法。
func validateSpec(spec FilterSpec) bool {
	return spec.ID != "" && spec.In != "" && spec.Out != "" && spec.Width >= 0 && spec.Height >= 0
}

// withDefaults 把零值宽高替换为配置默认尺寸。
func withDefaults(spec FilterSpec, cfg PlannerConfig) FilterSpec {
	if spec.Width == 0 {
		spec.Width = cfg.Width
	}
	if spec.Height == 0 {
		spec.Height = cfg.Height
	}
	return spec
}

// RegisterFilter 登记一个滤镜。
func (p *FilterChainPlanner) RegisterFilter(spec FilterSpec) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !validateSpec(spec) {
		p.stats.Rejected++
		return ErrInvalidSpec
	}
	for _, registered := range p.filters {
		if registered.ID == spec.ID {
			p.stats.Rejected++
			return ErrDuplicateFilter
		}
	}
	if len(p.filters) >= p.cfg.MaxFilters {
		p.stats.Rejected++
		return ErrFilterLimit
	}
	p.filters = append(p.filters, withDefaults(spec, p.cfg))
	return nil
}

// UpdateFilter 修改已登记滤镜的描述。
func (p *FilterChainPlanner) UpdateFilter(spec FilterSpec) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !validateSpec(spec) {
		p.stats.Rejected++
		return ErrInvalidSpec
	}
	for i, registered := range p.filters {
		if registered.ID == spec.ID {
			p.filters[i] = withDefaults(spec, p.cfg)
			return nil
		}
	}
	return ErrUnknownFilter
}

// UnregisterFilter 删除一个已登记滤镜。
func (p *FilterChainPlanner) UnregisterFilter(id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, registered := range p.filters {
		if registered.ID == id {
			p.filters = append(p.filters[:i], p.filters[i+1:]...)
			return nil
		}
	}
	return ErrUnknownFilter
}

// Filters 返回登记表副本。
func (p *FilterChainPlanner) Filters() []FilterSpec {
	p.mu.Lock()
	defer p.mu.Unlock()
	return cloneFilters(p.filters)
}

func cloneFilters(src []FilterSpec) []FilterSpec {
	if len(src) == 0 {
		return []FilterSpec{}
	}
	dst := make([]FilterSpec, len(src))
	copy(dst, src)
	return dst
}

func cloneNodes(src []ChainNode) []ChainNode {
	if len(src) == 0 {
		return []ChainNode{}
	}
	dst := make([]ChainNode, len(src))
	copy(dst, src)
	return dst
}

func clonePlan(plan ChainPlan) ChainPlan {
	return ChainPlan{Revision: plan.Revision, Nodes: cloneNodes(plan.Nodes)}
}

// lookupSpec 在登记表中按标识查找滤镜。
func (p *FilterChainPlanner) lookupSpec(id string) (FilterSpec, bool) {
	for _, registered := range p.filters {
		if registered.ID == id {
			return registered, true
		}
	}
	return FilterSpec{}, false
}

// buildNodes 按链描述展开滤镜节点与格式断点转换节点，不落地也不分配实例标识。
func (p *FilterChainPlanner) buildNodes(ids []string) ([]ChainNode, error) {
	nodes := make([]ChainNode, 0, len(ids)*2)
	var previous *ChainNode
	for _, id := range ids {
		spec, ok := p.lookupSpec(id)
		if !ok {
			return nil, ErrUnknownFilter
		}
		if previous != nil && previous.Out != spec.In {
			nodes = append(nodes, ChainNode{
				Position: len(nodes),
				Kind:     NodeConverter,
				In:       previous.Out,
				Out:      spec.In,
				Width:    previous.Width,
				Height:   previous.Height,
			})
		}
		nodes = append(nodes, ChainNode{
			Position: len(nodes),
			Kind:     NodeFilter,
			FilterID: spec.ID,
			In:       spec.In,
			Out:      spec.Out,
			Width:    spec.Width,
			Height:   spec.Height,
		})
		previous = &nodes[len(nodes)-1]
	}
	if len(nodes) > p.cfg.MaxChainNodes {
		return nil, ErrChainTooLong
	}
	return nodes, nil
}

// Compile 把链描述编译成执行序列。
func (p *FilterChainPlanner) Compile(ids []string) (ChainPlan, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(ids) == 0 {
		return ChainPlan{}, ErrEmptyChain
	}
	nodes, err := p.buildNodes(ids)
	if err != nil {
		return ChainPlan{}, err
	}
	converters := 0
	for i := range nodes {
		nodes[i].InstanceID = p.nextID
		p.nextID++
		if nodes[i].Kind == NodeConverter {
			converters++
		}
	}
	p.revision++
	revision := p.revision
	plan := ChainPlan{Revision: revision, Nodes: nodes}
	p.plan = clonePlan(plan)
	p.hasPlan = true
	p.stats.Compiles++
	p.stats.ConvertersInserted += converters
	return plan, nil
}

// ChainLength 计算链描述对应的节点总数，不落地。
func (p *FilterChainPlanner) ChainLength(ids []string) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(ids) == 0 {
		return 0, ErrEmptyChain
	}
	nodes, err := p.buildNodes(ids)
	if err != nil {
		return 0, err
	}
	return len(nodes), nil
}

// CurrentPlan 返回最近一次成功编译的链。
func (p *FilterChainPlanner) CurrentPlan() (ChainPlan, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.hasPlan {
		return ChainPlan{}, false
	}
	return clonePlan(p.plan), true
}

// Resize 变更一个滤镜的尺寸并局部重建。
func (p *FilterChainPlanner) Resize(filterID string, width, height int) (RebuildResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.hasPlan {
		return RebuildResult{}, ErrNoPlan
	}
	if width <= 0 || height <= 0 {
		return RebuildResult{}, ErrInvalidSize
	}
	target := -1
	for i, node := range p.plan.Nodes {
		if node.Kind == NodeFilter && node.FilterID == filterID {
			target = i
			break
		}
	}
	if target < 0 {
		return RebuildResult{}, ErrNotInChain
	}

	keptInstance := 0
	if target > 0 {
		keptInstance = p.plan.Nodes[target-1].InstanceID
	}

	for i, registered := range p.filters {
		if registered.ID == filterID {
			p.filters[i].Width = width
			p.filters[i].Height = height
			break
		}
	}

	nodes := cloneNodes(p.plan.Nodes)
	nodes[target].Width = width
	nodes[target].Height = height
	nodes[target].InstanceID = p.nextID
	p.nextID++

	next := target + 1
	if next < len(nodes) && nodes[next].Kind == NodeConverter {
		nodes[next].Width = width
		nodes[next].Height = height
		nodes[next].InstanceID = p.nextID
		p.nextID++
	}

	p.revision++
	revision := p.revision
	p.plan = ChainPlan{Revision: revision, Nodes: nodes}
	p.stats.Rebuilds++
	return RebuildResult{
		Revision:     revision,
		RebuiltID:    filterID,
		Nodes:        cloneNodes(nodes),
		KeptInstance: keptInstance,
	}, nil
}

// Dimensions 返回滤镜当前生效的宽高。
func (p *FilterChainPlanner) Dimensions(filterID string) (width, height int, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if spec, ok := p.lookupSpec(filterID); ok {
		return spec.Width, spec.Height, nil
	}
	return 0, 0, ErrUnknownFilter
}

// Reset 清空当前链，保留登记表。
func (p *FilterChainPlanner) Reset() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.plan = ChainPlan{}
	p.hasPlan = false
	return nil
}

// Snapshot 导出配置、登记表、当前链与标识分配状态。
func (p *FilterChainPlanner) Snapshot() PlannerSnapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	snap := PlannerSnapshot{
		Version:      1,
		Config:       p.cfg,
		Filters:      cloneFilters(p.filters),
		HasPlan:      p.hasPlan,
		NextInstance: p.nextID,
		Stats:        p.stats,
	}
	if p.hasPlan {
		snap.Plan = clonePlan(p.plan)
	}
	return snap
}

// Restore 从快照恢复登记表与当前链。
func (p *FilterChainPlanner) Restore(snap PlannerSnapshot) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if snap.Version != 1 ||
		snap.Config.MaxFilters != p.cfg.MaxFilters ||
		snap.Config.MaxChainNodes != p.cfg.MaxChainNodes ||
		snap.Config.Width != p.cfg.Width ||
		snap.Config.Height != p.cfg.Height {
		return ErrSnapshotMismatch
	}
	p.cfg = snap.Config
	p.filters = cloneFilters(snap.Filters)
	p.hasPlan = snap.HasPlan
	if snap.HasPlan {
		p.plan = clonePlan(snap.Plan)
		p.revision = snap.Plan.Revision
	} else {
		p.plan = ChainPlan{}
		p.revision = 0
	}
	p.nextID = snap.NextInstance
	p.stats = snap.Stats
	return nil
}

// Stats 返回编译与重建计数。
func (p *FilterChainPlanner) Stats() PlannerStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stats
}
