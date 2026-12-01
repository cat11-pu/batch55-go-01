package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch55-go-auth-07"
)

func TestConfigNormalization(t *testing.T) {
	l := impl.NewRehashLadder(impl.RehashConfig{CurrentGeneration: 0, MinGeneration: -3})
	if got := l.CurrentGeneration(); got != 1 {
		t.Fatalf("current = %d, want 1", got)
	}
	if got := l.MinGeneration(); got != 1 {
		t.Fatalf("min = %d, want 1", got)
	}

	l = impl.NewRehashLadder(impl.RehashConfig{CurrentGeneration: 1, MinGeneration: 4})
	if got := l.CurrentGeneration(); got != 4 {
		t.Fatalf("current = %d, want raised to min 4", got)
	}
	if got := l.MinGeneration(); got != 4 {
		t.Fatalf("min = %d, want 4", got)
	}
}

func TestImportAllowsGenerationZeroAndValidates(t *testing.T) {
	l := impl.NewRehashLadder(impl.RehashConfig{CurrentGeneration: 2, MinGeneration: 1})
	rec := impl.StoredCredential{
		Account:    "legacy",
		Salt:       "salt-legacy",
		Hash:       impl.HashPassword("secret", "salt-legacy", 0),
		Generation: 0,
	}
	if err := l.Import(rec); err != nil {
		t.Fatalf("import gen 0: %v", err)
	}
	stored, ok := l.Stored("legacy")
	if !ok || stored.Generation != 0 || stored.Hash != rec.Hash {
		t.Fatalf("stored = %+v/%v, want imported record untouched", stored, ok)
	}

	bad := []impl.StoredCredential{
		{Account: "", Salt: "s", Hash: "h"},
		{Account: "a", Salt: "", Hash: "h"},
		{Account: "a", Salt: "s", Hash: ""},
	}
	for _, rec := range bad {
		if err := l.Import(rec); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("import %+v = %v, want ErrInvalidInput", rec, err)
		}
	}
	if err := l.Import(rec); !errors.Is(err, impl.ErrAccountExists) {
		t.Fatalf("duplicate import = %v, want ErrAccountExists", err)
	}
}

func TestRetiredAndAheadNeverRewrite(t *testing.T) {
	l := impl.NewRehashLadder(impl.RehashConfig{CurrentGeneration: 3, MinGeneration: 2})
	old := impl.StoredCredential{
		Account:    "retired-acct",
		Salt:       "salt-1",
		Hash:       impl.HashPassword("secret", "salt-1", 1),
		Generation: 1,
	}
	if err := l.Import(old); err != nil {
		t.Fatalf("import: %v", err)
	}
	if _, err := l.Verify("retired-acct", "secret"); !errors.Is(err, impl.ErrGenerationRetired) {
		t.Fatalf("verify = %v, want ErrGenerationRetired", err)
	}
	got, _ := l.Stored("retired-acct")
	if got.Generation != 1 || got.Hash != old.Hash {
		t.Fatalf("retired record rewritten: %+v", got)
	}
	if c := l.UpgradeCount("retired-acct"); c != 0 {
		t.Fatalf("retired upgrade count = %d, want 0", c)
	}

	snap := impl.LadderSnapshot{
		Version: 1,
		Current: 2,
		Min:     1,
		Records: []impl.StoredCredential{
			{
				Account:    "ahead-acct",
				Salt:       "salt-2",
				Hash:       impl.HashPassword("secret", "salt-2", 3),
				Generation: 3,
			},
		},
		Upgrades: map[string]int{},
	}
	l2 := impl.NewRehashLadder(impl.RehashConfig{CurrentGeneration: 2, MinGeneration: 1})
	if err := l2.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if _, err := l2.Verify("ahead-acct", "secret"); !errors.Is(err, impl.ErrGenerationAhead) {
		t.Fatalf("verify = %v, want ErrGenerationAhead", err)
	}
	got2, _ := l2.Stored("ahead-acct")
	if got2.Generation != 3 {
		t.Fatalf("ahead record rewritten: %+v", got2)
	}
}

