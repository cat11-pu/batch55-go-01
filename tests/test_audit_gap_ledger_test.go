package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-sys-08"
)

func TestAppendAssignsSequentialNumbers(t *testing.T) {
	l := impl.NewGapLedger(impl.LedgerConfig{Capacity: 4})
	for i, want := range []uint64{1, 2, 3} {
		seq, err := l.Append(impl.LevelInfo, []string{"a", "b", "c"}[i])
		if err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
		if seq != want {
			t.Fatalf("append %d seq = %d, want %d", i, seq, want)
		}
	}
	if got := l.NextSeq(); got != 4 {
		t.Fatalf("NextSeq = %d, want 4", got)
	}
	if got := l.Len(); got != 3 {
		t.Fatalf("Len = %d, want 3", got)
	}
}

func TestAppendRejectsUnknownLevel(t *testing.T) {
	l := impl.NewGapLedger(impl.LedgerConfig{Capacity: 4})
	if _, err := l.Append(impl.Level(9), "x"); !errors.Is(err, impl.ErrInvalidLevel) {
		t.Fatalf("want ErrInvalidLevel, got %v", err)
	}
	if got := l.Len(); got != 0 {
		t.Fatalf("Len = %d after rejected append", got)
	}
}

func TestCapacityDefaultsWhenUnset(t *testing.T) {
	if got := impl.NewGapLedger(impl.LedgerConfig{}).Capacity(); got != 8 {
		t.Fatalf("default capacity = %d, want 8", got)
	}
	if got := impl.NewGapLedger(impl.LedgerConfig{Capacity: -3}).Capacity(); got != 8 {
		t.Fatalf("negative capacity = %d, want 8", got)
	}
}

func TestReadConsumesInOrder(t *testing.T) {
	l := impl.NewGapLedger(impl.LedgerConfig{Capacity: 4})
	for _, p := range []string{"a", "b", "c"} {
		if _, err := l.Append(impl.LevelInfo, p); err != nil {
			t.Fatalf("append %s: %v", p, err)
		}
	}
	got, err := l.Read(2)
	if err != nil {
		t.Fatalf("read 2: %v", err)
	}
	if len(got) != 2 || got[0].Seq != 1 || got[1].Seq != 2 {
		t.Fatalf("unexpected first read: %+v", got)
	}
	if got := l.Len(); got != 1 {
		t.Fatalf("Len = %d, want 1", got)
	}
	rest, err := l.Read(5)
	if err != nil {
		t.Fatalf("read rest: %v", err)
	}
	if len(rest) != 1 || rest[0].Seq != 3 {
		t.Fatalf("unexpected rest: %+v", rest)
	}
}

