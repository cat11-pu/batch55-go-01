package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidCamera 表示近远平面不合法。
	ErrInvalidCamera = errors.New("invalid camera")
	// ErrInvalidBlockSize 表示块大小超出允许范围。
	ErrInvalidBlockSize = errors.New("invalid block size")
	// ErrInvalidDepth 表示粒子深度不是有限值。
	ErrInvalidDepth = errors.New("invalid depth")
)

// CamConfig 保存相机的近远平面。
type CamConfig struct {
	Near, Far float64
}

// Particle 是一个待排序的粒子。
type Particle struct {
	Depth   float64
	Emitter uint32
	Seq     uint32
	Tag     string
}

// SortStats 记录一次排序的规模。
type SortStats struct {
	Particles int
	Blocks    int
	Emitters  int
}

// SortKeyBatch 负责深度量化、键打包与稳定排序。
type SortKeyBatch struct {
	mu        sync.Mutex
	near      float64
	far       float64
	blockSize int
	order     []int
	keys      []uint32
	stats     SortStats
}

// NewSortKeyBatch 用给定相机参数构造排序器。
func NewSortKeyBatch(cfg CamConfig) *SortKeyBatch {
	return &SortKeyBatch{near: cfg.Near, far: cfg.Far, blockSize: 256}
}

// SetCamera 设置近远平面。
func (s *SortKeyBatch) SetCamera(near, far float64) error { return errNotImplemented }

// Near 返回当前近平面。
func (s *SortKeyBatch) Near() float64 { return 0 }

// Far 返回当前远平面。
func (s *SortKeyBatch) Far() float64 { return 0 }

// BlockSize 返回块大小。
func (s *SortKeyBatch) BlockSize() int { return 0 }

// SetBlockSize 设置块大小。
func (s *SortKeyBatch) SetBlockSize(n int) error { return errNotImplemented }

// Quantize 把深度量化为桶号。
func (s *SortKeyBatch) Quantize(depth float64) uint32 { return 0 }

// Pack 把桶号、发射器与发射序打包成 32 位键。
func (s *SortKeyBatch) Pack(emitter, seq, bucket uint32) uint32 { return 0 }

// Sort 返回按 32 位键稳定排序后的下标序列。
func (s *SortKeyBatch) Sort(in []Particle) ([]int, error) { return nil, errNotImplemented }

// Order 返回上一次排序的下标序列副本。
func (s *SortKeyBatch) Order() []int { return nil }

// KeyAt 返回上一次排序中第 i 个粒子的键。
func (s *SortKeyBatch) KeyAt(i int) (uint32, bool) { return 0, false }

// Stats 返回上一次排序的规模。
func (s *SortKeyBatch) Stats() SortStats { return SortStats{} }

// Reset 清空排序结果与统计。
func (s *SortKeyBatch) Reset() {}
