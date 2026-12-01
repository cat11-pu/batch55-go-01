package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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

// AnimLayer 把基础层与叠加层合成为骨骼姿态。
type AnimLayer struct {
	cfg AnimConfig
}

// NewAnimLayer 用给定配置建立混合器。
func NewAnimLayer(cfg AnimConfig) *AnimLayer {
	return &AnimLayer{cfg: cfg}
}

// AddLayer 加入基础层或叠加层。
func (a *AnimLayer) AddLayer(name string, spec LayerSpec) error {
	return errNotImplemented
}

// RemoveLayer 移除指定层。
func (a *AnimLayer) RemoveLayer(name string) error {
	return errNotImplemented
}

// SetWeight 调整指定层的权重。
func (a *AnimLayer) SetWeight(name string, w float64) error {
	return errNotImplemented
}

// SetMask 设置叠加层作用的骨骼列表。
func (a *AnimLayer) SetMask(name string, bones []string) error {
	return errNotImplemented
}

// Sample 在给定时刻把全部层合成到绑定姿态上。
func (a *AnimLayer) Sample(pose Pose, now int64) (Pose, error) {
	return nil, errNotImplemented
}

// BasePose 返回基础层在时间零点的姿态。
func (a *AnimLayer) BasePose() Pose {
	return nil
}

// Snapshot 输出可跨进程恢复的层与姿态快照。
func (a *AnimLayer) Snapshot() (AnimState, error) {
	return AnimState{}, errNotImplemented
}

// Restore 从快照恢复层表与基础姿态。
func (a *AnimLayer) Restore(st AnimState) error {
	return errNotImplemented
}

// Stats 返回层数、采样次数与骨骼数。
func (a *AnimLayer) Stats() AnimStats {
	return AnimStats{}
}
