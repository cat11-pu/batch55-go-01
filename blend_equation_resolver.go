package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示配置或参数不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownFactor 表示混合因子不在支持范围内。
	ErrUnknownFactor = errors.New("unknown blend factor")
	// ErrUnknownOp 表示混合运算不在支持范围内。
	ErrUnknownOp = errors.New("unknown blend op")
	// ErrEmptyWriteMask 表示写掩码为零。
	ErrEmptyWriteMask = errors.New("empty write mask")
	// ErrDualSourceMismatch 表示双源因子与双源标志不一致。
	ErrDualSourceMismatch = errors.New("dual source mismatch")
	// ErrLengthMismatch 表示两个像素切片长度不一致。
	ErrLengthMismatch = errors.New("length mismatch")
	// ErrInvalidState 表示快照版本或内容不合法。
	ErrInvalidState = errors.New("invalid state")
	// ErrUnknownPlan 表示计划没有指纹或未编译。
	ErrUnknownPlan = errors.New("unknown blend plan")
)

// Pixel 是四通道浮点像素。
type Pixel struct {
	R float64
	G float64
	B float64
	A float64
}

// BlendSpec 是一份混合状态描述。
type BlendSpec struct {
	SrcFactor  string
	DstFactor  string
	Op         string
	DualSource bool
	WriteMask  uint8
	SRGB       bool
}

// BlendPlan 是编译后的逐通道求值计划。
type BlendPlan struct {
	Fingerprint string
	Op          string
	SrcFactor   string
	DstFactor   string
	WriteMask   uint8
	SRGB        bool
	DualSource  bool
}

// BlendConfig 是混合器缓存配置。
type BlendConfig struct {
	CacheLimit int
}

// CacheStats 是混合计划缓存的计数视图。
type CacheStats struct {
	Size      int
	Hits      int
	Misses    int
	Evictions int
}

// BlendState 是混合器快照。
type BlendState struct {
	Version int
	Limit   int
	Entries []BlendSpec
}

// BlendEquation 把混合状态编译成逐通道计划并执行像素混合。
type BlendEquation struct {
	cfg BlendConfig
}

// NewBlendEquation 用给定配置建立混合器。
func NewBlendEquation(cfg BlendConfig) *BlendEquation {
	return &BlendEquation{cfg: cfg}
}

// ValidateState 校验一份混合状态描述。
func (b *BlendEquation) ValidateState(spec BlendSpec) error {
	return errNotImplemented
}

// ResolveBlend 编译混合状态并返回逐通道计划。
func (b *BlendEquation) ResolveBlend(spec BlendSpec) (BlendPlan, error) {
	return BlendPlan{}, errNotImplemented
}

// BlendPixel 按计划混合一对像素。
func (b *BlendEquation) BlendPixel(plan BlendPlan, src, dst Pixel) (Pixel, error) {
	return Pixel{}, errNotImplemented
}

// BlendRect 按计划逐像素混合两个等长切片。
func (b *BlendEquation) BlendRect(plan BlendPlan, src, dst []Pixel) ([]Pixel, error) {
	return nil, errNotImplemented
}

// PlanEqual 判断两个计划的指纹与字段是否一致。
func (b *BlendEquation) PlanEqual(a, b2 BlendPlan) bool {
	return false
}

// CacheStats 返回缓存大小与命中计数。
func (b *BlendEquation) CacheStats() CacheStats {
	return CacheStats{}
}

// ResetCache 清空计划缓存。
func (b *BlendEquation) ResetCache() {}

// Snapshot 输出可恢复的缓存快照。
func (b *BlendEquation) Snapshot() (BlendState, error) {
	return BlendState{}, errNotImplemented
}

// Restore 从快照恢复缓存配置与条目。
func (b *BlendEquation) Restore(st BlendState) error {
	return errNotImplemented
}
