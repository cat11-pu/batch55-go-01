// Package relaycheck 是 batch55-go-net-05 的自行补验套件，只依赖导出 API，
// 重点覆盖公开测试未展开的端点锁定、分片计数、控制连接级联回收与跨重启恢复。
package relaycheck

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	relay "gsb/batch55-go-net-05"
)

var scTick = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

func scConfig() relay.RelayConfig {
	return relay.RelayConfig{
		MaxMappings: 8,
		MappingIdle: 30 * time.Second,
		AssocIdle:   10 * time.Minute,
		MaxDatagram: 65535,
	}
}

func scIPv4(pktIP string, port uint16, payload []byte) []byte {
	addr := net.ParseIP(pktIP).To4()
	out := []byte{0, 0, 0, 1}
	out = append(out, addr...)
	out = append(out, byte(port>>8), byte(port))
	return append(out, payload...)
}

func scFragmented(pkt []byte) []byte {
	out := append([]byte(nil), pkt...)
	out[2] = 1
	return out
}

func scMustAssociate(t *testing.T, u *relay.UdpAssociate, control string, requested relay.Endpoint) string {
	t.Helper()
	id, err := u.Associate(control, requested, scTick)
	if err != nil {
		t.Fatalf("Associate(%q): %v", control, err)
	}
	return id
}

func scMustForward(t *testing.T, u *relay.UdpAssociate, id string, src relay.Endpoint, pkt []byte, now time.Time) relay.Forward {
	t.Helper()
	fwd, err := u.HandleDatagram(id, src, pkt, now)
	if err != nil {
		t.Fatalf("HandleDatagram: %v", err)
	}
	return fwd
}

// TestSelfCheckPendingLock 验证 0.0.0.0:0 待锁定关联：未通过校验的报文不锁，
// 首个合法数据报锁定源端点，之后异源一律伪造丢弃且锁定不可改写。
func TestSelfCheckPendingLock(t *testing.T) {
	u := relay.NewUdpAssociate(scConfig())
	pending := relay.Endpoint{Host: "0.0.0.0", Port: 0}
	id := scMustAssociate(t, u, "ctrl-lock", pending)
	if id != "a1" {
		t.Fatalf("first id = %q, want a1", id)
	}
	if got, err := u.Client(id); err != nil || got != pending {
		t.Fatalf("pre-lock Client = %+v, %v; want wildcard %+v", got, err, pending)
	}
	if state, err := u.Snapshot(); err != nil || state.Assocs[0].Locked {
		t.Fatalf("pre-lock snapshot = %+v, %v; want Locked=false", state.Assocs, err)
	}

	srcA := relay.Endpoint{Host: "198.51.100.20", Port: 51000}
	srcB := relay.Endpoint{Host: "198.51.100.99", Port: 52000}

	fragPkt := scFragmented(scIPv4("203.0.113.77", 9999, []byte("frag")))
	if _, err := u.HandleDatagram(id, srcA, fragPkt, scTick); !errors.Is(err, relay.ErrFragmented) {
		t.Fatalf("pre-lock frag = %v, want ErrFragmented", err)
	}
	badRSV := scIPv4("203.0.113.9", 53, []byte("bad"))
	badRSV[1] = 1
	if _, err := u.HandleDatagram(id, srcA, badRSV, scTick); !errors.Is(err, relay.ErrMalformedPacket) {
		t.Fatalf("pre-lock bad RSV = %v, want ErrMalformedPacket", err)
	}
	if got, _ := u.Client(id); got != pending {
		t.Fatalf("invalid packets locked client to %+v", got)
	}
	if mappings, _ := u.Mappings(id); len(mappings) != 0 {
		t.Fatalf("invalid packets created mappings %+v", mappings)
	}

	first := scMustForward(t, u, id, srcA, scIPv4("203.0.113.9", 53, []byte("first")), scTick)
	if first.Client != srcA || first.Target != (relay.Endpoint{Host: "203.0.113.9", Port: 53}) {
		t.Fatalf("first forward = %+v", first)
	}
	if got, err := u.Client(id); err != nil || got != srcA {
		t.Fatalf("post-lock Client = %+v, %v; want %+v", got, err, srcA)
	}
	if state, _ := u.Snapshot(); !state.Assocs[0].Locked || state.Assocs[0].Client != srcA {
		t.Fatalf("snapshot lock state = %+v", state.Assocs[0])
	}

	if _, err := u.HandleDatagram(id, srcB, scIPv4("203.0.113.9", 53, []byte("spoof")), scTick); !errors.Is(err, relay.ErrSpoofedSource) {
		t.Fatalf("spoof after lock = %v, want ErrSpoofedSource", err)
	}
	if got, _ := u.Client(id); got != srcA {
		t.Fatalf("lock rewritten to %+v", got)
	}
	if mappings, _ := u.Mappings(id); len(mappings) != 1 {
		t.Fatalf("spoof changed mappings: %+v", mappings)
	}

	repeat := scMustForward(t, u, id, srcA, scIPv4("203.0.113.9", 53, []byte("again")), scTick.Add(time.Second))
	if !bytes.Equal(repeat.Payload, []byte("again")) {
		t.Fatalf("repeat payload = %q", repeat.Payload)
	}
	st := u.Stats()
	if st.DroppedSpoof != 1 || st.DroppedFrag != 1 || st.DroppedMalformed != 1 || st.Forwarded != 2 || st.Mappings != 1 {
		t.Fatalf("stats after lock scenario = %+v", st)
	}
}

