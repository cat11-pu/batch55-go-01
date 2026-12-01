package task

import (
	"errors"
	"reflect"
	"testing"
	"time"

	impl "gsb/batch55-go-net-22"
)

var rtpNow = time.Unix(1700000000, 0)

const (
	endpointOne = "10.0.0.5:5004"
	ssrcOne     = uint32(0x11223344)
)

func rtpHit(payload uint8) impl.RTPPacket {
	return impl.RTPPacket{Endpoint: endpointOne, SSRC: ssrcOne, PayloadType: payload}
}

func boundSession(t *testing.T) *impl.SsrcAdmission {
	t.Helper()
	s := impl.NewSsrcAdmission(impl.RTPConfig{})
	if err := s.Bind("s1", endpointOne, []uint32{ssrcOne}, []uint8{96}, rtpNow); err != nil {
		t.Fatalf("bind: %v", err)
	}
	return s
}

func TestBindRegistersSession(t *testing.T) {
	s := boundSession(t)
	session, ok := s.Lookup("s1")
	if !ok {
		t.Fatalf("session missing")
	}
	if session.Endpoint != endpointOne {
		t.Fatalf("endpoint = %q", session.Endpoint)
	}
	if !reflect.DeepEqual(session.SSRCs, []uint32{ssrcOne}) {
		t.Fatalf("ssrcs = %v", session.SSRCs)
	}
	if !reflect.DeepEqual(session.PayloadTypes, []uint8{96}) {
		t.Fatalf("payload types = %v", session.PayloadTypes)
	}
	if !session.LastSeen.Equal(rtpNow) {
		t.Fatalf("last seen = %v, want %v", session.LastSeen, rtpNow)
	}
	if got := s.Stats().Binds; got != 1 {
		t.Fatalf("binds = %d, want 1", got)
	}
}

func TestBindRejectsEmptySession(t *testing.T) {
	s := impl.NewSsrcAdmission(impl.RTPConfig{})
	if err := s.Bind("  ", endpointOne, []uint32{ssrcOne}, []uint8{96}, rtpNow); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("blank session want ErrInvalidInput, got %v", err)
	}
	if got := s.Stats().BindRejected; got != 1 {
		t.Fatalf("bind rejected = %d, want 1", got)
	}
}

func TestBindRejectsDuplicateSsrcInRequest(t *testing.T) {
	s := impl.NewSsrcAdmission(impl.RTPConfig{})
	if err := s.Bind("s1", endpointOne, []uint32{ssrcOne, ssrcOne}, []uint8{96}, rtpNow); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("duplicate ssrc want ErrInvalidInput, got %v", err)
	}
	if got := s.Stats().BindRejected; got != 1 {
		t.Fatalf("bind rejected = %d, want 1", got)
	}
}

func TestBindRejectsEmptySsrcSet(t *testing.T) {
	s := impl.NewSsrcAdmission(impl.RTPConfig{})
	if err := s.Bind("s1", endpointOne, nil, []uint8{96}, rtpNow); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty ssrc set want ErrInvalidInput, got %v", err)
	}
	if err := s.Bind("s1", endpointOne, []uint32{ssrcOne}, nil, rtpNow); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty payload set want ErrInvalidInput, got %v", err)
	}
}

func TestBindRejectsBadEndpoint(t *testing.T) {
	s := impl.NewSsrcAdmission(impl.RTPConfig{})
	for _, endpoint := range []string{"10.0.0.5", "10.0.0.5:0", "10.0.0.5:70000", ":5004"} {
		if err := s.Bind("s1", endpoint, []uint32{ssrcOne}, []uint8{96}, rtpNow); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("endpoint %q want ErrInvalidInput, got %v", endpoint, err)
		}
	}
}

func TestOnRTPForwardsRegisteredPacket(t *testing.T) {
	s := boundSession(t)
	later := rtpNow.Add(5 * time.Second)
	report, err := s.OnRTP(rtpHit(96), later)
	if err != nil {
		t.Fatalf("on rtp: %v", err)
	}
	if report.Verdict != impl.VerdictForwarded || !report.Forwarded || report.Session != "s1" {
		t.Fatalf("report = %+v", report)
	}
	if got := s.Stats().Forwarded; got != 1 {
		t.Fatalf("forwarded = %d, want 1", got)
	}
	session, _ := s.Lookup("s1")
	if !session.LastSeen.Equal(later) {
		t.Fatalf("last seen = %v, want %v", session.LastSeen, later)
	}
}

func TestOnRTPRejectsWrongPayloadType(t *testing.T) {
	s := boundSession(t)
	report, err := s.OnRTP(rtpHit(97), rtpNow)
	if err != nil {
		t.Fatalf("on rtp: %v", err)
	}
	if report.Verdict != impl.VerdictPayloadRejected || report.Forwarded {
		t.Fatalf("report = %+v, want payload_rejected", report)
	}
	if got := s.Stats().PayloadRejected; got != 1 {
		t.Fatalf("payload rejected = %d, want 1", got)
	}
	if got := s.Stats().Forwarded; got != 0 {
		t.Fatalf("forwarded = %d, want 0", got)
	}
}