func TestReadZeroConsumesNothing(t *testing.T) {
	l := impl.NewGapLedger(impl.LedgerConfig{Capacity: 4})
	if _, err := l.Append(impl.LevelInfo, "a"); err != nil {
		t.Fatalf("append: %v", err)
	}
	got, err := l.Read(0)
	if err != nil {
		t.Fatalf("read zero: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("read zero returned %d entries", len(got))
	}
	if got := l.Len(); got != 1 {
		t.Fatalf("Len = %d, want 1", got)
	}
}

func TestPeekDoesNotConsume(t *testing.T) {
	l := impl.NewGapLedger(impl.LedgerConfig{Capacity: 4})
	if _, err := l.Append(impl.LevelInfo, "a"); err != nil {
		t.Fatalf("append a: %v", err)
	}
	if _, err := l.Append(impl.LevelWarn, "b"); err != nil {
		t.Fatalf("append b: %v", err)
	}
	got := l.Peek()
	if len(got) != 2 || got[0].Payload != "a" || got[1].Payload != "b" {
		t.Fatalf("unexpected peek: %+v", got)
	}
	if got := l.Len(); got != 2 {
		t.Fatalf("Len = %d after peek, want 2", got)
	}
}

func TestAppendKeepsCapacityWhenFull(t *testing.T) {
	l := impl.NewGapLedger(impl.LedgerConfig{Capacity: 2})
	for _, p := range []string{"a", "b", "c"} {
		if _, err := l.Append(impl.LevelInfo, p); err != nil {
			t.Fatalf("append %s: %v", p, err)
		}
	}
	if got := l.Len(); got != 2 {
		t.Fatalf("Len = %d, want 2", got)
	}
	got := l.Peek()
	if len(got) != 2 || got[0].Payload != "b" || got[1].Payload != "c" {
		t.Fatalf("unexpected buffer: %+v", got)
	}
}

func TestNextSeqGrowsWithPlainAppends(t *testing.T) {
	l := impl.NewGapLedger(impl.LedgerConfig{Capacity: 8})
	for _, p := range []string{"a", "b", "c"} {
		if _, err := l.Append(impl.LevelWarn, p); err != nil {
			t.Fatalf("append %s: %v", p, err)
		}
	}
	if got := l.NextSeq(); got != 4 {
		t.Fatalf("NextSeq = %d, want 4", got)
	}
}

func TestVerifyCleanLedger(t *testing.T) {
	l := impl.NewGapLedger(impl.LedgerConfig{Capacity: 4})
	if _, err := l.Append(impl.LevelInfo, "a"); err != nil {
		t.Fatalf("append a: %v", err)
	}
	if _, err := l.Append(impl.LevelCritical, "b"); err != nil {
		t.Fatalf("append b: %v", err)
	}
	if err := l.Verify(); err != nil {
		t.Fatalf("verify clean ledger: %v", err)
	}
}

func TestVerifyRejectsRegressedSeq(t *testing.T) {
	l := impl.NewGapLedger(impl.LedgerConfig{Capacity: 4})
	snap := impl.LedgerSnapshot{
		Version: 1,
		Next:    5,
		Records: []impl.Entry{{Seq: 2, Payload: "x"}, {Seq: 1, Payload: "y"}},
	}
	if err := l.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if err := l.Verify(); !errors.Is(err, impl.ErrSeqRegression) {
		t.Fatalf("want ErrSeqRegression, got %v", err)
	}
}

func TestVerifyRejectsDuplicateSeq(t *testing.T) {
	l := impl.NewGapLedger(impl.LedgerConfig{Capacity: 4})
	snap := impl.LedgerSnapshot{
		Version: 1,
		Next:    3,
		Records: []impl.Entry{{Seq: 1, Payload: "x"}, {Seq: 1, Payload: "y"}},
	}
	if err := l.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if err := l.Verify(); !errors.Is(err, impl.ErrSeqRegression) {
		t.Fatalf("want ErrSeqRegression, got %v", err)
	}
}

func TestRotateStartsNewEpoch(t *testing.T) {
	l := impl.NewGapLedger(impl.LedgerConfig{Capacity: 4})
	if _, err := l.Append(impl.LevelInfo, "a"); err != nil {
		t.Fatalf("append a: %v", err)
	}
	if _, err := l.Append(impl.LevelInfo, "b"); err != nil {
		t.Fatalf("append b: %v", err)
	}
	if err := l.Rotate(); err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if got := l.Epoch(); got != 1 {
		t.Fatalf("Epoch = %d, want 1", got)
	}
	if got := l.NextSeq(); got != 1 {
		t.Fatalf("NextSeq after rotate = %d, want 1", got)
	}
	if got := l.Len(); got != 0 {
		t.Fatalf("Len after rotate = %d, want 0", got)
	}
	if err := l.Verify(); err != nil {
		t.Fatalf("verify after rotate: %v", err)
	}
}

func TestRestoreRejectsUnsupportedVersion(t *testing.T) {
	l := impl.NewGapLedger(impl.LedgerConfig{Capacity: 4})
	if err := l.Restore(impl.LedgerSnapshot{Version: 2}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	src := impl.NewGapLedger(impl.LedgerConfig{Capacity: 4})
	if _, err := src.Append(impl.LevelInfo, "a"); err != nil {
		t.Fatalf("append a: %v", err)
	}
	if _, err := src.Append(impl.LevelWarn, "b"); err != nil {
		t.Fatalf("append b: %v", err)
	}
	snap := src.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewGapLedger(impl.LedgerConfig{Capacity: 4})
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore snapshot: %v", err)
	}
	if got := restored.Len(); got != 2 {
		t.Fatalf("restored Len = %d, want 2", got)
	}
	if got := restored.NextSeq(); got != 3 {
		t.Fatalf("restored NextSeq = %d, want 3", got)
	}
	got := restored.Peek()
	if len(got) != 2 || got[0].Payload != "a" || got[1].Payload != "b" {
		t.Fatalf("unexpected restored buffer: %+v", got)
	}
}

func TestReadRejectsUnjustifiedGap(t *testing.T) {
	l := impl.NewGapLedger(impl.LedgerConfig{Capacity: 4})
	snap := impl.LedgerSnapshot{
		Version: 1,
		Next:    5,
		Records: []impl.Entry{{Seq: 1, Payload: "a"}, {Seq: 4, Payload: "d"}},
	}
	if err := l.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if _, err := l.Read(2); !errors.Is(err, impl.ErrTampered) {
		t.Fatalf("want ErrTampered, got %v", err)
	}
}
