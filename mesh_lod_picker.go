package task

import (
	"errors"
	"math"
	"sync"
)

var (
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

const (
	// lodSnapshotVersion 是 Snapshot 写出、Restore 唯一接受的版本。
	lodSnapshotVersion = 1

	// defaultMaxErrorPixels 是未配置像素预算时的默认预算（1 像素）。
	defaultMaxErrorPixels = 1.0
	// defaultMinDistance 是包围球最近点距离非正时钳到的最小正值。
	defaultMinDistance = 1e-6
	// defaultUpBand 是默认上浮带：误差高出预算 12% 才回到更细一级。
	defaultUpBand = 0.12
	// defaultDownBand 是默认下浮带：粗一级误差低于预算 3% 才进到更粗一级。
	defaultDownBand = 0.03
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
	mu        sync.Mutex
	cameraSet bool
	camera    Camera
	levels    []LodLevel
	maxError  float64
	minDist   float64
	upBand    float64
	downBand  float64
	states    map[string]ViewState
	stats     LodStats
}

// NewLodChoice 用给定配置构造选级器；非正的阈值字段回落到默认值。
func NewLodChoice(cfg LodConfig) *LodChoice {
	c := &LodChoice{
		maxError: cfg.MaxErrorPixels,
		minDist:  cfg.MinDistance,
		upBand:   cfg.UpBand,
		downBand: cfg.DownBand,
		states:   make(map[string]ViewState),
	}
	if !(c.maxError > 0) {
		c.maxError = defaultMaxErrorPixels
	}
	if !(c.minDist > 0) {
		c.minDist = defaultMinDistance
	}
	if !(c.upBand > 0) {
		c.upBand = defaultUpBand
	}
	if !(c.downBand > 0) {
		c.downBand = defaultDownBand
	}
	return c
}

// cameraValid 校验相机：竖直视场角严格大于 0 且小于 π，视口高度为正。
func cameraValid(cam Camera) bool {
	return cam.FOVY > 0 && cam.FOVY < math.Pi && cam.Viewport > 0
}

// lodTableValid 校验级表：非空、几何误差非负且随下标单调不减（相等允许）。
func lodTableValid(levels []LodLevel) bool {
	if len(levels) == 0 {
		return false
	}
	previous := levels[0].Error
	if previous < 0 {
		return false
	}
	for i := 1; i < len(levels); i++ {
		current := levels[i].Error
		if current < 0 || current < previous {
			return false
		}
		previous = current
	}
	return true
}

// bandValid 校验滞回带落在 [0,1)：负数、1 与大于 1 的值都不接受。
func bandValid(band float64) bool {
	return band >= 0 && band < 1
}

// focalPixels 按 f = 视口高度 / (2 * tan(FOVY/2)) 计算焦距（像素）。
func focalPixels(cam Camera) float64 {
	return float64(cam.Viewport) / (2.0 * math.Tan(cam.FOVY/2.0))
}

// closestDistance 计算相机到包围球最近点的距离（球心距减半径）。
// 结果不是正数时钳到 floor（最小正值），并返回是否发生钳位，
// 保证后续除法不会遇到零或 NaN。
func closestDistance(camPosition, center [3]float64, radius, floor float64) (float64, bool) {
	dx := camPosition[0] - center[0]
	dy := camPosition[1] - center[1]
	dz := camPosition[2] - center[2]
	centerDistance := math.Sqrt(dx*dx + dy*dy + dz*dz)
	distance := centerDistance - radius
	if !(distance > 0) {
		return floor, true
	}
	return distance, false
}

// projectedError 把某一级的几何误差换算成屏幕误差（像素）。
func projectedError(geometryError, focal, distance float64) float64 {
	return geometryError * focal / distance
}

// initialLevel 实现第一次选级：取屏幕误差不超过预算的最大下标；
// 连下标 0 都超预算时停在 0，因为已经没有更细的级可用。
func initialLevel(screenErrors []float64, budget float64) int {
	for i := len(screenErrors) - 1; i >= 0; i-- {
		if screenErrors[i] <= budget {
			return i
		}
	}
	return 0
}

// SetLods 登记级表；空表、负误差或误差随下标下降时返回 ErrInvalidLod，
// 校验失败保留原级表与已有网格状态。
func (l *LodChoice) SetLods(levels []LodLevel) error {
	if !lodTableValid(levels) {
		return ErrInvalidLod
	}
	copied := make([]LodLevel, len(levels))
	copy(copied, levels)

	l.mu.Lock()
	defer l.mu.Unlock()
	l.levels = copied
	return nil
}

// Lods 返回当前级表的副本，调用方修改不影响选级器。
func (l *LodChoice) Lods() []LodLevel {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]LodLevel, len(l.levels))
	copy(out, l.levels)
	return out
}

