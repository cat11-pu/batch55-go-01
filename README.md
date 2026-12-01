角色披风在镜头推到画面边缘时出现竖向接缝，同一张贴图在另一台机器上接缝位置又偏了一格；查下来，采样坐标变成负数后，环绕索引被当成 0 处理。范围是 gsb/batch55-go-gfx-03 的 bilinear_tap_resolver.go，包名 task，核心类型 TapQuad，负责纹理登记、环绕寻址、双线性权重与线性化求值。

纹理登记用 RegisterTexture(id string, w, h int, srgb bool) error，纹素写入用 SetTexel(id string, x, y int, v Rgba) error，采样器设置用 SetSampler(id string, wrap WrapMode, border [4]uint8) error；一次查询调 Resolve(id string, u, v float64) (TapResult, error)，最近邻查询调 ResolveNearest(id string, u, v float64) (int, int, error)，过滤模式用 SetFilter(filter FilterMode) error 切换。

需要落地的行为：
1. NewTapQuad(cfg SamplerConfig) 保存过滤模式，配置值不合法时按最近邻处理；新注册纹理的默认环绕取配置值，配置值不合法时按 repeat。
2. RegisterTexture 要求 id 非空、宽高都为正，否则返回 ErrInvalidTexture；重复 id 返回 ErrTextureExists；注册后纹素全为 0。
3. SetTexel 与 TexelValue 只接受 0 到宽减一、0 到高减一之间的坐标，越界返回 ErrTexelOutOfRange，纹理不存在返回 ErrUnknownTexture；TextureSize 返回宽高。
4. SetSampler 只接受 repeat、mirror、border 三种环绕，否则返回 ErrInvalidWrap；border 是越界时使用的四分量颜色。
5. SetFilter 只接受最近邻与双线性，否则返回 ErrInvalidFilter；Filter 返回当前值。
6. 双线性坐标取 u 乘宽减 0.5 与 v 乘高减 0.5，起点是向下取整，小数部分作为权重；四个 tap 的顺序固定为左上、右上、左下、右下，权重是横纵权重的乘积。
7. repeat 用向下取整取模，负的纹素坐标必须落到高位索引，例如宽 4 时负一落到 3；向零取整会让负坐标挤到 0 和 1 上，是错的。
8. mirror 按两倍宽为周期折叠，后半周期反射；border 在索引越界时使用配置的边界颜色，并保留该 tap 原本的权重，不重新归一化。
9. 普通纹理的通道值除以 255 后直接加权；sRGB 纹理的 R、G、B 三个通道先在每个 tap 上做 sRGB 到线性的解码再加权，A 通道不参与解码；先加权再统一解码会得到偏离的线性值。
10. Resolve 返回四个 texel、四个权重与四个线性分量；ResolveNearest 返回最近纹素的整数坐标，同样要经过环绕映射。
11. Resolve 与 ResolveNearest 分别累加 Resolves 与 Nearest，ResetStats 把两者清零；u 或 v 为 NaN 或无穷返回 ErrInvalidUV，纹理不存在返回 ErrUnknownTexture。
12. Snapshot 输出 Version 为 1、过滤模式、按注册顺序排列的纹理（尺寸、sRGB 标记、环绕、边界颜色、纹素副本）与计数；Restore 校验版本、尺寸、纹素数量、环绕与重复 id，失败返回 ErrInvalidSnapshot。

硬约束：同一实例的查询要并发安全，纹素写入不能与查询读到半更新状态；快照恢复后继续查询的 tap 索引、权重与线性值必须与恢复前一致；同一 UV 重复查询结果逐位一致。

跑通 go test ./... 是底线，用例不许改、不许跳过，也不许按固定输入硬编码。交付物是一份采样核对记录：四个 tap 的索引、权重与线性分量在三种环绕下的对照，以及同一查询切到最近邻后的索引差。
