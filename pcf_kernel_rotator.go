package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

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
	return &PcfKernel{limit: cfg.BiasLimit, kernel: cfg.Kernel}
}

// SetShadowMap 设置阴影贴图边长与深度数据。
func (k *PcfKernel) SetShadowMap(size int, depths []float64) error {
	return errNotImplemented
}

// Size 返回阴影贴图边长。
func (k *PcfKernel) Size() int { return 0 }

// SetKernel 替换采样集。
func (k *PcfKernel) SetKernel(kernel []Vec2) error { return errNotImplemented }

// KernelSize 返回当前采样集大小。
func (k *PcfKernel) KernelSize() int { return 0 }

// RotateAt 返回像素对应的旋转角。
func (k *PcfKernel) RotateAt(x, y int) float64 { return 0 }

// DepthBias 返回给定入射角下的深度偏置。
func (k *PcfKernel) DepthBias(nDotL float64) float64 { return 0 }

// SetBiasLimit 设置深度偏置上限。
func (k *PcfKernel) SetBiasLimit(v float64) error { return errNotImplemented }

// BiasLimit 返回当前深度偏置上限。
func (k *PcfKernel) BiasLimit() float64 { return 0 }

// Sample 返回第 i 个采样点的 uv 与深度。
func (k *PcfKernel) Sample(x, y, i int) (SampleInfo, error) {
	return SampleInfo{}, errNotImplemented
}

// Visibility 返回像素的软阴影可见度。
func (k *PcfKernel) Visibility(x, y int, fragDepth, nDotL float64) (float64, error) {
	return 0, errNotImplemented
}

// Stats 返回累计统计。
func (k *PcfKernel) Stats() PcfStats { return PcfStats{} }

// Reset 清空统计。
func (k *PcfKernel) Reset() {}
