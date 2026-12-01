package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-game-18"
)

func newPrestige(t *testing.T) *impl.PrestigeRun {
	t.Helper()
	p := impl.NewPrestigeRun(impl.PrestigeConfig{Segments: []impl.PrestigeSegment{
		{MinLevel: 1, MaxLevel: 10, PointsPerLevel: 3},
		{MinLevel: 11, MaxLevel: 20, PointsPerLevel: 7},
	}})
	if p == nil {
		t.Fatal("new prestige ledger returned nil")
	}
	return p
}

func registerPrestige(t *testing.T, p *impl.PrestigeRun, id string, level, exp int64, wallet map[string]int64) {
	t.Helper()
	if err := p.RegisterCharacter(id, level, exp, wallet); err != nil {
		t.Fatalf("register %s: %v", id, err)
	}
}

func TestNewPrestigeRunRejectsInvalidSegments(t *testing.T) {
	p := impl.NewPrestigeRun(impl.PrestigeConfig{Segments: []impl.PrestigeSegment{
		{MinLevel: 1, MaxLevel: 10, PointsPerLevel: 3},
		{MinLevel: 12, MaxLevel: 20, PointsPerLevel: 7},
	}})
	if err := p.RegisterCharacter("c1", 5, 0, nil); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("want ErrInvalidConfig for a gap in segments, got %v", err)
	}
	if p := newPrestige(t); p == nil {
		t.Fatal("valid config must be accepted")
	}
}

func TestRegisterRejectsDuplicateCharacter(t *testing.T) {
	p := newPrestige(t)
	registerPrestige(t, p, "c1", 5, 0, nil)
	if err := p.RegisterCharacter("c1", 6, 0, nil); !errors.Is(err, impl.ErrDuplicateCharacter) {
		t.Fatalf("want ErrDuplicateCharacter, got %v", err)
	}
}

func TestRegisterRejectsInvalidLevel(t *testing.T) {
	p := newPrestige(t)
	if err := p.RegisterCharacter("c1", 0, 0, nil); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for level 0, got %v", err)
	}
}

func TestPreviewFirstLevel(t *testing.T) {
	p := newPrestige(t)
	got, err := p.Preview(1)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if got != 3 {
		t.Fatalf("level 1 points: want 3, got %d", got)
	}
}

func TestPreviewSegmentUpperBound(t *testing.T) {
	p := newPrestige(t)
	got, err := p.Preview(10)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if got != 30 {
		t.Fatalf("level 10 points: want 30, got %d", got)
	}
}

