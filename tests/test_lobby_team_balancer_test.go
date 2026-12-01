package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-game-19"
)

func newSplit(t *testing.T, budget int) *impl.TeamSplit {
	t.Helper()
	s := impl.NewTeamSplit(impl.SplitConfig{SwapBudget: budget})
	if s == nil {
		t.Fatal("new split ledger returned nil")
	}
	return s
}

func addPlayer(t *testing.T, s *impl.TeamSplit, id string, rating int64) {
	t.Helper()
	if err := s.Register(id, rating); err != nil {
		t.Fatalf("register %s: %v", id, err)
	}
}

func TestNewTeamSplitRejectsNegativeBudget(t *testing.T) {
	s := impl.NewTeamSplit(impl.SplitConfig{SwapBudget: -1})
	if err := s.Register("a", 100); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("want ErrInvalidConfig for negative budget, got %v", err)
	}
	if s := newSplit(t, 0); s == nil {
		t.Fatal("zero budget must be accepted")
	}
}

func TestRegisterRejectsDuplicatePlayer(t *testing.T) {
	s := newSplit(t, 0)
	addPlayer(t, s, "a", 100)
	if err := s.Register("a", 90); !errors.Is(err, impl.ErrDuplicatePlayer) {
		t.Fatalf("want ErrDuplicatePlayer, got %v", err)
	}
}

func TestRegisterRejectsNegativeRating(t *testing.T) {
	s := newSplit(t, 0)
	if err := s.Register("a", -1); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for negative rating, got %v", err)
	}
}

func TestSubmitPartyRejectsUnknownMember(t *testing.T) {
	s := newSplit(t, 0)
	addPlayer(t, s, "a", 100)
	if err := s.SubmitParty("p1", []string{"a", "ghost"}); !errors.Is(err, impl.ErrUnknownPlayer) {
		t.Fatalf("want ErrUnknownPlayer, got %v", err)
	}
}

func TestSubmitPartyRejectsPlayerAlreadyInParty(t *testing.T) {
	s := newSplit(t, 0)
	addPlayer(t, s, "a", 100)
	addPlayer(t, s, "b", 90)
	if err := s.SubmitParty("p1", []string{"a"}); err != nil {
		t.Fatalf("submit p1: %v", err)
	}
	if err := s.SubmitParty("p2", []string{"a", "b"}); !errors.Is(err, impl.ErrAlreadyInParty) {
		t.Fatalf("want ErrAlreadyInParty, got %v", err)
	}
}

func TestBalanceRejectsOddPlayerCount(t *testing.T) {
	s := newSplit(t, 0)
	addPlayer(t, s, "a", 100)
	addPlayer(t, s, "b", 90)
	addPlayer(t, s, "c", 80)
	if _, err := s.Balance(); !errors.Is(err, impl.ErrUnbalanced) {
		t.Fatalf("want ErrUnbalanced for three players, got %v", err)
	}
}

func TestBalanceRejectsOversizedParty(t *testing.T) {
	s := newSplit(t, 0)
	addPlayer(t, s, "a", 100)
	addPlayer(t, s, "b", 90)
	addPlayer(t, s, "c", 80)
	addPlayer(t, s, "d", 70)
	if err := s.SubmitParty("p1", []string{"a", "b", "c"}); err != nil {
		t.Fatalf("submit p1: %v", err)
	}
	if _, err := s.Balance(); !errors.Is(err, impl.ErrUnbalanced) {
		t.Fatalf("want ErrUnbalanced for oversized party, got %v", err)
	}
}

func TestBalancePlacesHeavierBlocksFirst(t *testing.T) {
	s := newSplit(t, 0)
	addPlayer(t, s, "a", 100)
	addPlayer(t, s, "b", 60)
	addPlayer(t, s, "c", 40)
	addPlayer(t, s, "d", 20)
	res, err := s.Balance()
	if err != nil {
		t.Fatalf("balance: %v", err)
	}
	if res.LeftRating != 120 || res.RightRating != 100 {
		t.Fatalf("ratings: want 120/100, got %d/%d", res.LeftRating, res.RightRating)
	}
	if res.Diff != 20 || res.Swaps != 0 || res.StoppedByBudget {
		t.Fatalf("want diff 20 swaps 0 stopped false, got %+v", res)
	}
	if len(res.Left) != 2 || len(res.Right) != 2 {
		t.Fatalf("side sizes: want 2/2, got %d/%d", len(res.Left), len(res.Right))
	}
}

