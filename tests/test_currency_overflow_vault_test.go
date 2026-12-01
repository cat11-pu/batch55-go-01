package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-game-24"
)

func newVault(t *testing.T, ttl int64) *impl.OverflowVault {
	t.Helper()
	return impl.NewOverflowVault(impl.VaultConfig{EntryTTL: ttl})
}

func registerAccount(t *testing.T, v *impl.OverflowVault, id string, balance, cap int64) {
	t.Helper()
	if err := v.RegisterAccount(id, balance, cap); err != nil {
		t.Fatalf("register %s: %v", id, err)
	}
}

func entriesTotal(entries []impl.VaultEntry) int64 {
	total := int64(0)
	for _, entry := range entries {
		total += entry.Amount
	}
	return total
}

func TestRegisterAccountStores(t *testing.T) {
	v := newVault(t, 100)
	registerAccount(t, v, "a", 950, 1000)
	if got := v.Balance("a"); got != 950 {
		t.Fatalf("balance = %d, want 950", got)
	}
	if got := v.Stats().Accounts; got != 1 {
		t.Fatalf("accounts = %d, want 1", got)
	}
	if err := v.RegisterAccount("a", 0, 1000); !errors.Is(err, impl.ErrDuplicateAccount) {
		t.Fatalf("want ErrDuplicateAccount, got %v", err)
	}
}

func TestRegisterAccountRejectsInvalid(t *testing.T) {
	v := newVault(t, 100)
	if err := v.RegisterAccount("a", -1, 1000); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative balance: want ErrInvalidInput, got %v", err)
	}
	if err := v.RegisterAccount("b", 1200, 1000); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("balance above cap: want ErrInvalidInput, got %v", err)
	}
}

func TestGrantWithinCap(t *testing.T) {
	v := newVault(t, 100)
	registerAccount(t, v, "a", 100, 1000)
	result, err := v.Grant("a", 200, 0)
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	if result.Credited != 200 || result.Overflow != 0 || result.Vaulted {
		t.Fatalf("result = %+v, want credited 200 without vault entry", result)
	}
	if got := v.Balance("a"); got != 300 {
		t.Fatalf("balance = %d, want 300", got)
	}
	if got := entriesTotal(v.Entries("a")); got != 0 {
		t.Fatalf("vault total = %d, want 0", got)
	}
}

func TestGrantOverflowCreatesEntry(t *testing.T) {
	v := newVault(t, 100)
	registerAccount(t, v, "a", 950, 1000)
	result, err := v.Grant("a", 200, 0)
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	if result.Credited != 50 || result.Overflow != 150 || !result.Vaulted {
		t.Fatalf("result = %+v, want credited 50 overflow 150 vaulted", result)
	}
	if got := v.Balance("a"); got != 1000 {
		t.Fatalf("balance = %d, want 1000", got)
	}
	if got := entriesTotal(v.Entries("a")); got != 150 {
		t.Fatalf("vault total = %d, want 150", got)
	}
}

func TestGrantRejectsUnknownAccount(t *testing.T) {
	v := newVault(t, 100)
	if _, err := v.Grant("missing", 10, 0); !errors.Is(err, impl.ErrUnknownAccount) {
		t.Fatalf("want ErrUnknownAccount, got %v", err)
	}
}

func TestGrantRejectsNonPositive(t *testing.T) {
	v := newVault(t, 100)
	registerAccount(t, v, "a", 100, 1000)
	if _, err := v.Grant("a", 0, 0); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("zero: want ErrInvalidAmount, got %v", err)
	}
	if _, err := v.Grant("a", -5, 0); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("negative: want ErrInvalidAmount, got %v", err)
	}
}

func TestClaimPartial(t *testing.T) {
	v := newVault(t, 1000)
	registerAccount(t, v, "a", 900, 1000)
	if _, err := v.Grant("a", 150, 0); err != nil {
		t.Fatalf("grant: %v", err)
	}
	if err := v.SetCap("a", 1020); err != nil {
		t.Fatalf("set cap: %v", err)
	}
	result, err := v.Claim("a", 10)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if result.Claimed != 20 || result.Remaining != 30 {
		t.Fatalf("result = %+v, want claimed 20 remaining 30", result)
	}
	if got := v.Balance("a"); got != 1020 {
		t.Fatalf("balance = %d, want 1020", got)
	}
}