// TestSelfCheckFragmentCount 验证分片报文整份丢弃、只计 DroppedFrag，
// 不解析目标、不建映射、不计转发。
func TestSelfCheckFragmentCount(t *testing.T) {
	u := relay.NewUdpAssociate(scConfig())
	client := relay.Endpoint{Host: "192.0.2.1", Port: 40000}
	id := scMustAssociate(t, u, "c-frag", client)

	pkt := scFragmented(scIPv4("203.0.113.77", 9999, bytes.Repeat([]byte("z"), 12)))
	if _, err := u.HandleDatagram(id, client, pkt, scTick); !errors.Is(err, relay.ErrFragmented) {
		t.Fatalf("fragment = %v, want ErrFragmented", err)
	}
	st := u.Stats()
	if st.DroppedFrag != 1 || st.DroppedSpoof != 0 || st.DroppedMalformed != 0 || st.Forwarded != 0 || st.Mappings != 0 {
		t.Fatalf("stats after fragment = %+v", st)
	}
	if mappings, err := u.Mappings(id); err != nil || len(mappings) != 0 {
		t.Fatalf("fragment left mappings = %+v, %v", mappings, err)
	}

	scMustForward(t, u, id, client, scIPv4("203.0.113.9", 53, []byte("ok")), scTick)
	st = u.Stats()
	if st.DroppedFrag != 1 || st.Forwarded != 1 || st.Mappings != 1 {
		t.Fatalf("stats after valid packet = %+v", st)
	}
}

// TestSelfCheckCloseControlCascade 验证控制连接关闭级联销毁关联与全部映射，
// 不留孤儿索引，之后报文按未知关联丢弃，且控制槽位可重新建立关联。
func TestSelfCheckCloseControlCascade(t *testing.T) {
	u := relay.NewUdpAssociate(scConfig())
	clientA := relay.Endpoint{Host: "192.0.2.1", Port: 40000}
	clientB := relay.Endpoint{Host: "192.0.2.2", Port: 40001}

	id1 := scMustAssociate(t, u, "ctrl-a", clientA)
	scMustForward(t, u, id1, clientA, scIPv4("203.0.113.9", 53, []byte("a1")), scTick)
	scMustForward(t, u, id1, clientA, scIPv4("203.0.113.10", 53, []byte("a2")), scTick)

	id2 := scMustAssociate(t, u, "ctrl-b", clientB)
	scMustForward(t, u, id2, clientB, scIPv4("203.0.113.20", 53, []byte("b1")), scTick)

	if st := u.Stats(); st.Associations != 2 || st.Mappings != 3 {
		t.Fatalf("pre-close stats = %+v", st)
	}

	if n := u.CloseControl("ctrl-a"); n != 1 {
		t.Fatalf("CloseControl(ctrl-a) = %d, want 1", n)
	}
	if n := u.CloseControl("ctrl-a"); n != 0 {
		t.Fatalf("repeat CloseControl = %d, want 0", n)
	}
	if n := u.CloseControl("missing"); n != 0 {
		t.Fatalf("CloseControl(missing) = %d, want 0", n)
	}

	st := u.Stats()
	if st.Associations != 1 || st.Mappings != 1 {
		t.Fatalf("post-cascade stats = %+v, want Associations=1 Mappings=1", st)
	}
	if _, err := u.HandleDatagram(id1, clientA, scIPv4("203.0.113.9", 53, []byte("late")), scTick); !errors.Is(err, relay.ErrUnknownAssociation) {
		t.Fatalf("datagram after control close = %v, want ErrUnknownAssociation", err)
	}
	if _, err := u.Client(id1); !errors.Is(err, relay.ErrUnknownAssociation) {
		t.Fatalf("Client after cascade = %v, want ErrUnknownAssociation", err)
	}
	if _, err := u.Mappings(id1); !errors.Is(err, relay.ErrUnknownAssociation) {
		t.Fatalf("Mappings after cascade = %v, want ErrUnknownAssociation", err)
	}
	if err := u.Close(id1); !errors.Is(err, relay.ErrUnknownAssociation) {
		t.Fatalf("Close cascaded assoc = %v, want ErrUnknownAssociation", err)
	}

	if got, err := u.Client(id2); err != nil || got != clientB {
		t.Fatalf("surviving assoc Client = %+v, %v", got, err)
	}
	if mappings, err := u.Mappings(id2); err != nil || len(mappings) != 1 || mappings[0] != (relay.Endpoint{Host: "203.0.113.20", Port: 53}) {
		t.Fatalf("surviving mappings = %+v, %v", mappings, err)
	}
	scMustForward(t, u, id2, clientB, scIPv4("203.0.113.20", 53, []byte("b2")), scTick.Add(time.Second))

	reborn := scMustAssociate(t, u, "ctrl-a", relay.Endpoint{Host: "192.0.2.3", Port: 40002})
	if reborn != "a3" {
		t.Fatalf("reborn id = %q, want a3 (numbering must advance)", reborn)
	}
	if st := u.Stats(); st.AssocCreated != 3 || st.Associations != 2 {
		t.Fatalf("stats after rebind = %+v", st)
	}
}

