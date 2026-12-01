package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-vuln-10"
)

const gibValue = "ghp_A1b2C3d4E5f6G7h8I9j0"
const stripeValue = "sk_live_Zx9Yw8Vu7Ts6Rq5Po4"
const lowValue = "sk_live_aaaaaaaaaa"

func scanLine(t *testing.T, l *impl.SecretLedger, path, line string) []impl.Finding {
	t.Helper()
	out, err := l.ScanFile(path, []string{line})
	if err != nil {
		t.Fatalf("scan %s: %v", path, err)
	}
	return out
}

func TestScanFileFindsHighEntropySecret(t *testing.T) {
	l := impl.NewLedger(impl.ScanConfig{})
	out, err := l.ScanFile("cmd/main.go", []string{`token := "` + gibValue + `"`})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("findings = %d, want 1", len(out))
	}
	f := out[0]
	if f.Kind != "github" || f.Value != gibValue {
		t.Fatalf("finding = %+v", f)
	}
	if f.Occurrences != 1 || len(f.Locations) != 1 || f.Locations[0] != "cmd/main.go" {
		t.Fatalf("occurrences/locations = %d/%v", f.Occurrences, f.Locations)
	}
	stats := l.Stats()
	if stats.Findings != 1 || stats.Scanned != 1 || stats.Skipped != 0 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestEntropyValues(t *testing.T) {
	l := impl.NewLedger(impl.ScanConfig{})
	if got := l.Entropy("aaaa"); got != 0 {
		t.Fatalf("entropy aaaa = %v, want 0", got)
	}
	if got := l.Entropy("ab"); got != 1 {
		t.Fatalf("entropy ab = %v, want 1", got)
	}
	if got := l.Entropy("abcd"); got != 2 {
		t.Fatalf("entropy abcd = %v, want 2", got)
	}
	if got := l.Entropy(""); got != 0 {
		t.Fatalf("entropy empty = %v, want 0", got)
	}
}

func TestScanFileIgnoresLowEntropy(t *testing.T) {
	l := impl.NewLedger(impl.ScanConfig{})
	out, err := l.ScanFile("config/settings.go", []string{`key := "` + lowValue + `"`})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("findings = %d, want 0", len(out))
	}
	progress, err := l.Progress()
	if err != nil {
		t.Fatalf("progress: %v", err)
	}
	if progress.Skipped != 1 || progress.Scanned != 1 {
		t.Fatalf("progress = %+v", progress)
	}
}

func TestScanFileIgnoresUnknownPrefix(t *testing.T) {
	l := impl.NewLedger(impl.ScanConfig{})
	out, err := l.ScanFile("internal/util.go", []string{`const sample = "abcdefghijklmnopqrstuvwx"`})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("findings = %d, want 0", len(out))
	}
	if got := l.Stats().Findings; got != 0 {
		t.Fatalf("findings = %d, want 0", got)
	}
}

func TestFindingsSortedByEntropyDesc(t *testing.T) {
	l := impl.NewLedger(impl.ScanConfig{})
	scanLine(t, l, "a/one.go", `a := "`+gibValue+`"`)
	scanLine(t, l, "b/two.go", `b := "`+stripeValue+`"`)
	got := l.Findings()
	if len(got) != 2 {
		t.Fatalf("findings = %d, want 2", len(got))
	}
	if got[0].Value != stripeValue || got[1].Value != gibValue {
		t.Fatalf("order = %q then %q", got[0].Value, got[1].Value)
	}
}

func TestAllowExemptsRegisteredPath(t *testing.T) {
	l := impl.NewLedger(impl.ScanConfig{})
	if err := l.Allow("testdata/", stripeValue); err != nil {
		t.Fatalf("allow: %v", err)
	}
	out, err := l.ScanFile("testdata/fixture.go", []string{`key := "` + stripeValue + `"`})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("findings = %d, want 0", len(out))
	}
	if got := l.Stats().Exempted; got != 1 {
		t.Fatalf("exempted = %d, want 1", got)
	}
}

func TestAllowRejectsInvalidInput(t *testing.T) {
	l := impl.NewLedger(impl.ScanConfig{})
	if err := l.Allow("", stripeValue); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty prefix: want ErrInvalidInput, got %v", err)
	}
	if err := l.Allow("testdata/", ""); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty value: want ErrInvalidInput, got %v", err)
	}
}

