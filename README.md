粒子特效在对局后期开始闪烁，越靠近相机的火星越容易和远山穿插，换一台相机参数不同的机器之后顺序又变了。特效师把发射器调成逐个生成、按序补帧，画面仍然周期性闪一下，像是排序键在近距离上反复落到同一个桶里。范围是 gsb/batch55-go-gfx-18 的 particle_sort_key.go，包名 task，核心类型 SortKeyBatch，负责把相机空间深度量化成桶号，与发射器编号、发射序打包成 32 位键，再块内计数排序、跨块稳定归并。

公开接口：NewSortKeyBatch(cfg CamConfig) *SortKeyBatch；SetCamera(near, far float64) error；Near() float64；Far() float64；BlockSize() int；SetBlockSize(n int) error；Quantize(depth float64) uint32；Pack(emitter, seq, bucket uint32) uint32；Sort(in []Particle) ([]int, error)；Order() []int；KeyAt(i int) (uint32, bool)；Stats() SortStats；Reset()。

需要落地的行为：
1. 构造时 Near 为 0 取 0.1，Far 为 0 取 1000，块大小默认 256，相机参数只由 SetCamera 修改。
2. SetCamera 要求近平面大于 0、远平面大于近平面且两者有限，否则返回 ErrInvalidCamera；成功后 Near 与 Far 立即返回新值。
3. Quantize 按 log(depth/near) 除以 log(far/near) 的比例乘 255 后四舍五入；深度小于等于近平面给 0，大于等于远平面给 255，结果始终落在 0 到 255。
4. Pack 的布局固定为 bucket<<24 加 (emitter&0xff)<<16 加 (seq&0xffff)，高 8 位是桶号，中间 8 位是发射器，低 16 位是发射序，超出的高位直接截断。
5. SetBlockSize 只接受 2 到 4096，越界返回 ErrInvalidBlockSize；块大小只决定分批方式，不改变最终顺序。
6. Sort 接收粒子切片，返回新的下标序列，按 Pack 生成的键升序排列；输入切片的元素顺序与字段都不被改写。
7. 块内对 32 位键做低位优先的稳定计数排序，每次处理一个 8 位数字共四轮；跨块按完整键两两稳定归并，键相等时保留较早块里的元素。
8. 键完全相同的粒子在整个序列里保持输入中的相对顺序，不允许排序把同键粒子重排；同一输入重复 Sort 必须输出完全一致的下标序列。
9. Order 返回上次排序结果的副本，修改返回值不影响内部状态；尚未排序时返回空；KeyAt(i) 返回排序后第 i 个粒子的键，下标越界返回 false。
10. Stats 记录 Particles、Blocks、Emitters 三项：粒子总数、按块大小切出的块数、不同发射器的个数；Reset 只清空排序结果与统计，不改相机参数与块大小。
11. Sort 遇到 NaN 或无穷深度返回 ErrInvalidDepth 并清空上次结果；空输入返回长度 0 的非 nil 下标与 nil 错误，统计归零。

硬约束：相机参数、块大小与上次排序结果是一组共享状态，SetCamera 与 Sort 之间必须互斥，一次排序读到的近远平面不能中途变化；同一输入重复排序必须幂等，Order 只能给副本；单块上限 4096、桶号只有 256 档、键固定 32 位，任何字段都不能越界写到相邻位。自查以 go test ./... 全量通过为准，不得修改或跳过用例，也不得按固定下标返回硬编码顺序。

交付物是排序核对结果：一组乱序粒子的桶号、32 位键与最终下标序列，外加同输入重复排序的比对。
