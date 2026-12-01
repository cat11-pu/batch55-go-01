package task

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	impl "gsb/batch55-go-net-22"
)

var edgeBase = time.Unix(1700000100, 0)

func edgePacket(endpoint string, ssrc uint32, payloadType uint8) impl.RTPPacket {
	return impl.RTPPacket{Endpoint: endpoint, SSRC: ssrc, PayloadType: payloadType}
}

func TestEdgeTombstone29And31Seconds(t *testing.T) {
	ledger := impl.NewSsrcAdmission(impl.RTPConfig{})
	const endpoint = "10.20.30.40:5004"
	const ssrc = uint32(0x22334455)

	if err := ledger.Bind("session-a", endpoint, []uint32{ssrc}, []uint8{96}, edgeBase); err != nil {
		t.Fatalf("bind: %v", err)
	}
	if err := ledger.Revoke("session-a", edgeBase); err != nil {
		t.Fatalf("revoke: %v", err)
	}

	at29 := edgeBase.Add(29 * time.Second)
	report29, err := ledger.OnRTP(edgePacket(endpoint, ssrc, 96), at29)
	if err != nil {
		t.Fatalf("29s OnRTP: %v", err)
	}
	if report29.Verdict != impl.VerdictTombstoned || report29.Forwarded || report29.Session != "session-a" {
		t.Fatalf("29s report = %+v", report29)
	}
	if stats := ledger.Stats(); stats.Tombstoned != 1 || stats.SessionUnknown != 0 {
		t.Fatalf("boundary stats after 29s = %+v", stats)
	}

	err = ledger.Bind("session-b", "10.20.30.41:5004", []uint32{ssrc}, []uint8{96}, at29)
	if !errors.Is(err, impl.ErrSsrcInUse) {
		t.Fatalf("rebind during tombstone err = %v, want ErrSsrcInUse", err)
	}
	if _, ok := ledger.Lookup("session-b"); ok {
		t.Fatal("rejected tombstone rebind must not create session")
	}

	at31 := edgeBase.Add(31 * time.Second)
	report31, err := ledger.OnRTP(edgePacket(endpoint, ssrc, 96), at31)
	if err != nil {
		t.Fatalf("31s OnRTP: %v", err)
	}
	if report31.Verdict != impl.VerdictSessionUnknown || report31.Forwarded || report31.Session != "" {
		t.Fatalf("31s report = %+v", report31)
	}
	if tombstones := ledger.Tombstones(at31); len(tombstones) != 0 {
		t.Fatalf("expired tombstones = %+v", tombstones)
	}

	if err := ledger.Bind("session-b", endpoint, []uint32{ssrc}, []uint8{96}, at31); err != nil {
		t.Fatalf("rebind after tombstone expiry: %v", err)
	}
	if owner, ok := ledger.Owner(ssrc); !ok || owner != "session-b" {
		t.Fatalf("owner after expiry = %q ok=%v", owner, ok)
	}
}

