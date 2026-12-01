package task

import (
	"errors"
	"math"
	"sync"
)

var (
	// ErrInvalidInput 表示配置或参数不符合约定。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDuplicateLayer 表示层名已经存在。
	ErrDuplicateLayer = errors.New("duplicate layer")
	// ErrUnknownLayer 表示层名没有登记。
	ErrUnknownLayer = errors.New("unknown layer")
	// ErrNoBaseLayer 表示还没有基础层就添加叠加层。
	ErrNoBaseLayer = errors.New("no base layer")
	// ErrDuplicateBase 表示基础层已经存在。
	ErrDuplicateBase = errors.New("duplicate base layer")
	// ErrInvalidKind 表示层类型或叠加方式不合法。
	ErrInvalidKind = errors.New("invalid layer kind")
	// ErrBadKeyframes 表示键帧时间乱序或越界。
	ErrBadKeyframes = errors.New("bad keyframes")
	// ErrInvalidWeight 表示权重不在合法区间。
	ErrInvalidWeight = errors.New("invalid weight")
	// ErrMaskOnBase 表示试图给基础层设置遮罩。
	ErrMaskOnBase = errors.New("mask on base layer")
	// ErrBaseRequired 表示删除基础层时还有叠加层依赖它。
	ErrBaseRequired = errors.New("base layer required")
	// ErrInvalidState 表示快照版本或内容不合法。
	ErrInvalidState = errors.New("invalid state")
)

// Channel 是一根骨骼的四个通道值。
type Channel struct {
	X float64
	Y float64
	Z float64
	W float64
}

// Pose 是骨骼名到通道值的映射。
type Pose map[string]Channel

// BoneKey 是一根骨骼在某个时刻的键帧值。
type BoneKey struct {
	Bone  string
	Time  int64
	Value Channel
}

// LayerSpec 描述一层动画的来源方式与键帧。
type LayerSpec struct {
	Kind   string
	Op     string
	Weight float64
	Keys   []BoneKey
}

// AnimConfig 是混合器的循环与通道配置。
type AnimConfig struct {
	LoopMillis int64
	ChannelMin float64
	ChannelMax float64
}

// LayerInfo 是层在快照里的可恢复描述。
type LayerInfo struct {
	Name   string
	Spec   LayerSpec
	Weight float64
	Mask   []string
}

// AnimStats 是混合器的计数视图。
type AnimStats struct {
	Layers  int
	Samples int
	Bones   int
}

// AnimState 是混合器的快照结构。
type AnimState struct {
	Version int
	Layers  []LayerInfo
	Base    Pose
}

// snapshotVersion 是 AnimState 当前支持的快照版本。
const snapshotVersion = 1

// AnimLayer 把基础层与叠加层合成为骨骼姿态。
type AnimLayer struct {
	cfg AnimConfig

	mu sync.Mutex

	// order 保存层的加入顺序；层顺序是合成结果的一部分，不按名称或权重重排。
	order []*animLayer
	// byName 按层名索引已登记的层，用于重名与未知层判定。
	byName map[string]*animLayer
	// base 指向唯一的基础层；尚无基础层时为 nil。
	base *animLayer

	// samples 记录成功完成的采样次数。
	samples int
}

// animLayer 是单个层的运行时状态。
type animLayer struct {
	name   string
	spec   LayerSpec
	weight float64

	// boneOrder 是键轨中骨骼名首次出现的顺序。
	boneOrder []string
	// tracks 按骨骼名分组的键帧，组内时间严格递增。
	tracks map[string][]BoneKey

	// mask 是去重并保留原顺序的掩码；maskConfigured 区分“从未设置”与“显式置空”。
	mask           []string
	maskConfigured bool
}

// NewAnimLayer 用给定配置建立混合器。
func NewAnimLayer(cfg AnimConfig) *AnimLayer {
	return &AnimLayer{
		cfg:    cfg,
		byName: make(map[string]*animLayer),
	}
}

// configUsable 报告循环时长与通道区间是否满足约定（时长为正、上限严格大于下限）。
func configUsable(cfg AnimConfig) bool {
	return cfg.LoopMillis > 0 && cfg.ChannelMax > cfg.ChannelMin
}

