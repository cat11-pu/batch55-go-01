运营把商品昵称改成带引号和等号的一串字符后，详情页的标签在浏览器里被拆成了两个属性，凭空多出一个鼠标悬停事件。回滚这次改动才看清：模板最后一步的编码器对所有落点都套同一张字符表，无引号属性、URL 属性与脚本字符串的差别被整段抹平。改动落在 gsb/batch55-go-vuln-05 的 html_context_encoder.go，包名 task，核心类型 SinkEncoder，职责是登记每个输出点的落点上下文，按上下文选字符表编码，并拦住编码结果被搬到别的落点复用。

对外方法：NewEncoder() *SinkEncoder；RegisterSink(path string, ctx Context) error；Sinks() []string；ContextOf(path string) Context；Encode(ctx Context, v string) (Encoded, error)；Check(enc Encoded, ctx Context) error；Protocol(rawURL string) (string, error)；Unsafe(ctx Context, v string) []rune；Snapshot() (EncoderState, error)；Restore(state EncoderState) error；Stats() EncoderStats。Context 取值为 ContextUnknown、HTMLText、QuotedAttr、UnquotedAttr、URLAttr、JsString、StyleValue；Encoded 由 Value 与 Ctx 两个字段组成。

逐条要求：
1. RegisterSink 拒绝空路径和 ContextUnknown，重复登记同一个路径返回 ErrSinkConflict；ContextOf 对未登记的路径返回 ContextUnknown；Sinks 按字典序输出。
2. Encode 遇到 ContextUnknown 返回 ErrInvalidInput；成功时结果的 Ctx 与传入上下文一致，并累计编码次数。
3. HTML 文本与带引号属性共用实体表：&、<、>、双引号、单引号分别换成 &amp;、&lt;、&gt;、&quot;、&#39;。
4. 无引号属性在实体表之外还要把空格、制表符、换行、回车、等号、反引号换成数字实体，否则值会被浏览器拆成新的属性。
5. URL 属性先判协议再百分号编码：保留字符原样输出，其余逐字节编码为大写十六进制，& 编成 %26，空格编成 %20。
6. Protocol 先剥掉前导空白与控制字符再转小写比较，javascript、vbscript 一律拒绝，data 只拦 text/html，其余 data 放行，相对地址返回空协议名。
7. 脚本字符串落点把双引号、单引号、反斜杠、换行、回车、制表符转成反斜杠转义，<、>、& 转成四位十六进制转义，防止 </script> 提前闭合。
8. 样式值落点只保留字母、数字、连字符、下划线与点，其余字符转成反斜杠加小写十六进制码位再加一个空格。
9. Check 要求编码结果携带的上下文与目标一致，不一致返回 ErrContextMismatch 并计入拒绝次数。
10. Unsafe 按首次出现顺序、去重后列出该上下文下尚未编码的危险字符，未知上下文返回空。
11. Snapshot 输出版本 1 与登记表副本；Restore 只接受版本 1，版本不符返回 ErrStateMismatch；Stats 汇总编码次数、拒绝次数与当前登记数量。

一致性要求：登记表与计数要在并发登记、编码、快照之间保持一致，一次编码读到的登记表不能是半更新的；同一输入在同一上下文下必须得到逐字节相同的结果，快照恢复后重新编码不得变化；拒绝路径与成功路径的计数之和要等于调用次数。

验收看 go test ./... 的 15 条用例是否全过，不得改动用例、跳过或用固定输入写死；并发登记与快照恢复自行验证；只做本地实现，只依赖标准库。

交付物是一张落点对照表：六个上下文各给一条危险输入与编码后的结果、Unsafe 报出的字符序列，以及一次跨上下文复用被拒的样例。