func TestEdgeClassificationOrderAndDroppedPacketsDoNotRefresh(t *testing.T) {
	ledger := impl.NewSsrcAdmission(impl.RTPConfig{})
	const endpoint = "10.20.30.42:5004"
	const ssrc = uint32(0x33445566)

	if err := ledger.Bind("session-a", endpoint, []uint32{ssrc}, []uint8{96}, edgeBase); err != nil {
		t.Fatalf("bind: %v", err)
	}

	unknownAt := edgeBase.Add(50 * time.Second)
	unknown, err := ledger.OnRTP(edgePacket(endpoint, 0x778899aa, 97), unknownAt)
	if err != nil {
		t.Fatalf("unknown ssrc OnRTP: %v", err)
	}
	if unknown.Verdict != impl.VerdictUnknownSsrc {
		t.Fatalf("unknown verdict = %q", unknown.Verdict)
	}
	session, _ := ledger.Lookup("session-a")
	if !session.LastSeen.Equal(edgeBase) {
		t.Fatalf("unknown ssrc refreshed LastSeen = %v", session.LastSeen)
	}

	payloadAt := edgeBase.Add(51 * time.Second)
	payload, err := ledger.OnRTP(edgePacket(endpoint, ssrc, 97), payloadAt)
	if err != nil {
		t.Fatalf("payload OnRTP: %v", err)
	}
	if payload.Verdict != impl.VerdictPayloadRejected {
		t.Fatalf("payload verdict = %q", payload.Verdict)
	}
	session, _ = ledger.Lookup("session-a")
	if !session.LastSeen.Equal(edgeBase) {
		t.Fatalf("payload rejection refreshed LastSeen = %v", session.LastSeen)
	}

	if expired := ledger.Expire(edgeBase.Add(61 * time.Second)); expired != 1 {
		t.Fatalf("expired = %d, want 1", expired)
	}
	stats := ledger.Stats()
	if stats.UnknownSsrc != 1 || stats.PayloadRejected != 1 || stats.Expired != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestEdgeSuccessfulForwardRefreshesIdleDeadline(t *testing.T) {
	ledger := impl.NewSsrcAdmission(impl.RTPConfig{})
	const endpoint = "10.20.30.43:5004"
	const ssrc = uint32(0x44556677)

	if err := ledger.Bind("session-a", endpoint, []uint32{ssrc}, []uint8{96}, edgeBase); err != nil {
		t.Fatalf("bind: %v", err)
	}
	forwardAt := edgeBase.Add(50 * time.Second)
	if report, err := ledger.OnRTP(edgePacket(endpoint, ssrc, 96), forwardAt); err != nil || !report.Forwarded {
		t.Fatalf("forward report = %+v err=%v", report, err)
	}
	if expired := ledger.Expire(edgeBase.Add(110 * time.Second)); expired != 0 {
		t.Fatalf("exactly 60s after forward expired %d sessions", expired)
	}
	if expired := ledger.Expire(edgeBase.Add(111 * time.Second)); expired != 1 {
		t.Fatalf("61s after forward expired = %d, want 1", expired)
	}
}

func TestEdgeDuplicateEndpointSessionAndAtomicSSRCConflict(t *testing.T) {
	ledger := impl.NewSsrcAdmission(impl.RTPConfig{})
	if err := ledger.Bind("session-a", "10.20.30.44:5004", []uint32{1, 2}, []uint8{96}, edgeBase); err != nil {
		t.Fatalf("bind a: %v", err)
	}

	err := ledger.Bind("session-b", "10.20.30.45:5004", []uint32{3, 2}, []uint8{96}, edgeBase)
	if !errors.Is(err, impl.ErrSsrcInUse) {
		t.Fatalf("ssrc conflict err = %v, want ErrSsrcInUse", err)
	}
	if _, ok := ledger.Lookup("session-b"); ok {
		t.Fatal("failed SSRC registration partially created session-b")
	}
	if owner, ok := ledger.Owner(3); ok {
		t.Fatalf("SSRC 3 partially assigned to %q", owner)
	}
	if owner, ok := ledger.Owner(2); !ok || owner != "session-a" {
		t.Fatalf("SSRC 2 owner = %q ok=%v", owner, ok)
	}

	err = ledger.Bind("session-c", "10.20.30.44:5004", []uint32{4}, []uint8{96}, edgeBase)
	if !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("endpoint conflict err = %v, want ErrInvalidInput", err)
	}

	err = ledger.Bind("session-a", "10.20.30.44:5004", []uint32{5}, []uint8{96}, edgeBase)
	if !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("duplicate session err = %v, want ErrSessionExists", err)
	}

	report, err := ledger.OnRTP(edgePacket("10.20.30.44:5004", 2, 96), edgeBase.Add(time.Second))
	if err != nil || !report.Forwarded {
		t.Fatalf("original forward after conflicts = %+v err=%v", report, err)
	}
	stats := ledger.Stats()
	if stats.Binds != 1 || stats.BindRejected != 3 || stats.Forwarded != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestEdgeSessionsSortedAndViewsAreCopies(t *testing.T) {
	ledger := impl.NewSsrcAdmission(impl.RTPConfig{})
	bindings := []struct {
		id       string
		endpoint string
		ssrc     uint32
	}{
		{"zebra", "10.30.0.3:5004", 103},
		{"alpha", "10.30.0.1:5004", 101},
		{"middle", "10.30.0.2:5004", 102},
	}
	for _, binding := range bindings {
		if err := ledger.Bind(binding.id, binding.endpoint, []uint32{binding.ssrc}, []uint8{96}, edgeBase); err != nil {
			t.Fatalf("bind %s: %v", binding.id, err)
		}
	}
	if got := ledger.Sessions(); !reflect.DeepEqual(got, []string{"alpha", "middle", "zebra"}) {
		t.Fatalf("Sessions = %v", got)
	}
	session, ok := ledger.Lookup("middle")
	if !ok {
		t.Fatal("middle missing")
	}
	session.SSRCs[0] = 999
	session.PayloadTypes[0] = 127
	again, _ := ledger.Lookup("middle")
	if again.SSRCs[0] != 102 || again.PayloadTypes[0] != 96 {
		t.Fatalf("Lookup returned mutable internal state: %+v", again)
	}
}

