package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示账户为空或配置不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidAmount 表示金额字面量语法不合法或为负。
	ErrInvalidAmount = errors.New("invalid amount")
	// ErrPrecisionExceeded 表示小数位超出微单位精度且末位非零。
	ErrPrecisionExceeded = errors.New("precision exceeded")
	// ErrAmountRange 表示金额超出可记账的整数范围。
	ErrAmountRange = errors.New("amount range")
	// ErrOverLimit 表示单笔或累计超过限额。
	ErrOverLimit = errors.New("over limit")
	// ErrDuplicateRefund 表示同一金额键已经退过款。
	ErrDuplicateRefund = errors.New("duplicate refund")
)

// LedgerConfig 是限额配置，单位均为微单位。
type LedgerConfig struct {
	PerTxnLimit int64
	TotalLimit  int64
}

// Entry 是账本里的一条记账记录。
type Entry struct {
	Seq     int
	Kind    string
	Amount  int64
	Literal string
}

// AccountState 是快照里的一个账户。
type AccountState struct {
	Name       string
	Total      int64
	Entries    []Entry
	RefundKeys []string
}

// LedgerStats 汇总解析与记账计数。
type LedgerStats struct {
	Parsed     int
	Payments   int
	Refunds    int
	Rejected   int
	Duplicates int
	OverLimit  int
}

// LedgerState 是可持久化的账本状态。
type LedgerState struct {
	Version  int
	Accounts []AccountState
	Stats    LedgerStats
}

// AmountLiteralBook 维护按账户的支付限额与退款去重。
type AmountLiteralBook struct {
	cfg LedgerConfig
}

// NewAmountLiteralBook 创建账本，限额必须为正。
func NewAmountLiteralBook(cfg LedgerConfig) (*AmountLiteralBook, error) {
	return nil, errNotImplemented
}

// Parse 把金额字面量展开成微单位整数。
func (b *AmountLiteralBook) Parse(literal string) (int64, error) {
	return 0, errNotImplemented
}

// Key 返回金额归一后的整数键。
func (b *AmountLiteralBook) Key(literal string) (string, error) {
	return "", errNotImplemented
}

// Pay 记一笔支付并返回账户累计额。
func (b *AmountLiteralBook) Pay(account, literal string) (int64, error) {
	return 0, errNotImplemented
}

// Refund 记一笔退款并返回账户累计额。
func (b *AmountLiteralBook) Refund(account, literal string) (int64, error) {
	return 0, errNotImplemented
}

// Remaining 返回账户剩余额度。
func (b *AmountLiteralBook) Remaining(account string) int64 {
	return 0
}

// Total 返回账户累计额。
func (b *AmountLiteralBook) Total(account string) int64 {
	return 0
}

// Entries 返回账户的记账记录。
func (b *AmountLiteralBook) Entries(account string) []Entry {
	return nil
}

// RefundKeys 返回账户已使用的退款键。
func (b *AmountLiteralBook) RefundKeys(account string) []string {
	return nil
}

// Accounts 返回已出现的账户名。
func (b *AmountLiteralBook) Accounts() []string {
	return nil
}

// Snapshot 导出版本 1 的账本状态。
func (b *AmountLiteralBook) Snapshot() (LedgerState, error) {
	return LedgerState{}, errNotImplemented
}

// Restore 从快照恢复账本状态。
func (b *AmountLiteralBook) Restore(state LedgerState) error {
	return errNotImplemented
}

// Stats 返回解析与记账计数。
func (b *AmountLiteralBook) Stats() LedgerStats {
	return LedgerStats{}
}
