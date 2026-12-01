package task

import (
	"errors"
	"sync"
)

var (
	// ErrInvalidConfig 表示网格尺寸上限不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidGrid 表示查找表的网格尺寸、节点坐标或节点数量不合法。
	ErrInvalidGrid = errors.New("invalid grid")
	// ErrInvalidIndex 表示节点下标越界。
	ErrInvalidIndex = errors.New("invalid index")
	// ErrNoTable 表示还没有装载任何查找表。
	ErrNoTable = errors.New("no table")
	// ErrNoPendingSwap 表示没有待生效的替换表。
	ErrNoPendingSwap = errors.New("no pending swap")
	// ErrSnapshotMismatch 表示快照版本或配置与当前实例不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

// LutConfig 是查找表映射器的静态配置。
type LutConfig struct {
	// MaxSize 是单轴允许的最大节点数。
	MaxSize int
}

// RGB 是一个三通道颜色值，三通道都落在 [0,1]。
type RGB struct {
	R float64
	G float64
	B float64
}

// LutTable 是一张三维查找表。
type LutTable struct {
	// Size 是单轴节点数，三个轴相同。
	Size int
	// AxisR/AxisG/AxisB 是各轴的节点坐标，从 0 到 1 严格递增。
	AxisR []float64
	AxisG []float64
	AxisB []float64
	// Nodes 按下标 r*Size*Size + g*Size + b 排列。
	Nodes []RGB
}

// LutInfo 描述当前生效的查找表。
type LutInfo struct {
	Size       int
	Version    int
	Loaded     bool
	HasPending bool
}

// LutStats 汇总装载、替换与求值计数。
type LutStats struct {
	Loads       int
	Swaps       int
	Commits     int
	Evaluations int
	Samples     int
	Clamped     int
	Rejected    int
}

// LutSnapshot 是查找表与替换状态的可持久化快照。
type LutSnapshot struct {
	Version      int
	Config       LutConfig
	Table        LutTable
	HasTable     bool
	Pending      LutTable
	HasPending   bool
	TableVersion int
}

// CubeLutMapper 装载三维查找表并逐帧求值。
type CubeLutMapper struct {
	mu sync.Mutex

	cfg     LutConfig
	active  *LutTable
	pending *LutTable
	version int
	stats   LutStats
}

// NewCubeLutMapper 按配置创建映射器。
func NewCubeLutMapper(cfg LutConfig) *CubeLutMapper {
	return &CubeLutMapper{cfg: cfg}
}

// Load 校验并装载一张查找表，替换当前生效表。
func (m *CubeLutMapper) Load(table LutTable) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	next, err := m.validateTable(table)
	if err != nil {
		m.stats.Rejected++
		return err
	}
	m.active = next
	m.version++
	m.stats.Loads++
	return nil
}

// Swap 校验并暂存一张替换表，等 Commit 生效。
func (m *CubeLutMapper) Swap(table LutTable) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.active == nil {
		return ErrNoTable
	}
	next, err := m.validateTable(table)
	if err != nil {
		m.stats.Rejected++
		return err
	}
	m.pending = next
	m.stats.Swaps++
	return nil
}

// Commit 让暂存的替换表原子生效，返回新的表版本号。
func (m *CubeLutMapper) Commit() (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.active == nil {
		return 0, ErrNoTable
	}
	if m.pending == nil {
		return 0, ErrNoPendingSwap
	}
	m.active = m.pending
	m.pending = nil
	m.version++
	m.stats.Commits++
	return m.version, nil
}

// Evaluate 对单个颜色求值。
func (m *CubeLutMapper) Evaluate(c RGB) (RGB, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.active == nil {
		return RGB{}, ErrNoTable
	}
	out, clamped := evaluateTable(m.active, c)
	m.stats.Evaluations++
	m.stats.Samples++
	if clamped {
		m.stats.Clamped++
	}
	return out, nil
}

