package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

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

	cfg LutConfig
}

// NewCubeLutMapper 按配置创建映射器。
func NewCubeLutMapper(cfg LutConfig) *CubeLutMapper {
	return &CubeLutMapper{cfg: cfg}
}

// Load 校验并装载一张查找表，替换当前生效表。
func (m *CubeLutMapper) Load(table LutTable) error {
	return errNotImplemented
}

// Swap 校验并暂存一张替换表，等 Commit 生效。
func (m *CubeLutMapper) Swap(table LutTable) error {
	return errNotImplemented
}

// Commit 让暂存的替换表原子生效，返回新的表版本号。
func (m *CubeLutMapper) Commit() (int, error) {
	return 0, errNotImplemented
}

// Evaluate 对单个颜色求值。
func (m *CubeLutMapper) Evaluate(c RGB) (RGB, error) {
	return RGB{}, errNotImplemented
}

// EvaluateFrame 对一帧颜色求值，整帧使用同一张表。
func (m *CubeLutMapper) EvaluateFrame(pixels []RGB) ([]RGB, error) {
	return nil, errNotImplemented
}

// Node 返回网格节点上的颜色值。
func (m *CubeLutMapper) Node(r, g, b int) (RGB, error) {
	return RGB{}, errNotImplemented
}

// Current 返回当前生效表的信息。
func (m *CubeLutMapper) Current() LutInfo {
	return LutInfo{}
}

// Snapshot 导出查找表与替换状态。
func (m *CubeLutMapper) Snapshot() LutSnapshot {
	return LutSnapshot{}
}

// Restore 从快照恢复查找表与替换状态。
func (m *CubeLutMapper) Restore(snap LutSnapshot) error {
	return errNotImplemented
}

// Stats 返回装载、替换与求值计数。
func (m *CubeLutMapper) Stats() LutStats {
	return LutStats{}
}

// Reset 清空生效表与暂存表。
func (m *CubeLutMapper) Reset() error {
	return errNotImplemented
}
