package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-net-10"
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

func newGate(t *testing.T, blockCount int) (*impl.PortPredictionGate, *fakeClock) {
	t.Helper()
	clk := &fakeClock{t: time.Unix(0, 0)}
	g, err := impl.NewPortPredictionGate(impl.NATConfig{
		BasePort:   41000,
		BlockSize:  16,
		BlockCount: blockCount,
		CooldownMS: 60000,
		Now:        clk.Now,
	})
	if err != nil {
		t.Fatalf("new gate: %v", err)
	}
	return g, clk
}

func register(t *testing.T, g *impl.PortPredictionGate, host, secret string) impl.HostLayout {
	t.Helper()
	if err := g.RegisterHost(host, secret); err != nil {
		t.Fatalf("register %s: %v", host, err)
	}
	layout, err := g.HostLayout(host)
	if err != nil {
		t.Fatalf("layout %s: %v", host, err)
	}
	return layout
}

func request(host string, srcPort uint16) impl.OutboundRequest {
	return impl.OutboundRequest{
		Host:    host,
		SrcPort: srcPort,
		DstIP:   "198.51.100.7",
		DstPort: 445,
	}
}

func TestNewRejectsSmallBlock(t *testing.T) {
	_, err := impl.NewPortPredictionGate(impl.NATConfig{
		BasePort:   41000,
		BlockSize:  1,
		BlockCount: 1,
		CooldownMS: 60000,
	})
	if !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("want ErrInvalidConfig, got %v", err)
	}
}

func TestRegisterDuplicateHost(t *testing.T) {
	g, _ := newGate(t, 1)
	register(t, g, "host-a", "host-a-12")
	err := g.RegisterHost("host-a", "other-secret")
	if !errors.Is(err, impl.ErrHostExists) {
		t.Fatalf("want ErrHostExists, got %v", err)
	}
}

func TestUnknownHostOutboundRejected(t *testing.T) {
	g, _ := newGate(t, 1)
	if _, err := g.OpenOutbound(request("ghost", 50000)); !errors.Is(err, impl.ErrUnknownHost) {
		t.Fatalf("want ErrUnknownHost, got %v", err)
	}
}

func TestFirstAllocationAtBlockStart(t *testing.T) {
	g, _ := newGate(t, 1)
	layout := register(t, g, "host-a", "host-a-12")
	port, err := g.OpenOutbound(request("host-a", 50000))
	if err != nil {
		t.Fatalf("open outbound: %v", err)
	}
	if port != layout.Start {
		t.Fatalf("first port = %d, want block start %d", port, layout.Start)
	}
}

func TestAllocationsDistinctWithinBlock(t *testing.T) {
	g, _ := newGate(t, 1)
	layout := register(t, g, "host-a", "host-a-12")
	seen := map[uint16]bool{}
	for i := 0; i < 4; i++ {
		port, err := g.OpenOutbound(request("host-a", uint16(50000+i)))
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		if port < layout.Start || int(port) >= int(layout.Start)+16 {
			t.Fatalf("port %d outside block starting %d", port, layout.Start)
		}
		if seen[port] {
			t.Fatalf("duplicate port %d", port)
		}
		seen[port] = true
	}
}

func TestBlockExhaustion(t *testing.T) {
	g, _ := newGate(t, 1)
	register(t, g, "host-a", "host-a-12")
	for i := 0; i < 16; i++ {
		if _, err := g.OpenOutbound(request("host-a", uint16(50000+i))); err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
	}
	_, err := g.OpenOutbound(request("host-a", 60000))
	if !errors.Is(err, impl.ErrPortExhausted) {
		t.Fatalf("want ErrPortExhausted, got %v", err)
	}
	if stats := g.Stats(); stats.Exhausted != 1 {
		t.Fatalf("exhausted = %d, want 1", stats.Exhausted)
	}
}

func TestIdempotentOutboundReuse(t *testing.T) {
	g, _ := newGate(t, 1)
	register(t, g, "host-a", "host-a-12")
	req := request("host-a", 50000)
	first, err := g.OpenOutbound(req)
	if err != nil {
		t.Fatalf("first open: %v", err)
	}
	second, err := g.OpenOutbound(req)
	if err != nil {
		t.Fatalf("second open: %v", err)
	}
	if first != second {
		t.Fatalf("ports differ: %d vs %d", first, second)
	}
	if n := g.MappingCount("host-a"); n != 1 {
		t.Fatalf("mapping count = %d, want 1", n)
	}
}

func TestReleaseUnknownMappingRejected(t *testing.T) {
	g, _ := newGate(t, 1)
	register(t, g, "host-a", "host-a-12")
	if err := g.Release("host-a", 41005); !errors.Is(err, impl.ErrNoMapping) {
		t.Fatalf("want ErrNoMapping, got %v", err)
	}
}

