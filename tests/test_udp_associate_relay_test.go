package task

import (
	"bytes"
	"errors"
	"net"
	"testing"
	"time"

	impl "gsb/batch55-go-net-05"
)

var udpTick = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func newRelay() *impl.UdpAssociate {
	return impl.NewUdpAssociate(impl.RelayConfig{
		MaxMappings: 4,
		MappingIdle: 30 * time.Second,
		AssocIdle:   10 * time.Minute,
		MaxDatagram: 65535,
	})
}

func mustAssociate(t *testing.T, u *impl.UdpAssociate, control string, requested impl.Endpoint) string {
	t.Helper()
	id, err := u.Associate(control, requested, udpTick)
	if err != nil {
		t.Fatalf("associate %s: %v", control, err)
	}
	return id
}

func ipv4Packet(ip string, port uint16, payload []byte) []byte {
	addr := net.ParseIP(ip).To4()
	out := []byte{0, 0, 0, 1}
	out = append(out, addr...)
	out = append(out, byte(port>>8), byte(port))
	return append(out, payload...)
}

func ipv6Packet(ip string, port uint16, payload []byte) []byte {
	addr := net.ParseIP(ip).To16()
	out := []byte{0, 0, 0, 4}
	out = append(out, addr...)
	out = append(out, byte(port>>8), byte(port))
	return append(out, payload...)
}

func domainPacket(host string, port uint16, payload []byte) []byte {
	out := []byte{0, 0, 0, 3, byte(len(host))}
	out = append(out, []byte(host)...)
	out = append(out, byte(port>>8), byte(port))
	return append(out, payload...)
}

