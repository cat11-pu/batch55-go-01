package task

import (
	"errors"
	"math"
	"sync"
)

var (
	// ErrInvalidSize 表示基础级宽高不是正数。
	ErrInvalidSize = errors.New("invalid size")
	// ErrShortBuffer 表示纹素数量与宽乘高不等。
	ErrShortBuffer = errors.New("short buffer")
	// ErrNoLevel 表示请求的级别超出链长。
	ErrNoLevel = errors.New("no such level")
	// ErrOutOfBounds 表示采样坐标不在该级尺寸内。
	ErrOutOfBounds = errors.New("out of bounds")
	// ErrInvalidGamma 表示累加空间取值不认识。
	ErrInvalidGamma = errors.New("invalid gamma mode")
	// ErrInvalidSnapshot 表示快照版本或字段不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// GammaMode 选择下采样的累加空间。
type GammaMode int

const (
	// GammaLinear 直接在线性亮度上累加。
	GammaLinear GammaMode = iota
	// GammaSRGB 先把编码值解到线性光再累加，最后重新编码。
	GammaSRGB
)

// ChainConfig 是生成链的配置。
type ChainConfig struct {
	Gamma GammaMode
}

// ChainStats 记录累计统计。
type ChainStats struct {
	Builds    int
	Resamples int
	Texels    int
	Levels    int
}

// ChainSnapshot 是整条链的快照。
type ChainSnapshot struct {
	Version int
	Width   int
	Height  int
	Gamma   GammaMode
	Pixels  [][]uint8
	Stats   ChainStats
}

// MipChain 保存第 0 级与逐级下采样结果。
type MipChain struct {
	mu     sync.RWMutex
	gamma  GammaMode
	width  int
	height int
	levels [][]uint8
	sizes  [][2]int
	stats  ChainStats
}

const maxInt = int(^uint(0) >> 1)

// NewMipChain 用给定配置构造生成链。
func NewMipChain(cfg ChainConfig) *MipChain {
	return &MipChain{gamma: cfg.Gamma}
}

// chainSizes 返回基础级尺寸对应的整条链各级尺寸：
// 每级宽高各自按上取整折半 ((d+1)/2) 且不小于 1，直到 1×1。
func chainSizes(baseWidth, baseHeight int) [][2]int {
	sizes := make([][2]int, 0, 8)
	width, height := baseWidth, baseHeight
	for {
		sizes = append(sizes, [2]int{width, height})
		if width == 1 && height == 1 {
			break
		}
		width = (width + 1) / 2
		if width < 1 {
			width = 1
		}
		height = (height + 1) / 2
		if height < 1 {
			height = 1
		}
	}
	return sizes
}

func cloneBytes(src []uint8) []uint8 {
	dst := make([]uint8, len(src))
	copy(dst, src)
	return dst
}

// sRGBToLinear 按标准 IEC 61966-2-1 曲线把 8 位编码纹素解到线性光。
func sRGBToLinear(texel uint8) float64 {
	c := float64(texel) / 255.0
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

// linearToSRGB 把线性光均值按标准曲线编码回 8 位并四舍五入。
func linearToSRGB(linear float64) uint8 {
	var encoded float64
	if linear <= 0.0031308 {
		encoded = 12.92 * linear
	} else {
		encoded = 1.055*math.Pow(linear, 1.0/2.4) - 0.055
	}
	return roundClampUint8(encoded * 255.0)
}

func roundClampUint8(value float64) uint8 {
	rounded := math.Round(value)
	switch {
	case rounded <= 0:
		return 0
	case rounded >= 255:
		return 255
	default:
		return uint8(rounded)
	}
}

// downsample 取源级每个目标纹素对应的 2×2 邻域平均。
// 奇数尺寸产生的末行末列只遍历真实存在的纹素并按真实个数求平均，
// 不用零填充凑满四个。
func downsample(src []uint8, srcSize, dstSize [2]int, mode GammaMode) []uint8 {
	srcWidth, srcHeight := srcSize[0], srcSize[1]
	dstWidth, dstHeight := dstSize[0], dstSize[1]
	dst := make([]uint8, dstWidth*dstHeight)

	for dstY := 0; dstY < dstHeight; dstY++ {
		y0 := dstY * 2
		y1 := y0 + 1
		if y1 > srcHeight-1 {
			y1 = srcHeight - 1
		}
		for dstX := 0; dstX < dstWidth; dstX++ {
			x0 := dstX * 2
			x1 := x0 + 1
			if x1 > srcWidth-1 {
				x1 = srcWidth - 1
			}

			accumulator := 0.0
			count := 0
			for y := y0; y <= y1; y++ {
				rowBase := y * srcWidth
				for x := x0; x <= x1; x++ {
					texel := src[rowBase+x]
					if mode == GammaSRGB {
						accumulator += sRGBToLinear(texel)
					} else {
						accumulator += float64(texel)
					}
					count++
				}
			}

			average := accumulator / float64(count)
			index := dstY*dstWidth + dstX
			if mode == GammaSRGB {
				dst[index] = linearToSRGB(average)
			} else {
				dst[index] = roundClampUint8(average)
			}
		}
	}
	return dst
}

// Build 用第 0 级纹素重建整条链。
// 校验失败时不触碰已有链；成功时在锁内一次性提交完整新链，
// 重复 Build 只重算并替换同一组级别，绝不追加级数。
func (m *MipChain) Build(width, height int, base []uint8) error {
	if width <= 0 || height <= 0 {
		return ErrInvalidSize
	}
	if uint64(width) > uint64(maxInt)/uint64(height) {
		return ErrInvalidSize
	}
	area := width * height
	if len(base) != area {
		return ErrShortBuffer
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	baseCopy := cloneBytes(base)
	sizes := chainSizes(width, height)
	levels := make([][]uint8, len(sizes))
	levels[0] = baseCopy

	resampled := 0
	for level := 1; level < len(sizes); level++ {
		levels[level] = downsample(levels[level-1], sizes[level-1], sizes[level], m.gamma)
		resampled += sizes[level][0] * sizes[level][1]
	}
	totalTexels := area + resampled

	m.width = width
	m.height = height
	m.sizes = sizes
	m.levels = levels
	m.stats.Builds++
	m.stats.Texels += totalTexels
	m.stats.Resamples += resampled
	m.stats.Levels = len(sizes)
	return nil
}

// Level 返回指定级别的纹素副本；调用方修改副本不影响内部链。
func (m *MipChain) Level(level int) ([]uint8, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if level < 0 || level >= len(m.levels) {
		return nil, ErrNoLevel
	}
	return cloneBytes(m.levels[level]), nil
}

// LevelSize 返回指定级别的宽高。
func (m *MipChain) LevelSize(level int) (int, int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if level < 0 || level >= len(m.sizes) {
		return 0, 0, ErrNoLevel
	}
	return m.sizes[level][0], m.sizes[level][1], nil
}

// SampleLevel 读取指定级别上的单个纹素；坐标越界返回 ErrOutOfBounds。
func (m *MipChain) SampleLevel(level, x, y int) (uint8, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if level < 0 || level >= len(m.levels) {
		return 0, ErrNoLevel
	}
	width, height := m.sizes[level][0], m.sizes[level][1]
	if x < 0 || y < 0 || x >= width || y >= height {
		return 0, ErrOutOfBounds
	}
	return m.levels[level][y*width+x], nil
}

// SetGammaMode 切换下采样的累加空间；非法取值不改动当前模式。
func (m *MipChain) SetGammaMode(mode GammaMode) error {
	if mode != GammaLinear && mode != GammaSRGB {
		return ErrInvalidGamma
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gamma = mode
	return nil
}

// Gamma 返回当前累加空间。
func (m *MipChain) Gamma() GammaMode {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.gamma
}

// ChainLength 返回整条链的级数；尚未 Build 时为 0。
func (m *MipChain) ChainLength() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.levels)
}

// BaseSize 返回基础级宽高；尚未 Build 时为 0,0。
func (m *MipChain) BaseSize() (int, int) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.width, m.height
}

// Stats 返回累计统计。
func (m *MipChain) Stats() ChainStats {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.stats
}

// Snapshot 返回版本号、宽高、累加空间、各级纹素深拷贝与统计。
func (m *MipChain) Snapshot() ChainSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	snap := ChainSnapshot{
		Version: 1,
		Width:   m.width,
		Height:  m.height,
		Gamma:   m.gamma,
		Stats:   m.stats,
		Pixels:  make([][]uint8, len(m.levels)),
	}
	for level, pixels := range m.levels {
		snap.Pixels[level] = cloneBytes(pixels)
	}
	return snap
}

