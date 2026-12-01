package task

import (
	"errors"
	"math"
	"sort"
	"sync"
)

var (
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
func NewBvhTree(cfg BvhConfig) *BvhTree {
	if cfg.LeafCapacity <= 0 {
		cfg.LeafCapacity = 4
	}
	if cfg.MaxDepth <= 0 {
		cfg.MaxDepth = 16
	}
	return &BvhTree{cfg: cfg}
}

// Build 用一批包围盒重建树。
func (b *BvhTree) Build(boxes []Aabb) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	for _, box := range boxes {
		if !validBox(box) {
			return ErrInvalidBox
		}
	}

	boxCopy := make([]Aabb, len(boxes))
	copy(boxCopy, boxes)

	b.boxes = boxCopy
	b.nodes = nil
	b.order = nil
	b.depth = 0
	b.built = true
	if len(boxes) == 0 {
		b.stats.Builds++
		b.stats.Nodes = 0
		return nil
	}

	order := make([]int, len(boxes))
	for i := range order {
		order[i] = i
	}
	builder := bvhBuilder{
		cfg:   b.cfg,
		boxes: boxCopy,
		order: order,
	}
	builder.build(0, len(boxes), 1, unionAll(boxCopy))

	b.nodes = builder.nodes
	b.order = builder.order
	b.depth = builder.depth
	b.stats.Builds++
	b.stats.Nodes = len(b.nodes)
	return nil
}

// Query 返回与查询盒相交的图元下标，按升序排列。
func (b *BvhTree) Query(box Aabb) ([]int, error) {
	if !validBox(box) {
		return nil, ErrInvalidBox
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if !b.built {
		return nil, ErrNotBuilt
	}
	b.stats.Queries++

	hits := make([]int, 0)
	if len(b.nodes) == 0 {
		return hits, nil
	}
	b.collectHits(0, box, &hits)
	sort.Ints(hits)
	if len(hits) > 1 {
		out := hits[:1]
		for _, idx := range hits[1:] {
			if idx != out[len(out)-1] {
				out = append(out, idx)
			}
		}
		hits = out
	}
	return hits, nil
}

// Traverse 返回一次查询的遍历计数。
func (b *BvhTree) Traverse(box Aabb) (TraverseStats, error) {
	if !validBox(box) {
		return TraverseStats{}, ErrInvalidBox
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if !b.built {
		return TraverseStats{}, ErrNotBuilt
	}
	b.stats.Queries++

	var stats TraverseStats
	if len(b.nodes) == 0 {
		return stats, nil
	}
	b.traverseNode(0, box, &stats)
	return stats, nil
}

// NodeCount 返回节点数。
func (b *BvhTree) NodeCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.nodes)
}

// Depth 返回树高，空树为 0。
func (b *BvhTree) Depth() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.depth
}

// RootBox 返回根节点包围盒。
func (b *BvhTree) RootBox() (Aabb, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.nodes) == 0 {
		return Aabb{}, false
	}
	node := b.nodes[0]
	return aabbFromNode(node), true
}

// SplitAxis 返回内部节点使用的分裂轴，叶节点返回 -1。
func (b *BvhTree) SplitAxis(node int) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	if node < 0 || node >= len(b.nodes) || b.nodes[node].Leaf {
		return -1
	}
	return b.nodes[node].Axis
}

// LeafCapacity 返回生效的叶容量。
func (b *BvhTree) LeafCapacity() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg.LeafCapacity
}

// MaxDepth 返回生效的最大深度。
func (b *BvhTree) MaxDepth() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg.MaxDepth
}

// Stats 返回累计统计。
func (b *BvhTree) Stats() BvhStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.stats
}

// Snapshot 导出树快照。
func (b *BvhTree) Snapshot() (BvhState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	state := BvhState{
		Version: 1,
		Config:  b.cfg,
		Nodes:   append([]BvhNode(nil), b.nodes...),
		Order:   append([]int(nil), b.order...),
		Boxes:   append([]Aabb(nil), b.boxes...),
	}
	return state, nil
}