func TestEdgeSetPayloadTypesReplacesAndValidates(t *testing.T) {
	ledger := impl.NewSsrcAdmission(impl.RTPConfig{})
	const endpoint = "10.20.30.46:5004"
	const ssrc = uint32(0x55667788)
	if err := ledger.Bind("session-a", endpoint, []uint32{ssrc}, []uint8{96}, edgeBase); err != nil {
		t.Fatalf("bind: %v", err)
	}

	if err := ledger.SetPayloadTypes("session-a", nil, edgeBase); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty types err = %v", err)
	}
	if err := ledger.SetPayloadTypes("session-a", []uint8{128}, edgeBase); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("type 128 err = %v", err)
	}
	if err := ledger.SetPayloadTypes("missing", []uint8{96}, edgeBase); !errors.Is(err, impl.ErrNoSession) {
		t.Fatalf("missing session err = %v", err)
	}
	if err := ledger.SetPayloadTypes("session-a", []uint8{97, 98}, edgeBase.Add(10*time.Second)); err != nil {
		t.Fatalf("replace payload types: %v", err)
	}

	if report, _ := ledger.OnRTP(edgePacket(endpoint, ssrc, 96), edgeBase.Add(11*time.Second)); report.Verdict != impl.VerdictPayloadRejected {
		t.Fatalf("old payload verdict = %q", report.Verdict)
	}
	if report, err := ledger.OnRTP(edgePacket(endpoint, ssrc, 98), edgeBase.Add(11*time.Second)); err != nil || !report.Forwarded {
		t.Fatalf("new payload report = %+v err=%v", report, err)
	}
	session, _ := ledger.Lookup("session-a")
	if !session.LastSeen.Equal(edgeBase.Add(11 * time.Second)) {
		t.Fatalf("LastSeen = %v", session.LastSeen)
	}
}

func TestEdgeSnapshotRestoreKeepsTombstoneDeadlineAndStats(t *testing.T) {
	ledger := impl.NewSsrcAdmission(impl.RTPConfig{})
	const endpoint = "10.20.30.47:5004"
	const ssrc = uint32(0x66778899)
	if err := ledger.Bind("session-a", endpoint, []uint32{ssrc}, []uint8{96}, edgeBase); err != nil {
		t.Fatalf("bind: %v", err)
	}
	if _, err := ledger.OnRTP(edgePacket(endpoint, ssrc, 96), edgeBase.Add(5*time.Second)); err != nil {
		t.Fatalf("forward: %v", err)
	}
	if err := ledger.Revoke("session-a", edgeBase.Add(10*time.Second)); err != nil {
		t.Fatalf("revoke: %v", err)
	}

	snapshot, err := ledger.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snapshot.Version != 1 || len(snapshot.Sessions) != 0 || len(snapshot.Tombstones) != 1 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	if want := edgeBase.Add(40 * time.Second); !snapshot.Tombstones[0].ExpiresAt.Equal(want) {
		t.Fatalf("ExpiresAt = %v, want %v", snapshot.Tombstones[0].ExpiresAt, want)
	}

	restored := impl.NewSsrcAdmission(impl.RTPConfig{})
	if err := restored.Restore(snapshot); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Stats(); !reflect.DeepEqual(got, snapshot.Stats) {
		t.Fatalf("restored stats = %+v, snapshot = %+v", got, snapshot.Stats)
	}

	blockedAt := edgeBase.Add(39 * time.Second)
	if err := restored.Bind("session-b", "10.20.30.48:5004", []uint32{ssrc}, []uint8{96}, blockedAt); !errors.Is(err, impl.ErrSsrcInUse) {
		t.Fatalf("restored tombstone bind err = %v", err)
	}
	report, err := restored.OnRTP(edgePacket(endpoint, ssrc, 96), blockedAt)
	if err != nil || report.Verdict != impl.VerdictTombstoned {
		t.Fatalf("restored tombstone report = %+v err=%v", report, err)
	}

	expiredAt := edgeBase.Add(41 * time.Second)
	report, err = restored.OnRTP(edgePacket(endpoint, ssrc, 96), expiredAt)
	if err != nil || report.Verdict != impl.VerdictSessionUnknown {
		t.Fatalf("restored expired report = %+v err=%v", report, err)
	}
	if err := restored.Bind("session-c", endpoint, []uint32{ssrc}, []uint8{96}, expiredAt); err != nil {
		t.Fatalf("rebind after restored expiry: %v", err)
	}

	unchanged := impl.NewSsrcAdmission(impl.RTPConfig{})
	if err := unchanged.Bind("keep", "10.20.30.49:5004", []uint32{1}, []uint8{96}, edgeBase); err != nil {
		t.Fatalf("bind keep: %v", err)
	}
	if err := unchanged.Restore(impl.RTPState{Version: 2}); !errors.Is(err, impl.ErrStateVersion) {
		t.Fatalf("version error = %v", err)
	}
	badState := impl.RTPState{Version: 1, Sessions: []impl.Session{{
		ID: "bad", Endpoint: "not-host-port", SSRCs: []uint32{1}, PayloadTypes: []uint8{96},
	}}}
	if err := unchanged.Restore(badState); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("invalid restore error = %v", err)
	}
	if _, ok := unchanged.Lookup("keep"); !ok {
		t.Fatal("failed Restore mutated existing ledger")
	}
}

