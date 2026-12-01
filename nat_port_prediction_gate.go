package task

import (
	"errors"
	"hash/fnv"
	"sync"
	"time"
)

var (
	// ErrInvalidConfig 表示端口块、块数量或基础端口不可用。
	ErrInvalidConfig = errors.New("invalid nat config")
	// ErrInvalidHost 表示主机名或秘密为空。
	ErrInvalidHost = errors.New("invalid host registration")
	// ErrHostExists 表示同一主机重复登记。
	ErrHostExists = errors.New("host already registered")
	// ErrUnknownHost 表示主机没有登记。
	ErrUnknownHost = errors.New("unknown host")
	// ErrInvalidRequest 表示出向请求缺少目的地址或端口。
	ErrInvalidRequest = errors.New("invalid outbound request")
	// ErrNoMapping 表示该主机与外部端口没有活动映射。
	ErrNoMapping = errors.New("mapping not found")
	// ErrPortExhausted 表示端口块内没有可用端口。
	ErrPortExhausted = errors.New("external port exhausted")
	// ErrSnapshotVersion 表示快照版本号不可识别。
	ErrSnapshotVersion = errors.New("unsupported snapshot version")
)

// NATConfig 是出口网关的端口分配策略。
type NATConfig struct {
	BasePort   uint16
	BlockSize  int
	BlockCount int
	CooldownMS int
	Now        func() time.Time
}

// OutboundRequest 描述一条出向连接的内网来源与外部目的。
type OutboundRequest struct {
	Host    string
	SrcPort uint16
	DstIP   string
	DstPort uint16
}

// InboundPacket 描述一条到达外部端口的入向报文。
type InboundPacket struct {
	ExternalPort uint16
	SrcIP        string
	SrcPort      uint16
}

// HostLayout 是分配给某台主机的端口块与步长。
type HostLayout struct {
	Host  string
	Start uint16
	Step  int
}

// InboundVerdict 是入向报文的放行结果。
type InboundVerdict string

const (
	// InboundAllowed 表示命中活动映射且源地址端口完全一致。
	InboundAllowed InboundVerdict = "allowed"
	// InboundDropped 表示没有映射或源不匹配，静默丢弃。
	InboundDropped InboundVerdict = "dropped"
)

// NATStats 是端口分配与入向过滤的计数。
type NATStats struct {
	Hosts           int
	Allocated       int
	Released        int
	Exhausted       int
	InboundAllowed  int
	InboundDropped  int
	CooldownRejects int
}

// MappingSnapshot 是一条活动映射的可持久化形式。
type MappingSnapshot struct {
	Host         string
	ExternalPort uint16
	SrcPort      uint16
	DstIP        string
	DstPort      uint16
}

// CooldownSnapshot 是一个冷却端口的截止时间。
type CooldownSnapshot struct {
	Port    uint16
	UntilMS int64
}

// NATSnapshot 是出口网关的可持久化状态。
type NATSnapshot struct {
	Version   int
	Layouts   []HostLayout
	NextIndex map[string]int
	Mappings  []MappingSnapshot
	Cooldowns []CooldownSnapshot
	Stats     NATStats
}

// PortPredictionGate 负责不可预测的外部端口分配与入向映射校验。
type PortPredictionGate struct {
	cfg    NATConfig
	mu     sync.Mutex
	hosts  map[string]*hostState
	blocks map[int]string
	active map[uint16]*mappingRecord
	stats  NATStats
}

// snapshotVersion 是 Snapshot 写出的快照版本号。
const snapshotVersion = 1

// ErrBlockCapacity 表示配置内的端口块已全部分配给登记主机。
var ErrBlockCapacity = errors.New("no free port block for host")

// outboundKey 是一条出向映射的幂等键：主机内的内网源端口与外部目的。
type outboundKey struct {
	srcPort uint16
	dstIP   string
	dstPort uint16
}

// mappingRecord 是一条活动 NAT 映射的内部记录。
type mappingRecord struct {
	host         string
	externalPort uint16
	srcPort      uint16
	dstIP        string
	dstPort      uint16
}

// hostState 保存一台主机的端口块布局、跳选游标、映射、幂等键与冷却表。
type hostState struct {
	layout   HostLayout
	cursor   int
	mappings map[uint16]*mappingRecord
	keys     map[outboundKey]uint16
	cooldown map[uint16]int64
}

// natHash 用 FNV-1a 把秘密与用途标签确定性地混合成 64 位摘要。
func natHash(label, secret string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(label))
	_, _ = h.Write([]byte{':'})
	_, _ = h.Write([]byte(secret))
	return h.Sum64()
}

