package task

import (
	"errors"
	"math"
	"sync"
)

var (
	// ErrInvalidKernel 表示采样集为空、过大或偏移越界。
	ErrInvalidKernel = errors.New("invalid kernel")
	// ErrInvalidShadowMap 表示尺寸或深度数据不合法。
	ErrInvalidShadowMap = errors.New("invalid shadow map")
	// ErrInvalidBiasLimit 表示偏置上限不是正的有限值。
	ErrInvalidBiasLimit = errors.New("invalid bias limit")
	// ErrInvalidSample 表示采样下标超出采样集。
	ErrInvalidSample = errors.New("invalid sample")
	// ErrNoShadowMap 表示还没有设置阴影深度数据。
	ErrNoShadowMap = errors.New("no shadow map")
	// ErrInvalidInput 表示查询参数出现 NaN。
	ErrInvalidInput = errors.New("invalid input")
)

const (
	defaultBiasLimit = 0.01
	maxKernelSize    = 64
	maxKernelOffset  = 0.5
)

// 标准 16 点泊松盘，归一化到半径 0.5。
var defaultKernel = []Vec2{
	{X: -0.38171314875827789, Y: -0.16170344753704},
	{X: 0.38315968293277869, Y: -0.31156788496615345},
	{X: -0.038164214404284233, Y: -0.37659636005570613},
	{X: 0.1397805319508115, Y: 0.11908175175995447},
	{X: -0.37112487194289329, Y: 0.1854698113473649},
	{X: -0.33042429884006591, Y: -0.35622892709937515},
	{X: -0.15510392331729206, Y: 0.11214897582492632},
	{X: 0.39501523365865931, Y: 0.30653379124917829},
	{X: 0.17960195621666245, Y: -0.39512527212538129},
	{X: 0.21777121911577982, Y: -0.19196120563323171},
	{X: -0.10736778094375368, Y: -0.16975416177891961},
	{X: 0.32091519401796931, Y: 0.07735509710392563},
	{X: -0.098015277116774366, Y: 0.40401941200779379},
	{X: -0.32988019679278258, Y: 0.37051304331832352},
	{X: 0.080977411394119583, Y: 0.31866163814994658},
	{X: 0.058281815549244255, Y: -0.057137623772592676},
}

// Vec2 是一个二维偏移。
type Vec2 struct {
	X, Y float64
}

// PcfConfig 保存初始采样集与偏置上限。
type PcfConfig struct {
	BiasLimit float64
	Kernel    []Vec2
}

// SampleInfo 描述一次采样的 uv 与深度。
type SampleInfo struct {
	U, V   float64
	Depth  float64
	Inside bool
}

// PcfStats 记录查询与采样计数。
type PcfStats struct {
	Queries int
	Taps    int
	OffMap  int
}

// PcfKernel 按像素旋转采样盘并做阴影可见度比较。
type PcfKernel struct {
	mu     sync.Mutex
	limit  float64
	kernel []Vec2
	size   int
	depths []float64
	stats  PcfStats
}

// NewPcfKernel 用给定配置构造采样器。
func NewPcfKernel(cfg PcfConfig) *PcfKernel {
	limit := cfg.BiasLimit
	if !validBiasLimit(limit) {
		limit = defaultBiasLimit
	}

	kernel := cfg.Kernel
	if !validKernel(kernel) {
		kernel = defaultKernel
	}

	return &PcfKernel{
		limit:  limit,
		kernel: cloneKernel(kernel),
	}
}

func validBiasLimit(v float64) bool {
	return v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0)
}

func validKernel(kernel []Vec2) bool {
	if len(kernel) == 0 || len(kernel) > maxKernelSize {
		return false
	}
	for _, offset := range kernel {
		if math.IsNaN(offset.X) || math.IsNaN(offset.Y) ||
			math.Abs(offset.X) > maxKernelOffset || math.Abs(offset.Y) > maxKernelOffset {
			return false
		}
	}
	return true
}

func cloneKernel(kernel []Vec2) []Vec2 {
	out := make([]Vec2, len(kernel))
	copy(out, kernel)
	return out
}

// SetShadowMap 设置阴影贴图边长与深度数据。
func (k *PcfKernel) SetShadowMap(size int, depths []float64) error {
	if size <= 0 || size > int(^uint(0)>>1)/size {
		return ErrInvalidShadowMap
	}
	if len(depths) != size*size {
		return ErrInvalidShadowMap
	}
	for _, depth := range depths {
		if math.IsNaN(depth) || math.IsInf(depth, 0) || depth < 0 || depth > 1 {
			return ErrInvalidShadowMap
		}
	}

	newDepths := make([]float64, len(depths))
	copy(newDepths, depths)

	k.mu.Lock()
	k.size = size
	k.depths = newDepths
	k.mu.Unlock()
	return nil
}

// Size 返回阴影贴图边长。
func (k *PcfKernel) Size() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.size
}

