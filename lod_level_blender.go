package task

import (
	"errors"
	"math"
	"sync"
)

var (
	// ErrInvalidInput 表示参数不是有限值或不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidConfig 表示基础尺寸、层号或偏置不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidUV 表示 uv 分量超出范围。
	ErrInvalidUV = errors.New("invalid uv")
	// ErrInvalidLevel 表示层号超出范围。
	ErrInvalidLevel = errors.New("invalid level")
	// ErrInvalidState 表示快照版本或内容不合法。
	ErrInvalidState = errors.New("invalid state")
)

// lodStateVersion 是当前唯一接受的快照版本。
const lodStateVersion = 1

// UV 是二维贴图坐标。
type UV struct {
	U float64
	V float64
}

// LodConfig 是 LOD 分解的基础配置。
type LodConfig struct {
	BaseWidth  int
	BaseHeight int
	MaxLevel   int
	Bias       float64
}

// LodSample 是一次 LOD 分解的结果。
type LodSample struct {
	Level     int
	NextLevel int
	Weights   [2]float64
	Texel     UV
	NextTexel UV
	Clamped   bool
}

// LodStats 是分解计数视图。
type LodStats struct {
	Resolves int
	Clamped  int
}

// LodState 是 LOD 分解器的快照。
type LodState struct {
	Version    int
	BaseWidth  int
	BaseHeight int
	MaxLevel   int
	Bias       float64
}

// LodBlend 把连续 LOD 分解成层号、权重对与逐层纹素坐标。
type LodBlend struct {
	mu    sync.RWMutex
	cfg   LodConfig
	stats LodStats
}

// NewLodBlend 用给定配置建立分解器。
func NewLodBlend(cfg LodConfig) *LodBlend {
	return &LodBlend{cfg: cfg}
}

// finiteFloat 报告 f 是否为有限值（NaN 与正负无穷均不合法）。
func finiteFloat(f float64) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0)
}

// configValid 校验构造/恢复保存的基础配置。
func configValid(cfg LodConfig) bool {
	return cfg.BaseWidth > 0 && cfg.BaseHeight > 0 && cfg.MaxLevel >= 0 && finiteFloat(cfg.Bias)
}

// uvInRange 报告 uv 两个分量是否都落在闭区间 [0,1]。
func uvInRange(uv UV) bool {
	return !math.IsNaN(uv.U) && !math.IsNaN(uv.V) &&
		uv.U >= 0 && uv.U <= 1 && uv.V >= 0 && uv.V <= 1
}

// levelSize 返回第 level 层的宽高：基础宽高右移 level 位，小于一按一算。
func levelSize(cfg LodConfig, level int) (int, int) {
	width := cfg.BaseWidth >> level
	if width < 1 {
		width = 1
	}
	height := cfg.BaseHeight >> level
	if height < 1 {
		height = 1
	}
	return width, height
}

// texelCoord 按指定层自己的宽高、以纹素中心为基准换算纹素坐标：
// coord = uv * 该层尺寸 - 0.5。
func texelCoord(cfg LodConfig, level int, uv UV) UV {
	width, height := levelSize(cfg, level)
	return UV{
		U: uv.U*float64(width) - 0.5,
		V: uv.V*float64(height) - 0.5,
	}
}

// decomposition 是同一次 LOD 分解产出的全部字段。
type decomposition struct {
	level     int
	nextLevel int
	weights   [2]float64
	clamped   bool
}

// decompose 先把偏置加到连续 LOD 上（只加一次），再钳制到 [0, MaxLevel]，
// 然后取向下取整的层号与小数权重。
func decompose(cfg LodConfig, lod float64) decomposition {
	maxLevel := cfg.MaxLevel
	maxLOD := float64(maxLevel)

	effective := lod + cfg.Bias
	clamped := effective < 0 || effective > maxLOD

	clampedLOD := effective
	if clampedLOD < 0 {
		clampedLOD = 0
	}
	if clampedLOD > maxLOD {
		clampedLOD = maxLOD
	}

	level := int(math.Floor(clampedLOD))
	switch {
	case level < 0:
		level = 0
	case level > maxLevel:
		level = maxLevel
	}

	frac := clampedLOD - float64(level)
	if frac < 0 || frac >= 1 {
		frac = 0
	}

	result := decomposition{level: level, nextLevel: level, clamped: clamped}
	if frac == 0 || level >= maxLevel {
		// 小数部分为零，或已落在末级：只采一层，下一层就是本层。
		result.weights = [2]float64{1, 0}
		return result
	}

	highWeight := frac
	lowWeight := 1 - highWeight
	result.weights = [2]float64{lowWeight, highWeight}
	result.nextLevel = level + 1
	return result
}

