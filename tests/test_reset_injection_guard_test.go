package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-net-02"
)

type fakeClock struct {
	t time.Time
}

func (c *fakeClock) Now() time.Time {
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.t = c.t.Add(d)
}

func newGuard(t *testing.T, budget int) (*impl.ResetInjectionGuard, *fakeClock) {
	t.Helper()
	clk := &fakeClock{t: time.Unix(0, 0)}
	g, err := impl.NewResetInjectionGuard(impl.ResetGuardConfig{
		ReceiveWindow:   4096,
		ChallengeBudget: budget,
		WindowMS:        1000,
		CooldownMS:      100,
		Now:             clk.Now,
	})
	if err != nil {
		t.Fatalf("new guard: %v", err)
	}
	return g, clk
}

func key(local, remote string) impl.ConnKey {
	return impl.ConnKey{Local: local, Remote: remote}
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	_, err := impl.NewResetInjectionGuard(impl.ResetGuardConfig{
		ReceiveWindow:   0,
		ChallengeBudget: 10,
		WindowMS:        1000,
		CooldownMS:      100,
	})
	if !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("want ErrInvalidConfig, got %v", err)
	}
}

func TestOpenConnectionTracksState(t *testing.T) {
	g, _ := newGuard(t, 10)
	if err := g.OpenConnection(key("10.0.0.1:443", "203.0.113.9:5555"), 1001); err != nil {
		t.Fatalf("open: %v", err)
	}
	if n := g.ActiveConnections(); n != 1 {
		t.Fatalf("active = %d, want 1", n)
	}
	st, ok := g.State(key("10.0.0.1:443", "203.0.113.9:5555"))
	if !ok || st != impl.StateEstablished {
		t.Fatalf("state = %q ok=%v, want ESTABLISHED", st, ok)
	}
}

func TestOpenDuplicateConnectionRejected(t *testing.T) {
	g, _ := newGuard(t, 10)
	k := key("10.0.0.1:443", "203.0.113.9:5555")
	if err := g.OpenConnection(k, 1001); err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := g.OpenConnection(k, 2000); !errors.Is(err, impl.ErrDuplicateConnection) {
		t.Fatalf("want ErrDuplicateConnection, got %v", err)
	}
}

func TestInjectRSTUnknownConnectionRejected(t *testing.T) {
	g, _ := newGuard(t, 10)
	verdict, err := g.InjectRST(key("10.0.0.1:443", "203.0.113.9:5555"), 1001)
	if !errors.Is(err, impl.ErrUnknownConnection) {
		t.Fatalf("want ErrUnknownConnection, got %v", err)
	}
	if verdict != impl.VerdictDropped {
		t.Fatalf("verdict = %q, want dropped", verdict)
	}
}

func TestExactRSTClosesConnection(t *testing.T) {
	g, _ := newGuard(t, 10)
	k := key("10.0.0.1:443", "203.0.113.9:5555")
	if err := g.OpenConnection(k, 1001); err != nil {
		t.Fatalf("open: %v", err)
	}
	verdict, err := g.InjectRST(k, 1001)
	if err != nil {
		t.Fatalf("inject: %v", err)
	}
	if verdict != impl.VerdictClosed {
		t.Fatalf("verdict = %q, want closed", verdict)
	}
	if n := g.ActiveConnections(); n != 0 {
		t.Fatalf("active = %d, want 0", n)
	}
	if st, ok := g.State(k); !ok || st != impl.StateClosed {
		t.Fatalf("state = %q ok=%v, want CLOSED", st, ok)
	}
}

func TestOutOfWindowRSTDropped(t *testing.T) {
	g, _ := newGuard(t, 10)
	k := key("10.0.0.1:443", "203.0.113.9:5555")
	if err := g.OpenConnection(k, 1001); err != nil {
		t.Fatalf("open: %v", err)
	}
	verdict, err := g.InjectRST(k, 1001+4096)
	if err != nil {
		t.Fatalf("inject: %v", err)
	}
	if verdict != impl.VerdictDropped {
		t.Fatalf("verdict = %q, want dropped", verdict)
	}
	if st, _ := g.State(k); st != impl.StateEstablished {
		t.Fatalf("state = %q, want ESTABLISHED", st)
	}
	if got := g.Stats().Dropped; got != 1 {
		t.Fatalf("dropped = %d, want 1", got)
	}
}

