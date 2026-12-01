package ledger

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-net-10"
)

// ledgerClock 是核对账专用的可控时钟（并发安全）。
type ledgerClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *ledgerClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *ledgerClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func ledgerNewGate(t *testing.T, blockCount int, clk *ledgerClock) *impl.PortPredictionGate {
	t.Helper()
	g, err := impl.NewPortPredictionGate(impl.NATConfig{
		BasePort:   41000,
		BlockSize:  16,
		BlockCount: blockCount,
		CooldownMS: 60000,
		Now:        clk.Now,
	})
	if err != nil {
		t.Fatalf("ledger gate: %v", err)
	}
	return g
}

func ledgerRequest(host string, srcPort uint16) impl.OutboundRequest {
	return impl.OutboundRequest{
		Host:    host,
		SrcPort: srcPort,
		DstIP:   "203.0.113.24",
		DstPort: 443,
	}
}

// TestPortPredictionVerificationLedger 产出端口预测防护的核对账：
// 八次跳选序列、四元组复用、非对端探测丢弃计数、冷却期耗尽错误码。
func TestPortPredictionVerificationLedger(t *testing.T) {
	clk := &ledgerClock{t: time.Unix(0, 0)}
	g := ledgerNewGate(t, 4, clk)
	const host = "ledger-host"
	const secret = "slipstream-defense-2026"
	if err := g.RegisterHost(host, secret); err != nil {
		t.Fatalf("register: %v", err)
	}
	layout, err := g.HostLayout(host)
	if err != nil {
		t.Fatalf("layout: %v", err)
	}

	fmt.Printf("[ledger] layout host=%s start=%d step=%d blockSize=16 range=[%d,%d)\n",
		layout.Host, layout.Start, layout.Step, layout.Start, int(layout.Start)+16)

	// 1) 八次连续出向分配：块内按互质固定步长跳选。
	var seq [8]uint16
	offsets := make([]int, 8)
	for i := 0; i < 8; i++ {
		port, err := g.OpenOutbound(ledgerRequest(host, uint16(51000+i)))
		if err != nil {
			t.Fatalf("alloc %d: %v", i, err)
		}
		seq[i] = port
		offsets[i] = int(port) - int(layout.Start)
	}
	jumpDeltas := make([]int, 8)
	for i := 0; i < 8; i++ {
		wantOffset := (i * layout.Step) % 16
		if offsets[i] != wantOffset {
			t.Fatalf("seq[%d] offset=%d, want jump position %d (step %d)", i, offsets[i], wantOffset, layout.Step)
		}
		if i > 0 {
			d := (offsets[i] - offsets[i-1] + 16) % 16
			jumpDeltas[i] = d
		}
		if int(seq[i]) < int(layout.Start) || int(seq[i]) >= int(layout.Start)+16 {
			t.Fatalf("seq[%d]=%d outside block", i, seq[i])
		}
	}
	seen := map[uint16]bool{}
	for _, p := range seq {
		if seen[p] {
			t.Fatalf("duplicate sequence port %d", p)
		}
		seen[p] = true
	}
	fmt.Printf("[ledger] 1) eight allocations: %v\n", seq)
	fmt.Printf("[ledger]    offsets in block: %v  jump deltas(mod16): %v\n", offsets, jumpDeltas)

	// 2) 同一四元组重复请求：返回同一外部端口，不新增映射、不推进游标。
	firstReq := ledgerRequest(host, 51000)
	reuse, err := g.OpenOutbound(firstReq)
	if err != nil {
		t.Fatalf("reuse open: %v", err)
	}
	if reuse != seq[0] {
		t.Fatalf("reuse port=%d want %d", reuse, seq[0])
	}
	if n := g.MappingCount(host); n != 8 {
		t.Fatalf("mapping count after reuse=%d want 8", n)
	}
	if stats := g.Stats(); stats.Allocated != 8 {
		t.Fatalf("allocated after reuse=%d want 8", stats.Allocated)
	}
	snap, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.NextIndex[host] != 8 {
		t.Fatalf("cursor after reuse=%d want 8", snap.NextIndex[host])
	}
	fmt.Printf("[ledger] 2) same-tuple reuse: port=%d (first=%d) mappings=%d allocated=%d cursor=%d\n",
		reuse, seq[0], g.MappingCount(host), g.Stats().Allocated, snap.NextIndex[host])

	// 3) 一组非对端探测：严格映射+对端校验，不匹配一律静默丢弃并计数。
	dropProbes := 0
	allowProbes := 0
	for i, port := range seq {
		bad := impl.InboundPacket{ExternalPort: port, SrcIP: "198.51.100.99", SrcPort: 9999}
		verdict, err := g.AllowInbound(bad)
		if err != nil || verdict != impl.InboundDropped {
			t.Fatalf("wrong-peer probe %d: verdict=%q err=%v", i, verdict, err)
		}
		dropProbes++
	}
	extraDrops := []impl.InboundPacket{
		{ExternalPort: seq[1], SrcIP: "203.0.113.24", SrcPort: 444},                                    // 源端口不符
		{ExternalPort: seq[2], SrcIP: "198.51.100.7", SrcPort: 443},                                    // 源地址不符
		{ExternalPort: layout.Start + uint16((8*layout.Step)%16), SrcIP: "203.0.113.24", SrcPort: 443}, // 块内未映射槽
		{ExternalPort: layout.Start + uint16((9*layout.Step)%16), SrcIP: "203.0.113.24", SrcPort: 443},
		{ExternalPort: 40999, SrcIP: "203.0.113.24", SrcPort: 443}, // 块范围之下
		{ExternalPort: 41064, SrcIP: "203.0.113.24", SrcPort: 443}, // 配置范围之上
	}
	for _, pkt := range extraDrops {
		verdict, err := g.AllowInbound(pkt)
		if err != nil || verdict != impl.InboundDropped {
			t.Fatalf("extra drop probe %+v: verdict=%q err=%v", pkt, verdict, err)
		}
		dropProbes++
	}
	correct := impl.InboundPacket{ExternalPort: seq[0], SrcIP: "203.0.113.24", SrcPort: 443}
	verdict, err := g.AllowInbound(correct)
	if err != nil || verdict != impl.InboundAllowed {
		t.Fatalf("correct peer probe: verdict=%q err=%v", verdict, err)
	}
	allowProbes++
	stats := g.Stats()
	if stats.InboundDropped != dropProbes {
		t.Fatalf("InboundDropped=%d want %d", stats.InboundDropped, dropProbes)
	}
	if stats.InboundAllowed != allowProbes {
		t.Fatalf("InboundAllowed=%d want %d", stats.InboundAllowed, allowProbes)
	}
	fmt.Printf("[ledger] 3) inbound probes: dropped=%d (non-peer/unmapped/out-of-block), allowed=%d (exact peer)\n",
		stats.InboundDropped, stats.InboundAllowed)

	// 4) 填满块内剩余 8 个槽位后释放首端口；冷却期内新连接分配失败。
	for i := 0; i < 8; i++ {
		if _, err := g.OpenOutbound(ledgerRequest(host, uint16(51008+i))); err != nil {
			t.Fatalf("fill alloc %d: %v", i, err)
		}
	}
	if n := g.MappingCount(host); n != 16 {
		t.Fatalf("full block mappings=%d want 16", n)
	}
	releasedPort := seq[0]
	if err := g.Release(host, releasedPort); err != nil {
		t.Fatalf("release %d: %v", releasedPort, err)
	}
	if n := g.MappingCount(host); n != 15 || g.ActiveMappings() != 15 {
		t.Fatalf("after release mappings host=%d active=%d want 15/15", n, g.ActiveMappings())
	}
	_, err = g.OpenOutbound(ledgerRequest(host, 52000))
	if !errors.Is(err, impl.ErrPortExhausted) {
		t.Fatalf("cooldown-window alloc want ErrPortExhausted, got %v", err)
	}
	stats = g.Stats()
	if stats.Exhausted != 1 || stats.CooldownRejects != 1 || stats.Released != 1 {
		t.Fatalf("cooldown exhaustion stats=%+v want Exhausted=1 CooldownRejects=1 Released=1", stats)
	}
	fmt.Printf("[ledger] 4) release port=%d -> cooldown %dms; new alloc error=%v; stats Exhausted=%d CooldownRejects=%d Released=%d\n",
		releasedPort, 60000, err, stats.Exhausted, stats.CooldownRejects, stats.Released)

	// 冷却未满：59999ms 时仍然拒绝，失败计数累计。
	clk.advance(59999 * time.Millisecond)
	if _, err := g.OpenOutbound(ledgerRequest(host, 52001)); !errors.Is(err, impl.ErrPortExhausted) {
		t.Fatalf("at 59999ms want ErrPortExhausted, got %v", err)
	}
	// 冷却满 60000ms（再推进 2ms）：首端口解冻并可被新连接复用。
	clk.advance(2 * time.Millisecond)
	reusedAfterCooldown, err := g.OpenOutbound(ledgerRequest(host, 52002))
	if err != nil {
		t.Fatalf("after cooldown alloc: %v", err)
	}
	if reusedAfterCooldown != releasedPort {
		t.Fatalf("post-cooldown port=%d want released %d", reusedAfterCooldown, releasedPort)
	}
	stats = g.Stats()
	fmt.Printf("[ledger]    boundary: 59999ms still ErrPortExhausted; at 60001ms reuses %d; Exhausted=%d CooldownRejects=%d Allocated=%d\n",
		reusedAfterCooldown, stats.Exhausted, stats.CooldownRejects, stats.Allocated)
}

