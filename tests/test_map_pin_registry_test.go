package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-game-13"
)

var pinBase = time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)

func newPinRegistry(t *testing.T) *impl.PinRegistry {
	t.Helper()
	r, err := impl.NewPinRegistry(impl.PinConfig{PersonalLimit: 8, SharedLimit: 4, SharedTTL: 5 * time.Minute})
	if err != nil {
		t.Fatalf("new registry: %v", err)
	}
	if err := r.RegisterTeam("raid", "leader"); err != nil {
		t.Fatalf("register team: %v", err)
	}
	return r
}

func personalPinSpec(id, player string, at time.Time) impl.PinSpec {
	return impl.PinSpec{PinID: id, PlayerID: player, TeamID: "raid", Label: id, Kind: impl.PinPersonal, CreatedAt: at}
}

func sharedPinSpec(id, player string, at time.Time) impl.PinSpec {
	return impl.PinSpec{PinID: id, PlayerID: player, TeamID: "raid", Label: id, Kind: impl.PinShared, CreatedAt: at}
}

func TestNewValidatesConfig(t *testing.T) {
	cases := []impl.PinConfig{
		{PersonalLimit: 0, SharedLimit: 4, SharedTTL: time.Minute},
		{PersonalLimit: 8, SharedLimit: 0, SharedTTL: time.Minute},
		{PersonalLimit: 8, SharedLimit: 4, SharedTTL: 0},
	}
	for _, cfg := range cases {
		if _, err := impl.NewPinRegistry(cfg); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("cfg %+v: want ErrInvalidInput, got %v", cfg, err)
		}
	}
	if _, err := impl.NewPinRegistry(impl.PinConfig{PersonalLimit: 8, SharedLimit: 4, SharedTTL: time.Minute}); err != nil {
		t.Fatalf("valid config: %v", err)
	}
}

func TestRegisterTeam(t *testing.T) {
	r := newPinRegistry(t)
	if err := r.RegisterTeam("", "leader"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty team: want ErrInvalidInput, got %v", err)
	}
	if err := r.RegisterTeam("raid", "leader"); !errors.Is(err, impl.ErrDuplicateTeam) {
		t.Fatalf("duplicate team: want ErrDuplicateTeam, got %v", err)
	}
	if err := r.RegisterTeam("party", ""); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty captain: want ErrInvalidInput, got %v", err)
	}
	if err := r.RegisterTeam("party", "leader"); err != nil {
		t.Fatalf("register second team: %v", err)
	}
}

func TestPlacePersonalPin(t *testing.T) {
	r := newPinRegistry(t)
	if err := r.Place(personalPinSpec("p1", "alice", pinBase)); err != nil {
		t.Fatalf("place: %v", err)
	}
	pin, ok := r.Get("p1")
	if !ok || pin.Kind != impl.PinPersonal || pin.PlayerID != "alice" {
		t.Fatalf("get: %+v ok=%v", pin, ok)
	}
	count := r.Count("alice")
	if count.Personal != 1 || count.Shared != 0 {
		t.Fatalf("count: %+v", count)
	}
}

func TestPlaceDuplicatePin(t *testing.T) {
	r := newPinRegistry(t)
	if err := r.Place(personalPinSpec("p1", "alice", pinBase)); err != nil {
		t.Fatalf("place: %v", err)
	}
	if err := r.Place(personalPinSpec("p1", "alice", pinBase)); !errors.Is(err, impl.ErrDuplicatePin) {
		t.Fatalf("want ErrDuplicatePin, got %v", err)
	}
}

func TestPlaceValidation(t *testing.T) {
	r := newPinRegistry(t)
	if err := r.Place(impl.PinSpec{PinID: "", PlayerID: "alice", TeamID: "raid", Kind: impl.PinPersonal, CreatedAt: pinBase}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty pin: want ErrInvalidInput, got %v", err)
	}
	if err := r.Place(impl.PinSpec{PinID: "p1", PlayerID: "alice", TeamID: "raid", Kind: "team", CreatedAt: pinBase}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("bad kind: want ErrInvalidInput, got %v", err)
	}
	if err := r.Place(impl.PinSpec{PinID: "p2", PlayerID: "alice", TeamID: "raid", Kind: impl.PinPersonal}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("zero created: want ErrInvalidInput, got %v", err)
	}
	if err := r.Place(impl.PinSpec{PinID: "p3", PlayerID: "alice", TeamID: "nope", Kind: impl.PinPersonal, CreatedAt: pinBase}); !errors.Is(err, impl.ErrUnknownTeam) {
		t.Fatalf("unknown team: want ErrUnknownTeam, got %v", err)
	}
}

