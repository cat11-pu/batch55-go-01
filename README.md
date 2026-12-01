渲染组接上调试层以后，拷贝相关的报错一夜之间翻了四倍：同一张块压缩贴图的最末两级被当成像素格式算字节，放行了一段会写到帧缓冲之外的范围；立方体贴图的第六层之后还能提交，数组贴图的层号与三维贴图的深度片又被当成同一个字段。更麻烦的是同一次提交里，前一条拷贝刚写过的区域被后一条当成源读走，画面边缘多出一圈脏边。

范围是 gsb/batch55-go-gfx-13 的 texel_transfer_audit.go，包名 task，核心类型 TexelTransfer，管纹理登记、子资源裁决、格式比对与写后读别名，入口是 NewTexelTransfer() *TexelTransfer 与 AddTexture(desc TextureDesc) error。

1. 登记时宽高必须为正，深度与层缺省按 1 算，Cube 固定六层且深度为一，格式的块宽、块高、每块字节数为正，平面格式还要有色度面的块尺寸与字节数，任何一项不合法返回 ErrInvalidDesc；LevelSize(texture string, mip int) (int, int, int, error) 每级宽高深各右移一位、最小取一，mip 超出链长返回 ErrSubresourceRange。

2. TexelSubresource 的 mip 落在链内，层号落在 Layers 之内，深度片落在该级深度片数之内，越界一律 ErrSubresourceRange；三维按深度片、数组按层、立方体按六层各算各的。

3. 平面格式的亮度面用亮度尺寸，色度面宽高各取一半且至少为一，并按自己的块尺寸与每块字节数算；非平面格式只接受 AspectColor，平面格式只接受 AspectLuma 或 AspectChroma，方向对不上返回 ErrAspectMismatch。

4. 范围的 W、H 任一为零或 D 为负返回 ErrEmptyExtent，D 不填按一片算；偏移必须按所属平面的块尺寸对齐，否则 ErrMisalignedOffset；偏移加范围超出该级尺寸返回 ErrOutOfBounds。

5. 宽高必须是块的整数倍，只有恰好顶到该级边缘时才允许非整块，其余情况返回 ErrMisalignedExtent；深度方向不按块切。

6. SpanBlocks(span TexelSpan) (int, error) 与 SpanBytes(span TexelSpan) (int, error) 按块几何折算，块压缩的末级即使小于一个块也按一整块计字节，不能拿宽乘高乘每像素字节去估。

7. FormatCompatible(src, dst TexelFormat) error 只比块宽、块高、每块字节数与 sRGB 标记，平面格式再比色度面的三项，不认格式名；RGBA8 到 BGRA8 合法，到 SRGBA8 因 sRGB 不同判 ErrIncompatibleFormat。

8. CheckPair(op TexelCopy) error 先校验两个范围，再要求平面方向一致，再比格式；同一纹理同一子资源内源与目标范围相交返回 ErrOverlap。

9. Submit(copies []TexelCopy) ([]CopyVerdict, error) 按输入顺序逐条处理，每条先做单条校验，再把它的源与本次提交里前面几条写过的目标范围比对，落在同一纹理同一子资源且范围相交就返回 ErrReadWriteHazard。

10. 别名只在同一纹理、同一子资源里成立：不同 mip、不同层、不同深度片即使坐标相同也不算，边贴边不算相交，只有真正共享纹素才算。

11. 一次 Submit 里任何一条失败，整批都不写入，Writes 与 TotalBytes 保持原样，失败计数加一；成功时返回每条拷贝的块数与字节数，索引与输入顺序一致。

12. Writes() []TexelSpan 返回最近一次成功提交写入的目标范围副本；TotalBytes() int 与 Stats() TexelStats 随成功提交累加，Reset 清掉登记表之外的记录与计数。

硬约束：登记表、写入记录与统计在同一把锁里读写，一次 Submit 要么整批落地、要么一条都不落地；别名裁决只看本次提交内的先后顺序，不把上一批的写入当成障碍；块数、字节数与偏移都用整数算。

一切以 go test ./... 的结果为准，用例不得修改、跳过或按固定坐标写死；只做本地实现，平面格式与同批写后读要自行补验。交付物是一张逐条裁决表：每条拷贝的索引、块数、字节数与命中的错误码，以及同一提交里写后读那一对拷贝的先后位置和最终结论。
