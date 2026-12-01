月末对账时，财务发现一笔不碰签名也不改渠道的资损：攻击者把超过单笔限额的支付拆成几十笔小数，每笔单看都合规，浮点累加到最后一笔时总额差一个最小单位，拦截始终没有触发；退款侧又用同一数值的不同写法反复提交，按原始字符串去重一笔都没拦住。两条线索指向同一处：金额在入口被转成了浮点，限额和退款键都建立在有损的值上。

范围是 gsb/batch55-go-vuln-13 的 amount_literal_ledger.go，包名 task，核心类型 AmountLiteralBook。它按账户记账，金额入口只接受字面量，先按十进制展开成微单位整数（一单位等于百万分之一），再做单笔、累计与退款去重判定。

NewAmountLiteralBook(cfg LedgerConfig) (*AmountLiteralBook, error) 建账本，cfg 的 PerTxnLimit 与 TotalLimit 都是微单位整数，小于等于零返回 ErrInvalidInput。Parse(literal string) (int64, error) 返回微单位整数；Key(literal string) (string, error) 返回归一后的十进制整数键；Pay(account, literal string) (int64, error) 与 Refund(account, literal string) (int64, error) 返回记账后的账户累计额。

需要落地的行为：
1. 字面量接受整数、小数与指数三种写法，正号可省，负号一律拒绝；空串返回 ErrInvalidInput，语法错误返回 ErrInvalidAmount。
2. 小数展开按十进制进行，不经过 float64：小数位超过六位时，只有末位全是零才接受，否则返回 ErrPrecisionExceeded；1e-6 是一微单位，1e-7 必须拒绝。
3. 展开结果必须落在 int64 内，超出返回 ErrAmountRange；1e19 这类字面量不能溢出成负数或环绕值。
4. Key 把不同写法的同一数值归一到同一个整数键，退款去重以此为键，不能拿原始字符串比较。
5. 单笔限额用精确整数比较：小于等于上限放行，大于才返回 ErrOverLimit。
6. 累计限额同样用精确整数比较，恰好等于上限放行；失败的一笔不得改变累计额、剩余额度与记账记录。
7. 累计相加可能溢出 int64：先判溢出再判限额，溢出返回 ErrAmountRange，整笔回退，账本与统计保持原值。
8. 退款按归一后的整数键去重，重复键返回 ErrDuplicateRefund；金额不同则允许，退款不得超过当前累计额，超过返回 ErrOverLimit。
9. 账户按需创建，账户名为空返回 ErrInvalidInput；Remaining、Total、Entries、RefundKeys 与 Accounts 给出当前视图，读操作不得改动账本。
10. 每条记账记录带序号、类型、微单位金额与原始字面量，序号在账户内连续递增，退款记录与支付记录共用同一序列。
11. Snapshot() (LedgerState, error) 输出版本 1 的账户、累计额、记录、退款键与计数；Restore 只接受版本 1，账户名为空或重复、累计额为负、记录金额非正、退款键重复都返回 ErrInvalidInput 且不改动现有账本；Stats() LedgerStats 汇总解析、支付、退款、拒绝、重复与超限次数。

硬约束：解析、记账、退款去重与快照共用一把锁，单笔与累计判定必须基于同一时刻的累计额；同一份账本重复快照要得到同一批账户与记录，失败请求不能留下半个账户或半条记录；账本与计数要能通过快照跨重启延续，恢复失败不得覆盖当前账本；自查以 go test ./... 全量通过为准。

交付一份金额绕过复核：拆分支付与同值异写退款各自的触发字面量、归一后的整数键、每笔判定前后的累计额与剩余额度，以及溢出回退后的账本状态。