// Restore 从快照恢复树。
func (b *BvhTree) Restore(st BvhState) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	depth, err := validateState(st)
	if err != nil {
		return ErrInvalidSnapshot
	}

	b.cfg = st.Config
	b.nodes = append([]BvhNode(nil), st.Nodes...)
	b.order = append([]int(nil), st.Order...)
	b.boxes = append([]Aabb(nil), st.Boxes...)
	b.depth = depth
	b.built = true
	b.stats.Nodes = len(b.nodes)
	return nil
}

func (b *BvhTree) collectHits(nodeIdx int, box Aabb, hits *[]int) {
	nd := b.nodes[nodeIdx]
	if !intersects(aabbFromNode(nd), box) {
		return
	}
	if nd.Leaf {
		last := nd.First + nd.Count
		for i := nd.First; i < last; i++ {
			if intersects(b.boxes[b.order[i]], box) {
				*hits = append(*hits, b.order[i])
			}
		}
		return
	}
	if nd.Left >= 0 && nd.Left < len(b.nodes) {
		b.collectHits(nd.Left, box, hits)
	}
	if nd.Right >= 0 && nd.Right < len(b.nodes) {
		b.collectHits(nd.Right, box, hits)
	}
}

func (b *BvhTree) traverseNode(nodeIdx int, box Aabb, stats *TraverseStats) {
	nd := b.nodes[nodeIdx]
	if !intersects(aabbFromNode(nd), box) {
		return
	}
	stats.VisitedNodes++
	if nd.Leaf {
		last := nd.First + nd.Count
		for i := nd.First; i < last; i++ {
			stats.TestedPrimitives++
			if intersects(b.boxes[b.order[i]], box) {
				stats.Hits++
			}
		}
		return
	}
	if nd.Left >= 0 && nd.Left < len(b.nodes) {
		b.traverseNode(nd.Left, box, stats)
	}
	if nd.Right >= 0 && nd.Right < len(b.nodes) {
		b.traverseNode(nd.Right, box, stats)
	}
}

type bvhBuilder struct {
	cfg   BvhConfig
	boxes []Aabb
	order []int
	nodes []BvhNode
	depth int
}

func (p *bvhBuilder) build(first, count, depth int, bounds Aabb) int {
	nodeIdx := len(p.nodes)
	p.nodes = append(p.nodes, BvhNode{
		Min:  [3]float64{bounds.MinX, bounds.MinY, bounds.MinZ},
		Max:  [3]float64{bounds.MaxX, bounds.MaxY, bounds.MaxZ},
		Axis: -1,
	})
	if depth > p.depth {
		p.depth = depth
	}

	if count <= p.cfg.LeafCapacity || count <= 1 || depth >= p.cfg.MaxDepth {
		node := &p.nodes[nodeIdx]
		node.Leaf = true
		node.First = first
		node.Count = count
		return nodeIdx
	}

	axis, split, leftBounds, rightBounds := p.bestSplit(first, count)
	if split <= 0 || split >= count {
		node := &p.nodes[nodeIdx]
		node.Leaf = true
		node.First = first
		node.Count = count
		return nodeIdx
	}

	p.nodes[nodeIdx].Axis = axis
	left := p.build(first, split, depth+1, leftBounds)
	right := p.build(first+split, count-split, depth+1, rightBounds)
	p.nodes[nodeIdx].Left = left
	p.nodes[nodeIdx].Right = right
	p.nodes[nodeIdx].First = 0
	p.nodes[nodeIdx].Count = 0
	return nodeIdx
}

