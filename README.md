运营把一张活动海报的图层拼好之后，预览里边缘是干净的，导出后却多出一圈发白的细边；把其中一层隐藏起来，剩下的图层序号还会整体前移，脚本按序号回读时配错了层。范围是 gsb/batch55-go-gfx-02 的 layer_blend_compositor.go，包名 task，核心类型 BlendLayer，负责层栈维护、四种模式求值与整幅或局部合成。

层栈由 AddLayer(spec LayerSpec) (int, error)、SetLayer(index int, spec LayerSpec) error 与 RemoveLayer(index int) error 维护，合成由 Composite() (Canvas, error) 与 CompositeRect(rect Rect) (Canvas, error) 完成，统计与恢复走 LayerStats() []LayerStat、Reset() error、Snapshot() (BlendState, error) 和 Restore(st BlendState) error。

需要落地的行为：
1. NewBlendLayer(cfg BlendConfig) 的宽或高小于等于 0 时按 1 处理，背景色原样保存，构造本身不做拒绝。
2. AddLayer 追加一层并返回从 0 开始的下标；模式只接受正常、正片叠底、滤色、叠加四个值，否则返回 ErrInvalidMode；不透明度必须是 0 到 1 之间的有限值，否则返回 ErrInvalidOpacity，失败时不改变层栈。
3. SetLayer 只替换指定层，下标越界返回 ErrLayerNotFound，参数校验失败时该层保持原样；RemoveLayer 删除后其后的层整体前移，LayerCount 返回当前层数。
4. 正常模式取源色；正片叠底取源乘底层除以 255；滤色取 255 减去两边的补值乘积再除以 255；叠加在底层不大于 127 时取两倍源乘底层除以 255，否则取 255 减去两倍补值乘积除以 255。中间值按浮点保留，不提前取整。
5. 每层先按模式求出混合值，再把不透明度作用在混合值与下层的差值上：输出等于底层加上混合值减底层再乘不透明度；先把不透明度乘到源色上再混合是错的。
6. 每层只做一次四舍五入，即向下取整加 0.5，不能先向下取整再舍入，结果再钳到 0 到 255。
7. 图层按下标从小到大叠加，下标大的压在上面；不可见层跳过像素写入，但保留原下标与层序，后续层不重排。
8. Composite 的像素按 y 升序、x 升序排列；CompositeRect 只处理矩形与画布的交集，交集为空返回 ErrEmptyRect，矩形自身不合法也返回 ErrEmptyRect。
9. LayerStats 返回每层的下标、模式、不透明度、可见标记与最近一次合成处理的像素数；每次合成开始时把贡献计数清零。
10. Reset 清空全部图层与贡献计数，保留宽高与背景。
11. Snapshot 输出 Version 为 1、宽高、背景与层栈副本；Restore 只接受 Version 1、正尺寸与逐层合法参数，失败返回 ErrInvalidSnapshot 且不改动当前状态。

硬约束：同一画布上的合成必须串行，模式写入与读取不能交错；快照恢复后重新合成的结果必须与恢复前逐像素一致；相同层序与参数重复合成得到相同像素与相同贡献计数。

最终以 go test ./... 全部通过为准，不能改动或跳过用例，也不能针对固定输入写死返回值。交付物是一张混合核对表：四种混合模式在给定底层与源色下的通道值、层序颠倒前后的最终像素，以及隐藏中间一层后的可见像素对照。
