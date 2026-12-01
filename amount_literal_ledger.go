package task

import (
	"errors"
	"math"
	"math/big"
	"strconv"
	"strings"
	"sync"
)

var (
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
	mu       sync.Mutex
	cfg      LedgerConfig
	accounts map[string]*accountBook
	order    []string
	stats    LedgerStats
}

type accountBook struct {
	total      int64
	entries    []Entry
	refundKeys map[string]struct{}
	refundSeq  []string
}

// NewAmountLiteralBook 创建账本，限额必须为正。
func NewAmountLiteralBook(cfg LedgerConfig) (*AmountLiteralBook, error) {
	if cfg.PerTxnLimit <= 0 || cfg.TotalLimit <= 0 {
		return nil, ErrInvalidInput
	}
	return &AmountLiteralBook{
		cfg:      cfg,
		accounts: make(map[string]*accountBook),
	}, nil
}

// parseLiteral 把金额字面量按十进制展开成微单位整数，不经过 float64。
func parseLiteral(literal string) (int64, error) {
	s := strings.TrimSpace(literal)
	if s == "" {
		return 0, ErrInvalidInput
	}
	s = strings.TrimPrefix(s, "+")
	if s == "" {
		return 0, ErrInvalidAmount
	}
	if strings.HasPrefix(s, "-") {
		return 0, ErrInvalidAmount
	}

	mantissa := s
	exp := 0
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		mantissa = s[:i]
		expPart := s[i+1:]
		negExp := false
		if strings.HasPrefix(expPart, "+") {
			expPart = expPart[1:]
		} else if strings.HasPrefix(expPart, "-") {
			negExp = true
			expPart = expPart[1:]
		}
		if expPart == "" || !isDigits(expPart) {
			return 0, ErrInvalidAmount
		}
		// 饱和解析指数，避免 1e999999999999 这类字面量撑爆 int。
		e := 0
		for _, c := range expPart {
			e = e*10 + int(c-'0')
			if e > 1<<30 {
				e = 1 << 30
				break
			}
		}
		if negExp {
			e = -e
		}
		exp = e
	}

	intPart, fracPart := mantissa, ""
	if i := strings.IndexByte(mantissa, '.'); i >= 0 {
		intPart, fracPart = mantissa[:i], mantissa[i+1:]
		if strings.IndexByte(fracPart, '.') >= 0 {
			return 0, ErrInvalidAmount
		}
	}
	if intPart == "" && fracPart == "" {
		return 0, ErrInvalidAmount
	}
	if (intPart != "" && !isDigits(intPart)) || (fracPart != "" && !isDigits(fracPart)) {
		return 0, ErrInvalidAmount
	}

	digits := intPart + fracPart
	if strings.Trim(digits, "0") == "" {
		return 0, nil
	}

	// 微单位 = digits * 10^(exp + 6 - len(fracPart))。
	shift := exp + 6 - len(fracPart)
	var resultDigits string
	if shift >= 0 {
		if shift > 40 {
			// 非零尾数乘上 10^41 以上必然超出 int64。
			return 0, ErrAmountRange
		}
		resultDigits = digits + strings.Repeat("0", shift)
	} else {
		need := -shift
		trimmed := strings.TrimRight(digits, "0")
		if len(digits)-len(trimmed) < need {
			return 0, ErrPrecisionExceeded
		}
		resultDigits = digits[:len(digits)-need]
	}
	resultDigits = strings.TrimLeft(resultDigits, "0")
	if resultDigits == "" {
		return 0, nil
	}
	if len(resultDigits) > 19 {
		return 0, ErrAmountRange
	}
	v, ok := new(big.Int).SetString(resultDigits, 10)
	if !ok || !v.IsInt64() {
		return 0, ErrAmountRange
	}
	return v.Int64(), nil
}

func isDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

// Parse 把金额字面量展开成微单位整数。
func (b *AmountLiteralBook) Parse(literal string) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	v, err := parseLiteral(literal)
	if err != nil {
		return 0, err
	}
	b.stats.Parsed++
	return v, nil
}

// Key 返回金额归一后的整数键。
func (b *AmountLiteralBook) Key(literal string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	v, err := parseLiteral(literal)
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(v, 10), nil
}

// Pay 记一笔支付并返回账户累计额。
func (b *AmountLiteralBook) Pay(account, literal string) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if account == "" {
		return 0, ErrInvalidInput
	}
	amount, err := parseLiteral(literal)
	if err != nil {
		b.stats.Rejected++
		return 0, err
	}
	if amount > b.cfg.PerTxnLimit {
		b.stats.OverLimit++
		b.stats.Rejected++
		return 0, ErrOverLimit
	}
	acc := b.accounts[account]
	var total int64
	if acc != nil {
		total = acc.total
	}
	if amount > math.MaxInt64-total {
		b.stats.Rejected++
		return 0, ErrAmountRange
	}
	newTotal := total + amount
	if newTotal > b.cfg.TotalLimit {
		b.stats.OverLimit++
		b.stats.Rejected++
		return 0, ErrOverLimit
	}
	if acc == nil {
		acc = &accountBook{refundKeys: make(map[string]struct{})}
		b.accounts[account] = acc
		b.order = append(b.order, account)
	}
	acc.total = newTotal
	acc.entries = append(acc.entries, Entry{
		Seq:     len(acc.entries) + 1,
		Kind:    "pay",
		Amount:  amount,
		Literal: literal,
	})
	b.stats.Payments++
	return newTotal, nil
}