// TestPortPredictionConcurrentNoDuplicate 验证同一把锁下并发分配绝不重复端口，
// 且并发入向裁决计数准确（race 检测器下运行）。
func TestPortPredictionConcurrentNoDuplicate(t *testing.T) {
	clk := &ledgerClock{t: time.Unix(0, 0)}
	g, err := impl.NewPortPredictionGate(impl.NATConfig{
		BasePort:   42000,
		BlockSize:  256,
		BlockCount: 2,
		CooldownMS: 60000,
		Now:        clk.Now,
	})
	if err != nil {
		t.Fatalf("concurrency gate: %v", err)
	}
	const host = "conc-host"
	if err := g.RegisterHost(host, "conc-secret"); err != nil {
		t.Fatalf("register: %v", err)
	}
	const workers = 64
	var wg sync.WaitGroup
	var mu sync.Mutex
	ports := make([]uint16, 0, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			port, err := g.OpenOutbound(impl.OutboundRequest{
				Host: host, SrcPort: uint16(40000 + i), DstIP: "10.20.30.40", DstPort: 8443,
			})
			if err != nil {
				errs <- err
				return
			}
			mu.Lock()
			ports = append(ports, port)
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent alloc: %v", err)
	}
	if len(ports) != workers {
		t.Fatalf("allocated ports=%d want %d", len(ports), workers)
	}
	uniq := map[uint16]bool{}
	for _, p := range ports {
		if uniq[p] {
			t.Fatalf("concurrent duplicate external port %d", p)
		}
		uniq[p] = true
	}
	if n := g.ActiveMappings(); n != workers {
		t.Fatalf("active mappings=%d want %d", n, workers)
	}

	var inboundWG sync.WaitGroup
	for _, p := range ports {
		inboundWG.Add(1)
		go func(port uint16) {
			defer inboundWG.Done()
			v, err := g.AllowInbound(impl.InboundPacket{ExternalPort: port, SrcIP: "10.20.30.40", SrcPort: 8443})
			if err != nil || v != impl.InboundAllowed {
				t.Errorf("concurrent inbound port %d verdict=%q err=%v", port, v, err)
			}
		}(p)
	}
	inboundWG.Wait()
	if stats := g.Stats(); stats.InboundAllowed != workers {
		t.Fatalf("InboundAllowed=%d want %d", stats.InboundAllowed, workers)
	}
}