// weightUsable 报告权重是否落在 [0,1]；NaN 视为非法。
func weightUsable(w float64) bool {
	return !math.IsNaN(w) && w >= 0 && w <= 1
}

// groupKeyframes 校验并按骨骼分组键帧：同一骨骼的时间必须严格递增，
// 且每个键帧时间都落在闭区间 [0, LoopMillis] 内。
func groupKeyframes(keys []BoneKey, loopMillis int64) ([]string, map[string][]BoneKey, error) {
	boneOrder := make([]string, 0)
	tracks := make(map[string][]BoneKey)
	for _, key := range keys {
		if key.Time < 0 || key.Time > loopMillis {
			return nil, nil, ErrBadKeyframes
		}
		track, exists := tracks[key.Bone]
		if !exists {
			boneOrder = append(boneOrder, key.Bone)
		} else if key.Time <= track[len(track)-1].Time {
			return nil, nil, ErrBadKeyframes
		}
		tracks[key.Bone] = append(track, key)
	}
	return boneOrder, tracks, nil
}

// dedupMask 对掩码骨骼名去重，并保留首次出现的顺序。
func dedupMask(bones []string) []string {
	mask := make([]string, 0, len(bones))
	seen := make(map[string]struct{}, len(bones))
	for _, bone := range bones {
		if _, ok := seen[bone]; ok {
			continue
		}
		seen[bone] = struct{}{}
		mask = append(mask, bone)
	}
	return mask
}

// clampChannel 把单个通道钳制到 [min,max]；区间内的值原样返回，避免引入漂移。
func clampChannel(value, min, max float64) float64 {
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}

// lerpChannel 在两个通道值之间做线性插值。
func lerpChannel(from, to Channel, u float64) Channel {
	return Channel{
		X: from.X + (to.X-from.X)*u,
		Y: from.Y + (to.Y-from.Y)*u,
		Z: from.Z + (to.Z-from.Z)*u,
		W: from.W + (to.W-from.W)*u,
	}
}

// sampleTrack 在循环轨道上采样一根骨骼。p 是已按循环时长取模的相位，
// loop 是循环时长。最后一个键帧到循环末尾的弧段跨过循环点，
// 与时间零点一侧的第一个键帧沿循环弧插值，而不是停在末帧。
func sampleTrack(track []BoneKey, p, loop int64) Channel {
	if len(track) == 1 {
		return track[0].Value
	}
	for i := range track {
		if track[i].Time == p {
			return track[i].Value
		}
	}

	first := track[0]
	last := track[len(track)-1]

	for i := 0; i+1 < len(track); i++ {
		t0 := track[i].Time
		t1 := track[i+1].Time
		if t0 < p && p < t1 {
			u := float64(p-t0) / float64(t1-t0)
			return lerpChannel(track[i].Value, track[i+1].Value, u)
		}
	}

	// 循环环绕弧：末帧 -> 循环点 -> 零点一侧首帧。
	wrapLength := (loop - last.Time) + first.Time
	if wrapLength <= 0 {
		return last.Value
	}
	var arc int64
	if p < first.Time {
		// 相位在零点与首帧之间：弧长 = 末帧到循环末尾 + 零点到当前相位。
		arc = (loop - last.Time) + p
	} else {
		// 相位在末帧与循环末尾之间：弧长 = 当前相位到末帧的距离。
		arc = p - last.Time
	}
	u := float64(arc) / float64(wrapLength)
	return lerpChannel(last.Value, first.Value, u)
}

// AddLayer 加入基础层或叠加层。
func (a *AnimLayer) AddLayer(name string, spec LayerSpec) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if name == "" {
		return ErrInvalidInput
	}
	if _, exists := a.byName[name]; exists {
		return ErrDuplicateLayer
	}
	if spec.Kind != "base" && spec.Kind != "add" {
		return ErrInvalidKind
	}
	if spec.Kind == "add" && spec.Op != "add" && spec.Op != "override" {
		return ErrInvalidKind
	}
	if !weightUsable(spec.Weight) {
		return ErrInvalidWeight
	}
	boneOrder, tracks, err := groupKeyframes(spec.Keys, a.cfg.LoopMillis)
	if err != nil {
		return err
	}
	if spec.Kind == "base" {
		if a.base != nil {
			return ErrDuplicateBase
		}
	} else if a.base == nil {
		return ErrNoBaseLayer
	}

	layer := &animLayer{
		name:      name,
		spec:      spec,
		weight:    spec.Weight,
		boneOrder: boneOrder,
		tracks:    tracks,
	}
	layer.spec.Keys = append([]BoneKey(nil), spec.Keys...)

	a.order = append(a.order, layer)
	a.byName[name] = layer
	if spec.Kind == "base" {
		a.base = layer
	}
	return nil
}

