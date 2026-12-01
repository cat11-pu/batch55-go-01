package task

import (
	"errors"
	"math"
	"sync"
)

var (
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
	near, far := cfg.Near, cfg.Far
	if near == 0 {
		near = 0.1
	}
	if far == 0 {
		far = 1000
	}
	return &SortKeyBatch{near: near, far: far, blockSize: 256}
}

// SetCamera 设置近远平面。
func (s *SortKeyBatch) SetCamera(near, far float64) error {
	if math.IsNaN(near) || math.IsInf(near, 0) ||
		math.IsNaN(far) || math.IsInf(far, 0) ||
		near <= 0 || far <= near {
		return ErrInvalidCamera
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.near = near
	s.far = far
	return nil
}

// Near 返回当前近平面。
func (s *SortKeyBatch) Near() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.near
}

// Far 返回当前远平面。
func (s *SortKeyBatch) Far() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.far
}

// BlockSize 返回块大小。
func (s *SortKeyBatch) BlockSize() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.blockSize
}

// SetBlockSize 设置块大小。
func (s *SortKeyBatch) SetBlockSize(n int) error {
	if n < 2 || n > 4096 {
		return ErrInvalidBlockSize
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blockSize = n
	return nil
}

// Quantize 把深度量化为桶号。
func (s *SortKeyBatch) Quantize(depth float64) uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.quantizeLocked(depth)
}

// Pack 把桶号、发射器与发射序打包成 32 位键。
func (s *SortKeyBatch) Pack(emitter, seq, bucket uint32) uint32 {
	return bucket<<24 | (emitter&0xff)<<16 | seq&0xffff
}

// Sort 返回按 32 位键稳定排序后的下标序列。
func (s *SortKeyBatch) Sort(in []Particle) ([]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(in) == 0 {
		s.order = make([]int, 0)
		s.keys = nil
		s.stats = SortStats{}
		return make([]int, 0), nil
	}

	for i := range in {
		depth := in[i].Depth
		if math.IsNaN(depth) || math.IsInf(depth, 0) {
			s.order = nil
			s.keys = nil
			s.stats = SortStats{}
			return nil, ErrInvalidDepth
		}
	}

	n := len(in)
	keys := make([]uint32, n)
	order := make([]int, n)
	emitters := make(map[uint32]struct{}, n)
	for i := range in {
		p := &in[i]
		keys[i] = s.packLocked(p.Emitter, p.Seq, s.quantizeLocked(p.Depth))
		order[i] = i
		emitters[p.Emitter] = struct{}{}
	}

	blockSize := s.blockSize
	blockCount := (n + blockSize - 1) / blockSize

	tmpKeys := make([]uint32, n)
	tmpOrder := make([]int, n)

	for start := 0; start < n; start += blockSize {
		end := start + blockSize
		if end > n {
			end = n
		}
		radixSortBlock(keys[start:end], order[start:end], tmpKeys[start:end], tmpOrder[start:end])
	}

	curKeys, curOrder := keys, order
	nextKeys, nextOrder := tmpKeys, tmpOrder
	for unit := 1; unit < blockCount; unit *= 2 {
		for first := 0; first < blockCount; first += 2 * unit {
			start := first * blockSize
			mid := (first + unit) * blockSize
			end := (first + 2*unit) * blockSize
			if start > n {
				start = n
			}
			if mid > n {
				mid = n
			}
			if end > n {
				end = n
			}
			stableMerge(curKeys[start:mid], curOrder[start:mid],
				curKeys[mid:end], curOrder[mid:end],
				nextKeys[start:end], nextOrder[start:end])
		}
		curKeys, nextKeys = nextKeys, curKeys
		curOrder, nextOrder = nextOrder, curOrder
	}

	s.order = curOrder
	s.keys = curKeys
	s.stats = SortStats{
		Particles: n,
		Blocks:    blockCount,
		Emitters:  len(emitters),
	}
	return append([]int(nil), curOrder...), nil
}

// Order 返回上一次排序的下标序列副本。
func (s *SortKeyBatch) Order() []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]int, len(s.order))
	copy(out, s.order)
	return out
}

// KeyAt 返回上一次排序中第 i 个粒子的键。
func (s *SortKeyBatch) KeyAt(i int) (uint32, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i < 0 || i >= len(s.keys) {
		return 0, false
	}
	return s.keys[i], true
}

// Stats 返回上一次排序的规模。
func (s *SortKeyBatch) Stats() SortStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

// Reset 清空排序结果与统计。
func (s *SortKeyBatch) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.order = nil
	s.keys = nil
	s.stats = SortStats{}
}

func (s *SortKeyBatch) quantizeLocked(depth float64) uint32 {
	if math.IsNaN(depth) {
		return 0
	}
	if depth <= s.near {
		return 0
	}
	if depth >= s.far {
		return 255
	}
	logSpan := math.Log(s.far / s.near)
	if math.IsNaN(logSpan) || math.IsInf(logSpan, 0) || logSpan <= 0 {
		return 0
	}
	ratio := math.Log(depth/s.near) / logSpan
	if math.IsNaN(ratio) {
		return 0
	}
	scaled := math.Round(ratio * 255)
	if scaled < 0 {
		return 0
	}
	if scaled > 255 {
		return 255
	}
	return uint32(scaled)
}

func (s *SortKeyBatch) packLocked(emitter, seq, bucket uint32) uint32 {
	return bucket<<24 | (emitter&0xff)<<16 | seq&0xffff
}

// radixSortBlock performs four stable 8-bit LSD counting-sort passes in
// place. tmpKeys/tmpOrder must have the same length as the input slices.
func radixSortBlock(keys []uint32, order []int, tmpKeys []uint32, tmpOrder []int) {
	srcKeys, srcOrder := keys, order
	dstKeys, dstOrder := tmpKeys, tmpOrder
	var count [256]int

	for shift := uint(0); shift < 32; shift += 8 {
		for i := range count {
			count[i] = 0
		}
		for _, key := range srcKeys {
			count[(key>>shift)&0xff]++
		}
		pos := 0
		for i := range count {
			c := count[i]
			count[i] = pos
			pos += c
		}
		for i, key := range srcKeys {
			digit := (key >> shift) & 0xff
			at := count[digit]
			dstKeys[at] = key
			dstOrder[at] = srcOrder[i]
			count[digit] = at + 1
		}
		srcKeys, dstKeys = dstKeys, srcKeys
		srcOrder, dstOrder = dstOrder, srcOrder
	}
	// Four passes leave the sorted data back in the original slices.
}

// stableMerge merges two sorted runs, preferring the left run on equal keys.
func stableMerge(leftKeys []uint32, leftOrder []int, rightKeys []uint32, rightOrder []int,
	outKeys []uint32, outOrder []int) {
	i, j, k := 0, 0, 0
	for i < len(leftKeys) && j < len(rightKeys) {
		if leftKeys[i] <= rightKeys[j] {
			outKeys[k] = leftKeys[i]
			outOrder[k] = leftOrder[i]
			i++
		} else {
			outKeys[k] = rightKeys[j]
			outOrder[k] = rightOrder[j]
			j++
		}
		k++
	}
	for ; i < len(leftKeys); i++ {
		outKeys[k] = leftKeys[i]
		outOrder[k] = leftOrder[i]
		k++
	}
	for ; j < len(rightKeys); j++ {
		outKeys[k] = rightKeys[j]
		outOrder[k] = rightOrder[j]
		k++
	}
}