// TestSelfCheckSnapshotRestoreLockAndNumbering 验证快照还原待锁定状态、
// 已锁定客户端、映射集合与关联编号推进，且坏版本恢复不破坏当前表。
func TestSelfCheckSnapshotRestoreLockAndNumbering(t *testing.T) {
	cfg := scConfig()
	u1 := relay.NewUdpAssociate(cfg)
	pendingID := scMustAssociate(t, u1, "ctrl-pending", relay.Endpoint{Host: "0.0.0.0", Port: 0})
	lockedClient := relay.Endpoint{Host: "192.0.2.1", Port: 40000}
	lockedID := scMustAssociate(t, u1, "ctrl-locked", lockedClient)
	target := relay.Endpoint{Host: "203.0.113.9", Port: 53}
	scMustForward(t, u1, lockedID, lockedClient, scIPv4(target.Host, target.Port, []byte("snap")), scTick)

	state, err := u1.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Version != 1 || state.NextAssoc != 2 || len(state.Assocs) != 2 {
		t.Fatalf("snapshot header = version %d next %d assocs %d", state.Version, state.NextAssoc, len(state.Assocs))
	}

	u2 := relay.NewUdpAssociate(cfg)
	if err := u2.Restore(state); err != nil {
		t.Fatalf("restore into fresh instance: %v", err)
	}
	if st := u2.Stats(); st.Associations != 2 || st.Mappings != 1 || st.Forwarded != 1 {
		t.Fatalf("restored stats = %+v", st)
	}
	if got, err := u2.Client(lockedID); err != nil || got != lockedClient {
		t.Fatalf("restored locked client = %+v, %v", got, err)
	}
	if mappings, err := u2.Mappings(lockedID); err != nil || len(mappings) != 1 || mappings[0] != target {
		t.Fatalf("restored mappings = %+v, %v", mappings, err)
	}
	if got, err := u2.Client(pendingID); err != nil || got != (relay.Endpoint{Host: "0.0.0.0", Port: 0}) {
		t.Fatalf("restored pending client = %+v, %v", got, err)
	}

	lockSrc := relay.Endpoint{Host: "198.51.100.20", Port: 51000}
	fwd := scMustForward(t, u2, pendingID, lockSrc, scIPv4("203.0.113.30", 53, []byte("after-restore")), scTick.Add(time.Second))
	if fwd.Client != lockSrc {
		t.Fatalf("pending assoc did not lock after restore: %+v", fwd)
	}
	if got, _ := u2.Client(pendingID); got != lockSrc {
		t.Fatalf("restored pending lock = %+v", got)
	}

	nextID := scMustAssociate(t, u2, "ctrl-new", relay.Endpoint{Host: "192.0.2.9", Port: 40009})
	if nextID != "a3" {
		t.Fatalf("id after restore = %q, want a3 (NextAssoc must advance)", nextID)
	}

	bad := state
	bad.Version = 9
	if err := u2.Restore(bad); !errors.Is(err, relay.ErrSnapshotVersion) {
		t.Fatalf("bad version restore = %v, want ErrSnapshotVersion", err)
	}
	if st := u2.Stats(); st.Associations != 3 {
		t.Fatalf("table changed after rejected restore: %+v", st)
	}
	if _, err := u2.Client(pendingID); err != nil {
		t.Fatalf("pending assoc unusable after rejected restore: %v", err)
	}
}

