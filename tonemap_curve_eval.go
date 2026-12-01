package task

import (
	"errors"
	"math"
	"sync"
)

var (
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
	if cfg.Operator == "" {
		cfg.Operator = "filmic"
	}
	if cfg.Exposure == 0 {
		cfg.Exposure = 1
	}
	if cfg.WhitePoint == 0 {
		cfg.WhitePoint = 4
	}
	return &ToneCurve{cfg: cfg}
}

// SetOperator 切换映射算子。
func (t *ToneCurve) SetOperator(name string) error {
	if name != "filmic" {
		return ErrUnknownOperator
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	t.cfg.Operator = name
	return nil
}

// Operator 返回当前算子名。
func (t *ToneCurve) Operator() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cfg.Operator
}

// SetExposure 设置曝光倍数。
func (t *ToneCurve) SetExposure(e float64) error {
	if !isFinite(e) || e <= 0 {
		return ErrInvalidExposure
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	t.cfg.Exposure = e
	return nil
}

// Exposure 返回当前曝光倍数。
func (t *ToneCurve) Exposure() float64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cfg.Exposure
}

// SetWhitePoint 设置白点。
func (t *ToneCurve) SetWhitePoint(w float64) error {
	if !isFinite(w) || w <= 1 {
		return ErrInvalidWhitePoint
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	t.cfg.WhitePoint = w
	return nil
}

// WhitePoint 返回当前白点。
func (t *ToneCurve) WhitePoint() float64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cfg.WhitePoint
}

// Map 映射一个颜色。
func (t *ToneCurve) Map(r, g, b float64) (Vec3, error) {
	if math.IsNaN(r) || math.IsNaN(g) || math.IsNaN(b) {
		t.mu.Lock()
		t.stats.Rejected++
		t.mu.Unlock()
		return Vec3{}, ErrNaNInput
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	out, clamped := mapVec(Vec3{R: r, G: g, B: b}, t.cfg)
	t.stats.Mapped++
	t.stats.Clamped += clamped
	return out, nil
}

// MapBatch 映射一批颜色。
func (t *ToneCurve) MapBatch(in []Vec3) ([]Vec3, error) {
	if len(in) == 0 {
		return []Vec3{}, nil
	}

	for _, v := range in {
		if math.IsNaN(v.R) || math.IsNaN(v.G) || math.IsNaN(v.B) {
			t.mu.Lock()
			t.stats.Rejected++
			t.mu.Unlock()
			return nil, ErrNaNInput
		}
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	out := make([]Vec3, len(in))
	clamped := 0
	for i, v := range in {
		var n int
		out[i], n = mapVec(v, t.cfg)
		clamped += n
	}
	t.stats.Mapped += len(in)
	t.stats.Clamped += clamped
	return out, nil
}

// IsMonotonic 检查曲线在取样区间内是否不递减。
func (t *ToneCurve) IsMonotonic(samples int) bool {
	if samples < 2 {
		return false
	}

	t.mu.Lock()
	cfg := t.cfg
	t.mu.Unlock()

	end := 4 * cfg.WhitePoint
	step := end / float64(samples-1)
	prev := applyCurve(0, cfg)
	for i := 1; i < samples; i++ {
		x := step * float64(i)
		if i == samples-1 {
			x = end
		}
		cur := applyCurve(x*cfg.Exposure, cfg)
		if math.IsNaN(cur) || cur < prev-1e-12 {
			return false
		}
		prev = cur
	}
	return true
}

// Stats 返回累计统计。
func (t *ToneCurve) Stats() CurveStats {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.stats
}

// Reset 清空统计。
func (t *ToneCurve) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stats = CurveStats{}
}

// Snapshot 导出配置快照。
func (t *ToneCurve) Snapshot() CurveSnapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	return CurveSnapshot{
		Version:    1,
		Operator:   t.cfg.Operator,
		Exposure:   t.cfg.Exposure,
		WhitePoint: t.cfg.WhitePoint,
	}
}

// Restore 从快照恢复配置。
func (t *ToneCurve) Restore(s CurveSnapshot) error {
	if s.Version != 1 ||
		s.Operator != "filmic" ||
		!isFinite(s.Exposure) || s.Exposure <= 0 ||
		!isFinite(s.WhitePoint) || s.WhitePoint <= 1 {
		return ErrInvalidSnapshot
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	t.cfg = CurveConfig{
		Operator:   s.Operator,
		Exposure:   s.Exposure,
		WhitePoint: s.WhitePoint,
	}
	return nil
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func mapVec(v Vec3, cfg CurveConfig) (Vec3, int) {
	var out Vec3
	clamped := 0
	out.R, clamped = mapComponent(v.R, cfg, clamped)
	out.G, clamped = mapComponent(v.G, cfg, clamped)
	out.B, clamped = mapComponent(v.B, cfg, clamped)
	return out, clamped
}

func mapComponent(x float64, cfg CurveConfig, clamped int) (float64, int) {
	if x < 0 {
		x = 0
		clamped++
	}

	y := applyCurve(x*cfg.Exposure, cfg)
	if y == 0 {
		y = 0
	}
	return y, clamped
}

func applyCurve(x float64, cfg CurveConfig) float64 {
	const knee = 0.25
	const shoulder = 0.75

	if math.IsInf(x, 1) {
		return 1
	}
	if x <= knee {
		return x
	}

	w := cfg.WhitePoint
	d := w - knee
	s := d * (shoulder - knee) / (d - (shoulder - knee))
	if x <= w {
		return knee + (x-knee)/(1+(x-knee)/s)
	}

	t := w / 2
	return shoulder + (shoulder-knee)*(x-w)/((x-w)+t)
}
