package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

type testClock struct {
	t time.Time
}

func (c *testClock) now() time.Time { return c.t }

func newTestGraph(ttl time.Duration, capacity int, clock *testClock) *LinkGraph {
	return NewLinkGraph(LinkConfig{QuarantineTTL: ttl, QuarantineCapacity: capacity, Now: clock.now})
}

// TestConcurrentLinkContention 两个账号高并发争夺同一标识：只能有一个成功，
// 拒绝数与成功数之和等于尝试次数，Owner 任何时刻只指向一个账号。
func TestConcurrentLinkContention(t *testing.T) {
	clock := &testClock{t: time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)}
	g := newTestGraph(time.Hour, 16, clock)

	const goroutines = 64
	const attempts = 50
	var wg sync.WaitGroup
	var successes, taken, quarantined, duplicates int64
	var mu sync.Mutex

	for i := 0; i < goroutines; i++ {
		accountID := fmt.Sprintf("acct-%02d", i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < attempts; j++ {
				err := g.Link(accountID, " GitHub ", "org-1")
				switch {
				case err == nil:
					mu.Lock()
					successes++
					mu.Unlock()
				case errors.Is(err, ErrSubjectTaken):
					mu.Lock()
					taken++
					mu.Unlock()
				case errors.Is(err, ErrAlreadyLinked):
					mu.Lock()
					duplicates++
					mu.Unlock()
				case errors.Is(err, ErrQuarantined):
					mu.Lock()
					quarantined++
					mu.Unlock()
				default:
					t.Errorf("unexpected error: %v", err)
				}
			}
		}()
	}
	wg.Wait()

	if successes != 1 {
		t.Fatalf("successes = %d, want exactly 1", successes)
	}
	if successes+taken+quarantined+duplicates != goroutines*attempts {
		t.Fatalf("attempts mismatch: %d+%d+%d+%d != %d", successes, taken, quarantined, duplicates, goroutines*attempts)
	}
	owner, ok := g.Owner("github", "org-1")
	if !ok || owner == "" {
		t.Fatalf("owner = %q/%v, want single account", owner, ok)
	}
	if g.Count() != 1 {
		t.Fatalf("count = %d, want 1", g.Count())
	}
	if got := g.Stats().Rejected; int64(got) != taken {
		t.Fatalf("stats rejected = %d, want %d", got, taken)
	}
}

// TestConcurrentOwnerConsistency 边绑定边解绑边查询，统计与归属始终自洽。
func TestConcurrentOwnerConsistency(t *testing.T) {
	clock := &testClock{t: time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)}
	g := newTestGraph(time.Minute, 32, clock)
	_ = g.SetPassword("acct-a", true)
	_ = g.SetPassword("acct-b", true)

	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			acct := fmt.Sprintf("acct-%c", 'a'+i%2)
			for {
				select {
				case <-stop:
					return
				default:
				}
				_ = g.Link(acct, "github", "hot-subject")
				if _, ok := g.Owner("github", "hot-subject"); ok {
					if g.Stats().Links != g.Count() {
						t.Errorf("stats links %d != count %d", g.Stats().Links, g.Count())
					}
				}
				_ = g.Unlink(acct, "github", "hot-subject")
			}
		}(i)
	}
	time.Sleep(150 * time.Millisecond)
	close(stop)
	wg.Wait()

	if g.Stats().Links != g.Count() {
		t.Fatalf("final links %d != count %d", g.Stats().Links, g.Count())
	}
}

// TestQuarantineEntryAndExit 记录检疫进入时点与脱离时点，到期后可立即重绑。
func TestQuarantineEntryAndExit(t *testing.T) {
	start := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	clock := &testClock{t: start}
	g := newTestGraph(time.Hour, 8, clock)
	_ = g.SetPassword("acct-a", true)
	if err := g.Link("acct-a", "github", "42"); err != nil {
		t.Fatalf("link: %v", err)
	}
	if err := g.Unlink("acct-a", "github", "42"); err != nil {
		t.Fatalf("unlink: %v", err)
	}

	entries := g.QuarantineList()
	if len(entries) != 1 {
		t.Fatalf("quarantine entries = %d, want 1", len(entries))
	}
	entry := entries[0]
	if !entry.ReleasedAt.Equal(start) || !entry.ExpiresAt.Equal(start.Add(time.Hour)) {
		t.Fatalf("timing = %s -> %s, want %s -> %s", entry.ReleasedAt, entry.ExpiresAt, start, start.Add(time.Hour))
	}
	if !g.IsQuarantined("github", "42") {
		t.Fatal("subject should be quarantined")
	}
	if err := g.Link("acct-b", "github", "42"); !errors.Is(err, ErrQuarantined) {
		t.Fatalf("rebind in quarantine = %v, want ErrQuarantined", err)
	}

	clock.t = start.Add(time.Hour)
	if g.IsQuarantined("github", "42") {
		t.Fatal("subject should be released exactly at expiry")
	}
	if len(g.QuarantineList()) != 0 {
		t.Fatal("expired entry must leave QuarantineList")
	}
	if err := g.Link("acct-b", "github", "42"); err != nil {
		t.Fatalf("rebind after expiry: %v", err)
	}
	if owner, ok := g.Owner("github", "42"); !ok || owner != "acct-b" {
		t.Fatalf("owner = %q/%v, want acct-b/true", owner, ok)
	}
}