// SetCamera 设置选级使用的视点；参数非法时返回 ErrInvalidCamera 并保留原相机。
func (l *LodChoice) SetCamera(cam Camera) error {
	if !cameraValid(cam) {
		return ErrInvalidCamera
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.camera = cam
	l.cameraSet = true
	return nil
}

// Camera 返回上次设置的视点；从未设置时返回零值。
func (l *LodChoice) Camera() Camera {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.camera
}

// Select 为一个网格挑选 LOD 级。同一网格的当前级只在互斥锁临界区内读写。
func (l *LodChoice) Select(meshID string, center [3]float64, radius float64) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if !l.cameraSet {
		return 0, ErrInvalidCamera
	}
	if len(l.levels) == 0 {
		return 0, ErrNoLods
	}

	focal := focalPixels(l.camera)
	distance, clamped := closestDistance(l.camera.Position, center, radius, l.minDist)
	if clamped {
		l.stats.Clamped++
	}

	screenErrors := make([]float64, len(l.levels))
	for i, level := range l.levels {
		screenErrors[i] = projectedError(level.Error, focal, distance)
	}

	state, known := l.states[meshID]
	if !known || !state.Has {
		// 第一次选级走纯预算裁决；选出的下标是滞回裁决的不动点，
		// 同一输入连续重复 Select 不会漂移。
		level := initialLevel(screenErrors, l.maxError)
		l.states[meshID] = ViewState{
			Level:       level,
			ScreenError: screenErrors[level],
			Has:         true,
		}
		l.stats.Selects++
		return level, nil
	}

	current := state.Level
	if current < 0 || current >= len(l.levels) {
		// 级表被更短的新表替换后旧下标越界：按当前输入重新首选恢复自洽。
		level := initialLevel(screenErrors, l.maxError)
		l.states[meshID] = ViewState{
			Level:       level,
			ScreenError: screenErrors[level],
			Has:         true,
		}
		l.stats.Selects++
		return level, nil
	}

	upperThreshold := l.maxError * (1.0 + l.upBand)
	lowerThreshold := l.maxError * (1.0 - l.downBand)

	next := current
	switch {
	case current > 0 && screenErrors[current] > upperThreshold:
		// 当前渲染的较粗一级误差高出上浮阈值：退到更细的一级（每次只动一级）。
		next = current - 1
	case current < len(l.levels)-1 && screenErrors[current+1] < lowerThreshold:
		// 相邻更粗一级的屏幕误差已低于下浮阈值：进到更粗的一级（每次只动一级）。
		next = current + 1
	}

	l.stats.Selects++
	if next != current {
		l.stats.Switches++
	}
	l.states[meshID] = ViewState{
		Level:       next,
		ScreenError: screenErrors[next],
		Has:         true,
	}
	return next, nil
}

// Current 返回一个网格上次选出的级与是否存在；未选过返回 false。
func (l *LodChoice) Current(meshID string) (int, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	state, ok := l.states[meshID]
	if !ok || !state.Has {
		return 0, false
	}
	return state.Level, true
}

