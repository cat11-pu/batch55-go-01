package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidExposure 表示曝光不是正的有限值。
	ErrInvalidExposure = errors.New("invalid exposure")
	// ErrInvalidWhitePoint 表示白点没有大于 1。
	ErrInvalidWhitePoint = errors.New("invalid white point")
	// ErrUnknownOperator 表示算子名字不在支持范围。
	ErrUnknownOperator = errors.New("unknown operator")
	// ErrNaNInput 表示输入分量出现 NaN。
	ErrNaNInput = errors.New("nan input")
	// ErrInvalidSnapshot 表示快照版本或字段不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// Vec3 是一个三分量线性颜色。
type Vec3 struct {
	R, G, B float64
}

// CurveConfig 保存色调映射的初始配置。
type CurveConfig struct {
	Operator   string
	Exposure   float64
	WhitePoint float64
}

// CurveStats 记录映射调用与钳制次数。
type CurveStats struct {
	Mapped   int
	Clamped  int
	Rejected int
}

// CurveSnapshot 是配置快照。
type CurveSnapshot struct {
	Version    int
	Operator   string
	Exposure   float64
	WhitePoint float64
}

// ToneCurve 按曝光与三段曲线映射颜色。
type ToneCurve struct {
	mu    sync.Mutex
	cfg   CurveConfig
	stats CurveStats
}

// NewToneCurve 用给定配置构造映射器。
func NewToneCurve(cfg CurveConfig) *ToneCurve {
	return &ToneCurve{cfg: cfg}
}

// SetOperator 切换映射算子。
func (t *ToneCurve) SetOperator(name string) error { return errNotImplemented }

// Operator 返回当前算子名。
func (t *ToneCurve) Operator() string { return "" }

// SetExposure 设置曝光倍数。
func (t *ToneCurve) SetExposure(e float64) error { return errNotImplemented }

// Exposure 返回当前曝光倍数。
func (t *ToneCurve) Exposure() float64 { return 0 }

// SetWhitePoint 设置白点。
func (t *ToneCurve) SetWhitePoint(w float64) error { return errNotImplemented }

// WhitePoint 返回当前白点。
func (t *ToneCurve) WhitePoint() float64 { return 0 }

// Map 映射一个颜色。
func (t *ToneCurve) Map(r, g, b float64) (Vec3, error) { return Vec3{}, errNotImplemented }

// MapBatch 映射一批颜色。
func (t *ToneCurve) MapBatch(in []Vec3) ([]Vec3, error) { return nil, errNotImplemented }

// IsMonotonic 检查曲线在取样区间内是否不递减。
func (t *ToneCurve) IsMonotonic(samples int) bool { return false }

// Stats 返回累计统计。
func (t *ToneCurve) Stats() CurveStats { return CurveStats{} }

// Reset 清空统计。
func (t *ToneCurve) Reset() {}

// Snapshot 导出配置快照。
func (t *ToneCurve) Snapshot() CurveSnapshot { return CurveSnapshot{} }

// Restore 从快照恢复配置。
func (t *ToneCurve) Restore(s CurveSnapshot) error { return errNotImplemented }
