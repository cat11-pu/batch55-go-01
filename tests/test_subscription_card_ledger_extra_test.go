package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-game-15"
)

func TestClaimSameDayIsIdempotent(t *testing.T) {
	l := newCardLedger(t)
	if _, err := l.Purchase(10, 1); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	if _, err := l.Claim(10); err != nil {
		t.Fatalf("first claim: %v", err)
	}

	res, err := l.Claim(10)
	if err != nil {
		t.Fatalf("duplicate claim: %v", err)
	}
	if !res.Duplicate || res.Amount != 0 || res.RewardTotal != 100 {
		t.Fatalf("unexpected duplicate result: %+v", res)
	}
	if got := l.RewardTotal(); got != 100 {
		t.Fatalf("duplicate claim changed reward total: %d", got)
	}
}

func TestStackPurchaseKeepsClaimedDay(t *testing.T) {
	l := newCardLedger(t)
	if _, err := l.Purchase(10, 1); err != nil {
		t.Fatalf("first purchase: %v", err)
	}
	if _, err := l.Claim(10); err != nil {
		t.Fatalf("claim: %v", err)
	}
	before := l.Snapshot()

	res, err := l.Purchase(15, 2)
	if err != nil {
		t.Fatalf("stack purchase: %v", err)
	}
	if res.ExpiresAt != 100 || res.Cards != 3 || res.ExtendedDays != 60 {
		t.Fatalf("unexpected stack result: %+v", res)
	}
	if !l.Claimed(10) || l.RewardTotal() != before.State.RewardTotal {
		t.Fatal("stacking must not alter the day's claim state")
	}
}

func TestBackfillUsesLastWindowAndReportsForfeiture(t *testing.T) {
	l := newCardLedger(t)
	if _, err := l.Purchase(0, 1); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	for day := int64(0); day <= 24; day++ {
		if day > 0 {
			if err := l.AdvanceDay(day); err != nil {
				t.Fatalf("advance to %d: %v", day, err)
			}
		}
		if _, err := l.Claim(day); err != nil {
			t.Fatalf("claim %d: %v", day, err)
		}
	}
	if err := l.AdvanceDay(35); err != nil {
		t.Fatalf("advance to expiry plus five: %v", err)
	}

	res, err := l.Backfill(35)
	if err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if want := []int64{28, 29, 30}; !reflect.DeepEqual(res.Days, want) {
		t.Fatalf("backfill days: want %v, got %v", want, res.Days)
	}
	if res.Amount != 300 || res.Forfeited != 3 {
		t.Fatalf("backfill amount/forfeited: want 300/3, got %+v", res)
	}

	again, err := l.Backfill(36)
	if err != nil {
		t.Fatalf("repeat backfill: %v", err)
	}
	if len(again.Days) != 0 || again.Amount != 0 || again.Forfeited != 3 {
		t.Fatalf("repeat backfill must not grant again: %+v", again)
	}
	if got := l.RewardTotal(); got != 2800 {
		t.Fatalf("reward total after backfill: want 2800, got %d", got)
	}
}

func TestRestoreFailureLeavesLedgerUnchanged(t *testing.T) {
	l := newCardLedger(t)
	if _, err := l.Purchase(10, 1); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	if _, err := l.Claim(10); err != nil {
		t.Fatalf("claim: %v", err)
	}
	before := l.Snapshot()

	bad := before
	bad.State.ClaimedDays = []int64{10, 10}
	if err := l.Restore(bad); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot for duplicate claims, got %v", err)
	}

	bad = before
	bad.State.RewardTotal = 1
	if err := l.Restore(bad); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot for reward mismatch, got %v", err)
	}

	if got := l.Snapshot(); !reflect.DeepEqual(got, before) {
		t.Fatalf("failed restore changed ledger: before %+v, after %+v", before, got)
	}
}

func TestRenewedCardSnapshotRestores(t *testing.T) {
	l := newCardLedger(t)
	if _, err := l.Purchase(0, 1); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	if _, err := l.Claim(0); err != nil {
		t.Fatalf("claim: %v", err)
	}
	if err := l.AdvanceDay(35); err != nil {
		t.Fatalf("advance: %v", err)
	}
	if _, err := l.Purchase(35, 1); err != nil {
		t.Fatalf("renew: %v", err)
	}

	snap := l.Snapshot()
	fresh := newCardLedger(t)
	if err := fresh.Restore(snap); err != nil {
		t.Fatalf("restore renewed snapshot: %v", err)
	}
	if !fresh.Claimed(0) || fresh.RewardTotal() != 100 || fresh.Cards() != 1 {
		t.Fatalf("renewed state not restored: %+v", fresh.Stats())
	}
	if got := fresh.RemainingDays(); got != 31 {
		t.Fatalf("remaining after renewal restore: want 31, got %d", got)
	}
}