func TestOutOfWindowSYNDropped(t *testing.T) {
	g, _ := newGuard(t, 10)
	k := key("10.0.0.1:443", "203.0.113.9:5555")
	if err := g.OpenConnection(k, 1001); err != nil {
		t.Fatalf("open: %v", err)
	}
	verdict, err := g.InjectSYN(k, 100)
	if err != nil {
		t.Fatalf("inject: %v", err)
	}
	if verdict != impl.VerdictDropped {
		t.Fatalf("verdict = %q, want dropped", verdict)
	}
	if st, _ := g.State(k); st != impl.StateEstablished {
		t.Fatalf("state = %q, want ESTABLISHED", st)
	}
	if got := g.Stats().SYNInspected; got != 1 {
		t.Fatalf("syn inspected = %d, want 1", got)
	}
}

func TestAdvanceRCVNxtShiftsWindow(t *testing.T) {
	g, _ := newGuard(t, 10)
	k := key("10.0.0.1:443", "203.0.113.9:5555")
	if err := g.OpenConnection(k, 1001); err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := g.AdvanceRCVNxt(k, 5000); err != nil {
		t.Fatalf("advance: %v", err)
	}
	verdict, err := g.InjectRST(k, 1001)
	if err != nil {
		t.Fatalf("inject old seq: %v", err)
	}
	if verdict != impl.VerdictDropped {
		t.Fatalf("old seq verdict = %q, want dropped", verdict)
	}
	verdict, err = g.InjectRST(k, 6001)
	if err != nil {
		t.Fatalf("inject new seq: %v", err)
	}
	if verdict != impl.VerdictClosed {
		t.Fatalf("new seq verdict = %q, want closed", verdict)
	}
}

func TestOutOfWindowDropKeepsBudget(t *testing.T) {
	g, _ := newGuard(t, 5)
	k := key("10.0.0.1:443", "203.0.113.9:5555")
	if err := g.OpenConnection(k, 1001); err != nil {
		t.Fatalf("open: %v", err)
	}
	if got := g.ChallengeBudgetRemaining(); got != 5 {
		t.Fatalf("initial budget = %d, want 5", got)
	}
	if _, err := g.InjectRST(k, 9000); err != nil {
		t.Fatalf("inject: %v", err)
	}
	if got := g.ChallengeBudgetRemaining(); got != 5 {
		t.Fatalf("budget after drop = %d, want 5", got)
	}
}

func TestCloseConnectionUnknownRejected(t *testing.T) {
	g, _ := newGuard(t, 10)
	if err := g.CloseConnection(key("10.0.0.1:443", "203.0.113.9:5555")); !errors.Is(err, impl.ErrUnknownConnection) {
		t.Fatalf("want ErrUnknownConnection, got %v", err)
	}
}

func TestLateInjectionAfterCloseAccounted(t *testing.T) {
	g, _ := newGuard(t, 10)
	k := key("10.0.0.1:443", "203.0.113.9:5555")
	if err := g.OpenConnection(k, 1001); err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := g.InjectRST(k, 1001); err != nil {
		t.Fatalf("close: %v", err)
	}
	verdict, err := g.InjectSYN(k, 1001)
	if err != nil {
		t.Fatalf("late inject: %v", err)
	}
	if verdict != impl.VerdictIgnored {
		t.Fatalf("verdict = %q, want ignored", verdict)
	}
	stats := g.Stats()
	if stats.LateInjections != 1 {
		t.Fatalf("late = %d, want 1", stats.LateInjections)
	}
	if stats.ChallengesSent != 0 {
		t.Fatalf("challenges = %d, want 0", stats.ChallengesSent)
	}
}

