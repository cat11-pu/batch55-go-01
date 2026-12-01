package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-game-07"
)

func newRating(t *testing.T) *impl.StarRating {
	t.Helper()
	s, err := impl.NewStarRating(impl.RatingConfig{RewardTiers: []int{1, 2, 3}})
	if err != nil {
		t.Fatalf("new rating: %v", err)
	}
	return s
}

func clearResult(within, noDeaths bool) impl.ClearResult {
	return impl.ClearResult{Cleared: true, WithinTime: within, NoDeaths: noDeaths}
}

func TestNewValidatesConfig(t *testing.T) {
	bad := [][]int{nil, {}, {0}, {4}, {1, 1}, {2, 1}, {1, 3, 3}}
	for _, tiers := range bad {
		if _, err := impl.NewStarRating(impl.RatingConfig{RewardTiers: tiers}); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("tiers %v: want ErrInvalidInput, got %v", tiers, err)
		}
	}
	if _, err := impl.NewStarRating(impl.RatingConfig{RewardTiers: []int{1, 3}}); err != nil {
		t.Fatalf("valid tiers: %v", err)
	}
}

func TestSubmitNotCleared(t *testing.T) {
	s := newRating(t)
	if _, err := s.SubmitClear("stage1", impl.ClearResult{WithinTime: true, NoDeaths: true}); !errors.Is(err, impl.ErrNotCleared) {
		t.Fatalf("want ErrNotCleared, got %v", err)
	}
	if got := s.StageCount(); got != 0 {
		t.Fatalf("stage count: want 0, got %d", got)
	}
	if _, err := s.BestStar("stage1"); !errors.Is(err, impl.ErrUnknownStage) {
		t.Fatalf("uncleared stage must stay unknown, got %v", err)
	}
}