func TestPersonalLimitReached(t *testing.T) {
	r := newPinRegistry(t)
	for i := 0; i < 8; i++ {
		id := "p" + string(rune('a'+i))
		if err := r.Place(personalPinSpec(id, "alice", pinBase.Add(time.Duration(i)*time.Second))); err != nil {
			t.Fatalf("place %s: %v", id, err)
		}
	}
	if err := r.Place(personalPinSpec("p9", "alice", pinBase.Add(time.Minute))); !errors.Is(err, impl.ErrPersonalLimit) {
		t.Fatalf("want ErrPersonalLimit, got %v", err)
	}
	if count := r.Count("alice"); count.Personal != 8 {
		t.Fatalf("count after rejection: %+v", count)
	}
	if _, ok := r.Get("p9"); ok {
		t.Fatal("rejected pin must not be stored")
	}
}

func TestSharedLimitReached(t *testing.T) {
	r := newPinRegistry(t)
	for i := 0; i < 4; i++ {
		id := "s" + string(rune('a'+i))
		if err := r.Place(sharedPinSpec(id, "alice", pinBase.Add(time.Duration(i)*time.Second))); err != nil {
			t.Fatalf("place %s: %v", id, err)
		}
	}
	if err := r.Place(sharedPinSpec("s5", "alice", pinBase.Add(time.Minute))); !errors.Is(err, impl.ErrSharedLimit) {
		t.Fatalf("want ErrSharedLimit, got %v", err)
	}
}

func TestVisibleComposition(t *testing.T) {
	r := newPinRegistry(t)
	if err := r.Place(personalPinSpec("p1a", "alice", pinBase.Add(time.Minute))); err != nil {
		t.Fatalf("place: %v", err)
	}
	if err := r.Place(personalPinSpec("p1b", "alice", pinBase.Add(3*time.Minute))); err != nil {
		t.Fatalf("place: %v", err)
	}
	if err := r.Place(personalPinSpec("p2a", "bob", pinBase.Add(2*time.Minute))); err != nil {
		t.Fatalf("place: %v", err)
	}
	if err := r.Place(sharedPinSpec("s1", "bob", pinBase.Add(4*time.Minute))); err != nil {
		t.Fatalf("place: %v", err)
	}
	visible, err := r.Visible("raid", "alice", pinBase.Add(5*time.Minute))
	if err != nil {
		t.Fatalf("visible: %v", err)
	}
	if len(visible) != 3 {
		t.Fatalf("want 3 pins, got %d: %+v", len(visible), visible)
	}
	want := []string{"p1a", "p1b", "s1"}
	for i, id := range want {
		if visible[i].PinID != id {
			t.Fatalf("order at %d: want %s, got %s", i, id, visible[i].PinID)
		}
	}
}

func TestVisibleOnlyTeamSharedForNewPlayer(t *testing.T) {
	r := newPinRegistry(t)
	if err := r.Place(personalPinSpec("p1", "alice", pinBase)); err != nil {
		t.Fatalf("place: %v", err)
	}
	if err := r.Place(sharedPinSpec("s1", "alice", pinBase.Add(time.Minute))); err != nil {
		t.Fatalf("place: %v", err)
	}
	visible, err := r.Visible("raid", "carol", pinBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("visible: %v", err)
	}
	if len(visible) != 1 || visible[0].PinID != "s1" {
		t.Fatalf("want only the team shared pin, got %+v", visible)
	}
}

func TestVisibleExcludesExpiredPin(t *testing.T) {
	r := newPinRegistry(t)
	if err := r.Place(sharedPinSpec("s1", "alice", pinBase)); err != nil {
		t.Fatalf("place: %v", err)
	}
	visible, err := r.Visible("raid", "alice", pinBase.Add(6*time.Minute))
	if err != nil {
		t.Fatalf("visible: %v", err)
	}
	if len(visible) != 0 {
		t.Fatalf("expired pin must be invisible, got %+v", visible)
	}
}