func TestFailurePathsNeverTouchStorage(t *testing.T) {
	l := impl.NewRehashLadder(impl.RehashConfig{CurrentGeneration: 1, MinGeneration: 1})
	if err := l.Register("alice", "secret", "salt-1"); err != nil {
		t.Fatalf("register: %v", err)
	}
	before, _ := l.Stored("alice")

	if _, err := l.Verify("alice", "wrong"); !errors.Is(err, impl.ErrPasswordMismatch) {
		t.Fatalf("verify = %v, want ErrPasswordMismatch", err)
	}
	if _, err := l.Verify("ghost", "secret"); !errors.Is(err, impl.ErrUnknownAccount) {
		t.Fatalf("verify = %v, want ErrUnknownAccount", err)
	}
	after, _ := l.Stored("alice")
	if after != before {
		t.Fatalf("failure path changed storage: before=%+v after=%+v", before, after)
	}
	if c := l.UpgradeCount("alice"); c != 0 {
		t.Fatalf("upgrade count = %d, want 0", c)
	}
	if stats := l.Stats(); stats.Failures != 2 {
		t.Fatalf("failures = %d, want 2", stats.Failures)
	}
	if _, err := l.Verify("alice", "secret"); err != nil {
		t.Fatalf("correct verify after failures: %v", err)
	}
}

func TestSetCurrentGenerationIdempotent(t *testing.T) {
	l := impl.NewRehashLadder(impl.RehashConfig{CurrentGeneration: 3, MinGeneration: 1})
	if err := l.SetCurrentGeneration(3); err != nil {
		t.Fatalf("idempotent advance: %v", err)
	}
	if got := l.CurrentGeneration(); got != 3 {
		t.Fatalf("current = %d, want 3", got)
	}
}

func TestConcurrentVerifyUpgradesOnce(t *testing.T) {
	const goroutines = 64
	for round := 0; round < 5; round++ {
		t.Run(fmt.Sprintf("round%d", round), func(t *testing.T) {
			l := impl.NewRehashLadder(impl.RehashConfig{CurrentGeneration: 1, MinGeneration: 1})
			if err := l.Register("alice", "secret", "salt-1"); err != nil {
				t.Fatalf("register: %v", err)
			}
			if err := l.SetCurrentGeneration(3); err != nil {
				t.Fatalf("advance: %v", err)
			}

			start := make(chan struct{})
			var wg sync.WaitGroup
			results := make([]impl.VerifyResult, goroutines)
			errs := make([]error, goroutines)
			wg.Add(goroutines)
			for i := 0; i < goroutines; i++ {
				go func(idx int) {
					defer wg.Done()
					<-start
					results[idx], errs[idx] = l.Verify("alice", "secret")
				}(i)
			}
			close(start)
			wg.Wait()

			upgraded := 0
			for i, err := range errs {
				if err != nil {
					t.Fatalf("verify %d: %v", i, err)
				}
				if results[i].Generation != 3 {
					t.Fatalf("result gen = %d, want 3", results[i].Generation)
				}
				if results[i].Upgraded {
					upgraded++
				}
			}
			if upgraded != 1 {
				t.Fatalf("upgraded results = %d, want exactly 1", upgraded)
			}
			if c := l.UpgradeCount("alice"); c != 1 {
				t.Fatalf("upgrade count = %d, want 1", c)
			}
			rec, _ := l.Stored("alice")
			if rec.Generation != 3 {
				t.Fatalf("stored generation = %d, want 3", rec.Generation)
			}
			wantHash := impl.HashPassword("secret", "salt-1", 3)
			if rec.Hash != wantHash {
				t.Fatalf("stored hash = %q, want %q", rec.Hash, wantHash)
			}
			if stats := l.Stats(); stats.Upgrades != 1 || stats.Generations != 3 {
				t.Fatalf("stats = %+v, want upgrades 1 / generation 3", stats)
			}
		})
	}
}