// TestZeroTTLAllowsImmediateRebind 检疫时长为零时不留记录，解绑后立即重绑。
func TestZeroTTLAllowsImmediateRebind(t *testing.T) {
	clock := &testClock{t: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)}
	g := newTestGraph(0, 0, clock)
	_ = g.SetPassword("acct-a", true)
	if err := g.Link("acct-a", "github", "42"); err != nil {
		t.Fatalf("link: %v", err)
	}
	if err := g.Unlink("acct-a", "github", "42"); err != nil {
		t.Fatalf("unlink: %v", err)
	}
	if g.IsQuarantined("github", "42") || len(g.QuarantineList()) != 0 {
		t.Fatal("zero TTL must not keep quarantine records")
	}
	if err := g.Link("acct-b", "github", "42"); err != nil {
		t.Fatalf("immediate rebind: %v", err)
	}
}

// TestLastCredentialInterception 无口令且仅剩一条绑定时拦截解绑，状态完全不变。
func TestLastCredentialInterception(t *testing.T) {
	clock := &testClock{t: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)}
	g := newTestGraph(time.Hour, 8, clock)
	if err := g.Link("acct-a", "github", "42"); err != nil {
		t.Fatalf("link: %v", err)
	}
	if err := g.Unlink("acct-a", "github", "42"); !errors.Is(err, ErrLastCredential) {
		t.Fatalf("unlink = %v, want ErrLastCredential", err)
	}
	if owner, ok := g.Owner("github", "42"); !ok || owner != "acct-a" {
		t.Fatalf("owner = %q/%v, want acct-a/true", owner, ok)
	}
	if g.Count() != 1 || g.Stats().Quarantined != 0 || len(g.QuarantineList()) != 0 {
		t.Fatal("intercepted unlink must not change any state")
	}
	if links := g.ListLinks("acct-a"); len(links) != 1 {
		t.Fatalf("links = %d, want 1 retained", len(links))
	}

	_ = g.SetPassword("acct-a", true)
	if err := g.Unlink("acct-a", "github", "42"); err != nil {
		t.Fatalf("unlink with password: %v", err)
	}
	if _, ok := g.Owner("github", "42"); ok {
		t.Fatal("owner should be gone after permitted unlink")
	}
}

// TestUnlinkRejectsWrongAccount 非归属账号解绑返回 ErrNotLinked 且状态不变。
func TestUnlinkRejectsWrongAccount(t *testing.T) {
	clock := &testClock{t: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)}
	g := newTestGraph(time.Hour, 8, clock)
	_ = g.Link("acct-a", "github", "42")
	if err := g.Unlink("acct-b", "github", "42"); !errors.Is(err, ErrNotLinked) {
		t.Fatalf("wrong-account unlink = %v, want ErrNotLinked", err)
	}
	if owner, ok := g.Owner("github", "42"); !ok || owner != "acct-a" {
		t.Fatalf("owner = %q/%v, want acct-a/true", owner, ok)
	}
	if g.Stats().Quarantined != 0 {
		t.Fatal("wrong-account unlink must not create quarantine entries")
	}
}

// TestRestorePreservesAbsoluteExpiry 跨重启后用绝对到期时刻判断检疫期。
func TestRestorePreservesAbsoluteExpiry(t *testing.T) {
	start := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	oldClock := &testClock{t: start}
	old := newTestGraph(time.Hour, 8, oldClock)
	_ = old.SetPassword("acct-a", true)
	_ = old.Link("acct-a", "github", "42")
	_ = old.Link("acct-a", "google", "7")
	_ = old.Unlink("acct-a", "google", "7")
	snap := old.Snapshot()

	newClock := &testClock{t: start.Add(30 * time.Minute)}
	restored := newTestGraph(time.Hour, 8, newClock)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !restored.IsQuarantined("google", "7") {
		t.Fatal("quarantine must survive restart while unexpired")
	}
	if err := restored.Link("acct-b", "google", "7"); !errors.Is(err, ErrQuarantined) {
		t.Fatalf("rebind after restart = %v, want ErrQuarantined", err)
	}
	if !restored.HasPassword("acct-a") {
		t.Fatal("password flag must survive restart")
	}
	if owner, ok := restored.Owner("github", "42"); !ok || owner != "acct-a" {
		t.Fatalf("owner = %q/%v, want acct-a/true", owner, ok)
	}

	newClock.t = start.Add(time.Hour)
	if restored.IsQuarantined("google", "7") {
		t.Fatal("absolute expiry must release the subject after restart")
	}
	if err := restored.Link("acct-b", "google", "7"); err != nil {
		t.Fatalf("rebind after expiry: %v", err)
	}

	second := newTestGraph(time.Hour, 8, newClock)
	if err := second.Restore(restored.Snapshot()); err != nil {
		t.Fatalf("second restore: %v", err)
	}
	if owner, ok := second.Owner("google", "7"); !ok || owner != "acct-b" {
		t.Fatalf("owner = %q/%v, want acct-b/true", owner, ok)
	}
}

// TestStatsAccountsDedup 账号数按绑定或口令去重统计。
func TestStatsAccountsDedup(t *testing.T) {
	clock := &testClock{t: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)}
	g := newTestGraph(0, 0, clock)
	_ = g.SetPassword("acct-a", true)
	_ = g.Link("acct-a", "github", "1")
	_ = g.Link("acct-a", "google", "2")
	_ = g.Link("acct-b", "github", "3")
	stats := g.Stats()
	if stats.Accounts != 2 || stats.Links != 3 {
		t.Fatalf("stats = %+v, want accounts=2 links=3", stats)
	}
	_ = g.SetPassword("acct-c", true)
	if got := g.Stats().Accounts; got != 3 {
		t.Fatalf("accounts = %d, want 3", got)
	}
}
