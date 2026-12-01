package task

import (
	"errors"
	"fmt"
	"net"
	"sort"
	"sync"
	"time"
)

var (
	// ErrInvalidEndpoint 表示端点缺少合法地址或端口。
	ErrInvalidEndpoint = errors.New("invalid endpoint")
	// ErrInvalidControl 表示控制连接标识为空。
	ErrInvalidControl = errors.New("invalid control connection")
	// ErrControlInUse 表示该控制连接已经有一条关联。
	ErrControlInUse = errors.New("control connection already associated")
	// ErrUnknownAssociation 表示关联标识没有登记。
	ErrUnknownAssociation = errors.New("unknown association")
	// ErrSpoofedSource 表示数据报源端点与锁定客户端不符。
	ErrSpoofedSource = errors.New("spoofed source endpoint")
	// ErrMalformedPacket 表示数据报头或地址字段不合法。
	ErrMalformedPacket = errors.New("malformed datagram")
	// ErrFragmented 表示 FRAG 非零，整份数据报丢弃。
	ErrFragmented = errors.New("fragmented datagram dropped")
	// ErrDatagramTooLarge 表示数据报超过配置上限。
	ErrDatagramTooLarge = errors.New("datagram too large")
	// ErrMappingLimit 表示单条关联的映射数已达上限。
	ErrMappingLimit = errors.New("mapping limit reached")
	// ErrSnapshotVersion 表示快照版本号不可识别。
	ErrSnapshotVersion = errors.New("unsupported snapshot version")
)

// Endpoint 是 UDP 的地址与端口。
type Endpoint struct {
	Host string
	Port uint16
}

// RelayConfig 是 UDP 中继的静态配置。
type RelayConfig struct {
	MaxMappings int
	MappingIdle time.Duration
	AssocIdle   time.Duration
	MaxDatagram int
}

// Forward 是一条通过准入的数据报。
type Forward struct {
	AssocID   string
	ControlID string
	Target    Endpoint
	Payload   []byte
	Client    Endpoint
}

// AssocState 是一条关联的可持久化状态。
type AssocState struct {
	ID        string
	ControlID string
	Client    Endpoint
	Locked    bool
	CreatedAt time.Time
	LastSeen  time.Time
	Mappings  []Endpoint
}

// RelayStats 是中继计数。
type RelayStats struct {
	Associations     int
	Mappings         int
	Forwarded        int
	DroppedSpoof     int
	DroppedFrag      int
	DroppedMalformed int
	AssocCreated     int
	Swept            int
}

// RelayState 是关联表快照。
type RelayState struct {
	Version   int
	NextAssoc int
	Assocs    []AssocState
	Stats     RelayStats
}

// snapshotVersion 是 RelayState 当前支持的快照版本。
const snapshotVersion = 1

// relayAssociation 是一条关联在同一张表内的运行时记录：state 保存可持久化
// 状态，mappingAt 以目标端点为键记录最近活跃时间，order 保留映射建立顺序，
// 供 Mappings 与 Snapshot 稳定导出。
type relayAssociation struct {
	state     AssocState
	mappingAt map[Endpoint]time.Time
	order     []Endpoint
}

// UdpAssociate 按控制连接维护 UDP 关联、客户端锁定与目标映射。
type UdpAssociate struct {
	mu        sync.Mutex
	cfg       RelayConfig
	nextAssoc int
	controls  map[string]string
	assocs    map[string]*relayAssociation
	stats     RelayStats
}

// NewUdpAssociate 按配置创建中继。
func NewUdpAssociate(cfg RelayConfig) *UdpAssociate {
	return &UdpAssociate{
		cfg:      cfg,
		controls: make(map[string]string),
		assocs:   make(map[string]*relayAssociation),
	}
}

func (u *UdpAssociate) ensureLocked() {
	if u.controls == nil {
		u.controls = make(map[string]string)
	}
	if u.assocs == nil {
		u.assocs = make(map[string]*relayAssociation)
	}
}