// EvaluateFrame 对一帧颜色求值，整帧使用同一张表。
func (m *CubeLutMapper) EvaluateFrame(pixels []RGB) ([]RGB, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if len(pixels) == 0 {
		return []RGB{}, nil
	}
	if m.active == nil {
		return nil, ErrNoTable
	}

	out := make([]RGB, len(pixels))
	clampedSamples := 0
	for i, pixel := range pixels {
		var clamped bool
		out[i], clamped = evaluateTable(m.active, pixel)
		if clamped {
			clampedSamples++
		}
	}
	m.stats.Evaluations++
	m.stats.Samples += len(pixels)
	m.stats.Clamped += clampedSamples
	return out, nil
}

// Node 返回网格节点上的颜色值。
func (m *CubeLutMapper) Node(r, g, b int) (RGB, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.active == nil {
		return RGB{}, ErrNoTable
	}
	if r < 0 || r >= m.active.Size ||
		g < 0 || g >= m.active.Size ||
		b < 0 || b >= m.active.Size {
		return RGB{}, ErrInvalidIndex
	}
	index := r*m.active.Size*m.active.Size + g*m.active.Size + b
	return m.active.Nodes[index], nil
}

// Current 返回当前生效表的信息。
func (m *CubeLutMapper) Current() LutInfo {
	m.mu.Lock()
	defer m.mu.Unlock()

	info := LutInfo{
		Version:    m.version,
		HasPending: m.pending != nil,
	}
	if m.active != nil {
		info.Size = m.active.Size
		info.Loaded = true
	}
	return info
}

// Snapshot 导出查找表与替换状态。
func (m *CubeLutMapper) Snapshot() LutSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()

	snap := LutSnapshot{
		Version:      1,
		Config:       m.cfg,
		TableVersion: m.version,
		HasPending:   m.pending != nil,
	}
	if m.active != nil {
		snap.HasTable = true
		snap.Table = cloneTable(*m.active)
	}
	if m.pending != nil {
		snap.Pending = cloneTable(*m.pending)
	}
	return snap
}

// Restore 从快照恢复查找表与替换状态。
func (m *CubeLutMapper) Restore(snap LutSnapshot) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if snap.Version != 1 || snap.Config.MaxSize != m.cfg.MaxSize {
		return ErrSnapshotMismatch
	}

	var active *LutTable
	if snap.HasTable {
		table, err := m.validateTable(snap.Table)
		if err != nil {
			return err
		}
		active = table
	}

	var pending *LutTable
	if snap.HasPending {
		table, err := m.validateTable(snap.Pending)
		if err != nil {
			return err
		}
		pending = table
	}

	m.active = active
	m.pending = pending
	m.version = snap.TableVersion
	m.stats = LutStats{}
	return nil
}

// Stats 返回装载、替换与求值计数。
func (m *CubeLutMapper) Stats() LutStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stats
}

// Reset 清空生效表与暂存表。
func (m *CubeLutMapper) Reset() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.active == nil {
		return ErrNoTable
	}
	m.active = nil
	m.pending = nil
	m.version = 0
	m.stats = LutStats{}
	return nil
}

func (m *CubeLutMapper) validateTable(table LutTable) (*LutTable, error) {
	if m.cfg.MaxSize < 2 {
		return nil, ErrInvalidConfig
	}
	if table.Size < 2 || table.Size > m.cfg.MaxSize {
		return nil, ErrInvalidGrid
	}
	if len(table.AxisR) != table.Size ||
		len(table.AxisG) != table.Size ||
		len(table.AxisB) != table.Size {
		return nil, ErrInvalidGrid
	}
	if !validAxis(table.AxisR) || !validAxis(table.AxisG) || !validAxis(table.AxisB) {
		return nil, ErrInvalidGrid
	}

	maxInt := int(^uint(0) >> 1)
	if table.Size > maxInt/table.Size {
		return nil, ErrInvalidGrid
	}
	nodeCount := table.Size * table.Size
	if nodeCount > maxInt/table.Size || len(table.Nodes) != nodeCount*table.Size {
		return nil, ErrInvalidGrid
	}

	cloned := cloneTable(table)
	return &cloned, nil
}

