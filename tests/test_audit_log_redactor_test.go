package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-sys-06"
)

func newWriter(t *testing.T, max int, rules ...impl.RedactRule) *impl.AuditSegmentWriter {
	t.Helper()
	return impl.NewAuditSegmentWriter(impl.SegmentConfig{MaxRecords: max, Rules: rules})
}

func appendRecord(t *testing.T, w *impl.AuditSegmentWriter, rec impl.AuditRecord) int {
	t.Helper()
	index, err := w.Append(rec)
	if err != nil {
		t.Fatalf("append seq %d: %v", rec.Seq, err)
	}
	return index
}

func TestAppendMasksExactField(t *testing.T) {
	w := newWriter(t, 8, impl.RedactRule{Field: "password", Mode: impl.RedactMask})
	index := appendRecord(t, w, impl.AuditRecord{Kind: "login", Fields: map[string]string{
		"password": "hunter2",
		"action":   "open",
	}})
	rec, ok := w.RecordAt(index, 1)
	if !ok {
		t.Fatal("record 1 missing")
	}
	if rec.Fields["password"] != "***" {
		t.Fatalf("password = %q, want ***", rec.Fields["password"])
	}
	if rec.Seq != 1 {
		t.Fatalf("seq = %d, want 1", rec.Seq)
	}
}

func TestAppendAppliesPrefixRule(t *testing.T) {
	w := newWriter(t, 8, impl.RedactRule{Field: "sec", Prefix: true, Mode: impl.RedactMask})
	index := appendRecord(t, w, impl.AuditRecord{Kind: "call", Fields: map[string]string{
		"secret_token": "abc",
	}})
	rec, ok := w.RecordAt(index, 1)
	if !ok || rec.Fields["secret_token"] != "***" {
		t.Fatalf("record = %+v/%v, want secret_token masked", rec, ok)
	}
}

func TestAppendTailKeepsLastChars(t *testing.T) {
	w := newWriter(t, 8, impl.RedactRule{Field: "card", Mode: impl.RedactTail, Keep: 4})
	index := appendRecord(t, w, impl.AuditRecord{Kind: "pay", Fields: map[string]string{
		"card": "4111111111111234",
	}})
	rec, ok := w.RecordAt(index, 1)
	if !ok {
		t.Fatal("record missing")
	}
	if rec.Fields["card"] != "************1234" {
		t.Fatalf("card = %q", rec.Fields["card"])
	}
}

func TestAppendTailKeepsShortValue(t *testing.T) {
	w := newWriter(t, 8, impl.RedactRule{Field: "card", Mode: impl.RedactTail, Keep: 4})
	index := appendRecord(t, w, impl.AuditRecord{Kind: "pay", Fields: map[string]string{"card": "ab"}})
	rec, ok := w.RecordAt(index, 1)
	if !ok || rec.Fields["card"] != "ab" {
		t.Fatalf("record = %+v/%v, want card unchanged", rec, ok)
	}
}

func TestAppendRotatesSegment(t *testing.T) {
	w := newWriter(t, 2)
	for i := 0; i < 3; i++ {
		appendRecord(t, w, impl.AuditRecord{Kind: "tick"})
	}
	segments := w.Segments()
	if len(segments) != 2 {
		t.Fatalf("segments = %d, want 2", len(segments))
	}
	if segments[1].Records != 1 {
		t.Fatalf("second segment records = %d, want 1", segments[1].Records)
	}
	if got := w.Current(); got != 1 {
		t.Fatalf("current = %d, want 1", got)
	}
	if got := w.Stats().Rotations; got != 1 {
		t.Fatalf("rotations = %d, want 1", got)
	}
}

func TestAppendRejectsOutOfOrderSeq(t *testing.T) {
	w := newWriter(t, 8)
	appendRecord(t, w, impl.AuditRecord{Seq: 5, Kind: "tick"})
	if _, err := w.Append(impl.AuditRecord{Seq: 3, Kind: "tick"}); !errors.Is(err, impl.ErrOutOfOrder) {
		t.Fatalf("want ErrOutOfOrder, got %v", err)
	}
}