// isPendingWildcard 判定端点是否为唯一允许的待锁定请求 0.0.0.0:0。
func isPendingWildcard(endpoint Endpoint) bool {
	ip := net.ParseIP(endpoint.Host)
	return endpoint.Port == 0 && ip != nil && ip.To4() != nil && ip.Equal(net.IPv4zero)
}

// validateRequestedEndpoint 校验关联请求端点，返回是否进入待锁定状态。
func validateRequestedEndpoint(endpoint Endpoint) (bool, error) {
	ip := net.ParseIP(endpoint.Host)
	if ip == nil {
		return false, ErrInvalidEndpoint
	}
	if isPendingWildcard(endpoint) {
		return true, nil
	}
	if endpoint.Port == 0 || ip.IsUnspecified() {
		return false, ErrInvalidEndpoint
	}
	return false, nil
}

// Associate 为一条控制连接建立关联。
func (u *UdpAssociate) Associate(controlID string, requested Endpoint, now time.Time) (string, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.ensureLocked()

	if controlID == "" {
		return "", ErrInvalidControl
	}
	if _, exists := u.controls[controlID]; exists {
		return "", ErrControlInUse
	}
	pending, err := validateRequestedEndpoint(requested)
	if err != nil {
		return "", err
	}

	u.nextAssoc++
	assocID := fmt.Sprintf("a%d", u.nextAssoc)
	assoc := &relayAssociation{
		state: AssocState{
			ID:        assocID,
			ControlID: controlID,
			Client:    requested,
			Locked:    !pending,
			CreatedAt: now,
			LastSeen:  now,
		},
		mappingAt: make(map[Endpoint]time.Time),
	}
	u.assocs[assocID] = assoc
	u.controls[controlID] = assocID
	u.stats.Associations++
	u.stats.AssocCreated++
	return assocID, nil
}

// parseSOCKS5Request 解析完整 SOCKS5 UDP 请求头并返回目标端点与载荷。
// 保留字节非零或头部截断返回 ErrMalformedPacket；FRAG 非零返回 ErrFragmented，
// 此时不解析目标地址。
func parseSOCKS5Request(packet []byte) (Endpoint, []byte, error) {
	if len(packet) < 4 || packet[0] != 0 || packet[1] != 0 {
		return Endpoint{}, nil, ErrMalformedPacket
	}
	if packet[2] != 0 {
		return Endpoint{}, nil, ErrFragmented
	}

	pos := 4
	var host string
	switch packet[3] {
	case 1:
		if len(packet) < pos+4+2 {
			return Endpoint{}, nil, ErrMalformedPacket
		}
		host = net.IP(packet[pos : pos+4]).String()
		pos += 4
	case 4:
		if len(packet) < pos+16+2 {
			return Endpoint{}, nil, ErrMalformedPacket
		}
		host = net.IP(packet[pos : pos+16]).String()
		pos += 16
	case 3:
		nameLen := int(packet[pos])
		pos++
		if len(packet) < pos+nameLen+2 {
			return Endpoint{}, nil, ErrMalformedPacket
		}
		host = string(packet[pos : pos+nameLen])
		pos += nameLen
	default:
		return Endpoint{}, nil, ErrMalformedPacket
	}

	if len(packet) < pos+2 {
		return Endpoint{}, nil, ErrMalformedPacket
	}
	port := uint16(packet[pos])<<8 | uint16(packet[pos+1])
	if port == 0 {
		return Endpoint{}, nil, ErrMalformedPacket
	}

	payload := make([]byte, len(packet)-pos-2)
	copy(payload, packet[pos+2:])
	return Endpoint{Host: host, Port: port}, payload, nil
}