func TestPreviewRejectsZeroLevel(t *testing.T) {
	p := newPrestige(t)
	if _, err := p.Preview(0); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestCommitResetsLevelAndExp(t *testing.T) {
	p := newPrestige(t)
	registerPrestige(t, p, "c1", 5, 10, map[string]int64{"gold": 10})
	if exp, err := p.GainExp("c1", 5); err != nil || exp != 15 {
		t.Fatalf("gain exp: want 15, got %d err=%v", exp, err)
	}
	if _, err := p.Commit("r1", "c1"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	st, err := p.Snapshot("c1")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if st.Level != 1 || st.Exp != 0 {
		t.Fatalf("commit must reset to level 1 exp 0, got level=%d exp=%d", st.Level, st.Exp)
	}
}

func TestCommitAddsPoints(t *testing.T) {
	p := newPrestige(t)
	registerPrestige(t, p, "c1", 5, 0, nil)
	res, err := p.Commit("r1", "c1")
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if res.Points != 15 || res.TotalPoints != 15 {
		t.Fatalf("want 15 points, got %+v", res)
	}
	if got := p.Points("c1"); got != 15 {
		t.Fatalf("points: want 15, got %d", got)
	}
}

func TestCommitClearsNonWhitelistedWallet(t *testing.T) {
	p := newPrestige(t)
	if err := p.SetWhitelist([]string{"gem"}); err != nil {
		t.Fatalf("set whitelist: %v", err)
	}
	registerPrestige(t, p, "c1", 5, 0, map[string]int64{"gold": 100, "gem": 5})
	res, err := p.Commit("r1", "c1")
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if got := p.Wallet("c1")["gold"]; got != 0 {
		t.Fatalf("gold must be cleared, got %d", got)
	}
	if len(res.ClearedKeys) != 1 || res.ClearedKeys[0] != "gold" {
		t.Fatalf("cleared keys: want [gold], got %v", res.ClearedKeys)
	}
}

func TestCommitKeepsWhitelistedCurrency(t *testing.T) {
	p := newPrestige(t)
	if err := p.SetWhitelist([]string{"gem"}); err != nil {
		t.Fatalf("set whitelist: %v", err)
	}
	registerPrestige(t, p, "c1", 5, 0, map[string]int64{"gold": 100, "gem": 5})
	res, err := p.Commit("r1", "c1")
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if got := p.Wallet("c1")["gem"]; got != 5 {
		t.Fatalf("gem must be kept, got %d", got)
	}
	if len(res.KeptKeys) != 1 || res.KeptKeys[0] != "gem" {
		t.Fatalf("kept keys: want [gem], got %v", res.KeptKeys)
	}
}

func TestStatusReturnsCommittedResult(t *testing.T) {
	p := newPrestige(t)
	registerPrestige(t, p, "c1", 5, 0, nil)
	if _, err := p.Commit("r1", "c1"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	res, ok := p.Status("r1")
	if !ok {
		t.Fatal("settlement r1 must be found")
	}
	if res.ReqID != "r1" || res.CharacterID != "c1" || res.Points != 15 {
		t.Fatalf("status result: %+v", res)
	}
}

func TestStatusUnknownRequest(t *testing.T) {
	p := newPrestige(t)
	registerPrestige(t, p, "c1", 5, 0, nil)
	if _, err := p.Commit("r1", "c1"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, ok := p.Status("missing"); ok {
		t.Fatal("unknown request must not be found")
	}
	if _, ok := p.Status("r1"); !ok {
		t.Fatal("committed request must be found")
	}
}

func TestSetWhitelistRejectsDuplicateKeys(t *testing.T) {
	p := newPrestige(t)
	if err := p.SetWhitelist([]string{"gem", "gem"}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for duplicate keys, got %v", err)
	}
}

func TestSnapshotRestoreKeepsSettlements(t *testing.T) {
	p := newPrestige(t)
	registerPrestige(t, p, "c1", 5, 0, map[string]int64{"gold": 20})
	if _, err := p.Commit("r1", "c1"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	st, err := p.Snapshot("c1")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if st.Version != 1 {
		t.Fatalf("snapshot version: want 1, got %d", st.Version)
	}
	fresh := newPrestige(t)
	registerPrestige(t, fresh, "c1", 1, 0, nil)
	if err := fresh.Restore("c1", st); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := fresh.Points("c1"); got != 15 {
		t.Fatalf("points after restore: want 15, got %d", got)
	}
	if _, ok := fresh.Status("r1"); !ok {
		t.Fatal("settlement r1 must be queryable after restore")
	}
}

func TestRestoreRejectsBadState(t *testing.T) {
	p := newPrestige(t)
	registerPrestige(t, p, "c1", 5, 0, nil)
	if _, err := p.Commit("r1", "c1"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	st, err := p.Snapshot("c1")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	fresh := newPrestige(t)
	registerPrestige(t, fresh, "c1", 1, 0, nil)

	badVersion := st
	badVersion.Version = 2
	if err := fresh.Restore("c1", badVersion); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot for version 2, got %v", err)
	}

	badOwner := st
	badOwner.Settlements = map[string]impl.PrestigeResult{"r1": {ReqID: "r1", CharacterID: "c2", Points: 15, TotalPoints: 15}}
	if err := fresh.Restore("c1", badOwner); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot for foreign settlement, got %v", err)
	}
}