func TestBalanceKeepsPartyTogether(t *testing.T) {
	s := newSplit(t, 0)
	addPlayer(t, s, "a", 60)
	addPlayer(t, s, "b", 40)
	addPlayer(t, s, "c", 40)
	addPlayer(t, s, "d", 30)
	if err := s.SubmitParty("duo", []string{"a", "b"}); err != nil {
		t.Fatalf("submit duo: %v", err)
	}
	res, err := s.Balance()
	if err != nil {
		t.Fatalf("balance: %v", err)
	}
	if sideOf(res, "a") == 0 || sideOf(res, "a") != sideOf(res, "b") {
		t.Fatalf("party members must stay on one side, got %+v", res)
	}
}

func TestBalanceIsDeterministic(t *testing.T) {
	s := newSplit(t, 0)
	addPlayer(t, s, "a", 100)
	addPlayer(t, s, "b", 60)
	addPlayer(t, s, "c", 40)
	addPlayer(t, s, "d", 20)
	first, err := s.Balance()
	if err != nil {
		t.Fatalf("first balance: %v", err)
	}
	second, err := s.Balance()
	if err != nil {
		t.Fatalf("second balance: %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("balance must be deterministic: %+v vs %+v", first, second)
	}
}

func TestPreviewDoesNotRecordSplit(t *testing.T) {
	s := newSplit(t, 0)
	addPlayer(t, s, "a", 100)
	addPlayer(t, s, "b", 60)
	addPlayer(t, s, "c", 40)
	addPlayer(t, s, "d", 20)
	if _, err := s.Preview(); err != nil {
		t.Fatalf("preview: %v", err)
	}
	if last := s.LastSplit(); last.Left != nil || last.Right != nil {
		t.Fatalf("preview must not set last split, got %+v", last)
	}
	if got := s.Stats().Splits; got != 0 {
		t.Fatalf("splits after preview: want 0, got %d", got)
	}
	if _, err := s.Balance(); err != nil {
		t.Fatalf("balance: %v", err)
	}
	if got := s.Stats().Splits; got != 1 {
		t.Fatalf("splits after balance: want 1, got %d", got)
	}
}

func TestLastSplitRecordsBalance(t *testing.T) {
	s := newSplit(t, 0)
	addPlayer(t, s, "a", 100)
	addPlayer(t, s, "b", 60)
	addPlayer(t, s, "c", 40)
	addPlayer(t, s, "d", 20)
	res, err := s.Balance()
	if err != nil {
		t.Fatalf("balance: %v", err)
	}
	if got := s.LastSplit(); !reflect.DeepEqual(res, got) {
		t.Fatalf("last split mismatch: %+v vs %+v", res, got)
	}
}

func TestSetHistoryRejectsUnknownPlayer(t *testing.T) {
	s := newSplit(t, 0)
	addPlayer(t, s, "a", 100)
	addPlayer(t, s, "b", 90)
	if err := s.SetHistory([][2]string{{"a", "ghost"}}); !errors.Is(err, impl.ErrUnknownPlayer) {
		t.Fatalf("want ErrUnknownPlayer, got %v", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	s := newSplit(t, 0)
	addPlayer(t, s, "a", 100)
	addPlayer(t, s, "b", 60)
	addPlayer(t, s, "c", 40)
	addPlayer(t, s, "d", 20)
	if err := s.SetHistory([][2]string{{"a", "c"}}); err != nil {
		t.Fatalf("set history: %v", err)
	}
	if _, err := s.Balance(); err != nil {
		t.Fatalf("balance: %v", err)
	}
	snap, err := s.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("snapshot version: want 1, got %d", snap.Version)
	}
	fresh := newSplit(t, 0)
	if err := fresh.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	preview, err := fresh.Preview()
	if err != nil {
		t.Fatalf("preview after restore: %v", err)
	}
	if !reflect.DeepEqual(preview, snap.Last) {
		t.Fatalf("preview after restore: %+v vs %+v", preview, snap.Last)
	}
	if last := fresh.LastSplit(); !reflect.DeepEqual(last, snap.Last) {
		t.Fatalf("last split after restore: %+v vs %+v", last, snap.Last)
	}
}

func TestRestoreRejectsBadVersion(t *testing.T) {
	s := newSplit(t, 0)
	addPlayer(t, s, "a", 100)
	addPlayer(t, s, "b", 60)
	if _, err := s.Balance(); err != nil {
		t.Fatalf("balance: %v", err)
	}
	snap, err := s.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	snap.Version = 2
	fresh := newSplit(t, 0)
	if err := fresh.Restore(snap); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot, got %v", err)
	}
}

func sideOf(res impl.SplitResult, playerID string) int {
	for _, id := range res.Left {
		if id == playerID {
			return -1
		}
	}
	for _, id := range res.Right {
		if id == playerID {
			return 1
		}
	}
	return 0
}
