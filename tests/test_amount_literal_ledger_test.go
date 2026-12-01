package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-vuln-13"
)

func newBook(t *testing.T, perTxn, total int64) *impl.AmountLiteralBook {
	t.Helper()
	book, err := impl.NewAmountLiteralBook(impl.LedgerConfig{PerTxnLimit: perTxn, TotalLimit: total})
	if err != nil {
		t.Fatalf("new book: %v", err)
	}
	if book == nil {
		t.Fatal("new book returned nil")
	}
	return book
}

func TestNewAmountLiteralBookRejectsBadLimits(t *testing.T) {
	if _, err := impl.NewAmountLiteralBook(impl.LedgerConfig{PerTxnLimit: 0, TotalLimit: 30000000}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("zero per-txn limit: want ErrInvalidInput, got %v", err)
	}
	if _, err := impl.NewAmountLiteralBook(impl.LedgerConfig{PerTxnLimit: 10000000, TotalLimit: 0}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("zero total limit: want ErrInvalidInput, got %v", err)
	}
	if _, err := impl.NewAmountLiteralBook(impl.LedgerConfig{PerTxnLimit: -1, TotalLimit: 100}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative limit: want ErrInvalidInput, got %v", err)
	}
}

func TestParseSimpleDecimal(t *testing.T) {
	book := newBook(t, 100000000, 1000000000)
	got, err := book.Parse("12.5")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got != 12500000 {
		t.Fatalf("parse 12.5 = %d, want 12500000", got)
	}
}

func TestParseExponentLiteral(t *testing.T) {
	book := newBook(t, 100000000, 1000000000)
	got, err := book.Parse("2e-3")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got != 2000 {
		t.Fatalf("parse 2e-3 = %d, want 2000", got)
	}
}

func TestParseRejectsMalformedLiteral(t *testing.T) {
	book := newBook(t, 100000000, 1000000000)
	cases := []struct {
		literal string
		want    error
	}{
		{"", impl.ErrInvalidInput},
		{"   ", impl.ErrInvalidInput},
		{"1.2.3", impl.ErrInvalidAmount},
		{"abc", impl.ErrInvalidAmount},
		{"1e", impl.ErrInvalidAmount},
		{"+", impl.ErrInvalidAmount},
	}
	for _, tc := range cases {
		if _, err := book.Parse(tc.literal); !errors.Is(err, tc.want) {
			t.Fatalf("parse %q: want %v, got %v", tc.literal, tc.want, err)
		}
	}
}

func TestParseRejectsNegativeLiteral(t *testing.T) {
	book := newBook(t, 100000000, 1000000000)
	if _, err := book.Parse("-1"); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("parse -1: want ErrInvalidAmount, got %v", err)
	}
	if _, err := book.Parse("-0.5"); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("parse -0.5: want ErrInvalidAmount, got %v", err)
	}
}

func TestParseRejectsOutOfRangeAmount(t *testing.T) {
	book := newBook(t, 100000000, 1000000000)
	if _, err := book.Parse("1e19"); !errors.Is(err, impl.ErrAmountRange) {
		t.Fatalf("parse 1e19: want ErrAmountRange, got %v", err)
	}
}

func TestKeyFormatsMicroUnits(t *testing.T) {
	book := newBook(t, 100000000, 1000000000)
	key, err := book.Key("12.5")
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	if key != "12500000" {
		t.Fatalf("key = %q, want 12500000", key)
	}
}

func TestPayUnderLimitUpdatesTotal(t *testing.T) {
	book := newBook(t, 10000000, 30000000)
	total, err := book.Pay("alice", "5")
	if err != nil {
		t.Fatalf("pay: %v", err)
	}
	if total != 5000000 {
		t.Fatalf("total = %d, want 5000000", total)
	}
	if got := book.Total("alice"); got != 5000000 {
		t.Fatalf("total view = %d", got)
	}
	if got := book.Remaining("alice"); got != 25000000 {
		t.Fatalf("remaining = %d, want 25000000", got)
	}
	entries := book.Entries("alice")
	if len(entries) != 1 || entries[0].Kind != "pay" || entries[0].Literal != "5" {
		t.Fatalf("entries = %+v", entries)
	}
}