// SetBias 调整分解前的偏置；拒绝 NaN 与正负无穷。
func (l *LodBlend) SetBias(bias float64) error {
	if !finiteFloat(bias) {
		return ErrInvalidInput
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfg.Bias = bias
	return nil
}

// SetMaxLevel 调整最大层号；拒绝负数。
func (l *LodBlend) SetMaxLevel(level int) error {
	if level < 0 {
		return ErrInvalidLevel
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfg.MaxLevel = level
	return nil
}

// Resolve 分解一次连续 LOD，返回同一次分解得到的层号、权重对与两层纹素坐标。
func (l *LodBlend) Resolve(lod float64, uv UV) (LodSample, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	cfg := l.cfg
	if !configValid(cfg) {
		return LodSample{}, ErrInvalidConfig
	}
	if !finiteFloat(lod) {
		return LodSample{}, ErrInvalidInput
	}
	if !uvInRange(uv) {
		return LodSample{}, ErrInvalidUV
	}

	dec := decompose(cfg, lod)
	sample := LodSample{
		Level:     dec.level,
		NextLevel: dec.nextLevel,
		Weights:   dec.weights,
		Texel:     texelCoord(cfg, dec.level, uv),
		NextTexel: texelCoord(cfg, dec.nextLevel, uv),
		Clamped:   dec.clamped,
	}

	l.stats.Resolves++
	if dec.clamped {
		l.stats.Clamped++
	}
	return sample, nil
}

// Weights 返回给定 LOD 的低层权重与高层权重组成的有序对。
func (l *LodBlend) Weights(lod float64) ([2]float64, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	cfg := l.cfg
	if !configValid(cfg) {
		return [2]float64{}, ErrInvalidConfig
	}
	if !finiteFloat(lod) {
		return [2]float64{}, ErrInvalidInput
	}
	return decompose(cfg, lod).weights, nil
}

// LevelSize 返回第 level 层的宽高。
func (l *LodBlend) LevelSize(level int) (int, int, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	cfg := l.cfg
	if !configValid(cfg) {
		return 0, 0, ErrInvalidConfig
	}
	if level < 0 || level > cfg.MaxLevel {
		return 0, 0, ErrInvalidLevel
	}
	width, height := levelSize(cfg, level)
	return width, height, nil
}

// TexelCoord 返回第 level 层上 uv 对应的、以纹素中心为基准的纹素坐标。
func (l *LodBlend) TexelCoord(level int, uv UV) (UV, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	cfg := l.cfg
	if !configValid(cfg) {
		return UV{}, ErrInvalidConfig
	}
	if level < 0 || level > cfg.MaxLevel {
		return UV{}, ErrInvalidLevel
	}
	if !uvInRange(uv) {
		return UV{}, ErrInvalidUV
	}
	return texelCoord(cfg, level, uv), nil
}

// Levels 返回可用层数，即层号 0..MaxLevel 的总数。
func (l *LodBlend) Levels() int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.cfg.MaxLevel + 1
}

// Reset 清空累计计数，是统计计数的唯一清零入口。
func (l *LodBlend) Reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stats = LodStats{}
}

// Stats 返回分解计数视图。
func (l *LodBlend) Stats() LodStats {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.stats
}

// Snapshot 输出当前配置的版本化快照。
func (l *LodBlend) Snapshot() (LodState, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return LodState{
		Version:    lodStateVersion,
		BaseWidth:  l.cfg.BaseWidth,
		BaseHeight: l.cfg.BaseHeight,
		MaxLevel:   l.cfg.MaxLevel,
		Bias:       l.cfg.Bias,
	}, nil
}

// Restore 从快照恢复配置；只接受版本一且内容合法的快照。
func (l *LodBlend) Restore(st LodState) error {
	if st.Version != lodStateVersion {
		return ErrInvalidState
	}
	if st.BaseWidth <= 0 || st.BaseHeight <= 0 || st.MaxLevel < 0 || !finiteFloat(st.Bias) {
		return ErrInvalidState
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfg = LodConfig{
		BaseWidth:  st.BaseWidth,
		BaseHeight: st.BaseHeight,
		MaxLevel:   st.MaxLevel,
		Bias:       st.Bias,
	}
	return nil
}