func TestAllowIsIdempotent(t *testing.T) {
	l := impl.NewLedger(impl.ScanConfig{})
	if err := l.Allow("testdata/", stripeValue); err != nil {
		t.Fatalf("first allow: %v", err)
	}
	if err := l.Allow("testdata/", stripeValue); err != nil {
		t.Fatalf("second allow: %v", err)
	}
	if _, err := l.ScanFile("testdata/fixture.go", []string{`key := "` + stripeValue + `"`}); err != nil {
		t.Fatalf("scan: %v", err)
	}
	if got := l.Stats().Exempted; got != 1 {
		t.Fatalf("exempted = %d, want 1", got)
	}
}

func TestScanFileIdempotent(t *testing.T) {
	l := impl.NewLedger(impl.ScanConfig{})
	lines := []string{`token := "` + gibValue + `"`}
	if _, err := l.ScanFile("cmd/main.go", lines); err != nil {
		t.Fatalf("first scan: %v", err)
	}
	out, err := l.ScanFile("cmd/main.go", lines)
	if err != nil {
		t.Fatalf("second scan: %v", err)
	}
	if len(out) != 1 || out[0].Occurrences != 1 {
		t.Fatalf("after rescan: %+v", out)
	}
	if got := len(l.Findings()); got != 1 {
		t.Fatalf("findings = %d, want 1", got)
	}
	progress, err := l.Progress()
	if err != nil {
		t.Fatalf("progress: %v", err)
	}
	if progress.Scanned != 1 || progress.Skipped != 0 {
		t.Fatalf("progress = %+v", progress)
	}
}

func TestScanFileReplacesAfterContentChange(t *testing.T) {
	l := impl.NewLedger(impl.ScanConfig{})
	oldValue := "ghp_0123456789abcdef"
	if _, err := l.ScanFile("deploy/env.go", []string{`k := "` + oldValue + `"`}); err != nil {
		t.Fatalf("first scan: %v", err)
	}
	out, err := l.ScanFile("deploy/env.go", []string{`k := "` + gibValue + `"`})
	if err != nil {
		t.Fatalf("second scan: %v", err)
	}
	if len(out) != 1 || out[0].Value != gibValue {
		t.Fatalf("out = %+v", out)
	}
	all := l.Findings()
	if len(all) != 1 || all[0].Value != gibValue {
		t.Fatalf("findings = %+v", all)
	}
}

func TestCapacityKeepsTopEntropy(t *testing.T) {
	l := impl.NewLedger(impl.ScanConfig{Threshold: 3.5, Capacity: 2})
	first := "ghp_0123456789abcdef"
	second := "ghp_0123456789abcdefghij"
	third := "ghp_0123456789abcdefghijABCDEFGHIJ"
	scanLine(t, l, "a.go", `v := "`+first+`"`)
	scanLine(t, l, "b.go", `v := "`+second+`"`)
	scanLine(t, l, "c.go", `v := "`+third+`"`)
	all := l.Findings()
	if len(all) != 2 {
		t.Fatalf("findings = %d, want 2", len(all))
	}
	if all[0].Value != third || all[1].Value != second {
		t.Fatalf("kept = %q, %q", all[0].Value, all[1].Value)
	}
	if got := l.Stats().Dropped; got != 1 {
		t.Fatalf("dropped = %d, want 1", got)
	}
}

func TestProgressTracksScannedFiles(t *testing.T) {
	l := impl.NewLedger(impl.ScanConfig{})
	if err := l.MarkScanned("a.go"); err != nil {
		t.Fatalf("mark: %v", err)
	}
	if err := l.MarkScanned("a.go"); err != nil {
		t.Fatalf("mark again: %v", err)
	}
	progress, err := l.Progress()
	if err != nil {
		t.Fatalf("progress: %v", err)
	}
	if progress.Scanned != 1 {
		t.Fatalf("scanned = %d, want 1", progress.Scanned)
	}
	if err := l.MarkScanned(""); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty path: want ErrInvalidInput, got %v", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	l := impl.NewLedger(impl.ScanConfig{})
	scanLine(t, l, "cmd/main.go", `token := "`+gibValue+`"`)
	snap, err := l.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 || len(snap.Findings) != 1 {
		t.Fatalf("snapshot = %+v", snap)
	}
	restored := impl.NewLedger(impl.ScanConfig{})
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	all := restored.Findings()
	if len(all) != 1 || all[0].Value != gibValue {
		t.Fatalf("findings after restore = %+v", all)
	}
	progress, err := restored.Progress()
	if err != nil {
		t.Fatalf("progress: %v", err)
	}
	if progress.Scanned != 1 {
		t.Fatalf("scanned after restore = %d, want 1", progress.Scanned)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	l := impl.NewLedger(impl.ScanConfig{})
	if err := l.Restore(impl.LedgerState{Version: 4}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestScanFileRejectsEmptyPath(t *testing.T) {
	l := impl.NewLedger(impl.ScanConfig{})
	if _, err := l.ScanFile("", []string{"x"}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
