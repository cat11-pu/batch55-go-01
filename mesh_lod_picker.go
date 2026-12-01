package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrNoLods 表示还没有登记任何 LOD 级。
	ErrNoLods = errors.New("no lod levels")
	// ErrInvalidLod 表示级列表为空、误差为负或误差不单调。
	ErrInvalidLod = errors.New("invalid lod level")
	// ErrInvalidCamera 表示相机参数不可用。
	ErrInvalidCamera = errors.New("invalid camera")
	// ErrInvalidLevel 表示级别索引超出范围。
	ErrInvalidLevel = errors.New("invalid level")
	// ErrInvalidHysteresis 表示滞回带取值不合法。
	ErrInvalidHysteresis = errors.New("invalid hysteresis")
	// ErrInvalidSnapshot 表示快照版本或字段不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// LodLevel 是一级的几何误差，单位与世界坐标一致。
type LodLevel struct {
	Error float64
}

// Camera 描述一次选级使用的视点。
type Camera struct {
	Position [3]float64
	FOVY     float64
	Viewport int
}

// LodConfig 是选级的阈值配置，非正值取默认。
type LodConfig struct {
	MaxErrorPixels float64
	MinDistance    float64
	UpBand         float64
	DownBand       float64
}

// LodStats 记录累计统计。
type LodStats struct {
	Selects  int
	Switches int
	Forced   int
	Clamped  int
}

// ViewState 是一个网格上次选级的结果。
type ViewState struct {
	Level       int
	ScreenError float64
	Has         bool
}

// LodSnapshot 是选级器的完整快照。
type LodSnapshot struct {
	Version        int
	Camera         Camera
	Levels         []LodLevel
	MaxErrorPixels float64
	MinDistance    float64
	UpBand         float64
	DownBand       float64
	States         map[string]ViewState
	Stats          LodStats
}

// LodChoice 保存级表、相机与每个网格的当前级。
type LodChoice struct {
	mu       sync.Mutex
	camera   Camera
	levels   []LodLevel
	maxError float64
	minDist  float64
	upBand   float64
	downBand float64
	states   map[string]ViewState
	stats    LodStats
}

// NewLodChoice 用给定配置构造选级器。
func NewLodChoice(cfg LodConfig) *LodChoice {
	return &LodChoice{}
}

// SetLods 登记各级几何误差。
func (l *LodChoice) SetLods(levels []LodLevel) error { return errNotImplemented }

// Lods 返回当前级表。
func (l *LodChoice) Lods() []LodLevel { return nil }

// SetCamera 设置选级使用的视点。
func (l *LodChoice) SetCamera(cam Camera) error { return errNotImplemented }

// Camera 返回当前视点。
func (l *LodChoice) Camera() Camera { return Camera{} }

// Select 为一个网格挑选 LOD 级。
func (l *LodChoice) Select(meshID string, center [3]float64, radius float64) (int, error) {
	return 0, errNotImplemented
}

// Current 返回一个网格上次选出的级。
func (l *LodChoice) Current(meshID string) (int, bool) { return 0, false }

// ForceLevel 直接指定一个网格的当前级。
func (l *LodChoice) ForceLevel(meshID string, level int) error { return errNotImplemented }

// SetHysteresis 设置上浮带与下浮带。
func (l *LodChoice) SetHysteresis(up, down float64) error { return errNotImplemented }

// Hysteresis 返回当前上浮带与下浮带。
func (l *LodChoice) Hysteresis() (float64, float64) { return 0, 0 }

// Stats 返回累计统计。
func (l *LodChoice) Stats() LodStats { return LodStats{} }

// Snapshot 返回选级器的完整快照。
func (l *LodChoice) Snapshot() LodSnapshot { return LodSnapshot{} }

// Restore 用快照替换当前状态。
func (l *LodChoice) Restore(snap LodSnapshot) error { return errNotImplemented }

// Reset 清空每个网格的当前级与统计。
func (l *LodChoice) Reset() {}
