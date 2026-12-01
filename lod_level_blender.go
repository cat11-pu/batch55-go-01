package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
	cfg LodConfig
}

// NewLodBlend 用给定配置建立分解器。
func NewLodBlend(cfg LodConfig) *LodBlend {
	return &LodBlend{cfg: cfg}
}

// SetBias 调整分解前的偏置。
func (l *LodBlend) SetBias(bias float64) error {
	return errNotImplemented
}

// SetMaxLevel 调整最大层号。
func (l *LodBlend) SetMaxLevel(level int) error {
	return errNotImplemented
}

// Resolve 分解一次连续 LOD。
func (l *LodBlend) Resolve(lod float64, uv UV) (LodSample, error) {
	return LodSample{}, errNotImplemented
}

// Weights 返回给定 LOD 的低层与高层权重对。
func (l *LodBlend) Weights(lod float64) ([2]float64, error) {
	return [2]float64{}, errNotImplemented
}

// LevelSize 返回第 level 层的宽高。
func (l *LodBlend) LevelSize(level int) (int, int, error) {
	return 0, 0, errNotImplemented
}

// TexelCoord 返回第 level 层上 uv 对应的纹素坐标。
func (l *LodBlend) TexelCoord(level int, uv UV) (UV, error) {
	return UV{}, errNotImplemented
}

// Levels 返回可用层数。
func (l *LodBlend) Levels() int {
	return 0
}

// Reset 清空累计计数。
func (l *LodBlend) Reset() {}

// Stats 返回分解计数。
func (l *LodBlend) Stats() LodStats {
	return LodStats{}
}

// Snapshot 输出可恢复的配置快照。
func (l *LodBlend) Snapshot() (LodState, error) {
	return LodState{}, errNotImplemented
}

// Restore 从快照恢复配置。
func (l *LodBlend) Restore(st LodState) error {
	return errNotImplemented
}