// RemoveLayer 移除指定层；删除基础层时若仍有叠加层则拒绝。
func (a *AnimLayer) RemoveLayer(name string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	layer, exists := a.byName[name]
	if !exists {
		return ErrUnknownLayer
	}
	if layer.spec.Kind == "base" && len(a.order) > 1 {
		return ErrBaseRequired
	}

	for i, current := range a.order {
		if current == layer {
			a.order = append(a.order[:i], a.order[i+1:]...)
			break
		}
	}
	delete(a.byName, name)
	if layer == a.base {
		a.base = nil
	}
	return nil
}

// SetWeight 调整指定层的当前权重，权重必须在 [0,1] 内。
func (a *AnimLayer) SetWeight(name string, w float64) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	layer, exists := a.byName[name]
	if !exists {
		return ErrUnknownLayer
	}
	if !weightUsable(w) {
		return ErrInvalidWeight
	}
	layer.weight = w
	return nil
}

// SetMask 设置叠加层作用的骨骼列表；名称去重并保留原顺序，空列表表示不改动任何骨骼。
func (a *AnimLayer) SetMask(name string, bones []string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	layer, exists := a.byName[name]
	if !exists {
		return ErrUnknownLayer
	}
	if layer.spec.Kind == "base" {
		return ErrMaskOnBase
	}

	mask := dedupMask(bones)
	layer.mask = mask
	layer.maskConfigured = true
	return nil
}

// basePoseLocked 返回基础层在时间零点的姿态；调用方必须持有锁。
func (a *AnimLayer) basePoseLocked() Pose {
	pose := make(Pose)
	if a.base == nil || !configUsable(a.cfg) {
		return pose
	}
	for _, bone := range a.base.boneOrder {
		pose[bone] = sampleTrack(a.base.tracks[bone], 0, a.cfg.LoopMillis)
	}
	return pose
}

// Sample 从传入的绑定姿态出发，按加入顺序合成基础层与全部叠加层，
// 最后对每个通道统一钳制一次。
func (a *AnimLayer) Sample(pose Pose, now int64) (Pose, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !configUsable(a.cfg) {
		return nil, ErrInvalidInput
	}
	if now < 0 {
		return nil, ErrInvalidInput
	}
	if a.base == nil {
		return nil, ErrNoBaseLayer
	}

	result := make(Pose, len(pose))
	for bone, value := range pose {
		result[bone] = value
	}

	phase := now % a.cfg.LoopMillis
	loop := a.cfg.LoopMillis

	// 基础层覆盖自己有键帧的骨骼；没有键帧的骨骼保持绑定值。
	for _, bone := range a.base.boneOrder {
		result[bone] = sampleTrack(a.base.tracks[bone], phase, loop)
	}

	// 叠加层按加入顺序处理，后一层读取前一层的结果。
	for _, layer := range a.order {
		if layer.spec.Kind == "base" {
			continue
		}

		bones := layer.boneOrder
		if layer.maskConfigured {
			bones = layer.mask
		}

		for _, bone := range bones {
			track, ok := layer.tracks[bone]
			if !ok {
				// 该层没有这根骨骼的键轨：掩码外/无键骨骼直接沿用前一层结果。
				continue
			}
			key := sampleTrack(track, phase, loop)
			previous := result[bone]

			var mixed Channel
			if layer.spec.Op == "override" {
				keep := 1 - layer.weight
				mixed = Channel{
					X: previous.X*keep + layer.weight*key.X,
					Y: previous.Y*keep + layer.weight*key.Y,
					Z: previous.Z*keep + layer.weight*key.Z,
					W: previous.W*keep + layer.weight*key.W,
				}
			} else {
				mixed = Channel{
					X: previous.X + layer.weight*key.X,
					Y: previous.Y + layer.weight*key.Y,
					Z: previous.Z + layer.weight*key.Z,
					W: previous.W + layer.weight*key.W,
				}
			}
			result[bone] = mixed
		}
	}

	// 所有层累加/混合完成后，每个通道只统一钳制一次。
	for bone, value := range result {
		result[bone] = Channel{
			X: clampChannel(value.X, a.cfg.ChannelMin, a.cfg.ChannelMax),
			Y: clampChannel(value.Y, a.cfg.ChannelMin, a.cfg.ChannelMax),
			Z: clampChannel(value.Z, a.cfg.ChannelMin, a.cfg.ChannelMax),
			W: clampChannel(value.W, a.cfg.ChannelMin, a.cfg.ChannelMax),
		}
	}

	a.samples++
	return result, nil
}