// TestPortPredictionConcurrentSameTuple 验证同一四元组的并发重复请求只产生一条映射。
func TestPortPredictionConcurrentSameTuple(t *testing.T) {
	clk := &ledgerClock{t: time.Unix(0, 0)}
	g := ledgerNewGate(t, 1, clk)
	if err := g.RegisterHost("tuple-host", "tuple-secret"); err != nil {
		t.Fatalf("register: %v", err)
	}
	req := ledgerRequest("tuple-host", 45000)
	const workers = 32
	var wg sync.WaitGroup
	var mu sync.Mutex
	got := make(map[uint16]int)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			port, err := g.OpenOutbound(req)
			if err != nil {
				t.Errorf("concurrent reuse: %v", err)
				return
			}
			mu.Lock()
			got[port]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if len(got) != 1 {
		t.Fatalf("distinct reused ports=%d want 1 (%v)", len(got), got)
	}
	if n := g.MappingCount("tuple-host"); n != 1 {
		t.Fatalf("mapping count=%d want 1", n)
	}
	if stats := g.Stats(); stats.Allocated != 1 {
		t.Fatalf("allocated=%d want 1", stats.Allocated)
	}
}

// TestPortPredictionConfigMatrix 覆盖行为 1 的全部配置拒绝条件与 uint16 边界。
func TestPortPredictionConfigMatrix(t *testing.T) {
	base := impl.NATConfig{BasePort: 41000, BlockSize: 16, BlockCount: 4, CooldownMS: 60000}
	cases := []struct {
		name string
		mut  func(*impl.NATConfig)
	}{
		{"block size 1", func(c *impl.NATConfig) { c.BlockSize = 1 }},
		{"block size zero", func(c *impl.NATConfig) { c.BlockSize = 0 }},
		{"block count zero", func(c *impl.NATConfig) { c.BlockCount = 0 }},
		{"block count negative", func(c *impl.NATConfig) { c.BlockCount = -2 }},
		{"base port zero", func(c *impl.NATConfig) { c.BasePort = 0 }},
		{"cooldown negative", func(c *impl.NATConfig) { c.CooldownMS = -1 }},
		{"range overflow base+blocks", func(c *impl.NATConfig) {
			c.BasePort = 65535
			c.BlockSize = 2
			c.BlockCount = 1
		}},
		{"range overflow many blocks", func(c *impl.NATConfig) {
			c.BasePort = 41000
			c.BlockSize = 16
			c.BlockCount = 100000
		}},
	}
	for _, tc := range cases {
		cfg := base
		tc.mut(&cfg)
		if _, err := impl.NewPortPredictionGate(cfg); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("%s: want ErrInvalidConfig, got %v", tc.name, err)
		}
	}
	// 合法边界：最后一个块恰好结束在 65536。
	if _, err := impl.NewPortPredictionGate(impl.NATConfig{
		BasePort: 65534, BlockSize: 2, BlockCount: 1, CooldownMS: 0,
	}); err != nil {
		t.Fatalf("boundary config should be valid: %v", err)
	}
}