func TestEdgeConcurrentSameSSRCHasOneOwner(t *testing.T) {
	ledger := impl.NewSsrcAdmission(impl.RTPConfig{})
	const contendedSSRC = uint32(0x778899aa)
	const goroutines = 64

	var wg sync.WaitGroup
	start := make(chan struct{})
	var successes atomic.Int64
	var conflicts atomic.Int64

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			sessionID := fmt.Sprintf("race-session-%03d", i)
			endpoint := fmt.Sprintf("10.0.0.%d:%d", i+1, 5000+i)
			err := ledger.Bind(sessionID, endpoint, []uint32{contendedSSRC}, []uint8{96}, edgeBase)
			switch {
			case err == nil:
				successes.Add(1)
			case errors.Is(err, impl.ErrSsrcInUse):
				conflicts.Add(1)
			default:
				t.Errorf("unexpected bind error: %v", err)
			}
		}(i)
	}

	close(start)
	wg.Wait()

	if successes.Load() != 1 || conflicts.Load() != goroutines-1 {
		t.Fatalf("successes=%d conflicts=%d, want 1 and %d", successes.Load(), conflicts.Load(), goroutines-1)
	}
	if sessions := ledger.Sessions(); len(sessions) != 1 {
		t.Fatalf("active sessions = %v", sessions)
	}
	owner, ok := ledger.Owner(contendedSSRC)
	if !ok || owner == "" {
		t.Fatalf("contended SSRC owner = %q ok=%v", owner, ok)
	}
	stats := ledger.Stats()
	if stats.Binds != 1 || stats.BindRejected != goroutines-1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestEdgeConcurrentMixedOperationsRace(t *testing.T) {
	ledger := impl.NewSsrcAdmission(impl.RTPConfig{
		TombstoneFor:   time.Hour,
		SessionTimeout: time.Hour,
	})
	var wg sync.WaitGroup

	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for iteration := 0; iteration < 100; iteration++ {
				sessionID := fmt.Sprintf("mixed-%d-%d", worker, iteration)
				endpoint := fmt.Sprintf("10.%d.%d.%d:%d", worker, iteration/256, iteration%256, 30000+worker*100+iteration)
				ssrc := uint32(worker*1000 + iteration + 1)
				now := time.Now()
				if err := ledger.Bind(sessionID, endpoint, []uint32{ssrc}, []uint8{96}, now); err != nil {
					t.Errorf("bind %s: %v", sessionID, err)
					return
				}
				packet := impl.RTPPacket{Endpoint: endpoint, SSRC: ssrc, PayloadType: 96}
				if _, err := ledger.OnRTP(packet, time.Now()); err != nil {
					t.Errorf("OnRTP %s: %v", sessionID, err)
					return
				}
				if iteration%10 == 0 {
					_ = ledger.Revoke(sessionID, time.Now())
				}
				if iteration%7 == 0 {
					_ = ledger.Expire(time.Now())
				}
				_ = ledger.Stats()
				_ = ledger.Sessions()
				_, _ = ledger.Snapshot()
			}
		}(worker)
	}

	wg.Wait()
}
