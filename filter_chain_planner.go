package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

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

	plan    ChainPlan
	hasPlan bool
	nextID  int
	stats   PlannerStats
}

// NewFilterChainPlanner 按配置创建编译器。
func NewFilterChainPlanner(cfg PlannerConfig) *FilterChainPlanner {
	return &FilterChainPlanner{cfg: cfg}
}

// Config 返回实际生效的配置。
func (p *FilterChainPlanner) Config() PlannerConfig {
	return p.cfg
}

// RegisterFilter 登记一个滤镜。
func (p *FilterChainPlanner) RegisterFilter(spec FilterSpec) error {
	return errNotImplemented
}

// UpdateFilter 修改已登记滤镜的描述。
func (p *FilterChainPlanner) UpdateFilter(spec FilterSpec) error {
	return errNotImplemented
}

// UnregisterFilter 删除一个已登记滤镜。
func (p *FilterChainPlanner) UnregisterFilter(id string) error {
	return errNotImplemented
}

// Filters 返回登记表副本。
func (p *FilterChainPlanner) Filters() []FilterSpec {
	return nil
}

// Compile 把链描述编译成执行序列。
func (p *FilterChainPlanner) Compile(ids []string) (ChainPlan, error) {
	return ChainPlan{}, errNotImplemented
}

// ChainLength 计算链描述对应的节点总数，不落地。
func (p *FilterChainPlanner) ChainLength(ids []string) (int, error) {
	return 0, errNotImplemented
}

// CurrentPlan 返回最近一次成功编译的链。
func (p *FilterChainPlanner) CurrentPlan() (ChainPlan, bool) {
	return ChainPlan{}, false
}

// Resize 变更一个滤镜的尺寸并局部重建。
func (p *FilterChainPlanner) Resize(filterID string, width, height int) (RebuildResult, error) {
	return RebuildResult{}, errNotImplemented
}

// Dimensions 返回滤镜当前生效的宽高。
func (p *FilterChainPlanner) Dimensions(filterID string) (width, height int, err error) {
	return 0, 0, errNotImplemented
}

// Reset 清空当前链，保留登记表。
func (p *FilterChainPlanner) Reset() error {
	return errNotImplemented
}

// Snapshot 导出配置、登记表、当前链与标识分配状态。
func (p *FilterChainPlanner) Snapshot() PlannerSnapshot {
	return PlannerSnapshot{}
}

// Restore 从快照恢复登记表与当前链。
func (p *FilterChainPlanner) Restore(snap PlannerSnapshot) error {
	return errNotImplemented
}

// Stats 返回编译与重建计数。
func (p *FilterChainPlanner) Stats() PlannerStats {
	return PlannerStats{}
}