func TestAssociateReturnsIDAndClient(t *testing.T) {
	u := newRelay()
	client := impl.Endpoint{Host: "192.0.2.1", Port: 40000}
	id := mustAssociate(t, u, "c1", client)
	if id != "a1" {
		t.Fatalf("id = %q, want a1", id)
	}
	got, err := u.Client(id)
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	if got != client {
		t.Fatalf("client = %+v, want %+v", got, client)
	}
	if mappings, err := u.Mappings(id); err != nil || len(mappings) != 0 {
		t.Fatalf("mappings = %+v, %v", mappings, err)
	}
	stats := u.Stats()
	if stats.Associations != 1 || stats.AssocCreated != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestAssociateRejectsDuplicateControl(t *testing.T) {
	u := newRelay()
	mustAssociate(t, u, "c1", impl.Endpoint{Host: "192.0.2.1", Port: 40000})
	if _, err := u.Associate("c1", impl.Endpoint{Host: "192.0.2.2", Port: 40001}, udpTick); !errors.Is(err, impl.ErrControlInUse) {
		t.Fatalf("associate = %v, want ErrControlInUse", err)
	}
	if stats := u.Stats(); stats.Associations != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestHandleIPv4Datagram(t *testing.T) {
	u := newRelay()
	client := impl.Endpoint{Host: "192.0.2.1", Port: 40000}
	id := mustAssociate(t, u, "c1", client)
	fwd, err := u.HandleDatagram(id, client, ipv4Packet("203.0.113.9", 53, []byte("hi")), udpTick)
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	if fwd.AssocID != id || fwd.ControlID != "c1" || fwd.Client != client {
		t.Fatalf("forward = %+v", fwd)
	}
	if fwd.Target != (impl.Endpoint{Host: "203.0.113.9", Port: 53}) {
		t.Fatalf("target = %+v", fwd.Target)
	}
	if !bytes.Equal(fwd.Payload, []byte("hi")) {
		t.Fatalf("payload = %q", fwd.Payload)
	}
	if stats := u.Stats(); stats.Forwarded != 1 || stats.Mappings != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	mappings, err := u.Mappings(id)
	if err != nil || len(mappings) != 1 || mappings[0] != fwd.Target {
		t.Fatalf("mappings = %+v, %v", mappings, err)
	}
}

func TestHandleIPv6Datagram(t *testing.T) {
	u := newRelay()
	client := impl.Endpoint{Host: "192.0.2.1", Port: 40000}
	id := mustAssociate(t, u, "c1", client)
	fwd, err := u.HandleDatagram(id, client, ipv6Packet("2001:db8::53", 53, []byte("v6")), udpTick)
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	if fwd.Target.Host != "2001:db8::53" || fwd.Target.Port != 53 {
		t.Fatalf("target = %+v", fwd.Target)
	}
}

func TestHandleDomainDatagram(t *testing.T) {
	u := newRelay()
	client := impl.Endpoint{Host: "192.0.2.1", Port: 40000}
	id := mustAssociate(t, u, "c1", client)
	fwd, err := u.HandleDatagram(id, client, domainPacket("dns.example", 53, []byte("q")), udpTick)
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	if fwd.Target.Host != "dns.example" || fwd.Target.Port != 53 {
		t.Fatalf("target = %+v", fwd.Target)
	}
}

func TestSpoofedSourceRejected(t *testing.T) {
	u := newRelay()
	client := impl.Endpoint{Host: "192.0.2.1", Port: 40000}
	id := mustAssociate(t, u, "c1", client)
	other := impl.Endpoint{Host: "198.51.100.7", Port: 40001}
	_, err := u.HandleDatagram(id, other, ipv4Packet("203.0.113.9", 53, []byte("x")), udpTick)
	if !errors.Is(err, impl.ErrSpoofedSource) {
		t.Fatalf("handle = %v, want ErrSpoofedSource", err)
	}
	stats := u.Stats()
	if stats.DroppedSpoof != 1 || stats.Forwarded != 0 || stats.Mappings != 0 {
		t.Fatalf("stats = %+v", stats)
	}
	if mappings, _ := u.Mappings(id); len(mappings) != 0 {
		t.Fatalf("mappings = %+v, want empty", mappings)
	}
}

func TestMalformedShortPacket(t *testing.T) {
	u := newRelay()
	client := impl.Endpoint{Host: "192.0.2.1", Port: 40000}
	id := mustAssociate(t, u, "c1", client)
	if _, err := u.HandleDatagram(id, client, []byte{0, 0, 0}, udpTick); !errors.Is(err, impl.ErrMalformedPacket) {
		t.Fatalf("handle = %v, want ErrMalformedPacket", err)
	}
	if stats := u.Stats(); stats.DroppedMalformed != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestMalformedReservedBytes(t *testing.T) {
	u := newRelay()
	client := impl.Endpoint{Host: "192.0.2.1", Port: 40000}
	id := mustAssociate(t, u, "c1", client)
	pkt := ipv4Packet("203.0.113.9", 53, []byte("x"))
	pkt[1] = 1
	if _, err := u.HandleDatagram(id, client, pkt, udpTick); !errors.Is(err, impl.ErrMalformedPacket) {
		t.Fatalf("handle = %v, want ErrMalformedPacket", err)
	}
}

func TestMalformedAddressType(t *testing.T) {
	u := newRelay()
	client := impl.Endpoint{Host: "192.0.2.1", Port: 40000}
	id := mustAssociate(t, u, "c1", client)
	pkt := []byte{0, 0, 0, 9, 1, 2, 3, 4, 0, 53, 'x'}
	if _, err := u.HandleDatagram(id, client, pkt, udpTick); !errors.Is(err, impl.ErrMalformedPacket) {
		t.Fatalf("handle = %v, want ErrMalformedPacket", err)
	}
}

func TestDatagramTooLarge(t *testing.T) {
	u := impl.NewUdpAssociate(impl.RelayConfig{
		MaxMappings: 4,
		MappingIdle: 30 * time.Second,
		AssocIdle:   10 * time.Minute,
		MaxDatagram: 16,
	})
	client := impl.Endpoint{Host: "192.0.2.1", Port: 40000}
	id := mustAssociate(t, u, "c1", client)
	pkt := ipv4Packet("203.0.113.9", 53, bytes.Repeat([]byte("x"), 20))
	if _, err := u.HandleDatagram(id, client, pkt, udpTick); !errors.Is(err, impl.ErrDatagramTooLarge) {
		t.Fatalf("handle = %v, want ErrDatagramTooLarge", err)
	}
}

func TestMappingLimit(t *testing.T) {
	u := impl.NewUdpAssociate(impl.RelayConfig{
		MaxMappings: 2,
		MappingIdle: 30 * time.Second,
		AssocIdle:   10 * time.Minute,
		MaxDatagram: 65535,
	})
	client := impl.Endpoint{Host: "192.0.2.1", Port: 40000}
	id := mustAssociate(t, u, "c1", client)
	for _, ip := range []string{"203.0.113.9", "203.0.113.10"} {
		if _, err := u.HandleDatagram(id, client, ipv4Packet(ip, 53, []byte("x")), udpTick); err != nil {
			t.Fatalf("handle %s: %v", ip, err)
		}
	}
	if _, err := u.HandleDatagram(id, client, ipv4Packet("203.0.113.11", 53, []byte("x")), udpTick); !errors.Is(err, impl.ErrMappingLimit) {
		t.Fatalf("handle = %v, want ErrMappingLimit", err)
	}
	mappings, err := u.Mappings(id)
	if err != nil || len(mappings) != 2 {
		t.Fatalf("mappings = %+v, %v", mappings, err)
	}
	if stats := u.Stats(); stats.Forwarded != 2 || stats.Mappings != 2 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestSweepExpiresMappings(t *testing.T) {
	u := newRelay()
	client := impl.Endpoint{Host: "192.0.2.1", Port: 40000}
	id := mustAssociate(t, u, "c1", client)
	if _, err := u.HandleDatagram(id, client, ipv4Packet("203.0.113.9", 53, []byte("x")), udpTick); err != nil {
		t.Fatalf("handle: %v", err)
	}
	if got := u.Sweep(udpTick.Add(29 * time.Second)); got != 0 {
		t.Fatalf("early sweep = %d, want 0", got)
	}
	if got := u.Sweep(udpTick.Add(31 * time.Second)); got != 1 {
		t.Fatalf("sweep = %d, want 1", got)
	}
	if mappings, _ := u.Mappings(id); len(mappings) != 0 {
		t.Fatalf("mappings = %+v, want empty", mappings)
	}
	if stats := u.Stats(); stats.Swept != 1 || stats.Associations != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if _, err := u.HandleDatagram(id, client, ipv4Packet("203.0.113.9", 53, []byte("y")), udpTick.Add(32*time.Second)); err != nil {
		t.Fatalf("handle after sweep: %v", err)
	}
}

func TestWrapReplyHeader(t *testing.T) {
	u := newRelay()
	got, err := u.WrapReply(impl.Endpoint{Host: "198.51.100.7", Port: 5353}, []byte("pong"))
	if err != nil {
		t.Fatalf("wrap: %v", err)
	}
	want := []byte{0, 0, 0, 1, 198, 51, 100, 7, 0x14, 0xE9, 'p', 'o', 'n', 'g'}
	if !bytes.Equal(got, want) {
		t.Fatalf("reply = %v, want %v", got, want)
	}
}

func TestCloseAssociation(t *testing.T) {
	u := newRelay()
	client := impl.Endpoint{Host: "192.0.2.1", Port: 40000}
	id := mustAssociate(t, u, "c1", client)
	if _, err := u.HandleDatagram(id, client, ipv4Packet("203.0.113.9", 53, []byte("x")), udpTick); err != nil {
		t.Fatalf("handle: %v", err)
	}
	if err := u.Close(id); err != nil {
		t.Fatalf("close: %v", err)
	}
	if stats := u.Stats(); stats.Associations != 0 || stats.Mappings != 0 {
		t.Fatalf("stats = %+v", stats)
	}
	if _, err := u.HandleDatagram(id, client, ipv4Packet("203.0.113.9", 53, []byte("x")), udpTick); !errors.Is(err, impl.ErrUnknownAssociation) {
		t.Fatalf("handle after close = %v, want ErrUnknownAssociation", err)
	}
	if err := u.Close(id); !errors.Is(err, impl.ErrUnknownAssociation) {
		t.Fatalf("second close = %v, want ErrUnknownAssociation", err)
	}
}

func TestSnapshotRestoreKeepsAssociation(t *testing.T) {
	u := newRelay()
	client := impl.Endpoint{Host: "192.0.2.1", Port: 40000}
	id := mustAssociate(t, u, "c1", client)
	if _, err := u.HandleDatagram(id, client, ipv4Packet("203.0.113.9", 53, []byte("x")), udpTick); err != nil {
		t.Fatalf("handle: %v", err)
	}
	state, err := u.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if err := u.Close(id); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := u.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	stats := u.Stats()
	if stats.Associations != 1 || stats.Mappings != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if got, err := u.Client(id); err != nil || got != client {
		t.Fatalf("client = %+v, %v", got, err)
	}
	if mappings, err := u.Mappings(id); err != nil || len(mappings) != 1 {
		t.Fatalf("mappings = %+v, %v", mappings, err)
	}
	state.Version = 9
	if err := u.Restore(state); !errors.Is(err, impl.ErrSnapshotVersion) {
		t.Fatalf("restore = %v, want ErrSnapshotVersion", err)
	}
	if stats := u.Stats(); stats.Associations != 1 {
		t.Fatalf("stats after rejected restore = %+v", stats)
	}
}