func TestReleaseDecrementsMappings(t *testing.T) {
	g, _ := newGate(t, 1)
	register(t, g, "host-a", "host-a-12")
	port, err := g.OpenOutbound(request("host-a", 50000))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := g.Release("host-a", port); err != nil {
		t.Fatalf("release: %v", err)
	}
	if n := g.MappingCount("host-a"); n != 0 {
		t.Fatalf("mapping count = %d, want 0", n)
	}
	if n := g.ActiveMappings(); n != 0 {
		t.Fatalf("active mappings = %d, want 0", n)
	}
	if stats := g.Stats(); stats.Released != 1 {
		t.Fatalf("released = %d, want 1", stats.Released)
	}
}

func TestInboundExactMatchAllowed(t *testing.T) {
	g, _ := newGate(t, 1)
	register(t, g, "host-a", "host-a-12")
	port, err := g.OpenOutbound(request("host-a", 50000))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	verdict, err := g.AllowInbound(impl.InboundPacket{
		ExternalPort: port,
		SrcIP:        "198.51.100.7",
		SrcPort:      445,
	})
	if err != nil {
		t.Fatalf("allow inbound: %v", err)
	}
	if verdict != impl.InboundAllowed {
		t.Fatalf("verdict = %q, want allowed", verdict)
	}
	if stats := g.Stats(); stats.InboundAllowed != 1 {
		t.Fatalf("inbound allowed = %d, want 1", stats.InboundAllowed)
	}
}

func TestMultipleHostsDisjointBlocks(t *testing.T) {
	g, _ := newGate(t, 4)
	first := register(t, g, "host-a", "host-a-12")
	second := register(t, g, "host-b", "tenant-a")
	firstEnd := uint32(first.Start) + 16
	secondEnd := uint32(second.Start) + 16
	if first.Start < second.Start {
		if uint32(first.Start)+16 > uint32(second.Start) {
			t.Fatalf("blocks overlap: %d+16 > %d", first.Start, second.Start)
		}
	} else if uint32(second.Start)+16 > uint32(first.Start) {
		t.Fatalf("blocks overlap: %d+16 > %d", second.Start, first.Start)
	}
	if firstEnd <= uint32(first.Start) || secondEnd <= uint32(second.Start) {
		t.Fatal("block arithmetic overflowed")
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	g, _ := newGate(t, 1)
	register(t, g, "host-a", "host-a-12")
	port, err := g.OpenOutbound(request("host-a", 50000))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	state, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Version != 1 {
		t.Fatalf("version = %d, want 1", state.Version)
	}
	restored, _ := newGate(t, 1)
	if err := restored.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if n := restored.ActiveMappings(); n != 1 {
		t.Fatalf("restored mappings = %d, want 1", n)
	}
	verdict, err := restored.AllowInbound(impl.InboundPacket{
		ExternalPort: port,
		SrcIP:        "198.51.100.7",
		SrcPort:      445,
	})
	if err != nil {
		t.Fatalf("restored inbound: %v", err)
	}
	if verdict != impl.InboundAllowed {
		t.Fatalf("restored verdict = %q, want allowed", verdict)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	g, _ := newGate(t, 1)
	register(t, g, "host-a", "host-a-12")
	if _, err := g.OpenOutbound(request("host-a", 50000)); err != nil {
		t.Fatalf("open: %v", err)
	}
	state, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	state.Version = 9
	if err := g.Restore(state); !errors.Is(err, impl.ErrSnapshotVersion) {
		t.Fatalf("want ErrSnapshotVersion, got %v", err)
	}
	if n := g.ActiveMappings(); n != 1 {
		t.Fatalf("mappings after failed restore = %d, want 1", n)
	}
}

func TestResetClearsState(t *testing.T) {
	g, _ := newGate(t, 1)
	register(t, g, "host-a", "host-a-12")
	if _, err := g.OpenOutbound(request("host-a", 50000)); err != nil {
		t.Fatalf("open: %v", err)
	}
	g.Reset()
	if n := g.ActiveMappings(); n != 0 {
		t.Fatalf("mappings after reset = %d, want 0", n)
	}
	if stats := g.Stats(); stats != (impl.NATStats{}) {
		t.Fatalf("stats after reset = %+v", stats)
	}
	if _, err := g.OpenOutbound(request("host-a", 50001)); !errors.Is(err, impl.ErrUnknownHost) {
		t.Fatalf("want ErrUnknownHost after reset, got %v", err)
	}
}

func TestInvalidRequestRejected(t *testing.T) {
	g, _ := newGate(t, 1)
	register(t, g, "host-a", "host-a-12")
	_, err := g.OpenOutbound(impl.OutboundRequest{Host: "host-a", SrcPort: 50000, DstPort: 445})
	if !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("want ErrInvalidRequest, got %v", err)
	}
}
