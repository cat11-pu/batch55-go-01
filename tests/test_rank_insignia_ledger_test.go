package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-game-14"
)

func standardRanks() []impl.RankTier {
	return []impl.RankTier{
		{Name: "battle", Threshold: 0, Reward: "徽记"},
		{Name: "knight", Threshold: 1000, Reward: "骑士纹章"},
		{Name: "captain", Threshold: 2500, Reward: "队长披风"},
	}
}

func newInsigniaLedger(t *testing.T, weeklyCap int) *impl.InsigniaLedger {
	t.Helper()
	l, err := impl.NewInsigniaLedger(impl.InsigniaConfig{WeeklyCap: weeklyCap, Ranks: standardRanks()})
	if err != nil {
		t.Fatalf("new ledger: %v", err)
	}
	return l
}

func TestNewValidatesConfig(t *testing.T) {
	bad := []impl.InsigniaConfig{
		{WeeklyCap: 0, Ranks: standardRanks()},
		{WeeklyCap: 1000},
		{WeeklyCap: 1000, Ranks: []impl.RankTier{{Name: "battle", Threshold: 10, Reward: "x"}}},
		{WeeklyCap: 1000, Ranks: []impl.RankTier{{Name: "battle", Threshold: 0, Reward: "x"}, {Name: "knight", Threshold: 0, Reward: "y"}}},
		{WeeklyCap: 1000, Ranks: []impl.RankTier{{Name: "", Threshold: 0, Reward: "x"}}},
		{WeeklyCap: 1000, Ranks: []impl.RankTier{{Name: "battle", Threshold: 0, Reward: ""}}},
	}
	for _, cfg := range bad {
		if _, err := impl.NewInsigniaLedger(cfg); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("cfg %+v: want ErrInvalidInput, got %v", cfg, err)
		}
	}
	l := newInsigniaLedger(t, 1000)
	if l.Honor() != 0 {
		t.Fatalf("fresh honor: want 0, got %d", l.Honor())
	}
}

func TestInitialState(t *testing.T) {
	l := newInsigniaLedger(t, 1000)
	if l.Rank() != "battle" {
		t.Fatalf("initial rank: want battle, got %s", l.Rank())
	}
	if l.WeeklyGained() != 0 || l.WeeklyRemaining() != 1000 {
		t.Fatalf("weekly: gained=%d remaining=%d", l.WeeklyGained(), l.WeeklyRemaining())
	}
	if len(l.PendingRewards()) != 0 {
		t.Fatalf("fresh pending rewards: %+v", l.PendingRewards())
	}
	if len(l.RankTable()) != 3 {
		t.Fatalf("rank table size: want 3, got %d", len(l.RankTable()))
	}
}

func TestAwardWithinCap(t *testing.T) {
	l := newInsigniaLedger(t, 1000)
	result, err := l.Award(300)
	if err != nil {
		t.Fatalf("award: %v", err)
	}
	if result.Applied != 300 || result.Discarded != 0 || len(result.Promotions) != 0 {
		t.Fatalf("result: %+v", result)
	}
	if l.Honor() != 300 || l.WeeklyGained() != 300 || l.WeeklyRemaining() != 700 {
		t.Fatalf("state: honor=%d weekly=%d remaining=%d", l.Honor(), l.WeeklyGained(), l.WeeklyRemaining())
	}
}

func TestAwardRejectsNonPositive(t *testing.T) {
	l := newInsigniaLedger(t, 1000)
	for _, points := range []int{0, -5} {
		if _, err := l.Award(points); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("points %d: want ErrInvalidInput, got %v", points, err)
		}
	}
	if l.Honor() != 0 {
		t.Fatalf("honor after rejected awards: %d", l.Honor())
	}
}

func TestAwardCrossesSingleTier(t *testing.T) {
	l := newInsigniaLedger(t, 5000)
	result, err := l.Award(1200)
	if err != nil {
		t.Fatalf("award: %v", err)
	}
	if len(result.Promotions) != 1 || result.Promotions[0] != "knight" {
		t.Fatalf("promotions: %+v", result.Promotions)
	}
	if len(result.Rewards) != 1 || result.Rewards[0] != "骑士纹章" {
		t.Fatalf("rewards: %+v", result.Rewards)
	}
	if l.Rank() != "knight" {
		t.Fatalf("rank: want knight, got %s", l.Rank())
	}
}

func TestAwardBelowThresholdKeepsRank(t *testing.T) {
	l := newInsigniaLedger(t, 5000)
	result, err := l.Award(500)
	if err != nil {
		t.Fatalf("award: %v", err)
	}
	if len(result.Promotions) != 0 {
		t.Fatalf("must not promote below threshold: %+v", result.Promotions)
	}
	if l.Rank() != "battle" {
		t.Fatalf("rank: want battle, got %s", l.Rank())
	}
}

func TestAwardExactlyOnThreshold(t *testing.T) {
	l := newInsigniaLedger(t, 5000)
	result, err := l.Award(1000)
	if err != nil {
		t.Fatalf("award: %v", err)
	}
	if len(result.Promotions) != 1 || result.Promotions[0] != "knight" {
		t.Fatalf("exact threshold must promote: %+v", result.Promotions)
	}
}

func TestRepeatedAwardDoesNotRepeatPromotion(t *testing.T) {
	l := newInsigniaLedger(t, 5000)
	if _, err := l.Award(1200); err != nil {
		t.Fatalf("first award: %v", err)
	}
	result, err := l.Award(100)
	if err != nil {
		t.Fatalf("second award: %v", err)
	}
	if len(result.Promotions) != 0 {
		t.Fatalf("promotion must be granted once: %+v", result.Promotions)
	}
	if len(l.Promotions()) != 1 {
		t.Fatalf("promotion history: want 1, got %d", len(l.Promotions()))
	}
	if l.Honor() != 1300 {
		t.Fatalf("honor: want 1300, got %d", l.Honor())
	}
}