func TestSnapshotRestartKeepsRulesAndCounts(t *testing.T) {
	l := impl.NewRehashLadder(impl.RehashConfig{CurrentGeneration: 1, MinGeneration: 1})
	if err := l.Register("alice", "secret", "salt-1"); err != nil {
		t.Fatalf("register: %v", err)
	}
	legacy := impl.StoredCredential{
		Account:    "legacy",
		Salt:       "salt-legacy",
		Hash:       impl.HashPassword("old-secret", "salt-legacy", 0),
		Generation: 0,
	}
	if err := l.Import(legacy); err != nil {
		t.Fatalf("import: %v", err)
	}
	if err := l.SetCurrentGeneration(3); err != nil {
		t.Fatalf("advance: %v", err)
	}
	if _, err := l.Verify("alice", "secret"); err != nil {
		t.Fatalf("verify: %v", err)
	}

	snap := l.Snapshot()
	restarted := impl.NewRehashLadder(impl.RehashConfig{CurrentGeneration: 1, MinGeneration: 1})
	if err := restarted.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restarted.CurrentGeneration(); got != 3 {
		t.Fatalf("restored current = %d, want 3", got)
	}
	if c := restarted.UpgradeCount("alice"); c != 1 {
		t.Fatalf("restored upgrade count = %d, want 1", c)
	}

	// 已在当前代的记录不得重复升级。
	res, err := restarted.Verify("alice", "secret")
	if err != nil || res.Upgraded {
		t.Fatalf("verify after restart = %+v/%v, want no upgrade", res, err)
	}
	if c := restarted.UpgradeCount("alice"); c != 1 {
		t.Fatalf("upgrade count = %d, still want 1", c)
	}

	// 重启后继续推进代际，迁移规则仍然生效。
	if err := restarted.SetCurrentGeneration(4); err != nil {
		t.Fatalf("advance after restart: %v", err)
	}
	res, err = restarted.Verify("alice", "secret")
	if err != nil || !res.Upgraded || res.Generation != 4 {
		t.Fatalf("re-upgrade = %+v/%v, want upgraded to 4", res, err)
	}
	if c := restarted.UpgradeCount("alice"); c != 2 {
		t.Fatalf("upgrade count = %d, want 2", c)
	}

	// 下限抬升后，重启恢复的 gen 0 老记录返回重置提示且不改写。
	if err := restarted.SetCurrentGeneration(5); err != nil {
		t.Fatalf("advance: %v", err)
	}
	rebuilt := impl.NewRehashLadder(impl.RehashConfig{CurrentGeneration: 1, MinGeneration: 1})
	if err := rebuilt.Restore(restarted.Snapshot()); err != nil {
		t.Fatalf("second restore: %v", err)
	}
	// 手工构造下限抬升后的重启场景（快照 min=1，这里用更高下限配置重建后再灌入记录）。
	withFloor := impl.NewRehashLadder(impl.RehashConfig{CurrentGeneration: 5, MinGeneration: 2})
	legacySnap := rebuilt.Snapshot()
	legacySnap.Version = 1
	legacySnap.Current = 5
	legacySnap.Min = 2
	if err := withFloor.Restore(legacySnap); err != nil {
		t.Fatalf("restore with floor: %v", err)
	}
	if _, err := withFloor.Verify("legacy", "old-secret"); !errors.Is(err, impl.ErrGenerationRetired) {
		t.Fatalf("legacy verify = %v, want ErrGenerationRetired", err)
	}
	stored, _ := withFloor.Stored("legacy")
	if stored.Generation != 0 || stored.Hash != legacy.Hash {
		t.Fatalf("legacy record rewritten after restart: %+v", stored)
	}
}
