审计集中化上线两周后，合规抽查在一段登录日志里读到了明文口令，字段名登记的是 passwd，脱敏配置里只写了 password；同一批日志的段元数据也对不上，第二段的第一条序号不是 1，读取侧报出的缺失区间和写入顺序互相矛盾。范围是 gsb/batch55-go-sys-06 的 audit_log_redactor.go，包名 task，核心类型 AuditSegmentWriter，负责接收结构化审计记录、按字段规则脱敏、写满段容量后轮转并记账序号连续性。

写入入口是 Append(rec AuditRecord) (int, error)，返回记录落入的段索引；配置 SegmentConfig 只有 MaxRecords 与 Rules，MaxRecords 小于等于零时按 16 处理。AuditRecord 带 Seq、Kind、Fields 三部分，Seq 为零表示由写入器按本段顺序编号，从 1 开始，轮转后重新从 1 起。

需要落地的行为：
1. Append 要求 Kind 非空、Seq 不为负数，否则返回 ErrInvalidInput；显式序号必须大于本段当前最大序号，否则返回 ErrOutOfOrder。
2. 同一段内同一序号重复提交只保留第一条，重复次数单独累加，不覆盖已写入记录。
3. 当前段写满 MaxRecords 后下一条记录落入新段，Rotations 加一；新段的自动序号重新从 1 开始，跨段连续性由段元数据判断，不存在全局递增序号。
4. 脱敏只按配置的字段名精确匹配或前缀匹配，第一条命中的规则生效；mask 模式把值整体替换为三个星号，tail 模式保留末尾 Keep 个字符、前面的字符替换为星号，长度不超过 Keep 时原样保留。
5. 未命中任何规则的字段原样写入，不做全量兜底替换，也不按字段名猜敏感词。
6. 写入时复制字段表，调用方之后修改原始 map 不影响已落库内容；RecordAt(index, seq) 和 Records(index) 返回脱敏后的副本。
7. Gaps(index) 报出该段内从 1 到最大序号之间缺失的区间列表，区间按起点升序。
8. Segment(index) 与 Segments() 返回段索引、记录数、首末序号，Current() 返回当前段索引，尚未写入时为 -1。
9. Total() 返回全部段内的记录数，Duplicates() 返回被丢弃的重复条数，Stats 汇总写入、重复、脱敏与轮转计数。
10. SetRules(rules) 替换规则集，字段名为空、模式未知或 Keep 为负返回 ErrInvalidInput，替换后只影响后续记录。
11. Snapshot 输出版本 1 的全部段与计数，Restore 只接受版本 1，其余返回 ErrInvalidInput；恢复后可以继续写入。

硬约束：Append、轮转、规则替换与读取之间互斥，段切换与计数必须在同一步完成，不能出现段已建好而序号没落的状态；全部段、脱敏后的字段与计数要能通过 Snapshot/Restore 跨重启延续；段容量与序号递增顺序都要硬校验；收敛标志是 go test ./... 全部通过，测试本身不允许改动。

交付物是一份脱敏与轮转核对单：只配置 password 时 password 与 passwd 两个字段写入后的值、段容量为 2 时连写三条后第二段的首条序号、同一序号 5 提交两次后读到的内容与重复计数，以及一次 SetRules 之后旧规则是否还在影响新记录。
