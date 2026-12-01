package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-auth-07"
)

func newLadder(current, min int) *impl.RehashLadder {
	return impl.NewRehashLadder(impl.RehashConfig{CurrentGeneration: current, MinGeneration: min})
}

func TestHashPasswordIsDeterministic(t *testing.T) {
	first := impl.HashPassword("secret", "salt-1", 1)
	second := impl.HashPassword("secret", "salt-1", 1)
	if first == "" || len(first) != 64 {
		t.Fatalf("hash = %q, want 64 hex characters", first)
	}
	if first != second {
		t.Fatalf("hash not stable: %q vs %q", first, second)
	}
	if impl.HashPassword("secret", "salt-1", 2) == first {
		t.Fatal("different generations must derive different hashes")
	}
	if impl.HashPassword("other", "salt-1", 1) == first {
		t.Fatal("different secrets must derive different hashes")
	}
}

func TestRegisterStoresCurrentGeneration(t *testing.T) {
	l := newLadder(1, 1)
	if err := l.Register("alice", "secret", "salt-1"); err != nil {
		t.Fatalf("register: %v", err)
	}
	rec, ok := l.Stored("alice")
	if !ok {
		t.Fatal("record should exist")
	}
	if rec.Generation != 1 {
		t.Fatalf("generation = %d, want 1", rec.Generation)
	}
	if rec.Hash != impl.HashPassword("secret", "salt-1", 1) {
		t.Fatalf("hash = %q, want derived hash at generation 1", rec.Hash)
	}
	if rec.Salt != "salt-1" {
		t.Fatalf("salt = %q, want salt-1", rec.Salt)
	}
}

func TestRegisterRejectsEmptyFields(t *testing.T) {
	l := newLadder(1, 1)
	cases := [][3]string{
		{"", "secret", "salt-1"},
		{"alice", "", "salt-1"},
		{"alice", "secret", ""},
	}
	for _, c := range cases {
		if err := l.Register(c[0], c[1], c[2]); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("register(%q,%q,%q) = %v, want ErrInvalidInput", c[0], c[1], c[2], err)
		}
	}
	if _, ok := l.Stored("alice"); ok {
		t.Fatal("invalid registration must not create a record")
	}
}

func TestRegisterRejectsDuplicate(t *testing.T) {
	l := newLadder(1, 1)
	if err := l.Register("alice", "secret", "salt-1"); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := l.Register("alice", "other", "salt-2"); !errors.Is(err, impl.ErrAccountExists) {
		t.Fatalf("duplicate register = %v, want ErrAccountExists", err)
	}
	if got := l.Stats().Accounts; got != 1 {
		t.Fatalf("accounts = %d, want 1", got)
	}
}

func TestVerifySuccessAtCurrentGeneration(t *testing.T) {
	l := newLadder(1, 1)
	if err := l.Register("alice", "secret", "salt-1"); err != nil {
		t.Fatalf("register: %v", err)
	}
	res, err := l.Verify("alice", "secret")
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if res.Upgraded {
		t.Fatal("verify at current generation must not upgrade")
	}
	if res.Generation != 1 || res.Account != "alice" {
		t.Fatalf("result = %+v, want alice/1", res)
	}
	if got := l.UpgradeCount("alice"); got != 0 {
		t.Fatalf("upgrade count = %d, want 0", got)
	}
}

func TestVerifyUpgradesLaggingGeneration(t *testing.T) {
	l := newLadder(1, 1)
	if err := l.Register("alice", "secret", "salt-1"); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := l.SetCurrentGeneration(2); err != nil {
		t.Fatalf("advance generation: %v", err)
	}
	res, err := l.Verify("alice", "secret")
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if !res.Upgraded || res.Generation != 2 {
		t.Fatalf("result = %+v, want upgraded at generation 2", res)
	}
	rec, _ := l.Stored("alice")
	if rec.Generation != 2 {
		t.Fatalf("stored generation = %d, want 2", rec.Generation)
	}
	if rec.Hash != impl.HashPassword("secret", "salt-1", 2) {
		t.Fatalf("stored hash = %q, want generation 2 hash", rec.Hash)
	}
	if got := l.UpgradeCount("alice"); got != 1 {
		t.Fatalf("upgrade count = %d, want 1", got)
	}
	if got := l.Stats().Upgrades; got != 1 {
		t.Fatalf("stats upgrades = %d, want 1", got)
	}
}

