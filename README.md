同一个半透明水面的材质，在桌面上导出截图偏灰，在主机上却接近设计稿；把目标缓冲从线性换成 sRGB 之后色差更大，两边的因子与运算核对表却完全一致。渲染组把分歧收到混合状态的编译上，模块在 gsb/batch55-go-gfx-09 的 blend_equation_resolver.go，包名 task，核心类型 BlendEquation，负责把混合描述编译成逐通道求值计划并执行像素混合。

像素用四个浮点通道 R、G、B、A 表示；混合描述 BlendSpec 带源因子、目标因子、运算、双源标志、写掩码与是否 sRGB 目标。先调 NewBlendEquation(cfg BlendConfig) *BlendEquation，再用 ValidateState(spec BlendSpec) error 校验、ResolveBlend(spec BlendSpec) (BlendPlan, error) 编译；执行入口是 BlendPixel(plan BlendPlan, src Pixel, dst Pixel) (Pixel, error) 与 BlendRect(plan BlendPlan, src []Pixel, dst []Pixel) ([]Pixel, error)；辅助入口是 PlanEqual(a, b BlendPlan) bool、CacheStats() CacheStats、ResetCache()、Snapshot() (BlendState, error)、Restore(st BlendState) error。

需要落地的行为：
1. 源因子与目标因子只接受 one、zero、src_alpha、one_minus_src_alpha、dst_alpha、one_minus_dst_alpha、src_color、one_minus_src_color、dst_color、one_minus_dst_color，其余返回 ErrUnknownFactor。
2. 运算只接受 add、sub、rev_sub、min、max，其余返回 ErrUnknownOp；写掩码为零返回 ErrEmptyWriteMask。
3. 双源因子 src1_color 与 src1_alpha 只在双源标志打开时合法，否则返回 ErrDualSourceMismatch；其余因子在两种模式下都合法。
4. ResolveBlend 先校验再编译，计划里带状态指纹、运算、两个因子、写掩码、sRGB 标记与双源标记；同一状态重复解析返回指纹相同的计划，PlanEqual 为真。
5. 缓存上限取自 BlendConfig 的 CacheLimit，不大于零按六十四处理；超过上限按最久未用淘汰，CacheStats 返回大小、命中、未命中与淘汰计数。
6. add 按源乘源因子加上目标乘目标因子逐通道求值，sub 是源乘源因子减去目标乘目标因子，rev_sub 是目标乘目标因子减去源乘源因子，结果钳制到零到一。
7. 源的通道因子与目标的通道因子都按当前通道取分量，alpha 通道同样参与求值并受写掩码约束。
8. min 与 max 直接比较源和目标的编码值，忽略源因子与目标因子，不能先把因子乘进去再比较。
9. sRGB 目标上直接对编码值做混合，不先线性化再编码回去；非 sRGB 目标走同一套逐通道求值。
10. 写掩码某通道为零时该通道保留目标值，其余通道照常求值；掩码非零不代表整个像素跳过，也不能把掩码为零的通道算成源值。
11. BlendRect 要求两个切片等长，不等长返回 ErrLengthMismatch；逐像素复用同一计划，输出顺序与输入一致。
12. Snapshot 保存版本号、缓存上限与缓存条目，Restore 只接受版本一，版本不符返回 ErrInvalidState；恢复后同一状态再次解析应当命中缓存。

硬约束：编译与缓存读写在同一把锁下完成，同一状态并发解析只能产生一个缓存条目；计划的求值是纯函数，同一计划对同一对像素重复求值结果逐位一致；快照恢复不能把淘汰计数与上限弄反。

自查以 go test ./... 的 15 条用例全部通过为准，不得改动或跳过用例，也不得按固定输入写死。

交付物是一份混合求值对照：一个常规混合像素的四通道值、一次 min 运算的通道结果，以及同一状态两次解析的指纹与缓存计数。