// Restore 用快照原子替换当前状态。
// 只接受版本 1，且各级尺寸必须与宽高按折半规则自洽；
// 任何不合法快照都返回 ErrInvalidSnapshot 且不改动现有链。
func (m *MipChain) Restore(snap ChainSnapshot) error {
	if snap.Version != 1 {
		return ErrInvalidSnapshot
	}
	if snap.Width <= 0 || snap.Height <= 0 {
		return ErrInvalidSnapshot
	}
	if snap.Gamma != GammaLinear && snap.Gamma != GammaSRGB {
		return ErrInvalidSnapshot
	}

	sizes := chainSizes(snap.Width, snap.Height)
	if len(snap.Pixels) != len(sizes) {
		return ErrInvalidSnapshot
	}
	levels := make([][]uint8, len(sizes))
	for level, size := range sizes {
		expected := size[0] * size[1]
		if len(snap.Pixels[level]) != expected {
			return ErrInvalidSnapshot
		}
		levels[level] = cloneBytes(snap.Pixels[level])
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.gamma = snap.Gamma
	m.width = snap.Width
	m.height = snap.Height
	m.sizes = sizes
	m.levels = levels
	m.stats = snap.Stats
	return nil
}

// Reset 清空链、尺寸与统计；累加空间作为配置保留。
func (m *MipChain) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.width = 0
	m.height = 0
	m.levels = nil
	m.sizes = nil
	m.stats = ChainStats{}
}