// TestPortPredictionCooldownSnapshotRestore 验证冷却表随快照整体搬迁，
// 且未知版本恢复失败时旧状态保持可查询。
func TestPortPredictionCooldownSnapshotRestore(t *testing.T) {
	clk := &ledgerClock{t: time.Unix(0, 0)}
	g := ledgerNewGate(t, 1, clk)
	if err := g.RegisterHost("cool-host", "cool-secret"); err != nil {
		t.Fatalf("register: %v", err)
	}
	port, err := g.OpenOutbound(ledgerRequest("cool-host", 53000))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	for i := 1; i < 16; i++ {
		if _, err := g.OpenOutbound(ledgerRequest("cool-host", uint16(53000+i))); err != nil {
			t.Fatalf("fill %d: %v", i, err)
		}
	}
	if err := g.Release("cool-host", port); err != nil {
		t.Fatalf("release: %v", err)
	}
	state, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(state.Cooldowns) != 1 || state.Cooldowns[0].Port != port || state.Cooldowns[0].UntilMS != 60000 {
		t.Fatalf("cooldown snapshot=%+v", state.Cooldowns)
	}

	// 未知版本：拒绝且旧状态不变。
	bad := state
	bad.Version = 42
	if err := g.Restore(bad); !errors.Is(err, impl.ErrSnapshotVersion) {
		t.Fatalf("bad version want ErrSnapshotVersion, got %v", err)
	}
	if g.ActiveMappings() != 15 {
		t.Fatalf("state changed after failed restore: active=%d want 15", g.ActiveMappings())
	}

	// 用快照整体恢复到新网关（同一时钟起点），冷却仍然生效 -> 耗尽失败双计数。
	restored := ledgerNewGate(t, 1, clk)
	if err := restored.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored.ActiveMappings() != 15 {
		t.Fatalf("restored active=%d want 15", restored.ActiveMappings())
	}
	if rs := restored.Stats(); rs.Released != 1 || rs.Allocated != 16 || rs.Hosts != 1 {
		t.Fatalf("restored stats=%+v want Released=1 Allocated=16 Hosts=1", rs)
	}
	if _, err := restored.OpenOutbound(ledgerRequest("cool-host", 54000)); !errors.Is(err, impl.ErrPortExhausted) {
		t.Fatalf("restored cooldown alloc want ErrPortExhausted, got %v", err)
	}
	st := restored.Stats()
	if st.Exhausted != 1 || st.CooldownRejects != 1 {
		t.Fatalf("restored stats=%+v want Exhausted=1 CooldownRejects=1", st)
	}
}

