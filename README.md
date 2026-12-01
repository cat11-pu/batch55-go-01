美术总监把受击动画叠到跑步循环上做验收，同一帧里角色的左臂抖了三下、右腿却像被冻住；把角色换成另一套骨骼命名后，抖动的位置又整体漂开。定位下来问题集中在一套分层动画混合器上，路径是 gsb/batch55-go-gfx-06 的 anim_layer_mixer.go，包名 task，核心类型 AnimLayer，负责把基础层与若干叠加层依次合成为一套骨骼姿态，并处理循环回绕。

骨骼值用 X、Y、Z、W 四个通道表示，姿态是骨骼名到通道值的映射。构造入口是 NewAnimLayer(cfg AnimConfig) *AnimLayer，配置里带循环时长 LoopMillis、通道下限 ChannelMin 与上限 ChannelMax。层的增删与调整走 AddLayer(name string, spec LayerSpec) error、RemoveLayer(name string) error、SetWeight(name string, w float64) error、SetMask(name string, bones []string) error；采样与状态走 Sample(pose Pose, now int64) (Pose, error)、BasePose() Pose、Snapshot() (AnimState, error)、Restore(st AnimState) error；计数走 Stats() AnimStats。

需要落地的行为：
1. 构造时保存循环时长与通道上下限；时长不大于零、上限不大于下限时，采样与快照返回 ErrInvalidInput，不返回半成品姿态。
2. AddLayer 的名称不能为空，重名返回 ErrDuplicateLayer、空名返回 ErrInvalidInput；Kind 只能是 base 或 add，叠加层的 Op 只能是 add 或 override，其余返回 ErrInvalidKind。
3. 第一个加入的层必须是 base，基础层之前加叠加层返回 ErrNoBaseLayer，第二个基础层返回 ErrDuplicateBase；同一骨骼的键帧时间必须严格递增且落在零到循环时长之间，违规返回 ErrBadKeyframes。
4. SetWeight 只接受零到一之间的权重，越界返回 ErrInvalidWeight，层名不存在返回 ErrUnknownLayer；RemoveLayer 删除基础层时若还有叠加层，返回 ErrBaseRequired。
5. SetMask 只能用在叠加层，作用在基础层返回 ErrMaskOnBase；掩码内骨骼名去重后保留原顺序，传空列表表示该层不再改动任何骨骼。
6. Sample 从传入的绑定姿态出发，基础层按自己的键帧覆盖它涉及的骨骼，基础层没有键帧的骨骼保持绑定值；现在时刻为负返回 ErrInvalidInput，超过循环时长按取模折算。
7. 叠加层按加入顺序处理，后一层读前一层的结果；add 方式是前一层值加上权重乘以键值，override 方式是前一层值乘以一减权重再加上权重乘以键值。
8. 叠加层只处理掩码里的骨骼，掩码外的骨骼直接沿用前一层的结果，不做零权重插值，也不引入浮点漂移。
9. 所有层处理完以后，每个通道只统一钳制一次到通道上下限，不能每层各自钳制后再累加。
10. 循环采样时，最后一个键帧到循环末尾这一段要跨过循环点，与时间零点一侧的第一个键帧插值，不能直接停在末帧。
11. BasePose 返回基础层在时间零点的姿态；Snapshot 输出版本号、层顺序、每层的规格与权重掩码，Restore 只接受版本一，版本不符返回 ErrInvalidState。

硬约束：同一实例上的添加、删除、改权重、改掩码与采样互斥，一次采样期间不允许层表被改动；快照要能跨进程恢复出相同的层顺序、权重与掩码，恢复后的采样结果与快照前逐通道相等；层顺序是结果的一部分，不允许按层名或权重重新排列。

自查以 go test ./... 的 15 条用例全部通过为准，不得改动或跳过用例，也不得按固定输入写死。

交付物是一份分层合成对账表：遮罩外骨骼在叠加前后的逐通道值、两层累加与逐层钳制的通道差、循环末段三个时刻的插值值，以及一次快照恢复前后的层顺序与权重。
