package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-game-15"
)

func newCardLedger(t *testing.T) *impl.CardLedger {
	t.Helper()
	l, err := impl.NewCardLedger(impl.CardConfig{
		CardDays:     30,
		DailyReward:  100,
		BackfillDays: 3,
		MaxCards:     3,
	})
	if err != nil {
		t.Fatalf("new ledger: %v", err)
	}
	if l == nil {
		t.Fatal("new ledger returned nil")
	}
	return l
}

func TestNewCardLedgerRejectsBadConfig(t *testing.T) {
	if _, err := impl.NewCardLedger(impl.CardConfig{CardDays: 0, DailyReward: 100, BackfillDays: 3, MaxCards: 3}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("want ErrInvalidConfig for zero card days, got %v", err)
	}
	l, err := impl.NewCardLedger(impl.CardConfig{CardDays: 30, DailyReward: 100, BackfillDays: 3, MaxCards: 3})
	if err != nil {
		t.Fatalf("valid config must be accepted: %v", err)
	}
	if l == nil {
		t.Fatal("valid config returned nil ledger")
	}
}

func TestPurchaseSingleCardExpiry(t *testing.T) {
	l := newCardLedger(t)
	res, err := l.Purchase(10, 1)
	if err != nil {
		t.Fatalf("purchase: %v", err)
	}
	if res.ExpiresAt != 40 || res.Cards != 1 || res.ExtendedDays != 30 {
		t.Fatalf("want expiry 40 cards 1 extended 30, got %+v", res)
	}
	if !l.Active() {
		t.Fatal("card must be active on purchase day")
	}
	if got := l.RemainingDays(); got != 31 {
		t.Fatalf("remaining days including today: want 31, got %d", got)
	}
}

func TestPurchaseStacksOnActiveCard(t *testing.T) {
	l := newCardLedger(t)
	if _, err := l.Purchase(10, 1); err != nil {
		t.Fatalf("first purchase: %v", err)
	}
	res, err := l.Purchase(20, 1)
	if err != nil {
		t.Fatalf("stack purchase: %v", err)
	}
	if res.ExpiresAt != 70 {
		t.Fatalf("stack must extend from current expiry to 70, got %d", res.ExpiresAt)
	}
	if res.Cards != 2 {
		t.Fatalf("stacked cards: want 2, got %d", res.Cards)
	}
	if _, err := l.Purchase(20, 2); !errors.Is(err, impl.ErrCardLimit) {
		t.Fatalf("want ErrCardLimit beyond max cards, got %v", err)
	}
}

func TestPurchaseAfterExpiryRestartsFromNow(t *testing.T) {
	l := newCardLedger(t)
	if _, err := l.Purchase(10, 1); err != nil {
		t.Fatalf("first purchase: %v", err)
	}
	if err := l.AdvanceDay(50); err != nil {
		t.Fatalf("advance day: %v", err)
	}
	res, err := l.Purchase(50, 1)
	if err != nil {
		t.Fatalf("purchase after expiry: %v", err)
	}
	if res.ExpiresAt != 80 {
		t.Fatalf("expired purchase must start from now and end at 80, got %d", res.ExpiresAt)
	}
	if !l.Active() {
		t.Fatal("restarted card must be active")
	}
}

func TestAdvanceDayRejectsRollback(t *testing.T) {
	l := newCardLedger(t)
	if _, err := l.Purchase(10, 1); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	if err := l.AdvanceDay(5); !errors.Is(err, impl.ErrDayRollback) {
		t.Fatalf("want ErrDayRollback, got %v", err)
	}
	if err := l.AdvanceDay(10); err != nil {
		t.Fatalf("same day advance must be idempotent: %v", err)
	}
	if err := l.AdvanceDay(12); err != nil {
		t.Fatalf("advance day: %v", err)
	}
	if got := l.CurrentDay(); got != 12 {
		t.Fatalf("current day: want 12, got %d", got)
	}
}

func TestClaimGrantsDailyReward(t *testing.T) {
	l := newCardLedger(t)
	if _, err := l.Purchase(10, 1); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	res, err := l.Claim(10)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if res.Amount != 100 || res.Duplicate {
		t.Fatalf("want amount 100 and not duplicate, got %+v", res)
	}
	if !l.Claimed(10) {
		t.Fatal("day 10 must be marked claimed")
	}
	if l.Claimed(11) {
		t.Fatal("day 11 must stay unclaimed")
	}
	if got := l.RewardTotal(); got != 100 {
		t.Fatalf("reward total: want 100, got %d", got)
	}
}

func TestClaimRequiresCurrentDay(t *testing.T) {
	l := newCardLedger(t)
	if _, err := l.Purchase(10, 1); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	if _, err := l.Claim(11); !errors.Is(err, impl.ErrWrongDay) {
		t.Fatalf("want ErrWrongDay for a future day, got %v", err)
	}
}

func TestClaimRequiresActiveCard(t *testing.T) {
	l := newCardLedger(t)
	if _, err := l.Purchase(10, 1); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	if err := l.AdvanceDay(41); err != nil {
		t.Fatalf("advance day: %v", err)
	}
	if _, err := l.Claim(41); !errors.Is(err, impl.ErrNotActive) {
		t.Fatalf("want ErrNotActive after expiry, got %v", err)
	}
}