// HandleDatagram 解析并裁决一条 SOCKS5 UDP 请求数据报。
func (u *UdpAssociate) HandleDatagram(assocID string, src Endpoint, packet []byte, now time.Time) (Forward, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.ensureLocked()

	assoc, exists := u.assocs[assocID]
	if !exists {
		return Forward{}, ErrUnknownAssociation
	}
	if u.cfg.MaxDatagram > 0 && len(packet) > u.cfg.MaxDatagram {
		return Forward{}, ErrDatagramTooLarge
	}

	target, payload, err := parseSOCKS5Request(packet)
	if err != nil {
		switch {
		case errors.Is(err, ErrFragmented):
			u.stats.DroppedFrag++
		case errors.Is(err, ErrMalformedPacket):
			u.stats.DroppedMalformed++
		}
		return Forward{}, err
	}

	if !assoc.state.Locked {
		assoc.state.Locked = true
		assoc.state.Client = src
	} else if assoc.state.Client != src {
		u.stats.DroppedSpoof++
		return Forward{}, ErrSpoofedSource
	}

	if _, mapped := assoc.mappingAt[target]; mapped {
		assoc.mappingAt[target] = now
	} else {
		if u.cfg.MaxMappings > 0 && len(assoc.mappingAt) >= u.cfg.MaxMappings {
			return Forward{}, ErrMappingLimit
		}
		assoc.mappingAt[target] = now
		assoc.order = append(assoc.order, target)
		u.stats.Mappings++
	}

	assoc.state.LastSeen = now
	u.stats.Forwarded++
	return Forward{
		AssocID:   assoc.state.ID,
		ControlID: assoc.state.ControlID,
		Target:    target,
		Payload:   payload,
		Client:    assoc.state.Client,
	}, nil
}

// buildReplyHeader 构造 RSV=0、FRAG=0 的 SOCKS5 UDP 回程头。
func buildReplyHeader(target Endpoint) ([]byte, error) {
	header := []byte{0, 0, 0}
	if ip := net.ParseIP(target.Host); ip != nil {
		if ipv4 := ip.To4(); ipv4 != nil {
			header = append(header, 1)
			header = append(header, ipv4...)
		} else {
			header = append(header, 4)
			header = append(header, ip.To16()...)
		}
	} else {
		if len(target.Host) == 0 || len(target.Host) > 255 {
			return nil, ErrInvalidEndpoint
		}
		header = append(header, 3, byte(len(target.Host)))
		header = append(header, target.Host...)
	}
	header = append(header, byte(target.Port>>8), byte(target.Port))
	return header, nil
}

// WrapReply 把目标与载荷封装成回程数据报。
func (u *UdpAssociate) WrapReply(target Endpoint, payload []byte) ([]byte, error) {
	header, err := buildReplyHeader(target)
	if err != nil {
		return nil, err
	}
	if u.cfg.MaxDatagram > 0 && len(header)+len(payload) > u.cfg.MaxDatagram {
		return nil, ErrDatagramTooLarge
	}
	reply := make([]byte, 0, len(header)+len(payload))
	reply = append(reply, header...)
	reply = append(reply, payload...)
	return reply, nil
}

// Sweep 回收超过 MappingIdle 的空闲映射与超过 AssocIdle 的过期关联，
// 返回本次回收的空闲映射条数与过期关联条数之和。
func (u *UdpAssociate) Sweep(now time.Time) int {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.ensureLocked()

	reclaimed := 0
	for _, assoc := range u.assocs {
		for target, lastSeen := range assoc.mappingAt {
			if now.Sub(lastSeen) > u.cfg.MappingIdle {
				delete(assoc.mappingAt, target)
				reclaimed++
				u.stats.Mappings--
			}
		}

		keptOrder := assoc.order[:0]
		for _, target := range assoc.order {
			if _, ok := assoc.mappingAt[target]; ok {
				keptOrder = append(keptOrder, target)
			}
		}
		assoc.order = keptOrder

		if now.Sub(assoc.state.LastSeen) > u.cfg.AssocIdle {
			reclaimed++
			u.removeAssociationLocked(assoc)
		}
	}

	u.stats.Swept += reclaimed
	return reclaimed
}

// removeAssociationLocked 销毁一条关联并释放其全部映射与控制根索引；调用方须持有 u.mu。
func (u *UdpAssociate) removeAssociationLocked(assoc *relayAssociation) {
	assocID := assoc.state.ID
	delete(u.assocs, assocID)
	if current, ok := u.controls[assoc.state.ControlID]; ok && current == assocID {
		delete(u.controls, assoc.state.ControlID)
	}
	u.stats.Associations--
	u.stats.Mappings -= len(assoc.mappingAt)
}