// ForceLevel 直接写入指定级并计入强制次数；越界返回 ErrInvalidLevel。
func (l *LodChoice) ForceLevel(meshID string, level int) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if level < 0 || level >= len(l.levels) {
		return ErrInvalidLevel
	}
	state := l.states[meshID]
	state.Level = level
	state.Has = true
	l.states[meshID] = state
	l.stats.Forced++
	return nil
}

// SetHysteresis 设置上浮带与下浮带；两个值都必须落在 [0,1)，
// 否则返回 ErrInvalidHysteresis 并保持原值。
func (l *LodChoice) SetHysteresis(upBand, downBand float64) error {
	if !bandValid(upBand) || !bandValid(downBand) {
		return ErrInvalidHysteresis
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.upBand = upBand
	l.downBand = downBand
	return nil
}

// Hysteresis 返回当前的上浮带与下浮带。
func (l *LodChoice) Hysteresis() (float64, float64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.upBand, l.downBand
}

// Stats 返回累计统计的副本。
func (l *LodChoice) Stats() LodStats {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stats
}

// Snapshot 返回选级器的完整快照；级表与状态映射均为深拷贝。
func (l *LodChoice) Snapshot() LodSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()

	levels := make([]LodLevel, len(l.levels))
	copy(levels, l.levels)
	states := make(map[string]ViewState, len(l.states))
	for meshID, state := range l.states {
		states[meshID] = state
	}
	return LodSnapshot{
		Version:        lodSnapshotVersion,
		Camera:         l.camera,
		Levels:         levels,
		MaxErrorPixels: l.maxError,
		MinDistance:    l.minDist,
		UpBand:         l.upBand,
		DownBand:       l.downBand,
		States:         states,
		Stats:          l.stats,
	}
}

// snapshotSelfConsistent 校验快照版本与各字段是否自洽。
func snapshotSelfConsistent(snap LodSnapshot) bool {
	if snap.Version != lodSnapshotVersion {
		return false
	}
	if !cameraValid(snap.Camera) {
		return false
	}
	if !lodTableValid(snap.Levels) {
		return false
	}
	if !(snap.MaxErrorPixels > 0) || !(snap.MinDistance > 0) {
		return false
	}
	if !bandValid(snap.UpBand) || !bandValid(snap.DownBand) {
		return false
	}
	if snap.Stats.Selects < 0 || snap.Stats.Switches < 0 ||
		snap.Stats.Forced < 0 || snap.Stats.Clamped < 0 {
		return false
	}
	levelCount := len(snap.Levels)
	for _, state := range snap.States {
		if !state.Has {
			return false
		}
		if state.Level < 0 || state.Level >= levelCount {
			return false
		}
		if math.IsNaN(state.ScreenError) || state.ScreenError < 0 {
			return false
		}
	}
	return true
}

// Restore 用快照替换当前状态；只接受版本 1 且字段自洽的快照，
// 校验在加锁替换之前完成，被拒绝时当前状态保持不变。
func (l *LodChoice) Restore(snap LodSnapshot) error {
	if !snapshotSelfConsistent(snap) {
		return ErrInvalidSnapshot
	}

	levels := make([]LodLevel, len(snap.Levels))
	copy(levels, snap.Levels)
	states := make(map[string]ViewState, len(snap.States))
	for meshID, state := range snap.States {
		states[meshID] = state
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.camera = snap.Camera
	l.cameraSet = true
	l.levels = levels
	l.maxError = snap.MaxErrorPixels
	l.minDist = snap.MinDistance
	l.upBand = snap.UpBand
	l.downBand = snap.DownBand
	l.states = states
	l.stats = snap.Stats
	return nil
}

// Reset 清空每个网格的当前级与累计统计，保留相机、级表与滞回带。
func (l *LodChoice) Reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.states = make(map[string]ViewState)
	l.stats = LodStats{}
}