func validAxis(axis []float64) bool {
	if len(axis) < 2 || axis[0] != 0 || axis[len(axis)-1] != 1 {
		return false
	}
	for i := 1; i < len(axis); i++ {
		if !(axis[i] > axis[i-1]) {
			return false
		}
	}
	return true
}

func cloneTable(table LutTable) LutTable {
	return LutTable{
		Size:  table.Size,
		AxisR: append([]float64(nil), table.AxisR...),
		AxisG: append([]float64(nil), table.AxisG...),
		AxisB: append([]float64(nil), table.AxisB...),
		Nodes: append([]RGB(nil), table.Nodes...),
	}
}

func evaluateTable(table *LutTable, c RGB) (RGB, bool) {
	clamped := false
	r := clampUnit(c.R, &clamped)
	g := clampUnit(c.G, &clamped)
	b := clampUnit(c.B, &clamped)

	r0, fr := locateAxis(table.AxisR, r)
	g0, fg := locateAxis(table.AxisG, g)
	b0, fb := locateAxis(table.AxisB, b)
	size := table.Size

	base000 := r0*size*size + g0*size + b0
	base100 := base000 + size*size
	base010 := base000 + size
	base001 := base000 + 1

	v000 := table.Nodes[base000]
	v100 := table.Nodes[base100]
	v010 := table.Nodes[base010]
	v001 := table.Nodes[base001]
	v110 := table.Nodes[base100+size]
	v101 := table.Nodes[base100+1]
	v011 := table.Nodes[base010+1]
	v111 := table.Nodes[base100+size+1]

	return interpolateTetrahedron(v000, v100, v010, v001, v110, v101, v011, v111, fr, fg, fb), clamped
}

func clampUnit(v float64, clamped *bool) float64 {
	if v < 0 {
		*clamped = true
		return 0
	}
	if v > 1 {
		*clamped = true
		return 1
	}
	return v
}

func locateAxis(axis []float64, value float64) (int, float64) {
	last := len(axis) - 1
	if value <= axis[0] {
		return 0, 0
	}
	if value >= axis[last] {
		return last - 1, 1
	}

	lo, hi := 0, last
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		if axis[mid] <= value {
			lo = mid
		} else {
			hi = mid
		}
	}

	fraction := (value - axis[lo]) / (axis[lo+1] - axis[lo])
	if fraction < 0 {
		fraction = 0
	} else if fraction > 1 {
		fraction = 1
	}
	return lo, fraction
}

func interpolateTetrahedron(v000, v100, v010, v001, v110, v101, v011, v111 RGB, r, g, b float64) RGB {
	switch {
	case r >= g && g >= b:
		return blend4(v000, 1-r, v100, r-g, v110, g-b, v111, b)
	case r >= g && r >= b:
		return blend4(v000, 1-r, v100, r-b, v101, b-g, v111, g)
	case r >= g:
		return blend4(v000, 1-b, v001, b-r, v101, r-g, v111, g)
	case b >= g:
		return blend4(v000, 1-b, v001, b-g, v011, g-r, v111, r)
	case b >= r:
		return blend4(v000, 1-g, v010, g-b, v011, b-r, v111, r)
	default:
		return blend4(v000, 1-g, v010, g-r, v110, r-b, v111, b)
	}
}

func blend4(a RGB, wa float64, b RGB, wb float64, c RGB, wc float64, d RGB, wd float64) RGB {
	return RGB{
		R: a.R*wa + b.R*wb + c.R*wc + d.R*wd,
		G: a.G*wa + b.G*wb + c.G*wc + d.G*wd,
		B: a.B*wa + b.B*wb + c.B*wc + d.B*wd,
	}
}