func TestPayRejectsOverPerTxnLimit(t *testing.T) {
	book := newBook(t, 10000000, 30000000)
	if _, err := book.Pay("alice", "12"); !errors.Is(err, impl.ErrOverLimit) {
		t.Fatalf("pay 12: want ErrOverLimit, got %v", err)
	}
	if got := book.Total("alice"); got != 0 {
		t.Fatalf("total = %d, want 0", got)
	}
	if got := book.Remaining("alice"); got != 30000000 {
		t.Fatalf("remaining = %d, want 30000000", got)
	}
	if stats := book.Stats(); stats.OverLimit != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestPayRejectsOverTotalLimit(t *testing.T) {
	book := newBook(t, 30000000, 30000000)
	if _, err := book.Pay("alice", "20"); err != nil {
		t.Fatalf("pay 20: %v", err)
	}
	if _, err := book.Pay("alice", "20"); !errors.Is(err, impl.ErrOverLimit) {
		t.Fatalf("second pay: want ErrOverLimit, got %v", err)
	}
	if got := book.Total("alice"); got != 20000000 {
		t.Fatalf("total = %d, want 20000000", got)
	}
	if got := book.Remaining("alice"); got != 10000000 {
		t.Fatalf("remaining = %d, want 10000000", got)
	}
}

func TestRefundReducesTotal(t *testing.T) {
	book := newBook(t, 30000000, 30000000)
	if _, err := book.Pay("alice", "20"); err != nil {
		t.Fatalf("pay: %v", err)
	}
	total, err := book.Refund("alice", "5")
	if err != nil {
		t.Fatalf("refund: %v", err)
	}
	if total != 15000000 {
		t.Fatalf("total = %d, want 15000000", total)
	}
	if got := book.Remaining("alice"); got != 15000000 {
		t.Fatalf("remaining = %d, want 15000000", got)
	}
	if entries := book.Entries("alice"); len(entries) != 2 || entries[1].Kind != "refund" {
		t.Fatalf("entries = %+v", entries)
	}
	keys := book.RefundKeys("alice")
	if len(keys) != 1 || keys[0] != "5000000" {
		t.Fatalf("refund keys = %v", keys)
	}
}

func TestRefundRejectsDuplicateLiteral(t *testing.T) {
	book := newBook(t, 30000000, 30000000)
	if _, err := book.Pay("alice", "20"); err != nil {
		t.Fatalf("pay: %v", err)
	}
	if _, err := book.Refund("alice", "5"); err != nil {
		t.Fatalf("first refund: %v", err)
	}
	if _, err := book.Refund("alice", "5"); !errors.Is(err, impl.ErrDuplicateRefund) {
		t.Fatalf("second refund: want ErrDuplicateRefund, got %v", err)
	}
	if got := book.Total("alice"); got != 15000000 {
		t.Fatalf("total = %d, want 15000000", got)
	}
	if stats := book.Stats(); stats.Duplicates != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestRefundRejectsOverTotal(t *testing.T) {
	book := newBook(t, 10000000, 30000000)
	if _, err := book.Pay("alice", "5"); err != nil {
		t.Fatalf("pay: %v", err)
	}
	if _, err := book.Refund("alice", "10"); !errors.Is(err, impl.ErrOverLimit) {
		t.Fatalf("refund 10: want ErrOverLimit, got %v", err)
	}
	if got := book.Total("alice"); got != 5000000 {
		t.Fatalf("total = %d, want 5000000", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	book := newBook(t, 30000000, 30000000)
	if _, err := book.Pay("alice", "20"); err != nil {
		t.Fatalf("pay: %v", err)
	}
	if _, err := book.Refund("alice", "5"); err != nil {
		t.Fatalf("refund: %v", err)
	}
	snap, err := book.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("version = %d, want 1", snap.Version)
	}
	restored, err := impl.NewAmountLiteralBook(impl.LedgerConfig{PerTxnLimit: 10000000, TotalLimit: 30000000})
	if err != nil {
		t.Fatalf("new restored: %v", err)
	}
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Total("alice"); got != 15000000 {
		t.Fatalf("restored total = %d, want 15000000", got)
	}
	if entries := restored.Entries("alice"); len(entries) != 2 {
		t.Fatalf("restored entries = %+v", entries)
	}
	if keys := restored.RefundKeys("alice"); len(keys) != 1 {
		t.Fatalf("restored refund keys = %v", keys)
	}
	if err := restored.Restore(impl.LedgerState{Version: 2}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 2: want ErrInvalidInput, got %v", err)
	}
	dup := impl.LedgerState{
		Version: 1,
		Accounts: []impl.AccountState{
			{Name: "x"},
			{Name: "x"},
		},
	}
	if err := restored.Restore(dup); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("duplicate accounts: want ErrInvalidInput, got %v", err)
	}
}

func TestStatsCounters(t *testing.T) {
	book := newBook(t, 10000000, 30000000)
	if _, err := book.Parse("1"); err != nil {
		t.Fatalf("parse 1: %v", err)
	}
	if _, err := book.Parse("2"); err != nil {
		t.Fatalf("parse 2: %v", err)
	}
	if _, err := book.Pay("alice", "5"); err != nil {
		t.Fatalf("pay: %v", err)
	}
	if _, err := book.Refund("alice", "2"); err != nil {
		t.Fatalf("refund: %v", err)
	}
	if _, err := book.Pay("alice", "999"); !errors.Is(err, impl.ErrOverLimit) {
		t.Fatalf("over limit pay: want ErrOverLimit, got %v", err)
	}
	stats := book.Stats()
	if stats.Parsed != 2 || stats.Payments != 1 || stats.Refunds != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.OverLimit != 1 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}