// Refund 记一笔退款并返回账户累计额。
func (b *AmountLiteralBook) Refund(account, literal string) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if account == "" {
		return 0, ErrInvalidInput
	}
	amount, err := parseLiteral(literal)
	if err != nil {
		b.stats.Rejected++
		return 0, err
	}
	key := strconv.FormatInt(amount, 10)
	acc := b.accounts[account]
	if acc != nil {
		if _, dup := acc.refundKeys[key]; dup {
			b.stats.Duplicates++
			b.stats.Rejected++
			return 0, ErrDuplicateRefund
		}
	}
	var total int64
	if acc != nil {
		total = acc.total
	}
	if amount > total {
		b.stats.OverLimit++
		b.stats.Rejected++
		return 0, ErrOverLimit
	}
	if acc == nil {
		acc = &accountBook{refundKeys: make(map[string]struct{})}
		b.accounts[account] = acc
		b.order = append(b.order, account)
	}
	acc.total = total - amount
	acc.refundKeys[key] = struct{}{}
	acc.refundSeq = append(acc.refundSeq, key)
	acc.entries = append(acc.entries, Entry{
		Seq:     len(acc.entries) + 1,
		Kind:    "refund",
		Amount:  amount,
		Literal: literal,
	})
	b.stats.Refunds++
	return acc.total, nil
}

// Remaining 返回账户剩余额度。
func (b *AmountLiteralBook) Remaining(account string) int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg.TotalLimit - b.totalLocked(account)
}

// Total 返回账户累计额。
func (b *AmountLiteralBook) Total(account string) int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.totalLocked(account)
}

func (b *AmountLiteralBook) totalLocked(account string) int64 {
	if acc, ok := b.accounts[account]; ok {
		return acc.total
	}
	return 0
}

// Entries 返回账户的记账记录。
func (b *AmountLiteralBook) Entries(account string) []Entry {
	b.mu.Lock()
	defer b.mu.Unlock()
	acc, ok := b.accounts[account]
	if !ok || len(acc.entries) == 0 {
		return nil
	}
	out := make([]Entry, len(acc.entries))
	copy(out, acc.entries)
	return out
}

// RefundKeys 返回账户已使用的退款键。
func (b *AmountLiteralBook) RefundKeys(account string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	acc, ok := b.accounts[account]
	if !ok || len(acc.refundSeq) == 0 {
		return nil
	}
	out := make([]string, len(acc.refundSeq))
	copy(out, acc.refundSeq)
	return out
}

// Accounts 返回已出现的账户名。
func (b *AmountLiteralBook) Accounts() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, len(b.order))
	copy(out, b.order)
	return out
}

// Snapshot 导出版本 1 的账本状态。
func (b *AmountLiteralBook) Snapshot() (LedgerState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	state := LedgerState{Version: 1, Stats: b.stats}
	for _, name := range b.order {
		acc := b.accounts[name]
		as := AccountState{Name: name, Total: acc.total}
		if len(acc.entries) > 0 {
			as.Entries = make([]Entry, len(acc.entries))
			copy(as.Entries, acc.entries)
		}
		if len(acc.refundSeq) > 0 {
			as.RefundKeys = make([]string, len(acc.refundSeq))
			copy(as.RefundKeys, acc.refundSeq)
		}
		state.Accounts = append(state.Accounts, as)
	}
	return state, nil
}

// Restore 从快照恢复账本状态。
func (b *AmountLiteralBook) Restore(state LedgerState) error {
	if state.Version != 1 {
		return ErrInvalidInput
	}
	seen := make(map[string]struct{}, len(state.Accounts))
	type loadedAccount struct {
		total     int64
		entries   []Entry
		refundSeq []string
	}
	loaded := make(map[string]loadedAccount, len(state.Accounts))
	order := make([]string, 0, len(state.Accounts))
	for _, as := range state.Accounts {
		if as.Name == "" {
			return ErrInvalidInput
		}
		if _, dup := seen[as.Name]; dup {
			return ErrInvalidInput
		}
		seen[as.Name] = struct{}{}
		if as.Total < 0 {
			return ErrInvalidInput
		}
		keys := make(map[string]struct{}, len(as.RefundKeys))
		for _, k := range as.RefundKeys {
			if k == "" {
				return ErrInvalidInput
			}
			if _, dup := keys[k]; dup {
				return ErrInvalidInput
			}
			keys[k] = struct{}{}
		}
		entries := make([]Entry, len(as.Entries))
		for i, e := range as.Entries {
			if e.Amount <= 0 {
				return ErrInvalidInput
			}
			entries[i] = e
		}
		refundSeq := make([]string, len(as.RefundKeys))
		copy(refundSeq, as.RefundKeys)
		loaded[as.Name] = loadedAccount{total: as.Total, entries: entries, refundSeq: refundSeq}
		order = append(order, as.Name)
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.accounts = make(map[string]*accountBook, len(loaded))
	b.order = order
	for name, la := range loaded {
		acc := &accountBook{
			total:      la.total,
			entries:    la.entries,
			refundKeys: make(map[string]struct{}, len(la.refundSeq)),
			refundSeq:  la.refundSeq,
		}
		for _, k := range la.refundSeq {
			acc.refundKeys[k] = struct{}{}
		}
		b.accounts[name] = acc
	}
	b.stats = state.Stats
	return nil
}

// Stats 返回解析与记账计数。
func (b *AmountLiteralBook) Stats() LedgerStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.stats
}
