package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
)

const deliveryShared = "ghp_A1b2C3d4E5f6G7h8I9j0"

func deliveryScan(t *testing.T, l *SecretLedger, path, value string) []Finding {
	t.Helper()
	out, err := l.ScanFile(path, []string{`k := "` + value + `"`})
	if err != nil {
		t.Fatalf("ScanFile(%s): %v", path, err)
	}
	return out
}

func TestLedgerDeliveryCrossFileDedupTwoPaths(t *testing.T) {
	l := NewLedger(ScanConfig{})
	pathA := "services/order-center/cmd/auth.go"
	pathB := "services/payment-worker/internal/token.go"

	outA := deliveryScan(t, l, pathA, deliveryShared)
	if len(outA) != 1 || outA[0].Occurrences != 1 || len(outA[0].Locations) != 1 {
		t.Fatalf("path A contribution = %+v", outA)
	}
	outB := deliveryScan(t, l, pathB, deliveryShared)
	if len(outB) != 1 {
		t.Fatalf("path B contribution len = %d, want 1", len(outB))
	}
	merged := outB[0]
	if merged.Occurrences != 2 {
		t.Fatalf("Occurrences = %d, want 2", merged.Occurrences)
	}
	wantLocations := []string{pathA, pathB}
	if len(merged.Locations) != 2 || merged.Locations[0] != wantLocations[0] || merged.Locations[1] != wantLocations[1] {
		t.Fatalf("Locations = %v, want %v", merged.Locations, wantLocations)
	}
	all := l.Findings()
	if len(all) != 1 {
		t.Fatalf("Findings = %d, want 1: %+v", len(all), all)
	}
	if all[0].Value != deliveryShared || all[0].Occurrences != 2 || len(all[0].Locations) != 2 {
		t.Fatalf("table record = %+v", all[0])
	}
	progress, err := l.Progress()
	if err != nil {
		t.Fatalf("Progress: %v", err)
	}
	if progress.Files != 2 || progress.Scanned != 2 || progress.Skipped != 0 {
		t.Fatalf("Progress = %+v", progress)
	}
	if stats := l.Stats(); stats.Findings != 1 || stats.Scanned != 2 {
		t.Fatalf("Stats = %+v", stats)
	}

	if err := l.MarkScanned("ops/manual.go"); err != nil {
		t.Fatalf("MarkScanned: %v", err)
	}
	progress, _ = l.Progress()
	if progress.Files != 2 || progress.Scanned != 3 {
		t.Fatalf("after MarkScanned Progress = %+v, want Files=2 Scanned=3", progress)
	}
}

func TestLedgerDeliveryCapacityKeepsTwo(t *testing.T) {
	l := NewLedger(ScanConfig{Threshold: 3.5, Capacity: 2})
	values := []string{
		"ghp_0123456789abcdef",
		"ghp_0123456789abcdefghij",
		"ghp_0123456789abcdefghijABCDEFGHIJ",
	}
	for i, value := range values {
		deliveryScan(t, l, fmt.Sprintf("cap-%d.go", i), value)
	}
	all := l.Findings()
	if len(all) != 2 {
		t.Fatalf("Findings = %d, want 2", len(all))
	}
	if all[0].Value != values[2] || all[1].Value != values[1] {
		t.Fatalf("kept order = %q, %q; want %q, %q", all[0].Value, all[1].Value, values[2], values[1])
	}
	if stats := l.Stats(); stats.Dropped != 1 || stats.Findings != 2 {
		t.Fatalf("Stats = %+v, want Dropped=1 Findings=2", stats)
	}
}

