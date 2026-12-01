package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-net-16"
)

const baseTS = 1000

func defaultConfig() impl.OptionConfig {
	return impl.OptionConfig{
		LocalMSS:        1460,
		OutboundMTU:     1500,
		LocalWScale:     7,
		SACKRequested:   true,
		TimestampWanted: false,
	}
}

func newApplied(t *testing.T, cfg impl.OptionConfig, peer impl.SynOptions) *impl.OptionNegotiator {
	t.Helper()
	n := impl.NewOptionNegotiator(cfg)
	_ = n.Offer()
	if _, err := n.ApplyPeer(peer); err != nil {
		t.Fatalf("apply peer options: %v", err)
	}
	return n
}

func TestOfferAdvertisesLocalOptions(t *testing.T) {
	cfg := defaultConfig()
	cfg.TimestampWanted = true
	n := impl.NewOptionNegotiator(cfg)
	syn := n.Offer()
	if syn.MSS != 1460 {
		t.Fatalf("offer mss = %d, want 1460", syn.MSS)
	}
	if !syn.HasWScale || syn.WScale != 7 {
		t.Fatalf("offer wscale = %d present=%v, want 7 present", syn.WScale, syn.HasWScale)
	}
	if !syn.SACKPermitted {
		t.Fatalf("offer should advertise sack permitted")
	}
	if !syn.HasTimestamps {
		t.Fatalf("offer should advertise timestamps")
	}
	if got := n.Stats().Offers; got != 1 {
		t.Fatalf("offers = %d, want 1", got)
	}
}

func TestApplyPeerNegotiatesMSSWithMTU(t *testing.T) {
	cfg := defaultConfig()
	cfg.OutboundMTU = 1400
	n := newApplied(t, cfg, impl.SynOptions{MSS: 1460, WScale: 7, HasWScale: true})
	if got := n.EffectiveMSS(); got != 1360 {
		t.Fatalf("mss = %d, want 1360", got)
	}
	if got := n.Current().MSS; got != 1360 {
		t.Fatalf("negotiated mss = %d, want 1360", got)
	}
}

func TestApplyPeerClampsMSSFloor(t *testing.T) {
	n := newApplied(t, defaultConfig(), impl.SynOptions{MSS: 100, WScale: 7, HasWScale: true})
	if got := n.EffectiveMSS(); got != 536 {
		t.Fatalf("mss = %d, want 536", got)
	}
}

func TestApplyPeerClampsMSSCeiling(t *testing.T) {
	cfg := defaultConfig()
	cfg.LocalMSS = 65535
	cfg.OutboundMTU = 70000
	n := newApplied(t, cfg, impl.SynOptions{MSS: 65535, WScale: 7, HasWScale: true})
	if got := n.EffectiveMSS(); got != 65495 {
		t.Fatalf("mss = %d, want 65495", got)
	}
}

func TestApplyPeerRequiresOfferFirst(t *testing.T) {
	n := impl.NewOptionNegotiator(defaultConfig())
	_, err := n.ApplyPeer(impl.SynOptions{MSS: 1460, WScale: 7, HasWScale: true})
	if !errors.Is(err, impl.ErrHandshakeOrder) {
		t.Fatalf("want ErrHandshakeOrder, got %v", err)
	}
	if n.Stats().Applies != 0 {
		t.Fatalf("applies = %d, want 0", n.Stats().Applies)
	}
}

func TestApplyPeerSelectsSmallerWScale(t *testing.T) {
	n := newApplied(t, defaultConfig(), impl.SynOptions{MSS: 1460, WScale: 5, HasWScale: true})
	neg := n.Current()
	if !neg.ScaleEnabled {
		t.Fatalf("scale should be enabled")
	}
	if neg.WScale != 5 {
		t.Fatalf("wscale = %d, want 5", neg.WScale)
	}
}

func TestApplyPeerCapsWScaleAt14(t *testing.T) {
	cfg := defaultConfig()
	cfg.LocalWScale = 15
	n := newApplied(t, cfg, impl.SynOptions{MSS: 1460, WScale: 15, HasWScale: true})
	if !n.Current().ScaleEnabled {
		t.Fatalf("scale should be enabled")
	}
	if got := n.Current().WScale; got != 14 {
		t.Fatalf("wscale = %d, want 14", got)
	}
}