// natGCD 返回两个非负整数的最大公约数。
func natGCD(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// deriveBlockIndex 由秘密导出首选块下标，取值落在 [0, blockCount)。
func deriveBlockIndex(secret string, blockCount int) int {
	return int(natHash("block", secret) % uint64(blockCount))
}

// deriveStep 由秘密导出块内固定跳步，保证与块大小互质，取值落在 [1, blockSize-1]。
func deriveStep(secret string, blockSize int) int {
	step := int(natHash("step", secret)%uint64(blockSize-1)) + 1
	for natGCD(step, blockSize) != 1 {
		step++
		if step > blockSize-1 {
			step = 1
		}
	}
	return step
}

// nowMillis 返回配置时钟的当前 Unix 毫秒；时钟缺省时使用墙钟。
func (g *PortPredictionGate) nowMillis() int64 {
	return g.cfg.Now().UnixMilli()
}

// NewPortPredictionGate 校验配置并创建网关。
func NewPortPredictionGate(cfg NATConfig) (*PortPredictionGate, error) {
	if cfg.BlockSize < 2 || cfg.BlockCount <= 0 || cfg.BasePort == 0 || cfg.CooldownMS < 0 {
		return nil, ErrInvalidConfig
	}
	// 整个端口范围 [BasePort, BasePort+BlockCount*BlockSize) 必须落在 uint16 内。
	remaining := 65536 - int(cfg.BasePort)
	if cfg.BlockSize > remaining || cfg.BlockCount > remaining/cfg.BlockSize {
		return nil, ErrInvalidConfig
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &PortPredictionGate{
		cfg:    cfg,
		hosts:  make(map[string]*hostState),
		blocks: make(map[int]string),
		active: make(map[uint16]*mappingRecord),
	}, nil
}

// RegisterHost 为主机分配端口块并派生步长。
func (g *PortPredictionGate) RegisterHost(host, secret string) error {
	if host == "" || secret == "" {
		return ErrInvalidHost
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.hosts[host]; exists {
		return ErrHostExists
	}

	blockCount := g.cfg.BlockCount
	preferred := deriveBlockIndex(secret, blockCount)
	chosen := -1
	for probe := 0; probe < blockCount; probe++ {
		index := (preferred + probe) % blockCount
		if _, occupied := g.blocks[index]; !occupied {
			chosen = index
			break
		}
	}
	if chosen < 0 {
		return ErrBlockCapacity
	}

	layout := HostLayout{
		Host:  host,
		Start: g.cfg.BasePort + uint16(chosen*g.cfg.BlockSize),
		Step:  deriveStep(secret, g.cfg.BlockSize),
	}
	g.hosts[host] = &hostState{
		layout:   layout,
		mappings: make(map[uint16]*mappingRecord),
		keys:     make(map[outboundKey]uint16),
		cooldown: make(map[uint16]int64),
	}
	g.blocks[chosen] = host
	g.stats.Hosts = len(g.hosts)
	return nil
}

// HostLayout 返回某台主机的端口块与步长。
func (g *PortPredictionGate) HostLayout(host string) (HostLayout, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	state, ok := g.hosts[host]
	if !ok {
		return HostLayout{}, ErrUnknownHost
	}
	return state.layout, nil
}

// OpenOutbound 为出向连接分配外部端口。
func (g *PortPredictionGate) OpenOutbound(req OutboundRequest) (uint16, error) {
	if req.DstIP == "" || req.DstPort == 0 {
		return 0, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	state, ok := g.hosts[req.Host]
	if !ok {
		return 0, ErrUnknownHost
	}

	key := outboundKey{srcPort: req.SrcPort, dstIP: req.DstIP, dstPort: req.DstPort}
	if port, reused := state.keys[key]; reused {
		// 同一四元组的重复请求复用既有映射，不新增映射、不推进候选游标。
		return port, nil
	}

	nowMS := g.nowMillis()
	blockSize := g.cfg.BlockSize
	blockStart := int(state.layout.Start)
	step := state.layout.Step
	blockedByCooldown := 0

	// 沿与块大小互质的步长构成的置换序列绕块一周，
	// 寻找既无活动映射也不在冷却期的端口。
	for probe := 0; probe < blockSize; probe++ {
		sequence := (state.cursor + probe) % blockSize
		offset := (sequence * step) % blockSize
		port := uint16(blockStart + offset)

		if _, mapped := state.mappings[port]; mapped {
			continue
		}
		if untilMS, cooling := state.cooldown[port]; cooling {
			if nowMS < untilMS {
				blockedByCooldown++
				continue
			}
			delete(state.cooldown, port)
		}

		state.cursor = (sequence + 1) % blockSize
		record := &mappingRecord{
			host:         req.Host,
			externalPort: port,
			srcPort:      req.SrcPort,
			dstIP:        req.DstIP,
			dstPort:      req.DstPort,
		}
		state.mappings[port] = record
		state.keys[key] = port
		g.active[port] = record
		g.stats.Allocated++
		return port, nil
	}

	// 块内没有可分配端口：容量上限不可通过扩块或提前过期绕过。
	g.stats.Exhausted++
	if blockedByCooldown > 0 {
		g.stats.CooldownRejects++
	}
	return 0, ErrPortExhausted
}

// AllowInbound 裁决一条入向报文。
func (g *PortPredictionGate) AllowInbound(pkt InboundPacket) (InboundVerdict, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, mapped := g.active[pkt.ExternalPort]
	if !mapped || record.dstIP != pkt.SrcIP || record.dstPort != pkt.SrcPort {
		// 无映射、落在块外或对端不匹配：静默丢弃，不回 RST/ICMP 暴露端口状态。
		g.stats.InboundDropped++
		return InboundDropped, nil
	}

	g.stats.InboundAllowed++
	return InboundAllowed, nil
}

// Release 释放一条映射并让端口进入冷却。
func (g *PortPredictionGate) Release(host string, externalPort uint16) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	state, ok := g.hosts[host]
	if !ok {
		return ErrUnknownHost
	}
	record, ok := state.mappings[externalPort]
	if !ok {
		return ErrNoMapping
	}

	key := outboundKey{srcPort: record.srcPort, dstIP: record.dstIP, dstPort: record.dstPort}
	delete(state.mappings, externalPort)
	delete(state.keys, key)
	delete(g.active, externalPort)

	untilMS := g.nowMillis() + int64(g.cfg.CooldownMS)
	state.cooldown[externalPort] = untilMS
	g.stats.Released++
	return nil
}

// MappingCount 返回某台主机的活动映射数。
func (g *PortPredictionGate) MappingCount(host string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	state, ok := g.hosts[host]
	if !ok {
		return 0
	}
	return len(state.mappings)
}

// ActiveMappings 返回网关的活动映射总数。
func (g *PortPredictionGate) ActiveMappings() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.active)
}

// Stats 返回端口分配与入向过滤计数。
func (g *PortPredictionGate) Stats() NATStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stats
}