func TestLedgerDeliveryReplacementIsPathScoped(t *testing.T) {
	l := NewLedger(ScanConfig{})
	pathSharedA := "svc-a/auth.go"
	pathSharedB := "svc-b/token.go"
	deliveryScan(t, l, pathSharedA, deliveryShared)
	deliveryScan(t, l, pathSharedB, deliveryShared)

	// A 路径内容改为另一个不同长度指纹的旧值；共享凭据应只保留 B 路径。
	newForA := "ghp_0123456789abcdef"
	deliveryScan(t, l, pathSharedA, newForA)
	all := l.Findings()
	if len(all) != 2 {
		t.Fatalf("after A change Findings = %d, want 2: %+v", len(all), all)
	}
	var shared *Finding
	for i := range all {
		if all[i].Value == deliveryShared {
			shared = &all[i]
		}
	}
	if shared == nil {
		t.Fatalf("shared credential missing after A replacement: %+v", all)
	}
	if shared.Occurrences != 1 || len(shared.Locations) != 1 || shared.Locations[0] != pathSharedB {
		t.Fatalf("shared record after A replacement = %+v, want only %s", shared, pathSharedB)
	}

	// B 路径改成低熵内容后，共享指纹彻底消失，A 的新发现保留。
	out, err := l.ScanFile(pathSharedB, []string{`k := "sk_live_aaaaaaaaaa"`})
	if err != nil {
		t.Fatalf("rescan B: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("low-entropy rescan B returned %d findings", len(out))
	}
	all = l.Findings()
	if len(all) != 1 || all[0].Value != newForA || len(all[0].Locations) != 1 || all[0].Locations[0] != pathSharedA {
		t.Fatalf("final Findings = %+v, want only %s at %s", all, newForA, pathSharedA)
	}
}

func TestLedgerPrefixRegistryThreeClasses(t *testing.T) {
	cases := []struct {
		line string
		kind string
	}{
		{`aws := "AKIAIOSFODNN7EXAMPLE"`, "aws"},
		{`gl := "glpat-7Qf2Zx9K4mP6vR8sT3wY"`, "gitlab"},
		{`slack := "xoxb-A1b2C3d4E5f6G7h8I9j0K1"`, "slack"},
		{`gh := "ghp_A1b2C3d4E5f6G7h8I9j0"`, "github"},
	}
	for _, tc := range cases {
		l := NewLedger(ScanConfig{})
		out, err := l.ScanFile("src/secret.go", []string{tc.line})
		if err != nil {
			t.Fatalf("scan %q: %v", tc.line, err)
		}
		if len(out) != 1 || out[0].Kind != tc.kind {
			t.Fatalf("line %q -> %+v, want kind %s", tc.line, out, tc.kind)
		}
	}

	l := NewLedger(ScanConfig{})
	out, err := l.ScanFile("src/plain.go", []string{`const x = "mycustomprefix_abcdefghijklmnop"`})
	if err != nil {
		t.Fatalf("scan unknown prefix: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("unregistered prefix produced findings: %+v", out)
	}
}

func TestLedgerThresholdComparisonIsInclusive(t *testing.T) {
	l := NewLedger(ScanConfig{})
	entropy := l.Entropy(deliveryShared)

	equal := NewLedger(ScanConfig{Threshold: entropy, Capacity: 256})
	if out := deliveryScan(t, equal, "eq.go", deliveryShared); len(out) != 1 {
		t.Fatalf("threshold == entropy (%.6f) should hit, got %+v", entropy, out)
	}

	above := NewLedger(ScanConfig{Threshold: entropy + 1e-9, Capacity: 256})
	if out := deliveryScan(t, above, "above.go", deliveryShared); len(out) != 0 {
		t.Fatalf("threshold above entropy should miss, got %+v", out)
	}
}

func TestLedgerAllowPathPrefixBoundaryAndValueExactness(t *testing.T) {
	l := NewLedger(ScanConfig{})
	if err := l.Allow("testdata/", deliveryShared); err != nil {
		t.Fatalf("Allow: %v", err)
	}
	if out := deliveryScan(t, l, "testdata/fixture.go", deliveryShared); len(out) != 0 {
		t.Fatalf("prefix-matched path should be exempt: %+v", out)
	}
	// 前缀边界：testdata2/ 不以 testdata/ 开头。
	if out := deliveryScan(t, l, "testdata2/fixture.go", deliveryShared); len(out) != 1 {
		t.Fatalf("non-prefix path should still detect: %+v", out)
	}
	// 值必须完全相等。
	other := "ghp_0123456789abcdef"
	if out := deliveryScan(t, l, "testdata/other.go", other); len(out) != 1 {
		t.Fatalf("different value under same prefix should be detected: %+v", out)
	}
	if stats := l.Stats(); stats.Exempted != 1 {
		t.Fatalf("Exempted = %d, want 1", stats.Exempted)
	}
	if err := l.Allow("", deliveryShared); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty prefix error = %v", err)
	}
	if err := l.Allow("testdata/", ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty value error = %v", err)
	}
}

func TestLedgerSnapshotRoundTripWithCounters(t *testing.T) {
	l := NewLedger(ScanConfig{Threshold: 3.5, Capacity: 1})
	deliveryScan(t, l, "cap-low.go", "ghp_0123456789abcdef")
	deliveryScan(t, l, "cap-high.go", "ghp_0123456789abcdefghijABCDEFGHIJ")
	if _, err := l.ScanFile("low.go", []string{`k := "sk_live_aaaaaaaaaa"`}); err != nil {
		t.Fatalf("low scan: %v", err)
	}
	if err := l.Allow("fixtures/", "AKIAIOSFODNN7EXAMPLE"); err != nil {
		t.Fatalf("Allow: %v", err)
	}
	if _, err := l.ScanFile("fixtures/example.go", []string{`k := "AKIAIOSFODNN7EXAMPLE"`}); err != nil {
		t.Fatalf("fixture scan: %v", err)
	}

	before := l.Stats()
	snap, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("Version = %d, want 1", snap.Version)
	}
	if snap.Dropped != 1 || snap.Skipped != 2 || snap.Exempted != 1 {
		t.Fatalf("snapshot counters = skipped %d exempted %d dropped %d", snap.Skipped, snap.Exempted, snap.Dropped)
	}
	if len(snap.Files) != 4 || len(snap.Scanned) != 4 {
		t.Fatalf("snapshot files=%d scanned=%d, want 4/4", len(snap.Files), len(snap.Scanned))
	}

	restored := NewLedger(ScanConfig{})
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	after := restored.Stats()
	if after != before {
		t.Fatalf("stats after restore = %+v, want %+v", after, before)
	}
	progress, err := restored.Progress()
	if err != nil {
		t.Fatalf("Progress after restore: %v", err)
	}
	if progress.Files != 4 || progress.Scanned != 4 {
		t.Fatalf("progress after restore = %+v, want Files=4 Scanned=4", progress)
	}
	got := restored.Findings()
	if len(got) != 1 || got[0].Value != "ghp_0123456789abcdefghijABCDEFGHIJ" {
		t.Fatalf("restored findings = %+v", got)
	}
	if err := restored.Restore(LedgerState{Version: 2}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("version 2 restore error = %v, want ErrInvalidInput", err)
	}

	// 快照与 Restore 均为深拷贝：事后修改快照不得影响原账本或恢复结果。
	snap.Findings[0].Value = "mutated"
	snap.Files["tampered"] = 1
	snap.Scanned = append(snap.Scanned, "extra.go")
	if got := l.Findings(); len(got) != 1 || got[0].Value == "mutated" {
		t.Fatalf("snapshot mutation leaked into ledger: %+v", got)
	}
	if got := restored.Findings(); len(got) != 1 || got[0].Value == "mutated" {
		t.Fatalf("snapshot mutation leaked into restored ledger: %+v", got)
	}
	if progress, _ := restored.Progress(); progress.Files != 4 || progress.Scanned != 4 {
		t.Fatalf("restored progress changed after snapshot mutation: %+v", progress)
	}
}