func TestOnRTPRejectsUnknownEndpoint(t *testing.T) {
	s := boundSession(t)
	packet := impl.RTPPacket{Endpoint: "10.0.0.9:5004", SSRC: ssrcOne, PayloadType: 96}
	report, err := s.OnRTP(packet, rtpNow)
	if err != nil {
		t.Fatalf("on rtp: %v", err)
	}
	if report.Verdict != impl.VerdictSessionUnknown || report.Forwarded {
		t.Fatalf("report = %+v, want session_unknown", report)
	}
	if got := s.Stats().SessionUnknown; got != 1 {
		t.Fatalf("session unknown = %d, want 1", got)
	}
}

func TestRevokeRemovesSession(t *testing.T) {
	s := boundSession(t)
	if err := s.Revoke("s1", rtpNow); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, ok := s.Lookup("s1"); ok {
		t.Fatalf("session should be gone")
	}
	if got := s.Sessions(); len(got) != 0 {
		t.Fatalf("sessions = %v, want empty", got)
	}
	if _, ok := s.Owner(ssrcOne); ok {
		t.Fatalf("owner should be released")
	}
	if got := s.Stats().Revokes; got != 1 {
		t.Fatalf("revokes = %d, want 1", got)
	}
	tombs := s.Tombstones(rtpNow)
	if len(tombs) != 1 || !tombs[0].ExpiresAt.Equal(rtpNow.Add(30*time.Second)) {
		t.Fatalf("tombstones = %+v", tombs)
	}
	if err := s.Revoke("s1", rtpNow); !errors.Is(err, impl.ErrNoSession) {
		t.Fatalf("second revoke want ErrNoSession, got %v", err)
	}
}

func TestOwnerTracksSession(t *testing.T) {
	s := boundSession(t)
	if owner, ok := s.Owner(ssrcOne); !ok || owner != "s1" {
		t.Fatalf("owner = %q ok=%v, want s1", owner, ok)
	}
	if _, ok := s.Owner(0x55667788); ok {
		t.Fatalf("unknown ssrc should not have owner")
	}
}

func TestSetPayloadTypesAllowsNewType(t *testing.T) {
	s := boundSession(t)
	if err := s.SetPayloadTypes("s1", []uint8{96, 97}, rtpNow); err != nil {
		t.Fatalf("set payload types: %v", err)
	}
	report, err := s.OnRTP(rtpHit(97), rtpNow)
	if err != nil || !report.Forwarded {
		t.Fatalf("report = %+v err=%v, want forwarded", report, err)
	}
	if err := s.SetPayloadTypes("s1", nil, rtpNow); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty types want ErrInvalidInput, got %v", err)
	}
	if err := s.SetPayloadTypes("missing", []uint8{96}, rtpNow); !errors.Is(err, impl.ErrNoSession) {
		t.Fatalf("missing session want ErrNoSession, got %v", err)
	}
}

func TestExpireMovesIdleSession(t *testing.T) {
	s := boundSession(t)
	if got := s.Expire(rtpNow.Add(61 * time.Second)); got != 1 {
		t.Fatalf("expired = %d, want 1", got)
	}
	if _, ok := s.Lookup("s1"); ok {
		t.Fatalf("session should be expired")
	}
	if got := s.Stats().Expired; got != 1 {
		t.Fatalf("stats expired = %d, want 1", got)
	}
	if got := len(s.Tombstones(rtpNow.Add(61 * time.Second))); got != 1 {
		t.Fatalf("tombstones = %d, want 1", got)
	}
}

func TestExpireKeepsActiveSession(t *testing.T) {
	s := boundSession(t)
	if _, err := s.OnRTP(rtpHit(96), rtpNow.Add(30*time.Second)); err != nil {
		t.Fatalf("on rtp: %v", err)
	}
	if got := s.Expire(rtpNow.Add(70 * time.Second)); got != 0 {
		t.Fatalf("expired = %d, want 0", got)
	}
	if _, ok := s.Lookup("s1"); !ok {
		t.Fatalf("active session should survive")
	}
}

func TestStatsCounters(t *testing.T) {
	s := boundSession(t)
	if _, err := s.OnRTP(rtpHit(96), rtpNow); err != nil {
		t.Fatalf("forward: %v", err)
	}
	if _, err := s.OnRTP(rtpHit(97), rtpNow); err != nil {
		t.Fatalf("payload reject: %v", err)
	}
	unknown := impl.RTPPacket{Endpoint: "10.0.0.9:5004", SSRC: ssrcOne, PayloadType: 96}
	if _, err := s.OnRTP(unknown, rtpNow); err != nil {
		t.Fatalf("unknown endpoint: %v", err)
	}
	stats := s.Stats()
	if stats.Rtps != 3 || stats.Forwarded != 1 || stats.PayloadRejected != 1 || stats.SessionUnknown != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestSnapshotRestoreKeepsSession(t *testing.T) {
	s := boundSession(t)
	snap, err := s.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewSsrcAdmission(impl.RTPConfig{})
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	session, ok := restored.Lookup("s1")
	if !ok || session.Endpoint != endpointOne {
		t.Fatalf("restored session = %+v ok=%v", session, ok)
	}
	if _, err := restored.OnRTP(rtpHit(96), rtpNow); err != nil {
		t.Fatalf("on rtp after restore: %v", err)
	}
	if err := restored.Restore(impl.RTPState{Version: 2}); !errors.Is(err, impl.ErrStateVersion) {
		t.Fatalf("bad version want ErrStateVersion, got %v", err)
	}
}