// TestPortPredictionRegistrationAndReleaseErrors 补齐登记与释放的错误码矩阵。
func TestPortPredictionRegistrationAndReleaseErrors(t *testing.T) {
	clk := &ledgerClock{t: time.Unix(0, 0)}
	g := ledgerNewGate(t, 2, clk)
	if err := g.RegisterHost("", "secret"); !errors.Is(err, impl.ErrInvalidHost) {
		t.Fatalf("empty host want ErrInvalidHost, got %v", err)
	}
	if err := g.RegisterHost("h", ""); !errors.Is(err, impl.ErrInvalidHost) {
		t.Fatalf("empty secret want ErrInvalidHost, got %v", err)
	}
	if err := g.RegisterHost("h", "s"); err != nil {
		t.Fatalf("register h: %v", err)
	}
	if err := g.RegisterHost("h", "other"); !errors.Is(err, impl.ErrHostExists) {
		t.Fatalf("duplicate want ErrHostExists, got %v", err)
	}
	if err := g.Release("ghost", 41000); !errors.Is(err, impl.ErrUnknownHost) {
		t.Fatalf("release unknown host want ErrUnknownHost, got %v", err)
	}
	if err := g.Release("h", 41001); !errors.Is(err, impl.ErrNoMapping) {
		t.Fatalf("release missing mapping want ErrNoMapping, got %v", err)
	}
	if _, err := g.HostLayout("ghost"); !errors.Is(err, impl.ErrUnknownHost) {
		t.Fatalf("layout unknown want ErrUnknownHost, got %v", err)
	}
	if _, err := g.OpenOutbound(impl.OutboundRequest{Host: "h", SrcPort: 1, DstIP: "1.2.3.4"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("missing dst port want ErrInvalidRequest, got %v", err)
	}
	if _, err := g.OpenOutbound(impl.OutboundRequest{Host: "h", SrcPort: 1, DstPort: 80}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("missing dst ip want ErrInvalidRequest, got %v", err)
	}
}

// TestPortPredictionManyHostsCapacity 验证秘密导出的块互不重叠、布局确定性，
// 且块数量是主机容量上限。
func TestPortPredictionManyHostsCapacity(t *testing.T) {
	clk := &ledgerClock{t: time.Unix(0, 0)}
	g := ledgerNewGate(t, 12, clk)
	layouts := make(map[string]impl.HostLayout, 12)
	globalPorts := map[uint16]string{}
	for h := 0; h < 12; h++ {
		host := fmt.Sprintf("host-%02d", h)
		secret := fmt.Sprintf("secret-%02d", h)
		if err := g.RegisterHost(host, secret); err != nil {
			t.Fatalf("register %s: %v", host, err)
		}
		layout, err := g.HostLayout(host)
		if err != nil {
			t.Fatalf("layout %s: %v", host, err)
		}
		layouts[host] = layout
		if layout.Step < 1 || layout.Step >= 16 {
			t.Fatalf("step out of range: %+v", layout)
		}
		for i := 0; i < 16; i++ {
			port, err := g.OpenOutbound(ledgerRequest(host, uint16(2000+h*100+i)))
			if err != nil {
				t.Fatalf("alloc %s#%d: %v", host, i, err)
			}
			if int(port) < int(layout.Start) || int(port) >= int(layout.Start)+16 {
				t.Fatalf("port %d outside %s block %+v", port, host, layout)
			}
			if owner, dup := globalPorts[port]; dup {
				t.Fatalf("port %d shared by %s and %s", port, owner, host)
			}
			globalPorts[port] = host
		}
	}
	if len(globalPorts) != 12*16 || g.ActiveMappings() != 192 {
		t.Fatalf("global ports=%d active=%d want 192/192", len(globalPorts), g.ActiveMappings())
	}
	// 12 个块已占满：第 13 台主机无法再获得互不重叠的块。
	if err := g.RegisterHost("host-overflow", "secret-overflow"); err == nil {
		t.Fatal("registration beyond BlockCount should fail")
	}

	// 相同配置与秘密在独立网关中导出相同布局（确定性）。
	other := ledgerNewGate(t, 12, &ledgerClock{t: time.Unix(0, 0)})
	if err := other.RegisterHost("host-00", "secret-00"); err != nil {
		t.Fatalf("register other: %v", err)
	}
	otherLayout, err := other.HostLayout("host-00")
	if err != nil {
		t.Fatalf("other layout: %v", err)
	}
	if otherLayout != layouts["host-00"] {
		t.Fatalf("layout not deterministic: %+v vs %+v", otherLayout, layouts["host-00"])
	}
}

// TestPortPredictionCursorContinuesAfterRestore 验证快照中的候选游标恢复后，
// 下一次分配沿互质步长序列继续，而不是回到块首。
func TestPortPredictionCursorContinuesAfterRestore(t *testing.T) {
	clk := &ledgerClock{t: time.Unix(0, 0)}
	g := ledgerNewGate(t, 1, clk)
	if err := g.RegisterHost("cursor-host", "cursor-secret"); err != nil {
		t.Fatalf("register: %v", err)
	}
	layout, _ := g.HostLayout("cursor-host")
	for i := 0; i < 3; i++ {
		if _, err := g.OpenOutbound(ledgerRequest("cursor-host", uint16(61000+i))); err != nil {
			t.Fatalf("alloc %d: %v", i, err)
		}
	}
	state, err := g.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.NextIndex["cursor-host"] != 3 {
		t.Fatalf("cursor=%d want 3", state.NextIndex["cursor-host"])
	}
	if err := g.Restore(state); err != nil {
		t.Fatalf("restore same gate: %v", err)
	}
	want := layout.Start + uint16((3*layout.Step)%16)
	got, err := g.OpenOutbound(ledgerRequest("cursor-host", 61003))
	if err != nil {
		t.Fatalf("alloc after restore: %v", err)
	}
	if got != want {
		t.Fatalf("post-restore port=%d want cursor-continuation %d (step %d)", got, want, layout.Step)
	}
}

// TestPortPredictionConcurrentSmallBlockStress 验证小块高并发下成功端口唯一、
// 失败计数与容量严格一致（race 检测器下运行）。
func TestPortPredictionConcurrentSmallBlockStress(t *testing.T) {
	clk := &ledgerClock{t: time.Unix(0, 0)}
	g := ledgerNewGate(t, 1, clk)
	if err := g.RegisterHost("stress-host", "stress-secret"); err != nil {
		t.Fatalf("register: %v", err)
	}
	const workers = 128
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	failed := 0
	ports := map[uint16]struct{}{}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			port, err := g.OpenOutbound(ledgerRequest("stress-host", uint16(30000+i)))
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if !errors.Is(err, impl.ErrPortExhausted) {
					t.Errorf("worker %d unexpected err=%v", i, err)
				}
				failed++
				return
			}
			if _, dup := ports[port]; dup {
				t.Errorf("worker %d got duplicate port %d", i, port)
			}
			ports[port] = struct{}{}
			success++
		}(i)
	}
	wg.Wait()
	if success != 16 || failed != workers-16 || len(ports) != 16 {
		t.Fatalf("success=%d failed=%d unique=%d want 16/%d/16", success, failed, len(ports), workers-16)
	}
	st := g.Stats()
	if st.Allocated != 16 || st.Exhausted != workers-16 || st.CooldownRejects != 0 {
		t.Fatalf("stress stats=%+v want Allocated=16 Exhausted=%d CooldownRejects=0", st, workers-16)
	}
}