func TestLedgerConcurrentCrossFileDedupAtomic(t *testing.T) {
	l := NewLedger(ScanConfig{})
	const goroutines = 32
	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			path := fmt.Sprintf("svc-%02d/secret.go", i)
			if _, err := l.ScanFile(path, []string{`token := "` + deliveryShared + `"`}); err != nil {
				t.Errorf("concurrent scan %s: %v", path, err)
				return
			}
			_ = l.Findings()
			_ = l.Stats()
			_, _ = l.Progress()
			_, _ = l.Snapshot()
			if i%4 == 0 {
				_ = l.MarkScanned(fmt.Sprintf("manual-%02d.go", i))
			}
			if i%5 == 0 {
				_ = l.Allow("unused/", deliveryShared)
			}
		}(i)
	}
	wg.Wait()

	all := l.Findings()
	if len(all) != 1 {
		t.Fatalf("concurrent findings = %d, want 1: %+v", len(all), all)
	}
	f := all[0]
	if f.Occurrences != goroutines {
		t.Fatalf("Occurrences = %d, want %d (double counting?)", f.Occurrences, goroutines)
	}
	if len(f.Locations) != goroutines {
		t.Fatalf("Locations = %d, want %d", len(f.Locations), goroutines)
	}
	seen := make(map[string]struct{}, len(f.Locations))
	for _, loc := range f.Locations {
		if _, dup := seen[loc]; dup {
			t.Fatalf("duplicate location %s", loc)
		}
		seen[loc] = struct{}{}
	}
	if stats := l.Stats(); stats.Findings != 1 || stats.Scanned < goroutines {
		t.Fatalf("Stats = %+v", stats)
	}
}