// TestSelfCheckSweepAssocCascade 验证关联整体超过 AssocIdle 时被回收，
// 控制根与映射一并销毁，控制连接可重新登记。
func TestSelfCheckSweepAssocCascade(t *testing.T) {
	u := relay.NewUdpAssociate(relay.RelayConfig{
		MaxMappings: 4,
		MappingIdle: 10 * time.Minute,
		AssocIdle:   20 * time.Second,
		MaxDatagram: 65535,
	})
	client := relay.Endpoint{Host: "192.0.2.1", Port: 40000}
	id := scMustAssociate(t, u, "ctrl-sweep", client)
	scMustForward(t, u, id, client, scIPv4("203.0.113.9", 53, []byte("x")), scTick)
	scMustForward(t, u, id, client, scIPv4("203.0.113.10", 53, []byte("y")), scTick)

	if got := u.Sweep(scTick.Add(19 * time.Second)); got != 0 {
		t.Fatalf("early assoc sweep = %d, want 0", got)
	}
	if st := u.Stats(); st.Associations != 1 || st.Mappings != 2 {
		t.Fatalf("stats after early sweep = %+v", st)
	}

	got := u.Sweep(scTick.Add(21 * time.Second))
	if got != 1 {
		t.Fatalf("assoc cascade sweep = %d, want 1 expired association event", got)
	}
	st := u.Stats()
	if st.Associations != 0 || st.Mappings != 0 || st.Swept != 1 {
		t.Fatalf("stats after assoc sweep = %+v", st)
	}
	if _, err := u.Client(id); !errors.Is(err, relay.ErrUnknownAssociation) {
		t.Fatalf("swept assoc Client = %v, want ErrUnknownAssociation", err)
	}
	if n := u.CloseControl("ctrl-sweep"); n != 0 {
		t.Fatalf("control root survived sweep: CloseControl = %d", n)
	}
	reborn := scMustAssociate(t, u, "ctrl-sweep", client)
	if reborn != "a2" {
		t.Fatalf("reborn after sweep id = %q, want a2", reborn)
	}
}

// TestSelfCheckMappingRefreshDedup 验证同一目标重复出现只刷新活跃时间、
// 不增加映射计数，且刷新后能越过 MappingIdle 边界存活。
func TestSelfCheckMappingRefreshDedup(t *testing.T) {
	u := relay.NewUdpAssociate(relay.RelayConfig{
		MaxMappings: 4,
		MappingIdle: 30 * time.Second,
		AssocIdle:   10 * time.Minute,
		MaxDatagram: 65535,
	})
	client := relay.Endpoint{Host: "192.0.2.1", Port: 40000}
	id := scMustAssociate(t, u, "ctrl-refresh", client)
	target := relay.Endpoint{Host: "203.0.113.9", Port: 53}
	pkt := scIPv4(target.Host, target.Port, []byte("q"))
	scMustForward(t, u, id, client, pkt, scTick)
	scMustForward(t, u, id, client, pkt, scTick.Add(20*time.Second))
	scMustForward(t, u, id, client, pkt, scTick.Add(40*time.Second))

	if mappings, _ := u.Mappings(id); len(mappings) != 1 || mappings[0] != target {
		t.Fatalf("mappings after repeats = %+v", mappings)
	}
	if st := u.Stats(); st.Mappings != 1 || st.Forwarded != 3 {
		t.Fatalf("stats after repeats = %+v", st)
	}
	if got := u.Sweep(scTick.Add(45 * time.Second)); got != 0 {
		t.Fatalf("refreshed mapping swept at +45s (last refresh +40s, idle 30s): got %d", got)
	}
	if mappings, _ := u.Mappings(id); len(mappings) != 1 {
		t.Fatalf("refreshed mapping missing after sweep: %+v", mappings)
	}
	if got := u.Sweep(scTick.Add(71 * time.Second)); got != 1 {
		t.Fatalf("stale mapping sweep = %d, want 1", got)
	}
}