func TestClaimClearsEntry(t *testing.T) {
	v := newVault(t, 1000)
	registerAccount(t, v, "a", 900, 1000)
	if _, err := v.Grant("a", 150, 0); err != nil {
		t.Fatalf("grant: %v", err)
	}
	if err := v.SetCap("a", 1050); err != nil {
		t.Fatalf("set cap: %v", err)
	}
	result, err := v.Claim("a", 10)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if result.Claimed != 50 || result.Remaining != 0 {
		t.Fatalf("result = %+v, want claimed 50 remaining 0", result)
	}
	if got := entriesTotal(v.Entries("a")); got != 0 {
		t.Fatalf("vault total = %d, want 0", got)
	}
}

func TestPurgeRemovesExpired(t *testing.T) {
	v := newVault(t, 100)
	registerAccount(t, v, "a", 900, 1000)
	if _, err := v.Grant("a", 150, 900); err != nil {
		t.Fatalf("grant: %v", err)
	}
	if got := v.Purge(1001); got != 50 {
		t.Fatalf("purged = %d, want 50", got)
	}
	if got := entriesTotal(v.Entries("a")); got != 0 {
		t.Fatalf("vault total = %d, want 0", got)
	}
	if got := v.Stats().Destroyed; got != 50 {
		t.Fatalf("destroyed = %d, want 50", got)
	}
}

func TestPurgeKeepsUnexpired(t *testing.T) {
	v := newVault(t, 100)
	registerAccount(t, v, "a", 900, 1000)
	if _, err := v.Grant("a", 150, 900); err != nil {
		t.Fatalf("grant: %v", err)
	}
	if got := v.Purge(999); got != 0 {
		t.Fatalf("purged = %d, want 0", got)
	}
	if got := entriesTotal(v.Entries("a")); got != 50 {
		t.Fatalf("vault total = %d, want 50", got)
	}
}

func TestClaimPurgesExpired(t *testing.T) {
	v := newVault(t, 100)
	registerAccount(t, v, "a", 900, 1000)
	if _, err := v.Grant("a", 150, 900); err != nil {
		t.Fatalf("grant: %v", err)
	}
	if err := v.SetCap("a", 1100); err != nil {
		t.Fatalf("set cap: %v", err)
	}
	result, err := v.Claim("a", 1001)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if result.Purged != 50 || result.Claimed != 0 || result.Remaining != 0 {
		t.Fatalf("result = %+v, want purged 50 claimed 0", result)
	}
}

func TestSnapshotRestore(t *testing.T) {
	v := newVault(t, 1000)
	registerAccount(t, v, "a", 950, 1000)
	if _, err := v.Grant("a", 200, 0); err != nil {
		t.Fatalf("grant: %v", err)
	}
	snap, err := v.Snapshot("a")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := newVault(t, 1000)
	if err := restored.Restore("a", snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Balance("a"); got != 1000 {
		t.Fatalf("balance = %d, want 1000", got)
	}
	if got := entriesTotal(restored.Entries("a")); got != 150 {
		t.Fatalf("vault total = %d, want 150", got)
	}
	if err := restored.SetCap("a", 1100); err != nil {
		t.Fatalf("set cap: %v", err)
	}
	result, err := restored.Claim("a", 10)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if result.Claimed != 100 {
		t.Fatalf("claimed = %d, want 100", result.Claimed)
	}
}

func TestRestoreRejectsVersion(t *testing.T) {
	v := newVault(t, 100)
	if err := v.Restore("a", impl.VaultState{Version: 3}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot, got %v", err)
	}
}

func TestStatsCounters(t *testing.T) {
	v := newVault(t, 100)
	registerAccount(t, v, "a", 10, 1000)
	registerAccount(t, v, "b", 20, 1000)
	if _, err := v.Grant("a", 10, 0); err != nil {
		t.Fatalf("first grant: %v", err)
	}
	if _, err := v.Grant("a", 20, 0); err != nil {
		t.Fatalf("second grant: %v", err)
	}
	if _, err := v.Claim("a", 0); err != nil {
		t.Fatalf("claim: %v", err)
	}
	stats := v.Stats()
	if stats.Accounts != 2 || stats.Grants != 2 || stats.Claims != 1 || stats.Destroyed != 0 {
		t.Fatalf("stats = %+v, want accounts 2 grants 2 claims 1 destroyed 0", stats)
	}
}

func TestClaimUnknownAccount(t *testing.T) {
	v := newVault(t, 100)
	if _, err := v.Claim("missing", 0); !errors.Is(err, impl.ErrUnknownAccount) {
		t.Fatalf("want ErrUnknownAccount, got %v", err)
	}
}