// BasePose 返回基础层在时间零点的姿态（含循环回绕插值）。
func (a *AnimLayer) BasePose() Pose {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.basePoseLocked()
}

// Snapshot 输出版本号、层顺序、每层规格、当前权重与去重掩码。
func (a *AnimLayer) Snapshot() (AnimState, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !configUsable(a.cfg) {
		return AnimState{}, ErrInvalidInput
	}

	state := AnimState{
		Version: snapshotVersion,
		Layers:  make([]LayerInfo, 0, len(a.order)),
		Base:    a.basePoseLocked(),
	}
	for _, layer := range a.order {
		spec := layer.spec
		spec.Keys = append([]BoneKey(nil), layer.spec.Keys...)

		var mask []string
		if layer.mask != nil {
			mask = make([]string, len(layer.mask))
			copy(mask, layer.mask)
		}

		state.Layers = append(state.Layers, LayerInfo{
			Name:   layer.name,
			Spec:   spec,
			Weight: layer.weight,
			Mask:   mask,
		})
	}
	return state, nil
}

// Restore 只接受版本一快照；内容校验全部通过后才原子替换层表，
// 版本不符或内容非法返回 ErrInvalidState 且不改动当前实例。
func (a *AnimLayer) Restore(state AnimState) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if state.Version != snapshotVersion {
		return ErrInvalidState
	}

	layers := make([]*animLayer, 0, len(state.Layers))
	byName := make(map[string]*animLayer, len(state.Layers))
	var base *animLayer

	for _, info := range state.Layers {
		if info.Name == "" {
			return ErrInvalidState
		}
		if _, exists := byName[info.Name]; exists {
			return ErrInvalidState
		}
		if info.Spec.Kind != "base" && info.Spec.Kind != "add" {
			return ErrInvalidState
		}
		if info.Spec.Kind == "add" && info.Spec.Op != "add" && info.Spec.Op != "override" {
			return ErrInvalidState
		}
		if !weightUsable(info.Weight) {
			return ErrInvalidState
		}
		boneOrder, tracks, err := groupKeyframes(info.Spec.Keys, a.cfg.LoopMillis)
		if err != nil {
			return ErrInvalidState
		}
		if info.Spec.Kind == "base" {
			if base != nil {
				return ErrInvalidState
			}
		} else if base == nil {
			// 层顺序是状态的一部分：第一个层必须是基础层。
			return ErrInvalidState
		}

		var mask []string
		maskConfigured := false
		if info.Mask != nil {
			mask = dedupMask(info.Mask)
			maskConfigured = true
		}
		if info.Spec.Kind == "base" && len(mask) > 0 {
			return ErrInvalidState
		}

		spec := info.Spec
		spec.Keys = append([]BoneKey(nil), info.Spec.Keys...)
		layer := &animLayer{
			name:           info.Name,
			spec:           spec,
			weight:         info.Weight,
			boneOrder:      boneOrder,
			tracks:         tracks,
			mask:           mask,
			maskConfigured: maskConfigured,
		}
		layers = append(layers, layer)
		byName[info.Name] = layer
		if info.Spec.Kind == "base" {
			base = layer
		}
	}

	a.order = layers
	a.byName = byName
	a.base = base
	a.samples = 0
	return nil
}

// Stats 返回层数、成功采样次数与基础层键轨覆盖的骨骼数。
func (a *AnimLayer) Stats() AnimStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	stats := AnimStats{
		Layers:  len(a.order),
		Samples: a.samples,
	}
	if a.base != nil {
		stats.Bones = len(a.base.boneOrder)
	}
	return stats
}