func TestPrefixStatsCountDropped(t *testing.T) {
	g, _ := newGuard(t, 10)
	k1 := key("10.0.0.1:443", "203.0.113.9:5555")
	k2 := key("10.0.0.1:443", "198.51.100.7:1234")
	if err := g.OpenConnection(k1, 1001); err != nil {
		t.Fatalf("open k1: %v", err)
	}
	if err := g.OpenConnection(k2, 1001); err != nil {
		t.Fatalf("open k2: %v", err)
	}
	if _, err := g.InjectRST(k1, 20000); err != nil {
		t.Fatalf("inject k1: %v", err)
	}
	if _, err := g.InjectSYN(k2, 20000); err != nil {
		t.Fatalf("inject k2: %v", err)
	}
	first := g.PrefixStats("203.0.113.")
	if first.Injections != 1 || first.Dropped != 1 || first.Challenges != 0 {
		t.Fatalf("prefix 203.0.113 stats = %+v", first)
	}
	second := g.PrefixStats("198.51.100.")
	if second.Injections != 1 || second.Dropped != 1 {
		t.Fatalf("prefix 198.51.100 stats = %+v", second)
	}
	if other := g.PrefixStats("10."); other.Injections != 0 {
		t.Fatalf("unknown prefix = %+v", other)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	g, clk := newGuard(t, 10)
	ka := key("10.0.0.1:443", "203.0.113.9:5555")
	kb := key("10.0.0.1:443", "198.51.100.7:1234")
	if err := g.OpenConnection(ka, 1001); err != nil {
		t.Fatalf("open a: %v", err)
	}
	if err := g.OpenConnection(kb, 5001); err != nil {
		t.Fatalf("open b: %v", err)
	}
	if _, err := g.InjectRST(kb, 5001); err != nil {
		t.Fatalf("close b: %v", err)
	}
	state, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Version != 1 {
		t.Fatalf("version = %d, want 1", state.Version)
	}
	restored, err := impl.NewResetInjectionGuard(impl.ResetGuardConfig{
		ReceiveWindow:   4096,
		ChallengeBudget: 10,
		WindowMS:        1000,
		CooldownMS:      100,
		Now:             clk.Now,
	})
	if err != nil {
		t.Fatalf("new restored: %v", err)
	}
	if err := restored.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if n := restored.ActiveConnections(); n != 1 {
		t.Fatalf("restored active = %d, want 1", n)
	}
	if st, ok := restored.State(kb); !ok || st != impl.StateClosed {
		t.Fatalf("restored b state = %q ok=%v", st, ok)
	}
	if _, err := restored.InjectRST(ka, 1001); err != nil {
		t.Fatalf("inject restored a: %v", err)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	g, _ := newGuard(t, 10)
	k := key("10.0.0.1:443", "203.0.113.9:5555")
	if err := g.OpenConnection(k, 1001); err != nil {
		t.Fatalf("open: %v", err)
	}
	state, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	state.Version = 99
	if err := g.Restore(state); !errors.Is(err, impl.ErrSnapshotVersion) {
		t.Fatalf("want ErrSnapshotVersion, got %v", err)
	}
	if n := g.ActiveConnections(); n != 1 {
		t.Fatalf("active after failed restore = %d, want 1", n)
	}
}

func TestResetClearsState(t *testing.T) {
	g, _ := newGuard(t, 10)
	k := key("10.0.0.1:443", "203.0.113.9:5555")
	if err := g.OpenConnection(k, 1001); err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := g.InjectRST(k, 9000); err != nil {
		t.Fatalf("inject: %v", err)
	}
	g.Reset()
	if n := g.ActiveConnections(); n != 0 {
		t.Fatalf("active after reset = %d, want 0", n)
	}
	if _, ok := g.State(k); ok {
		t.Fatal("state still present after reset")
	}
	if stats := g.Stats(); stats != (impl.GuardStats{}) {
		t.Fatalf("stats after reset = %+v", stats)
	}
}