func TestDeleteOwnPersonalPin(t *testing.T) {
	r := newPinRegistry(t)
	if err := r.Place(personalPinSpec("p1", "alice", pinBase)); err != nil {
		t.Fatalf("place: %v", err)
	}
	if err := r.Delete("p1", "alice"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok := r.Get("p1"); ok {
		t.Fatal("deleted pin must be gone")
	}
	if count := r.Count("alice"); count.Personal != 0 {
		t.Fatalf("count after delete: %+v", count)
	}
}

func TestDeleteOtherPersonalRejected(t *testing.T) {
	r := newPinRegistry(t)
	if err := r.Place(personalPinSpec("p1", "alice", pinBase)); err != nil {
		t.Fatalf("place: %v", err)
	}
	if err := r.Delete("p1", "bob"); !errors.Is(err, impl.ErrNoPermission) {
		t.Fatalf("want ErrNoPermission, got %v", err)
	}
	if err := r.Delete("ghost", "alice"); !errors.Is(err, impl.ErrUnknownPin) {
		t.Fatalf("want ErrUnknownPin, got %v", err)
	}
	if _, ok := r.Get("p1"); !ok {
		t.Fatal("rejected delete must keep the pin")
	}
}

func TestSharePersonalPin(t *testing.T) {
	r := newPinRegistry(t)
	if err := r.Place(personalPinSpec("p1", "alice", pinBase)); err != nil {
		t.Fatalf("place: %v", err)
	}
	if err := r.Share("p1", "alice"); err != nil {
		t.Fatalf("share: %v", err)
	}
	pin, ok := r.Get("p1")
	if !ok || pin.Kind != impl.PinShared {
		t.Fatalf("want shared pin, got %+v ok=%v", pin, ok)
	}
	if !pin.CreatedAt.Equal(pinBase) {
		t.Fatalf("share must keep the original creation time, got %v", pin.CreatedAt)
	}
	count := r.Count("alice")
	if count.Personal != 0 || count.Shared != 1 {
		t.Fatalf("count after share: %+v", count)
	}
}

func TestSweepRemovesExpired(t *testing.T) {
	r := newPinRegistry(t)
	if err := r.Place(sharedPinSpec("s1", "alice", pinBase)); err != nil {
		t.Fatalf("place: %v", err)
	}
	if err := r.Place(sharedPinSpec("s2", "alice", pinBase.Add(2*time.Minute))); err != nil {
		t.Fatalf("place: %v", err)
	}
	if err := r.Place(personalPinSpec("p1", "alice", pinBase.Add(-time.Hour))); err != nil {
		t.Fatalf("place: %v", err)
	}
	if removed := r.Sweep(pinBase.Add(6 * time.Minute)); removed != 1 {
		t.Fatalf("want 1 removed, got %d", removed)
	}
	if _, ok := r.Get("s1"); ok {
		t.Fatal("expired shared pin must be swept")
	}
	if _, ok := r.Get("s2"); !ok {
		t.Fatal("live shared pin must stay")
	}
	if _, ok := r.Get("p1"); !ok {
		t.Fatal("personal pin must never expire")
	}
}

func TestSnapshotRestore(t *testing.T) {
	r := newPinRegistry(t)
	if err := r.Place(personalPinSpec("p1", "alice", pinBase)); err != nil {
		t.Fatalf("place: %v", err)
	}
	if err := r.Place(sharedPinSpec("s1", "bob", pinBase.Add(time.Minute))); err != nil {
		t.Fatalf("place: %v", err)
	}
	snap := r.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("version: want 1, got %d", snap.Version)
	}
	m, err := impl.NewPinRegistry(impl.PinConfig{PersonalLimit: 8, SharedLimit: 4, SharedTTL: 5 * time.Minute})
	if err != nil {
		t.Fatalf("new registry: %v", err)
	}
	if err := m.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if count := m.Count("alice"); count.Personal != 1 {
		t.Fatalf("restored count: %+v", count)
	}
	visible, err := m.Visible("raid", "carol", pinBase.Add(2*time.Minute))
	if err != nil || len(visible) != 1 || visible[0].PinID != "s1" {
		t.Fatalf("restored visible: %+v err=%v", visible, err)
	}
	if err := m.Restore(impl.PinSnapshot{Version: 2}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("bad version: want ErrInvalidSnapshot, got %v", err)
	}
	bad := impl.PinSnapshot{Version: 1, Teams: []impl.TeamState{{TeamID: "raid", CaptainID: "leader"}}, Pins: []impl.Pin{{PinID: "x", PlayerID: "a", TeamID: "ghost", Kind: impl.PinPersonal, CreatedAt: pinBase}}}
	if err := m.Restore(bad); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("unknown team pin: want ErrInvalidSnapshot, got %v", err)
	}
}