func TestVerifyUnknownAccount(t *testing.T) {
	l := newLadder(1, 1)
	if _, err := l.Verify("ghost", "secret"); !errors.Is(err, impl.ErrUnknownAccount) {
		t.Fatalf("verify = %v, want ErrUnknownAccount", err)
	}
	if got := l.Stats().Failures; got != 1 {
		t.Fatalf("failures = %d, want 1", got)
	}
}

func TestVerifyWrongSecret(t *testing.T) {
	l := newLadder(1, 1)
	if err := l.Register("alice", "secret", "salt-1"); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := l.Verify("alice", "wrong"); !errors.Is(err, impl.ErrPasswordMismatch) {
		t.Fatalf("verify = %v, want ErrPasswordMismatch", err)
	}
	if got := l.Stats().Failures; got != 1 {
		t.Fatalf("failures = %d, want 1", got)
	}
}

func TestVerifyAfterUpgradeIsStable(t *testing.T) {
	l := newLadder(1, 1)
	if err := l.Register("alice", "secret", "salt-1"); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := l.SetCurrentGeneration(2); err != nil {
		t.Fatalf("advance generation: %v", err)
	}
	if _, err := l.Verify("alice", "secret"); err != nil {
		t.Fatalf("first verify: %v", err)
	}
	res, err := l.Verify("alice", "secret")
	if err != nil {
		t.Fatalf("second verify: %v", err)
	}
	if res.Upgraded {
		t.Fatal("second verify must not upgrade again")
	}
	if got := l.UpgradeCount("alice"); got != 1 {
		t.Fatalf("upgrade count = %d, want 1", got)
	}
}

func TestSetCurrentGenerationAdvances(t *testing.T) {
	l := newLadder(1, 1)
	if got := l.CurrentGeneration(); got != 1 {
		t.Fatalf("current = %d, want 1", got)
	}
	if err := l.SetCurrentGeneration(3); err != nil {
		t.Fatalf("advance: %v", err)
	}
	if got := l.CurrentGeneration(); got != 3 {
		t.Fatalf("current = %d, want 3", got)
	}
	if got := l.Stats().Generations; got != 3 {
		t.Fatalf("stats generations = %d, want 3", got)
	}
}

func TestSetCurrentGenerationRejectsRegress(t *testing.T) {
	l := newLadder(3, 1)
	if err := l.SetCurrentGeneration(2); !errors.Is(err, impl.ErrGenerationRegress) {
		t.Fatalf("regress = %v, want ErrGenerationRegress", err)
	}
	if got := l.CurrentGeneration(); got != 3 {
		t.Fatalf("current = %d, want 3", got)
	}
}

func TestSetCurrentGenerationRejectsBelowMin(t *testing.T) {
	l := newLadder(2, 2)
	if err := l.SetCurrentGeneration(1); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("below min = %v, want ErrInvalidInput", err)
	}
	if got := l.CurrentGeneration(); got != 2 {
		t.Fatalf("current = %d, want 2", got)
	}
}

func TestImportStoresRecord(t *testing.T) {
	l := newLadder(1, 1)
	rec := impl.StoredCredential{
		Account:    "legacy",
		Salt:       "salt-1",
		Hash:       impl.HashPassword("secret", "salt-1", 1),
		Generation: 1,
	}
	if err := l.Import(rec); err != nil {
		t.Fatalf("import: %v", err)
	}
	stored, ok := l.Stored("legacy")
	if !ok || stored.Generation != 1 {
		t.Fatalf("stored = %+v/%v, want generation 1", stored, ok)
	}
	if _, err := l.Verify("legacy", "secret"); err != nil {
		t.Fatalf("verify imported record: %v", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	l := newLadder(1, 1)
	if err := l.Register("alice", "secret", "salt-1"); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := l.SetCurrentGeneration(2); err != nil {
		t.Fatalf("advance generation: %v", err)
	}
	if _, err := l.Verify("alice", "secret"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	snap := l.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := newLadder(2, 1)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	rec, ok := restored.Stored("alice")
	if !ok || rec.Generation != 2 {
		t.Fatalf("stored after restore = %+v/%v, want generation 2", rec, ok)
	}
	res, err := restored.Verify("alice", "secret")
	if err != nil {
		t.Fatalf("verify after restore: %v", err)
	}
	if res.Upgraded {
		t.Fatal("restored record is current, must not upgrade")
	}
	if got := restored.UpgradeCount("alice"); got != 1 {
		t.Fatalf("upgrade count after restore = %d, want 1", got)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	l := newLadder(1, 1)
	if err := l.Restore(impl.LadderSnapshot{Version: 99}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("restore = %v, want ErrInvalidInput", err)
	}
}