// Close 关闭一条关联并释放其全部映射。
func (u *UdpAssociate) Close(assocID string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.ensureLocked()

	assoc, exists := u.assocs[assocID]
	if !exists {
		return ErrUnknownAssociation
	}
	u.removeAssociationLocked(assoc)
	return nil
}

// CloseControl 关闭一条控制连接下的全部关联，返回被关闭的关联数。
func (u *UdpAssociate) CloseControl(controlID string) int {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.ensureLocked()

	assocID, exists := u.controls[controlID]
	if !exists {
		return 0
	}
	assoc, exists := u.assocs[assocID]
	if !exists {
		delete(u.controls, controlID)
		return 0
	}
	u.removeAssociationLocked(assoc)
	return 1
}

// Client 返回关联当前锁定的客户端端点。
func (u *UdpAssociate) Client(assocID string) (Endpoint, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.ensureLocked()

	assoc, exists := u.assocs[assocID]
	if !exists {
		return Endpoint{}, ErrUnknownAssociation
	}
	return assoc.state.Client, nil
}

// Mappings 按建立顺序返回关联的目标映射列表。
func (u *UdpAssociate) Mappings(assocID string) ([]Endpoint, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.ensureLocked()

	assoc, exists := u.assocs[assocID]
	if !exists {
		return nil, ErrUnknownAssociation
	}
	mappings := make([]Endpoint, 0, len(assoc.order))
	mappings = append(mappings, assoc.order...)
	return mappings, nil
}

// Snapshot 导出关联表与计数。
func (u *UdpAssociate) Snapshot() (RelayState, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.ensureLocked()

	state := RelayState{
		Version:   snapshotVersion,
		NextAssoc: u.nextAssoc,
		Stats:     u.stats,
	}
	assocIDs := make([]string, 0, len(u.assocs))
	for assocID := range u.assocs {
		assocIDs = append(assocIDs, assocID)
	}
	sort.Strings(assocIDs)

	for _, assocID := range assocIDs {
		assoc := u.assocs[assocID]
		item := assoc.state
		item.Mappings = make([]Endpoint, 0, len(assoc.order))
		item.Mappings = append(item.Mappings, assoc.order...)
		state.Assocs = append(state.Assocs, item)
	}
	return state, nil
}

// Restore 整体替换关联表与计数；版本未知或快照内容不一致时不改动当前表。
func (u *UdpAssociate) Restore(state RelayState) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.ensureLocked()

	if state.Version != snapshotVersion {
		return ErrSnapshotVersion
	}

	restoredAssocs := make(map[string]*relayAssociation, len(state.Assocs))
	restoredControls := make(map[string]string, len(state.Assocs))
	for _, item := range state.Assocs {
		if item.ID == "" {
			return errors.New("invalid snapshot: empty association id")
		}
		if _, duplicate := restoredAssocs[item.ID]; duplicate {
			return fmt.Errorf("invalid snapshot: duplicate association %q", item.ID)
		}
		if item.ControlID == "" {
			return errors.New("invalid snapshot: empty control id")
		}
		if existing, duplicate := restoredControls[item.ControlID]; duplicate && existing != item.ID {
			return fmt.Errorf("invalid snapshot: control %q bound to multiple associations", item.ControlID)
		}

		assoc := &relayAssociation{
			state:     item,
			mappingAt: make(map[Endpoint]time.Time, len(item.Mappings)),
			order:     append([]Endpoint(nil), item.Mappings...),
		}
		assoc.state.Mappings = append([]Endpoint(nil), item.Mappings...)
		for _, target := range item.Mappings {
			assoc.mappingAt[target] = item.LastSeen
		}
		restoredAssocs[item.ID] = assoc
		restoredControls[item.ControlID] = item.ID
	}

	u.assocs = restoredAssocs
	u.controls = restoredControls
	u.nextAssoc = state.NextAssoc
	u.stats = state.Stats
	return nil
}

// Stats 返回中继计数快照。
func (u *UdpAssociate) Stats() RelayStats {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.stats
}