func TestApplyPeerEnablesTimestampsOnlyWhenBothSides(t *testing.T) {
	both := defaultConfig()
	both.TimestampWanted = true
	cases := []struct {
		name string
		cfg  impl.OptionConfig
		peer impl.SynOptions
		want bool
	}{
		{"both", both, impl.SynOptions{MSS: 1460, WScale: 7, HasWScale: true, HasTimestamps: true}, true},
		{"peer only", defaultConfig(), impl.SynOptions{MSS: 1460, WScale: 7, HasWScale: true, HasTimestamps: true}, false},
		{"local only", both, impl.SynOptions{MSS: 1460, WScale: 7, HasWScale: true}, false},
	}
	for _, c := range cases {
		n := newApplied(t, c.cfg, c.peer)
		if got := n.Current().Timestamps; got != c.want {
			t.Fatalf("%s: timestamps = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestEncodeScaleShiftsAdvertisedWindow(t *testing.T) {
	n := newApplied(t, defaultConfig(), impl.SynOptions{MSS: 1460, WScale: 7, HasWScale: true})
	if got := n.EncodeScale(65535); got != 511 {
		t.Fatalf("scaled window = %d, want 511", got)
	}
	if got := n.EncodeScale(1000); got != 7 {
		t.Fatalf("scaled window = %d, want 7", got)
	}
}

func TestCheckTimestampRequiresNegotiatedTimestamps(t *testing.T) {
	n := newApplied(t, defaultConfig(), impl.SynOptions{MSS: 1460, WScale: 7, HasWScale: true})
	now := time.Unix(1700000000, 0)
	if _, err := n.CheckTimestamp(baseTS, now); !errors.Is(err, impl.ErrTimestampsOff) {
		t.Fatalf("want ErrTimestampsOff, got %v", err)
	}
}

func TestCheckTimestampRejectsOlderValue(t *testing.T) {
	cfg := defaultConfig()
	cfg.TimestampWanted = true
	n := newApplied(t, cfg, impl.SynOptions{MSS: 1460, WScale: 7, HasWScale: true, HasTimestamps: true})
	now := time.Unix(1700000000, 0)
	if _, err := n.CheckTimestamp(baseTS, now); err != nil {
		t.Fatalf("first timestamp: %v", err)
	}
	verdict, err := n.CheckTimestamp(baseTS-100, now)
	if !errors.Is(err, impl.ErrTimestampStale) {
		t.Fatalf("want ErrTimestampStale, got %v", err)
	}
	if verdict.Accepted {
		t.Fatalf("stale verdict should not be accepted")
	}
	if verdict.Reason != "paws" {
		t.Fatalf("reason = %q, want paws", verdict.Reason)
	}
	if got := n.Stats().Rejected; got != 1 {
		t.Fatalf("rejected = %d, want 1", got)
	}
}

func TestCheckTimestampAcceptsEqualValue(t *testing.T) {
	cfg := defaultConfig()
	cfg.TimestampWanted = true
	n := newApplied(t, cfg, impl.SynOptions{MSS: 1460, WScale: 7, HasWScale: true, HasTimestamps: true})
	now := time.Unix(1700000000, 0)
	for i := 0; i < 2; i++ {
		verdict, err := n.CheckTimestamp(baseTS, now.Add(time.Duration(i)*time.Millisecond))
		if err != nil {
			t.Fatalf("equal timestamp %d: %v", i, err)
		}
		if !verdict.Accepted {
			t.Fatalf("equal timestamp %d should be accepted", i)
		}
	}
	if got := n.Stats().Accepted; got != 2 {
		t.Fatalf("accepted = %d, want 2", got)
	}
}

func TestEnableSackRequiresPeerPermission(t *testing.T) {
	n := newApplied(t, defaultConfig(), impl.SynOptions{MSS: 1460, WScale: 7, HasWScale: true})
	if err := n.EnableSack(0); !errors.Is(err, impl.ErrSackNotOffered) {
		t.Fatalf("want ErrSackNotOffered, got %v", err)
	}
	if err := n.EnableSack(4); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestEnableSackOutboundRequiresTimestamps(t *testing.T) {
	peer := impl.SynOptions{MSS: 1460, WScale: 7, HasWScale: true, SACKPermitted: true}
	n := newApplied(t, defaultConfig(), peer)
	if err := n.EnableSack(0); !errors.Is(err, impl.ErrTimestampsRequired) {
		t.Fatalf("want ErrTimestampsRequired, got %v", err)
	}
	if err := n.EnableSack(1); err != nil {
		t.Fatalf("inbound sack: %v", err)
	}
	out, in := n.SackDirections()
	if out || !in {
		t.Fatalf("directions = %v/%v, want false/true", out, in)
	}

	cfg := defaultConfig()
	cfg.TimestampWanted = true
	n2 := newApplied(t, cfg, impl.SynOptions{MSS: 1460, WScale: 7, HasWScale: true, SACKPermitted: true, HasTimestamps: true})
	if err := n2.EnableSack(0); err != nil {
		t.Fatalf("outbound sack with timestamps: %v", err)
	}
	if out2, _ := n2.SackDirections(); !out2 {
		t.Fatalf("outbound sack should be enabled")
	}
}

func TestSnapshotRestoreKeepsPawsState(t *testing.T) {
	cfg := defaultConfig()
	cfg.TimestampWanted = true
	n := newApplied(t, cfg, impl.SynOptions{MSS: 1460, WScale: 7, HasWScale: true, HasTimestamps: true})
	now := time.Unix(1700000000, 0)
	if _, err := n.CheckTimestamp(baseTS, now); err != nil {
		t.Fatalf("prime timestamp: %v", err)
	}
	state, err := n.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", state.Version)
	}
	restored := impl.NewOptionNegotiator(cfg)
	if err := restored.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored.EffectiveMSS() != 1460 {
		t.Fatalf("restored mss = %d, want 1460", restored.EffectiveMSS())
	}
	if _, err := restored.CheckTimestamp(baseTS-1, now); !errors.Is(err, impl.ErrTimestampStale) {
		t.Fatalf("restored paws should reject older value, got %v", err)
	}
	if restored.Stats().Accepted != 1 || restored.Stats().Rejected != 1 {
		t.Fatalf("restored stats = %+v, want accepted 1 rejected 1", restored.Stats())
	}
}
