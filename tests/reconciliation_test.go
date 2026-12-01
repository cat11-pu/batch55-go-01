package task

import (
	"testing"

	impl "gsb/batch55-go-game-24"
)

// checkConservation 复核守恒等式：持有量 + 仓内 + 销毁 == 累计发放。
func checkConservation(t *testing.T, v *impl.OverflowVault, id string) {
	t.Helper()
	snap, err := v.Snapshot(id)
	if err != nil {
		t.Fatalf("snapshot %s: %v", id, err)
	}
	vaultTotal := int64(0)
	for _, entry := range snap.Entries {
		vaultTotal += entry.Amount
	}
	if got := snap.Balance + vaultTotal + snap.Destroyed; got != snap.GrantedTotal {
		t.Fatalf("守恒破裂: 持有 %d + 仓内 %d + 销毁 %d = %d, 累计发放 %d",
			snap.Balance, vaultTotal, snap.Destroyed, got, snap.GrantedTotal)
	}
}

// TestOverflowVaultReconciliation 是交付的守恒对账：
// 超上限发放明细、按到期顺序两次领取、严格过期清理前后的三项加总。
func TestOverflowVaultReconciliation(t *testing.T) {
	v := newVault(t, 100)
	registerAccount(t, v, "r", 900, 1000)

	// 第一笔超上限发放：100 入持有、150 进溢出仓（序号 1，1000 入库、1100 到期）。
	first, err := v.Grant("r", 250, 1000)
	if err != nil {
		t.Fatalf("first grant: %v", err)
	}
	if first.Credited != 100 || first.Overflow != 150 || !first.Vaulted || first.Balance != 1000 {
		t.Fatalf("first grant = %+v", first)
	}

	// 第二笔在持有已满时发放：全部 100 入仓（序号 2，1020 入库、1120 到期）。
	second, err := v.Grant("r", 100, 1020)
	if err != nil {
		t.Fatalf("second grant: %v", err)
	}
	if second.Credited != 0 || second.Overflow != 100 || !second.Vaulted {
		t.Fatalf("second grant = %+v", second)
	}

	entries := v.Entries("r")
	if len(entries) != 2 {
		t.Fatalf("entries len = %d, want 2", len(entries))
	}
	wantEntries := []impl.VaultEntry{
		{Seq: 1, Amount: 150, CreatedAt: 1000, ExpireAt: 1100},
		{Seq: 2, Amount: 100, CreatedAt: 1020, ExpireAt: 1120},
	}
	for i, want := range wantEntries {
		if entries[i] != want {
			t.Fatalf("entry %d = %+v, want %+v", i, entries[i], want)
		}
	}
	checkConservation(t, v, "r") // 1000 + 250 + 0 = 1250

	// 第一次领取：上限抬到 1080，先领最早到期的条目，回填 80 后余 70 留仓。
	if err := v.SetCap("r", 1080); err != nil {
		t.Fatalf("set cap: %v", err)
	}
	claim1, err := v.Claim("r", 1050)
	if err != nil {
		t.Fatalf("first claim: %v", err)
	}
	if claim1.Claimed != 80 || claim1.Purged != 0 || claim1.Remaining != 170 || claim1.Balance != 1080 {
		t.Fatalf("first claim = %+v", claim1)
	}
	if got := entriesTotal(v.Entries("r")); got != 170 {
		t.Fatalf("vault total after claim1 = %d, want 170", got)
	}
	checkConservation(t, v, "r") // 1080 + 170 + 0 = 1250

	// 第二次领取：时刻 1100 恰好等于条目 1 的到期时刻，边界上仍可领取，不算过期。
	if err := v.SetCap("r", 1120); err != nil {
		t.Fatalf("set cap: %v", err)
	}
	claim2, err := v.Claim("r", 1100)
	if err != nil {
		t.Fatalf("second claim: %v", err)
	}
	if claim2.Claimed != 40 || claim2.Purged != 0 || claim2.Remaining != 130 || claim2.Balance != 1120 {
		t.Fatalf("second claim = %+v", claim2)
	}
	checkConservation(t, v, "r") // 1120 + 130 + 0 = 1250

	// 严格过期边界：1100 时刻清理，到期时刻恰为 1100 的条目保留，清理量为 0。
	if purged := v.Purge(1100); purged != 0 {
		t.Fatalf("purge at expire boundary = %d, want 0", purged)
	}
	if got := v.Stats().Destroyed; got != 0 {
		t.Fatalf("destroyed at boundary = %d, want 0", got)
	}

	// 严格过期清理：1101 时条目 1（余 30）过期销毁，条目 2（100）未到期保留。
	if purged := v.Purge(1101); purged != 30 {
		t.Fatalf("purge after expiry = %d, want 30", purged)
	}
	if got := v.Stats().Destroyed; got != 30 {
		t.Fatalf("destroyed = %d, want 30", got)
	}
	left := v.Entries("r")
	if len(left) != 1 || left[0].Seq != 2 || left[0].Amount != 100 {
		t.Fatalf("entries after purge = %+v, want only seq 2 amount 100", left)
	}

	// 最终三项加总对账：持有 1120 + 仓内 100 + 销毁 30 == 累计发放 1250。
	snap, err := v.Snapshot("r")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Balance != 1120 || snap.GrantedTotal != 1250 || snap.Destroyed != 30 {
		t.Fatalf("final snapshot = %+v", snap)
	}
	if snap.Balance+entriesTotal(snap.Entries)+snap.Destroyed != snap.GrantedTotal {
		t.Fatalf("final conservation broken: %+v", snap)
	}

	// Entries 返回副本，调用方篡改不影响仓内状态。
	mutated := v.Entries("r")
	mutated[0].Amount = 999
	if got := entriesTotal(v.Entries("r")); got != 100 {
		t.Fatalf("entries not isolated, vault total = %d, want 100", got)
	}

	// 持有已满时领取：不清理、不销毁、不改条目。
	full, err := v.Claim("r", 1101)
	if err != nil {
		t.Fatalf("full claim: %v", err)
	}
	if full.Claimed != 0 || full.Purged != 0 || full.Remaining != 100 {
		t.Fatalf("full claim = %+v, want zero claim/purge", full)
	}

	// 快照跨重启恢复：守恒等式延续，序号自增也延续（下一条为序号 3）。
	restored := newVault(t, 100)
	if err := restored.Restore("r", snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	checkConservation(t, restored, "r")
	overflow, err := restored.Grant("r", 10, 1200)
	if err != nil {
		t.Fatalf("grant after restore: %v", err)
	}
	if overflow.Overflow != 10 {
		t.Fatalf("overflow after restore = %d, want 10", overflow.Overflow)
	}
	restoredEntries := restored.Entries("r")
	if restoredEntries[len(restoredEntries)-1].Seq != 3 {
		t.Fatalf("seq after restore = %d, want 3", restoredEntries[len(restoredEntries)-1].Seq)
	}

	// 恢复前复核失败不得改动既有账户。
	bad := snap
	bad.Balance = snap.Balance + 1
	guard := newVault(t, 100)
	registerAccount(t, guard, "r", 10, 1000)
	if err := guard.Restore("r", bad); err != impl.ErrInvalidSnapshot {
		t.Fatalf("bad restore err = %v, want ErrInvalidSnapshot", err)
	}
	if got := guard.Balance("r"); got != 10 {
		t.Fatalf("account mutated after failed restore, balance = %d, want 10", got)
	}

	stats := v.Stats()
	if stats.Accounts != 1 || stats.Grants != 2 || stats.Claims != 3 || stats.Destroyed != 30 {
		t.Fatalf("stats = %+v, want accounts 1 grants 2 claims 3 destroyed 30", stats)
	}
}

// TestRestoreRejectsBadFields 覆盖快照字段复核的各类非法输入。
func TestRestoreRejectsBadFields(t *testing.T) {
	valid := impl.VaultState{
		Version:      1,
		Balance:      90,
		Cap:          100,
		Seq:          1,
		Entries:      []impl.VaultEntry{{Seq: 1, Amount: 10, CreatedAt: 5, ExpireAt: 8}},
		GrantedTotal: 100,
	}
	cases := map[string]impl.VaultState{
		"negative balance":    withState(valid, func(s *impl.VaultState) { s.Balance = -1 }),
		"balance over cap":    withState(valid, func(s *impl.VaultState) { s.Balance = 101 }),
		"negative cap":        withState(valid, func(s *impl.VaultState) { s.Cap = -1 }),
		"seq too small":       withState(valid, func(s *impl.VaultState) { s.Seq = 0 }),
		"entry non-positive":  withState(valid, func(s *impl.VaultState) { s.Entries[0].Amount = 0 }),
		"expire before born":  withState(valid, func(s *impl.VaultState) { s.Entries[0].ExpireAt = 4 }),
		"conservation broken": withState(valid, func(s *impl.VaultState) { s.GrantedTotal = 99 }),
		"dup seq": withState(valid, func(s *impl.VaultState) {
			s.Seq = 2
			s.Entries = append(s.Entries, impl.VaultEntry{Seq: 1, Amount: 1, CreatedAt: 5, ExpireAt: 9})
		}),
	}
	for name, st := range cases {
		t.Run(name, func(t *testing.T) {
			v := newVault(t, 100)
			if err := v.Restore("r", st); err != impl.ErrInvalidSnapshot {
				t.Fatalf("err = %v, want ErrInvalidSnapshot", err)
			}
		})
	}
}

func withState(st impl.VaultState, mutate func(*impl.VaultState)) impl.VaultState {
	if len(st.Entries) > 0 {
		entries := make([]impl.VaultEntry, len(st.Entries))
		copy(entries, st.Entries)
		st.Entries = entries
	}
	mutate(&st)
	return st
}