func TestSubmitEmptyStageID(t *testing.T) {
	s := newRating(t)
	if _, err := s.SubmitClear("", clearResult(false, false)); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestSubmitThreeStar(t *testing.T) {
	s := newRating(t)
	star, err := s.SubmitClear("stage1", clearResult(true, true))
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if star != 3 {
		t.Fatalf("run star: want 3, got %d", star)
	}
	best, _ := s.BestStar("stage1")
	season, _ := s.SeasonStar("stage1")
	first, _ := s.FirstClear("stage1")
	if best != 3 || season != 3 || !first {
		t.Fatalf("best=%d season=%d first=%v", best, season, first)
	}
	if got := s.StageCount(); got != 1 {
		t.Fatalf("stage count: want 1, got %d", got)
	}
}

func TestSubmitOneStar(t *testing.T) {
	s := newRating(t)
	star, err := s.SubmitClear("stage1", clearResult(false, false))
	if err != nil || star != 1 {
		t.Fatalf("want star 1, got %d err=%v", star, err)
	}
	best, _ := s.BestStar("stage1")
	if best != 1 {
		t.Fatalf("best: want 1, got %d", best)
	}
}

func TestSubmitTwoStar(t *testing.T) {
	s := newRating(t)
	if star, err := s.SubmitClear("s1", clearResult(true, false)); err != nil || star != 2 {
		t.Fatalf("within time: want 2, got %d err=%v", star, err)
	}
	if star, err := s.SubmitClear("s2", clearResult(false, true)); err != nil || star != 2 {
		t.Fatalf("no deaths: want 2, got %d err=%v", star, err)
	}
	best, _ := s.BestStar("s2")
	if best != 2 {
		t.Fatalf("best: want 2, got %d", best)
	}
}

func TestRepeatSameStarKeepsProgress(t *testing.T) {
	s := newRating(t)
	if _, err := s.SubmitClear("stage1", clearResult(true, true)); err != nil {
		t.Fatalf("first: %v", err)
	}
	if star, err := s.SubmitClear("stage1", clearResult(true, true)); err != nil || star != 3 {
		t.Fatalf("repeat: want 3, got %d err=%v", star, err)
	}
	best, _ := s.BestStar("stage1")
	season, _ := s.SeasonStar("stage1")
	first, _ := s.FirstClear("stage1")
	if best != 3 || season != 3 || !first {
		t.Fatalf("repeat must keep progress, got best=%d season=%d first=%v", best, season, first)
	}
	if got := s.StageCount(); got != 1 {
		t.Fatalf("stage count: want 1, got %d", got)
	}
}

func TestUnknownStageQueries(t *testing.T) {
	s := newRating(t)
	if _, err := s.BestStar("ghost"); !errors.Is(err, impl.ErrUnknownStage) {
		t.Fatalf("best: want ErrUnknownStage, got %v", err)
	}
	if _, err := s.SeasonStar("ghost"); !errors.Is(err, impl.ErrUnknownStage) {
		t.Fatalf("season: want ErrUnknownStage, got %v", err)
	}
	if _, err := s.FirstClear("ghost"); !errors.Is(err, impl.ErrUnknownStage) {
		t.Fatalf("first: want ErrUnknownStage, got %v", err)
	}
	if _, err := s.RewardClaimed("ghost", 1); !errors.Is(err, impl.ErrUnknownStage) {
		t.Fatalf("claimed: want ErrUnknownStage, got %v", err)
	}
	if _, err := s.RewardCount("ghost"); !errors.Is(err, impl.ErrUnknownStage) {
		t.Fatalf("count: want ErrUnknownStage, got %v", err)
	}
}

func TestClaimReward(t *testing.T) {
	s := newRating(t)
	if _, err := s.SubmitClear("stage1", clearResult(true, true)); err != nil {
		t.Fatalf("submit: %v", err)
	}
	if err := s.ClaimReward("stage1", 1); err != nil {
		t.Fatalf("claim: %v", err)
	}
	claimed, err := s.RewardClaimed("stage1", 1)
	if err != nil || !claimed {
		t.Fatalf("want claimed, got %v err=%v", claimed, err)
	}
	if count, err := s.RewardCount("stage1"); err != nil || count != 1 {
		t.Fatalf("count: want 1, got %d err=%v", count, err)
	}
	if err := s.ClaimReward("ghost", 1); !errors.Is(err, impl.ErrUnknownStage) {
		t.Fatalf("unknown stage: want ErrUnknownStage, got %v", err)
	}
}

func TestClaimLockedTier(t *testing.T) {
	s := newRating(t)
	if _, err := s.SubmitClear("stage1", clearResult(false, false)); err != nil {
		t.Fatalf("submit: %v", err)
	}
	if err := s.ClaimReward("stage1", 2); !errors.Is(err, impl.ErrRewardLocked) {
		t.Fatalf("want ErrRewardLocked, got %v", err)
	}
	if claimed, _ := s.RewardClaimed("stage1", 2); claimed {
		t.Fatal("locked tier must not be marked claimed")
	}
	if count, _ := s.RewardCount("stage1"); count != 0 {
		t.Fatalf("count: want 0, got %d", count)
	}
}

func TestClaimInvalidTier(t *testing.T) {
	s, err := impl.NewStarRating(impl.RatingConfig{RewardTiers: []int{1, 3}})
	if err != nil {
		t.Fatalf("new rating: %v", err)
	}
	if _, err := s.SubmitClear("stage1", clearResult(true, true)); err != nil {
		t.Fatalf("submit: %v", err)
	}
	for _, tier := range []int{0, 2, 4} {
		if err := s.ClaimReward("stage1", tier); !errors.Is(err, impl.ErrInvalidTier) {
			t.Fatalf("tier %d: want ErrInvalidTier, got %v", tier, err)
		}
	}
}

func TestClaimMultipleTiers(t *testing.T) {
	s := newRating(t)
	if _, err := s.SubmitClear("stage1", clearResult(true, true)); err != nil {
		t.Fatalf("submit: %v", err)
	}
	for _, tier := range []int{1, 3} {
		if err := s.ClaimReward("stage1", tier); err != nil {
			t.Fatalf("claim %d: %v", tier, err)
		}
	}
	if count, err := s.RewardCount("stage1"); err != nil || count != 2 {
		t.Fatalf("count: want 2, got %d err=%v", count, err)
	}
	for _, tier := range []int{1, 3} {
		if claimed, _ := s.RewardClaimed("stage1", tier); !claimed {
			t.Fatalf("tier %d must be claimed", tier)
		}
	}
}

func TestStageCountAndList(t *testing.T) {
	s := newRating(t)
	for _, id := range []string{"stage2", "stage1"} {
		if _, err := s.SubmitClear(id, clearResult(false, false)); err != nil {
			t.Fatalf("submit %s: %v", id, err)
		}
	}
	if got := s.StageCount(); got != 2 {
		t.Fatalf("count: want 2, got %d", got)
	}
	list := s.ListStages()
	if len(list) != 2 || list[0] != "stage1" || list[1] != "stage2" {
		t.Fatalf("want [stage1 stage2], got %v", list)
	}
}

func TestSnapshotRestore(t *testing.T) {
	s := newRating(t)
	if _, err := s.SubmitClear("stage1", clearResult(true, true)); err != nil {
		t.Fatalf("submit: %v", err)
	}
	if err := s.ClaimReward("stage1", 1); err != nil {
		t.Fatalf("claim: %v", err)
	}
	snap := s.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("version: want 1, got %d", snap.Version)
	}
	if len(snap.Stages) != 1 || snap.Stages[0].StageID != "stage1" || snap.Stages[0].BestStar != 3 {
		t.Fatalf("snapshot: %+v", snap.Stages)
	}
	if len(snap.Stages[0].Claims) != 1 || snap.Stages[0].Claims[0] != 1 {
		t.Fatalf("snapshot claims: %+v", snap.Stages[0].Claims)
	}
	m := newRating(t)
	if err := m.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if best, _ := m.BestStar("stage1"); best != 3 {
		t.Fatalf("restored best: want 3, got %d", best)
	}
	if claimed, _ := m.RewardClaimed("stage1", 1); !claimed {
		t.Fatal("restored claim must stay")
	}
	if err := m.Restore(impl.RatingSnapshot{Version: 2}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("bad version: want ErrInvalidSnapshot, got %v", err)
	}
}

func TestRestoreRejectsBadRecord(t *testing.T) {
	s := newRating(t)
	if _, err := s.SubmitClear("stage1", clearResult(true, true)); err != nil {
		t.Fatalf("submit: %v", err)
	}
	badStar := impl.RatingSnapshot{
		Version: 1,
		Stages:  []impl.StageRecord{{StageID: "x", BestStar: 4, SeasonStar: 4, FirstClear: true}},
	}
	if err := s.Restore(badStar); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("bad star: want ErrInvalidSnapshot, got %v", err)
	}
	badClaim := impl.RatingSnapshot{
		Version: 1,
		Stages:  []impl.StageRecord{{StageID: "x", BestStar: 3, SeasonStar: 3, FirstClear: true, Claims: []int{4}}},
	}
	if err := s.Restore(badClaim); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("bad claim tier: want ErrInvalidSnapshot, got %v", err)
	}
	if best, _ := s.BestStar("stage1"); best != 3 {
		t.Fatalf("failed restore must keep old record, got %d", best)
	}
}