// Snapshot 导出主机块、映射与冷却表。
func (g *PortPredictionGate) Snapshot() (NATSnapshot, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	snapshot := NATSnapshot{
		Version:   snapshotVersion,
		Layouts:   make([]HostLayout, 0, len(g.hosts)),
		NextIndex: make(map[string]int, len(g.hosts)),
		Mappings:  make([]MappingSnapshot, 0, g.stats.Allocated),
		Cooldowns: make([]CooldownSnapshot, 0),
		Stats:     g.stats,
	}
	for host, state := range g.hosts {
		snapshot.Layouts = append(snapshot.Layouts, state.layout)
		snapshot.NextIndex[host] = state.cursor
		for port, record := range state.mappings {
			snapshot.Mappings = append(snapshot.Mappings, MappingSnapshot{
				Host:         host,
				ExternalPort: port,
				SrcPort:      record.srcPort,
				DstIP:        record.dstIP,
				DstPort:      record.dstPort,
			})
		}
		for port, untilMS := range state.cooldown {
			snapshot.Cooldowns = append(snapshot.Cooldowns, CooldownSnapshot{
				Port:    port,
				UntilMS: untilMS,
			})
		}
	}
	return snapshot, nil
}

// Restore 用快照整体替换网关状态。
func (g *PortPredictionGate) Restore(state NATSnapshot) error {
	if state.Version != snapshotVersion {
		return ErrSnapshotVersion
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	hosts := make(map[string]*hostState, len(state.Layouts))
	blocks := make(map[int]string, len(state.Layouts))
	for _, layout := range state.Layouts {
		index := (int(layout.Start) - int(g.cfg.BasePort)) / g.cfg.BlockSize
		hosts[layout.Host] = &hostState{
			layout:   layout,
			cursor:   state.NextIndex[layout.Host],
			mappings: make(map[uint16]*mappingRecord),
			keys:     make(map[outboundKey]uint16),
			cooldown: make(map[uint16]int64),
		}
		blocks[index] = layout.Host
	}

	active := make(map[uint16]*mappingRecord)
	for _, item := range state.Mappings {
		stateHost, ok := hosts[item.Host]
		if !ok {
			return ErrInvalidConfig
		}
		record := &mappingRecord{
			host:         item.Host,
			externalPort: item.ExternalPort,
			srcPort:      item.SrcPort,
			dstIP:        item.DstIP,
			dstPort:      item.DstPort,
		}
		stateHost.mappings[item.ExternalPort] = record
		stateHost.keys[outboundKey{
			srcPort: item.SrcPort,
			dstIP:   item.DstIP,
			dstPort: item.DstPort,
		}] = item.ExternalPort
		active[item.ExternalPort] = record
	}

	for _, item := range state.Cooldowns {
		owner := g.hostForPortLocked(hosts, item.Port)
		if owner == nil {
			return ErrInvalidConfig
		}
		owner.cooldown[item.Port] = item.UntilMS
	}

	// 所有新表构造完成后再整体切换；失败时旧状态仍可查询。
	g.hosts = hosts
	g.blocks = blocks
	g.active = active
	g.stats = state.Stats
	g.stats.Hosts = len(hosts)
	return nil
}

// hostForPortLocked 在已重建的主机表中按块范围找到端口所属主机。
func (g *PortPredictionGate) hostForPortLocked(hosts map[string]*hostState, port uint16) *hostState {
	for _, state := range hosts {
		start := int(state.layout.Start)
		if int(port) >= start && int(port) < start+g.cfg.BlockSize {
			return state
		}
	}
	return nil
}

// Reset 清空主机、映射、冷却与计数。
func (g *PortPredictionGate) Reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.hosts = make(map[string]*hostState)
	g.blocks = make(map[int]string)
	g.active = make(map[uint16]*mappingRecord)
	g.stats = NATStats{}
}