func TestAppendRejectsEmptyKind(t *testing.T) {
	w := newWriter(t, 8)
	if _, err := w.Append(impl.AuditRecord{Fields: map[string]string{"a": "b"}}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestAppendCopiesFields(t *testing.T) {
	w := newWriter(t, 8, impl.RedactRule{Field: "password", Mode: impl.RedactMask})
	fields := map[string]string{"password": "hunter2"}
	index, err := w.Append(impl.AuditRecord{Kind: "login", Fields: fields})
	if err != nil {
		t.Fatalf("append: %v", err)
	}
	fields["password"] = "changed"
	rec, ok := w.RecordAt(index, 1)
	if !ok || rec.Fields["password"] != "***" {
		t.Fatalf("record = %+v/%v, want stored copy", rec, ok)
	}
}

func TestRecordsPreservesOrder(t *testing.T) {
	w := newWriter(t, 8)
	for seq := 1; seq <= 3; seq++ {
		appendRecord(t, w, impl.AuditRecord{Seq: seq, Kind: "tick"})
	}
	records, err := w.Records(0)
	if err != nil {
		t.Fatalf("records: %v", err)
	}
	if len(records) != 3 {
		t.Fatalf("records = %d, want 3", len(records))
	}
	for i, rec := range records {
		if rec.Seq != i+1 {
			t.Fatalf("record %d seq = %d, want %d", i, rec.Seq, i+1)
		}
	}
}

func TestGapsReportsMissingRange(t *testing.T) {
	w := newWriter(t, 8)
	appendRecord(t, w, impl.AuditRecord{Seq: 1, Kind: "tick"})
	appendRecord(t, w, impl.AuditRecord{Seq: 4, Kind: "tick"})
	gaps := w.Gaps(0)
	if len(gaps) != 1 || gaps[0].From != 2 || gaps[0].To != 3 {
		t.Fatalf("gaps = %+v, want [{2 3}]", gaps)
	}
}

func TestSegmentOutOfRange(t *testing.T) {
	w := newWriter(t, 8)
	appendRecord(t, w, impl.AuditRecord{Kind: "tick"})
	if _, ok := w.Segment(3); ok {
		t.Fatal("segment 3 must not exist")
	}
	if _, err := w.Records(3); !errors.Is(err, impl.ErrNoSegment) {
		t.Fatalf("want ErrNoSegment, got %v", err)
	}
}

func TestStatsCounters(t *testing.T) {
	w := newWriter(t, 2, impl.RedactRule{Field: "password", Mode: impl.RedactMask})
	appendRecord(t, w, impl.AuditRecord{Kind: "login", Fields: map[string]string{"password": "a"}})
	appendRecord(t, w, impl.AuditRecord{Kind: "login", Fields: map[string]string{"password": "b"}})
	appendRecord(t, w, impl.AuditRecord{Kind: "login"})
	stats := w.Stats()
	if stats.Written != 3 || stats.Redacted != 2 || stats.Rotations != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if got := w.Total(); got != 3 {
		t.Fatalf("total = %d, want 3", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	w := newWriter(t, 4, impl.RedactRule{Field: "password", Mode: impl.RedactMask})
	appendRecord(t, w, impl.AuditRecord{Kind: "login", Fields: map[string]string{"password": "a"}})
	appendRecord(t, w, impl.AuditRecord{Kind: "login", Fields: map[string]string{"password": "b"}})
	state, err := w.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Version != 1 {
		t.Fatalf("version = %d, want 1", state.Version)
	}
	restored := newWriter(t, 4)
	if err := restored.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	rec, ok := restored.RecordAt(0, 2)
	if !ok || rec.Fields["password"] != "***" {
		t.Fatalf("restored record = %+v/%v", rec, ok)
	}
	index := appendRecord(t, restored, impl.AuditRecord{Kind: "login", Fields: map[string]string{"password": "c"}})
	if index != 0 {
		t.Fatalf("append after restore index = %d, want 0", index)
	}
	if got := restored.Total(); got != 3 {
		t.Fatalf("total after restore = %d, want 3", got)
	}
}

func TestRestoreRejectsBadVersion(t *testing.T) {
	w := newWriter(t, 4)
	if err := w.Restore(impl.SegmentState{Version: 9}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestSetRulesRejectsEmptyField(t *testing.T) {
	w := newWriter(t, 4)
	if err := w.SetRules([]impl.RedactRule{{Mode: impl.RedactMask}}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