func TestClaimAcrossDaysAccumulates(t *testing.T) {
	l := newCardLedger(t)
	if _, err := l.Purchase(10, 1); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	if _, err := l.Claim(10); err != nil {
		t.Fatalf("claim day 10: %v", err)
	}
	if err := l.AdvanceDay(11); err != nil {
		t.Fatalf("advance day: %v", err)
	}
	res, err := l.Claim(11)
	if err != nil {
		t.Fatalf("claim day 11: %v", err)
	}
	if res.RewardTotal != 200 {
		t.Fatalf("reward total in result: want 200, got %d", res.RewardTotal)
	}
	if got := l.RewardTotal(); got != 200 {
		t.Fatalf("reward total: want 200, got %d", got)
	}
}

func TestRemainingDaysCountsValidity(t *testing.T) {
	l := newCardLedger(t)
	if _, err := l.Purchase(10, 1); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	if got := l.RemainingDays(); got != 31 {
		t.Fatalf("remaining on purchase day: want 31, got %d", got)
	}
	if err := l.AdvanceDay(40); err != nil {
		t.Fatalf("advance day: %v", err)
	}
	if got := l.RemainingDays(); got != 1 {
		t.Fatalf("remaining on expiry day: want 1, got %d", got)
	}
	if !l.Active() {
		t.Fatal("expiry day is still valid")
	}
	if err := l.AdvanceDay(41); err != nil {
		t.Fatalf("advance day: %v", err)
	}
	if got := l.RemainingDays(); got != 0 {
		t.Fatalf("remaining after expiry: want 0, got %d", got)
	}
	if l.Active() {
		t.Fatal("card must be inactive after expiry")
	}
}

func TestBackfillWithinWindowGrantsMissingDays(t *testing.T) {
	l := newCardLedger(t)
	if _, err := l.Purchase(0, 1); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	for day := int64(0); day <= 29; day++ {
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
		t.Fatalf("advance to 35: %v", err)
	}
	res, err := l.Backfill(35)
	if err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if len(res.Days) != 1 || res.Days[0] != 30 {
		t.Fatalf("want only day 30 backfilled, got %v", res.Days)
	}
	if res.Amount != 100 || res.Forfeited != 0 {
		t.Fatalf("want amount 100 forfeited 0, got %+v", res)
	}
}

func TestBackfillRequiresExpiredCard(t *testing.T) {
	l := newCardLedger(t)
	if _, err := l.Purchase(10, 1); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	if err := l.AdvanceDay(20); err != nil {
		t.Fatalf("advance day: %v", err)
	}
	if _, err := l.Backfill(20); !errors.Is(err, impl.ErrNotExpired) {
		t.Fatalf("want ErrNotExpired while card is active, got %v", err)
	}
}

func TestBackfillIsIdempotent(t *testing.T) {
	l := newCardLedger(t)
	if _, err := l.Purchase(0, 1); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	for day := int64(0); day <= 29; day++ {
		if day > 0 {
			if err := l.AdvanceDay(day); err != nil {
				t.Fatalf("advance to %d: %v", day, err)
			}
		}
		if _, err := l.Claim(day); err != nil {
			t.Fatalf("claim %d: %v", day, err)
		}
	}
	if _, err := l.Backfill(35); err != nil {
		t.Fatalf("first backfill: %v", err)
	}
	res, err := l.Backfill(36)
	if err != nil {
		t.Fatalf("second backfill: %v", err)
	}
	if len(res.Days) != 0 || res.Amount != 0 {
		t.Fatalf("second backfill must grant nothing, got %+v", res)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	l := newCardLedger(t)
	if _, err := l.Purchase(10, 1); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	if _, err := l.Claim(10); err != nil {
		t.Fatalf("claim 10: %v", err)
	}
	if err := l.AdvanceDay(11); err != nil {
		t.Fatalf("advance day: %v", err)
	}
	if _, err := l.Claim(11); err != nil {
		t.Fatalf("claim 11: %v", err)
	}
	snap := l.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version: want 1, got %d", snap.Version)
	}
	fresh := newCardLedger(t)
	if err := fresh.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := fresh.CurrentDay(); got != 11 {
		t.Fatalf("current day after restore: want 11, got %d", got)
	}
	if fresh.Cards() != 1 || fresh.RewardTotal() != 200 {
		t.Fatalf("cards/reward after restore: %d/%d", fresh.Cards(), fresh.RewardTotal())
	}
	if !fresh.Claimed(10) || !fresh.Claimed(11) {
		t.Fatal("claimed days must survive restore")
	}
	if got := fresh.RemainingDays(); got != 30 {
		t.Fatalf("remaining days after restore: want 30, got %d", got)
	}
}

func TestRestoreRejectsInvalidSnapshot(t *testing.T) {
	l := newCardLedger(t)
	if _, err := l.Purchase(10, 1); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	fresh := newCardLedger(t)

	badVersion := l.Snapshot()
	badVersion.Version = 2
	if err := fresh.Restore(badVersion); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot for version 2, got %v", err)
	}

	badDay := l.Snapshot()
	badDay.State.ClaimedDays = []int64{99}
	if err := fresh.Restore(badDay); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot for claimed day beyond expiry, got %v", err)
	}
}