// TestSelfCheckAssociateValidation 覆盖空控制标识与非法请求端点。
func TestSelfCheckAssociateValidation(t *testing.T) {
	u := relay.NewUdpAssociate(scConfig())
	valid := relay.Endpoint{Host: "192.0.2.1", Port: 40000}
	if _, err := u.Associate("", valid, scTick); !errors.Is(err, relay.ErrInvalidControl) {
		t.Fatalf("empty control = %v, want ErrInvalidControl", err)
	}
	badEndpoints := []relay.Endpoint{
		{Host: "example.com", Port: 53},
		{Host: "", Port: 0},
		{Host: "0.0.0.0", Port: 1234},
		{Host: "::", Port: 0},
		{Host: "192.0.2.1", Port: 0},
		{Host: "not-an-ip", Port: 80},
	}
	for i, ep := range badEndpoints {
		control := fmt.Sprintf("ctrl-bad-%d", i)
		if _, err := u.Associate(control, ep, scTick); !errors.Is(err, relay.ErrInvalidEndpoint) {
			t.Fatalf("endpoint %+v = %v, want ErrInvalidEndpoint", ep, err)
		}
	}
	if _, err := u.Associate("ctrl-wild", relay.Endpoint{Host: "0.0.0.0", Port: 0}, scTick); err != nil {
		t.Fatalf("wildcard endpoint rejected: %v", err)
	}
	if st := u.Stats(); st.Associations != 1 || st.AssocCreated != 1 {
		t.Fatalf("failed associations mutated stats: %+v", st)
	}
}

// TestSelfCheckWrapReplyVariants 逐族校验回程头编码与超大载荷限制。
func TestSelfCheckWrapReplyVariants(t *testing.T) {
	u := relay.NewUdpAssociate(scConfig())
	got, err := u.WrapReply(relay.Endpoint{Host: "198.51.100.7", Port: 5353}, []byte("pong"))
	if err != nil {
		t.Fatalf("wrap ipv4: %v", err)
	}
	want := []byte{0, 0, 0, 1, 198, 51, 100, 7, 0x14, 0xE9, 'p', 'o', 'n', 'g'}
	if !bytes.Equal(got, want) {
		t.Fatalf("ipv4 reply = %v want %v", got, want)
	}

	v6, err := u.WrapReply(relay.Endpoint{Host: "2001:db8::53", Port: 53}, []byte("v6"))
	if err != nil {
		t.Fatalf("wrap ipv6: %v", err)
	}
	if v6[3] != 4 || len(v6) != 4+16+2+2 {
		t.Fatalf("ipv6 header = %x", v6)
	}

	dom, err := u.WrapReply(relay.Endpoint{Host: "dns.example", Port: 53}, []byte("q"))
	if err != nil {
		t.Fatalf("wrap domain: %v", err)
	}
	wantDom := append([]byte{0, 0, 0, 3, byte(len("dns.example"))}, []byte("dns.example")...)
	wantDom = append(wantDom, 0, 53, 'q')
	if !bytes.Equal(dom, wantDom) {
		t.Fatalf("domain reply = %v want %v", dom, wantDom)
	}

	small := relay.NewUdpAssociate(relay.RelayConfig{MaxDatagram: 8, MappingIdle: time.Second, AssocIdle: time.Second, MaxMappings: 1})
	if _, err := small.WrapReply(relay.Endpoint{Host: "198.51.100.7", Port: 5353}, []byte("hello")); !errors.Is(err, relay.ErrDatagramTooLarge) {
		t.Fatalf("oversize wrap = %v, want ErrDatagramTooLarge", err)
	}
}

// TestSelfCheckConcurrentTable 并发压测同一张表的关联、转发、回收与关闭，
// 配合 -race 验证原子更新与无死锁。
func TestSelfCheckConcurrentTable(t *testing.T) {
	u := relay.NewUdpAssociate(relay.RelayConfig{
		MaxMappings: 4,
		MappingIdle: time.Hour,
		AssocIdle:   time.Hour,
		MaxDatagram: 65535,
	})
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			control := fmt.Sprintf("ctrl-g%d", g)
			client := relay.Endpoint{Host: fmt.Sprintf("10.0.0.%d", g+1), Port: uint16(40000 + g)}
			id, err := u.Associate(control, client, scTick)
			if err != nil {
				t.Errorf("associate g%d: %v", g, err)
				return
			}
			for i := 0; i < 20; i++ {
				target := relay.Endpoint{Host: fmt.Sprintf("203.0.113.%d", (g*3+i)%250+1), Port: uint16(53 + i)}
				pkt := scIPv4(target.Host, target.Port, []byte("x"))
				_, _ = u.HandleDatagram(id, client, pkt, scTick.Add(time.Duration(i)*time.Millisecond))
				_ = u.Stats()
				_ = u.Sweep(scTick)
			}
			if g%2 == 0 {
				_ = u.CloseControl(control)
			} else {
				_ = u.Close(id)
			}
		}(g)
	}
	wg.Wait()
	_, _ = u.Snapshot()
}
