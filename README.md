图片托管区的运维在例行抽检时发现，上传目录里混进了一个扩展名写着 png 的条目，用文本编辑器打开却是一段能直接在浏览器里执行的页面脚本；同一周的另一个工单里，同事把客户端导出的 report.EXE 拖进后台，系统回了一句扩展名不支持，人工核对半天才确认内容本身没问题，最后只能靠同事逐个打开确认。范围是 gsb/batch55-go-vuln-09 的 upload_name_resolver.go，包名 task，核心类型 UploadName，负责在落盘之前把上传名字归一、取扩展名与主干，并按头部字节嗅探真实类型做交叉校验。

调用侧按 NewResolver(allow) 构造，allow 是小写扩展名清单；Resolve(name) 给出归一结果，Ext(name) 与 Stem(name) 只取片段，Sniff(head) 只认头部字节，CrossCheck(name, head) 把名字与内容合起来判，Allow(ext) 追加白名单，Snapshot 与 Restore 搬运白名单和计数，Stats 汇总解析、拒绝与不一致的次数。

需要落地的行为：
1. 构造时把白名单逐条去点、转小写保存，空串忽略，重复登记幂等；Allow(ext) 同样归一再登记，扩展名只允许字母与数字，否则返回 ErrInvalidInput。
2. Resolve 先按路径分隔符取最后一段，再切掉数据流后缀，然后剥掉尾部的点与空格，最后一段扩展名转小写；名字为空返回 ErrInvalidInput。
3. 名字里没有点、点后为空都返回 ErrEmptyExt；扩展名不在白名单返回 ErrExtNotAllowed；成功时 NameInfo 的 Base、Stem、Ext、Allowed 同时就位。
4. Ext 与 Stem 复用同一份归一逻辑，失败时返回空串，不改变任何计数。
5. Sniff 至少识别 png、jpg、gif、zip 与 html 片段，头部为空返回 ErrInvalidInput，认不出返回 ErrUnsupportedType。
6. CrossCheck 先做名字归一与白名单判定，再嗅探头部，两者不一致返回 ErrTypeMismatch；jpg 与 jpeg、htm 与 html 视为同一类。
7. 每次 Resolve 与 CrossCheck 在同一临界区内完成计数与判定，不允许先返回结果再补校验。
8. Resolved 只统计成功解析，Rejected 统计名字与白名单造成的拒绝，Mismatched 单独统计类型不一致。
9. 快照版本固定为 1，包含排序后的白名单与三项计数；Restore 遇到其他版本返回 ErrInvalidInput。
10. 同一文件名重复解析结果一致，同一扩展名重复 Allow 不改变白名单大小。
11. 白名单与计数要能跨重启延续，恢复后的第一次解析必须看到恢复的白名单。

硬约束：归一、类型判定与计数必须在一次调用内完成，不能先落盘再补校验；白名单与计数共用同一份快照，恢复期间不得出现半份白名单，自查以 go test ./... 全量通过为准。

交付物是这次抽检的两组对照：report.EXE 与 report.exe. 归一后的扩展名和主干、photo.png 配脚本头部时的错误码，以及恢复前后白名单条数与三项计数。