// SetKernel 替换采样集。
func (k *PcfKernel) SetKernel(kernel []Vec2) error {
	if !validKernel(kernel) {
		return ErrInvalidKernel
	}
	newKernel := cloneKernel(kernel)

	k.mu.Lock()
	k.kernel = newKernel
	k.mu.Unlock()
	return nil
}

// KernelSize 返回当前采样集大小。
func (k *PcfKernel) KernelSize() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.kernel)
}

// RotateAt 返回像素对应的旋转角。
func (k *PcfKernel) RotateAt(x, y int) float64 {
	const twoPi = 2 * math.Pi
	return float64(hashPixel(x, y)>>11) * (twoPi / float64(uint64(1)<<53))
}

func hashPixel(x, y int) uint64 {
	h := uint64(x)*0x9e3779b97f4a7c15 ^ uint64(y)*0xc2b2ae3d27d4eb4f ^ 0xd1b54a32d192ed03
	h ^= h >> 30
	h *= 0xbf58476d1ce4e5b9
	h ^= h >> 27
	h *= 0x94d049bb133111eb
	h ^= h >> 31
	return h
}

// DepthBias 返回给定入射角下的深度偏置。
func (k *PcfKernel) DepthBias(nDotL float64) float64 {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.depthBiasLocked(nDotL)
}

func (k *PcfKernel) depthBiasLocked(nDotL float64) float64 {
	if math.IsNaN(nDotL) {
		nDotL = 0
	}
	if nDotL < 0 {
		nDotL = 0
	} else if nDotL > 1 {
		nDotL = 1
	}

	bias := 0.0005 + 0.002*math.Tan(math.Acos(nDotL))
	if bias > k.limit {
		return k.limit
	}
	return bias
}

// SetBiasLimit 设置深度偏置上限。
func (k *PcfKernel) SetBiasLimit(v float64) error {
	if !validBiasLimit(v) {
		return ErrInvalidBiasLimit
	}
	k.mu.Lock()
	k.limit = v
	k.mu.Unlock()
	return nil
}

// BiasLimit 返回当前深度偏置上限。
func (k *PcfKernel) BiasLimit() float64 {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.limit
}

// Sample 返回第 i 个采样点的 uv 与深度。
func (k *PcfKernel) Sample(x, y, i int) (SampleInfo, error) {
	if i < 0 {
		return SampleInfo{}, ErrInvalidSample
	}

	k.mu.Lock()
	defer k.mu.Unlock()
	return k.sampleLocked(x, y, i)
}

func (k *PcfKernel) sampleLocked(x, y, i int) (SampleInfo, error) {
	if k.size <= 0 || len(k.depths) == 0 {
		return SampleInfo{}, ErrNoShadowMap
	}
	if i < 0 || i >= len(k.kernel) {
		return SampleInfo{}, ErrInvalidSample
	}

	offset := k.kernel[i]
	angle := k.RotateAt(x, y)
	sin, cos := math.Sincos(angle)
	rotated := Vec2{
		X: offset.X*cos - offset.Y*sin,
		Y: offset.X*sin + offset.Y*cos,
	}

	size := float64(k.size)
	info := SampleInfo{
		U: (float64(x)+0.5)/size + rotated.X,
		V: (float64(y)+0.5)/size + rotated.Y,
	}
	if info.U < 0 || info.U > 1 || info.V < 0 || info.V > 1 {
		return info, nil
	}

	tx := int(math.Floor(info.U * size))
	ty := int(math.Floor(info.V * size))
	if tx >= k.size {
		tx = k.size - 1
	}
	if ty >= k.size {
		ty = k.size - 1
	}
	info.Depth = k.depths[ty*k.size+tx]
	info.Inside = true
	return info, nil
}

// Visibility 返回像素的软阴影可见度。
func (k *PcfKernel) Visibility(x, y int, fragDepth, nDotL float64) (float64, error) {
	if math.IsNaN(fragDepth) || math.IsNaN(nDotL) {
		return 0, ErrInvalidInput
	}

	k.mu.Lock()
	defer k.mu.Unlock()

	if k.size <= 0 || len(k.depths) == 0 {
		return 0, ErrNoShadowMap
	}

	bias := k.depthBiasLocked(nDotL)
	lit := 0
	offMap := 0
	for i := range k.kernel {
		info, err := k.sampleLocked(x, y, i)
		if err != nil {
			return 0, err
		}
		if !info.Inside {
			lit++
			offMap++
			continue
		}
		if fragDepth-bias <= info.Depth {
			lit++
		}
	}

	total := len(k.kernel)
	k.stats.Queries++
	k.stats.Taps += total
	k.stats.OffMap += offMap

	visibility := float64(lit) / float64(total)
	if visibility < 0 {
		return 0, nil
	}
	if visibility > 1 {
		return 1, nil
	}
	return visibility, nil
}

// Stats 返回累计统计。
func (k *PcfKernel) Stats() PcfStats {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.stats
}

// Reset 清空统计。
func (k *PcfKernel) Reset() {
	k.mu.Lock()
	k.stats = PcfStats{}
	k.mu.Unlock()
}
