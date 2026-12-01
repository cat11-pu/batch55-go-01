package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidBox 表示包围盒的区间不合法。
	ErrInvalidBox = errors.New("invalid box")
	// ErrNotBuilt 表示还没有构建树就发起查询。
	ErrNotBuilt = errors.New("tree not built")
	// ErrInvalidSnapshot 表示快照版本或字段不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// Aabb 是一个三轴包围盒。
type Aabb struct {
	MinX, MinY, MinZ float64
	MaxX, MaxY, MaxZ float64
}

// BvhConfig 是构建配置。
type BvhConfig struct {
	LeafCapacity int
	MaxDepth     int
}

// BvhNode 是树节点，叶节点用 First/Count 指向图元顺序数组。
type BvhNode struct {
	Min, Max     [3]float64
	Left, Right  int
	First, Count int
	Axis         int
	Leaf         bool
}

// BvhStats 是累计统计。
type BvhStats struct {
	Builds  int
	Queries int
	Nodes   int
}

// TraverseStats 是一次查询的遍历计数。
type TraverseStats struct {
	VisitedNodes     int
	TestedPrimitives int
	Hits             int
}

// BvhState 是树快照。
type BvhState struct {
	Version int
	Config  BvhConfig
	Nodes   []BvhNode
	Order   []int
	Boxes   []Aabb
}

// BvhTree 用表面积启发式构建二叉树。
type BvhTree struct {
	mu    sync.Mutex
	cfg   BvhConfig
	boxes []Aabb
	order []int
	nodes []BvhNode
	depth int
	built bool
	stats BvhStats
}

// NewBvhTree 用给定配置构造构建器。
func NewBvhTree(cfg BvhConfig) *BvhTree { return &BvhTree{cfg: cfg} }

// Build 用一批包围盒重建树。
func (b *BvhTree) Build(boxes []Aabb) error { return errNotImplemented }

// Query 返回与查询盒相交的图元下标，按升序排列。
func (b *BvhTree) Query(box Aabb) ([]int, error) { return nil, errNotImplemented }

// Traverse 返回一次查询的遍历计数。
func (b *BvhTree) Traverse(box Aabb) (TraverseStats, error) {
	return TraverseStats{}, errNotImplemented
}

// NodeCount 返回节点数。
func (b *BvhTree) NodeCount() int { return 0 }

// Depth 返回树高，空树为 0。
func (b *BvhTree) Depth() int { return 0 }

// RootBox 返回根节点包围盒。
func (b *BvhTree) RootBox() (Aabb, bool) { return Aabb{}, false }

// SplitAxis 返回内部节点使用的分裂轴，叶节点返回 -1。
func (b *BvhTree) SplitAxis(node int) int { return -1 }

// LeafCapacity 返回生效的叶容量。
func (b *BvhTree) LeafCapacity() int { return 0 }

// MaxDepth 返回生效的最大深度。
func (b *BvhTree) MaxDepth() int { return 0 }

// Stats 返回累计统计。
func (b *BvhTree) Stats() BvhStats { return BvhStats{} }

// Snapshot 导出树快照。
func (b *BvhTree) Snapshot() (BvhState, error) { return BvhState{}, errNotImplemented }

// Restore 从快照恢复树。
func (b *BvhTree) Restore(st BvhState) error { return errNotImplemented }
