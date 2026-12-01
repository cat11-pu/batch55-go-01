# batch55-go-gfx-14

角色换装后肩膀位置的蒙皮会突然塌到原点，另一些顶点则整块跟着不相关的骨头走；同一帧里两次提交相同的骨骼集合，槽位编号还会变。范围是 gsb/batch55-go-gfx-14 的 skin_palette_packer.go，包名 task，核心类型 BonePalette，负责把每个顶点的骨骼影响裁剪、归一、写进固定步长的调色板槽位，并且只在帧提交时整体可见。

骨骼表由一组唯一编号组成，每根骨骼在调色板里按固定步长占一段连续槽位；顶点的影响先按权重从大到小排，权重相同按骨骼编号升序，只保留前若干路，再重新归一，使保留下来的权重和为一。槽位的物理偏移等于起始下标乘固定步长，一次写入覆盖整段，不与相邻顶点的槽位交叉。写入分待提交与已生效两层：Pack 只改待提交层，FrameCommit 才整体换到已生效层并推进帧号。

1. SetBones 登记骨骼，空表或空编号返回 ErrInvalidBone，编号重复返回 ErrDuplicateBone；Bones 按登记顺序返回编号。
2. SetInfluences 登记一个顶点的影响，顶点编号为空返回 ErrInvalidVertex，骨骼不在表里返回 ErrUnknownBone，权重为负返回 ErrInvalidWeight，同一骨骼出现两次返回 ErrDuplicateInfluence。
3. 影响路数可以超过上限，Pack 时按权重降序保留前 N 路，权重相同按骨骼编号升序决定去留；被丢弃的路数计入统计。
4. 保留下来的权重必须重新归一，不能直接沿用原值；全零权重按等权处理，避免顶点被压到原点。
5. 每个顶点第一次成功 Pack 时分配一段以固定步长递增的槽位，PaletteIndex 返回这段槽位的起始下标。
6. Pack 的结果只写入待提交层，FrameCommit 之前 PaletteIndex 返回上一帧已生效的槽位，不能提前看到新结果。
7. FrameCommit 把待提交层整体换到已生效层并把帧号加一；没有待提交内容时提交不报错，帧号照常推进。
8. Normalize 是公开的归一助手：校验骨骼与权重后按权重降序、编号升序排列并归一，不裁剪路数。
9. Pack 一个没有登记影响的顶点返回 ErrNoInfluences；PaletteIndex 查询从没登记过的顶点返回 ErrUnknownVertex。
10. 顶点数超过容量时 Pack 返回 ErrCapacity，不分配新槽位，也不改动已生效层。
11. Stats 输出已登记顶点数、Pack 次数、提交次数、当前帧号与被丢弃的影响总数。
12. Snapshot 输出版本号、配置、骨骼表、待提交与已生效两层以及统计；Restore 只接受版本 1 且两层记录自洽，否则返回 ErrInvalidSnapshot；恢复之后槽位编号必须与提交时一致，不能重新分配。

硬约束：SetInfluences、Pack、FrameCommit 与 PaletteIndex 共用一把互斥锁，待提交层换到已生效层必须在临界区内一次完成；同一帧内同一骨骼集合必须得到相同顺序的槽位；未提交的打包结果不得覆盖当前帧；所有接口只依赖标准库。

交付物是两份对照：一组三路影响的裁剪前后权重与槽位起点，以及第 0 帧与第 1 帧各自可读到的槽位序列。

## 构建与自测

```bash
go build ./...
go vet ./...
go test ./... -count=1
```