func (p *bvhBuilder) bestSplit(first, count int) (int, int, Aabb, Aabb) {
	bestAxis := -1
	bestSplit := 0
	bestCost := math.Inf(1)
	var bestLeft, bestRight Aabb
	var bestOrder []int

	for axis := 0; axis < 3; axis++ {
		ordered := append([]int(nil), p.order[first:first+count]...)
		sort.Slice(ordered, func(i, j int) bool {
			return p.less(ordered[i], ordered[j], axis)
		})

		prefix := make([]Aabb, count)
		suffix := make([]Aabb, count)
		prefix[0] = p.boxes[ordered[0]]
		for i := 1; i < count; i++ {
			prefix[i] = union(prefix[i-1], p.boxes[ordered[i]])
		}
		suffix[count-1] = p.boxes[ordered[count-1]]
		for i := count - 2; i >= 0; i-- {
			suffix[i] = union(suffix[i+1], p.boxes[ordered[i]])
		}

		for split := 1; split < count; split++ {
			leftBounds := prefix[split-1]
			rightBounds := suffix[split]
			cost := surfaceArea(leftBounds)*float64(split) +
				surfaceArea(rightBounds)*float64(count-split)
			if bestAxis == -1 || cost < bestCost {
				bestAxis = axis
				bestSplit = split
				bestCost = cost
				bestLeft = leftBounds
				bestRight = rightBounds
				bestOrder = ordered
			}
		}
	}

	if bestOrder != nil {
		copy(p.order[first:first+count], bestOrder)
	}
	return bestAxis, bestSplit, bestLeft, bestRight
}

func (p *bvhBuilder) less(a, b, axis int) bool {
	ba := p.boxes[a]
	bb := p.boxes[b]
	ca := centroidAxis(ba, axis)
	cb := centroidAxis(bb, axis)
	if ca < cb {
		return true
	}
	if ca > cb {
		return false
	}
	for _, pair := range [][2]float64{
		{ba.MinX, bb.MinX},
		{ba.MinY, bb.MinY},
		{ba.MinZ, bb.MinZ},
		{ba.MaxX, bb.MaxX},
		{ba.MaxY, bb.MaxY},
		{ba.MaxZ, bb.MaxZ},
	} {
		if pair[0] < pair[1] {
			return true
		}
		if pair[0] > pair[1] {
			return false
		}
	}
	return a < b
}

func validateState(st BvhState) (int, error) {
	if st.Version != 1 || st.Config.LeafCapacity <= 0 || st.Config.MaxDepth <= 0 {
		return 0, ErrInvalidSnapshot
	}
	if len(st.Order) != len(st.Boxes) {
		return 0, ErrInvalidSnapshot
	}
	for _, box := range st.Boxes {
		if !validBox(box) {
			return 0, ErrInvalidSnapshot
		}
	}

	seenOrder := make([]bool, len(st.Order))
	for _, idx := range st.Order {
		if idx < 0 || idx >= len(st.Boxes) || seenOrder[idx] {
			return 0, ErrInvalidSnapshot
		}
		seenOrder[idx] = true
	}

	if len(st.Boxes) == 0 {
		if len(st.Nodes) != 0 {
			return 0, ErrInvalidSnapshot
		}
		return 0, nil
	}
	if len(st.Nodes) == 0 {
		return 0, ErrInvalidSnapshot
	}

	for i := range st.Nodes {
		nd := st.Nodes[i]
		if !validNodeBounds(nd) {
			return 0, ErrInvalidSnapshot
		}
		if nd.Leaf {
			if nd.Count <= 0 || nd.First < 0 || nd.First > len(st.Order) ||
				nd.Count > len(st.Order)-nd.First {
				return 0, ErrInvalidSnapshot
			}
		} else {
			if nd.Axis < 0 || nd.Axis > 2 ||
				nd.Left < 0 || nd.Left >= len(st.Nodes) ||
				nd.Right < 0 || nd.Right >= len(st.Nodes) ||
				nd.Left == nd.Right || nd.First != 0 || nd.Count != 0 {
				return 0, ErrInvalidSnapshot
			}
		}
	}

	visited := make([]bool, len(st.Nodes))
	type visit struct {
		node  int
		depth int
	}
	stack := []visit{{node: 0, depth: 1}}
	maxDepth := 0
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if cur.node < 0 || cur.node >= len(st.Nodes) || visited[cur.node] {
			return 0, ErrInvalidSnapshot
		}
		visited[cur.node] = true
		if cur.depth > maxDepth {
			maxDepth = cur.depth
		}
		nd := st.Nodes[cur.node]
		if nd.Leaf {
			if cur.depth > st.Config.MaxDepth {
				return 0, ErrInvalidSnapshot
			}
			continue
		}
		if cur.depth >= st.Config.MaxDepth {
			return 0, ErrInvalidSnapshot
		}
		stack = append(stack,
			visit{node: nd.Left, depth: cur.depth + 1},
			visit{node: nd.Right, depth: cur.depth + 1},
		)
	}
	for _, ok := range visited {
		if !ok {
			return 0, ErrInvalidSnapshot
		}
	}

	covered := make([]bool, len(st.Order))
	for _, nd := range st.Nodes {
		if !nd.Leaf {
			continue
		}
		for i := nd.First; i < nd.First+nd.Count; i++ {
			if covered[i] {
				return 0, ErrInvalidSnapshot
			}
			covered[i] = true
		}
	}
	for _, ok := range covered {
		if !ok {
			return 0, ErrInvalidSnapshot
		}
	}
	return maxDepth, nil
}