func TestWeeklyRemainingDecreases(t *testing.T) {
	l := newInsigniaLedger(t, 1000)
	if _, err := l.Award(200); err != nil {
		t.Fatalf("award: %v", err)
	}
	if l.WeeklyRemaining() != 800 {
		t.Fatalf("remaining after 200: want 800, got %d", l.WeeklyRemaining())
	}
	if _, err := l.Award(300); err != nil {
		t.Fatalf("award: %v", err)
	}
	if l.WeeklyRemaining() != 500 {
		t.Fatalf("remaining after 500: want 500, got %d", l.WeeklyRemaining())
	}
}

func TestAwardExactlyConsumesWeeklyCap(t *testing.T) {
	l := newInsigniaLedger(t, 1000)
	result, err := l.Award(1000)
	if err != nil {
		t.Fatalf("award: %v", err)
	}
	if result.Applied != 1000 || result.Discarded != 0 {
		t.Fatalf("exact cap: %+v", result)
	}
	if l.WeeklyGained() != 1000 || l.WeeklyRemaining() != 0 {
		t.Fatalf("weekly: gained=%d remaining=%d", l.WeeklyGained(), l.WeeklyRemaining())
	}
}

func TestClaimReward(t *testing.T) {
	l := newInsigniaLedger(t, 5000)
	if _, err := l.Award(1200); err != nil {
		t.Fatalf("award: %v", err)
	}
	pending := l.PendingRewards()
	if len(pending) != 1 || pending[0] != "knight" {
		t.Fatalf("pending: %+v", pending)
	}
	reward, err := l.ClaimReward("knight")
	if err != nil || reward != "骑士纹章" {
		t.Fatalf("claim: %q err=%v", reward, err)
	}
	if _, err := l.ClaimReward("knight"); !errors.Is(err, impl.ErrAlreadyClaimed) {
		t.Fatalf("second claim: want ErrAlreadyClaimed, got %v", err)
	}
	if _, err := l.ClaimReward("battle"); !errors.Is(err, impl.ErrNoReward) {
		t.Fatalf("unearned rank: want ErrNoReward, got %v", err)
	}
	if len(l.PendingRewards()) != 0 {
		t.Fatalf("pending after claim: %+v", l.PendingRewards())
	}
}

func TestPromotionsRecord(t *testing.T) {
	l := newInsigniaLedger(t, 5000)
	if _, err := l.Award(1200); err != nil {
		t.Fatalf("award: %v", err)
	}
	promotions := l.Promotions()
	if len(promotions) != 1 {
		t.Fatalf("want 1 promotion, got %d", len(promotions))
	}
	if promotions[0].Rank != "knight" || promotions[0].Reward != "骑士纹章" || promotions[0].Claimed {
		t.Fatalf("promotion record: %+v", promotions[0])
	}
}

func TestResetWeekClearsWeekly(t *testing.T) {
	l := newInsigniaLedger(t, 1000)
	if _, err := l.Award(300); err != nil {
		t.Fatalf("award: %v", err)
	}
	if err := l.ResetWeek(); err != nil {
		t.Fatalf("reset week: %v", err)
	}
	if l.WeeklyGained() != 0 {
		t.Fatalf("weekly after reset: want 0, got %d", l.WeeklyGained())
	}
	if l.WeeklyRemaining() != 1000 {
		t.Fatalf("remaining after reset: want 1000, got %d", l.WeeklyRemaining())
	}
}

func TestSnapshotRestore(t *testing.T) {
	l := newInsigniaLedger(t, 5000)
	if _, err := l.Award(1200); err != nil {
		t.Fatalf("award: %v", err)
	}
	if _, err := l.ClaimReward("knight"); err != nil {
		t.Fatalf("claim: %v", err)
	}
	snap := l.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("version: want 1, got %d", snap.Version)
	}
	m := newInsigniaLedger(t, 5000)
	if err := m.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if m.Honor() != 1200 || m.Rank() != "knight" || m.WeeklyGained() != 1200 {
		t.Fatalf("restored state: honor=%d rank=%s weekly=%d", m.Honor(), m.Rank(), m.WeeklyGained())
	}
	promotions := m.Promotions()
	if len(promotions) != 1 || !promotions[0].Claimed {
		t.Fatalf("restored promotions: %+v", promotions)
	}
	if err := m.Restore(impl.InsigniaSnapshot{Version: 2}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("bad version: want ErrInvalidSnapshot, got %v", err)
	}
	bad := impl.InsigniaSnapshot{Version: 1, State: impl.InsigniaState{Honor: -1, RankIndex: 0}}
	if err := m.Restore(bad); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("negative honor: want ErrInvalidSnapshot, got %v", err)
	}
	over := impl.InsigniaSnapshot{Version: 1, State: impl.InsigniaState{Honor: 100, RankIndex: 0, WeeklyGained: 6000}}
	if err := m.Restore(over); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("weekly above cap: want ErrInvalidSnapshot, got %v", err)
	}
}

func TestRankTableIsCopy(t *testing.T) {
	l := newInsigniaLedger(t, 1000)
	table := l.RankTable()
	if len(table) != 3 || table[1].Name != "knight" {
		t.Fatalf("rank table: %+v", table)
	}
	table[0].Name = "mutated"
	if l.RankTable()[0].Name != "battle" {
		t.Fatal("RankTable must return a copy")
	}
}