func validBox(box Aabb) bool {
	for _, v := range [...]float64{
		box.MinX, box.MinY, box.MinZ,
		box.MaxX, box.MaxY, box.MaxZ,
	} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return box.MinX <= box.MaxX && box.MinY <= box.MaxY && box.MinZ <= box.MaxZ
}

func validNodeBounds(nd BvhNode) bool {
	for i := 0; i < 3; i++ {
		if math.IsNaN(nd.Min[i]) || math.IsInf(nd.Min[i], 0) ||
			math.IsNaN(nd.Max[i]) || math.IsInf(nd.Max[i], 0) {
			return false
		}
		if nd.Min[i] > nd.Max[i] {
			return false
		}
	}
	return true
}

func aabbFromNode(nd BvhNode) Aabb {
	return Aabb{
		MinX: nd.Min[0], MinY: nd.Min[1], MinZ: nd.Min[2],
		MaxX: nd.Max[0], MaxY: nd.Max[1], MaxZ: nd.Max[2],
	}
}

func centroidAxis(box Aabb, axis int) float64 {
	switch axis {
	case 0:
		return (box.MinX + box.MaxX) / 2
	case 1:
		return (box.MinY + box.MaxY) / 2
	default:
		return (box.MinZ + box.MaxZ) / 2
	}
}

func union(a, b Aabb) Aabb {
	return Aabb{
		MinX: math.Min(a.MinX, b.MinX),
		MinY: math.Min(a.MinY, b.MinY),
		MinZ: math.Min(a.MinZ, b.MinZ),
		MaxX: math.Max(a.MaxX, b.MaxX),
		MaxY: math.Max(a.MaxY, b.MaxY),
		MaxZ: math.Max(a.MaxZ, b.MaxZ),
	}
}

func unionAll(boxes []Aabb) Aabb {
	box := boxes[0]
	for _, other := range boxes[1:] {
		box = union(box, other)
	}
	return box
}

func surfaceArea(box Aabb) float64 {
	dx := box.MaxX - box.MinX
	dy := box.MaxY - box.MinY
	dz := box.MaxZ - box.MinZ
	return 2 * (dx*dy + dy*dz + dz*dx)
}

func intersects(a, b Aabb) bool {
	return a.MinX <= b.MaxX && a.MaxX >= b.MinX &&
		a.MinY <= b.MaxY && a.MaxY >= b.MinY &&
		a.MinZ <= b.MaxZ && a.MaxZ >= b.MinZ
}
