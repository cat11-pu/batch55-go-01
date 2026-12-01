package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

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

// UdpAssociate 按控制连接维护 UDP 关联与目标映射。
type UdpAssociate struct {
	cfg RelayConfig
}

// NewUdpAssociate 按配置创建中继。
func NewUdpAssociate(cfg RelayConfig) *UdpAssociate {
	return &UdpAssociate{cfg: cfg}
}

// Associate 为一条控制连接建立关联。
func (u *UdpAssociate) Associate(controlID string, requested Endpoint, now time.Time) (string, error) {
	return "", errNotImplemented
}

// HandleDatagram 解析并裁决一条 SOCKS5 UDP 请求数据报。
func (u *UdpAssociate) HandleDatagram(assocID string, src Endpoint, packet []byte, now time.Time) (Forward, error) {
	return Forward{}, errNotImplemented
}

// WrapReply 把目标与载荷封装成回程数据报。
func (u *UdpAssociate) WrapReply(target Endpoint, payload []byte) ([]byte, error) {
	return nil, errNotImplemented
}

// Sweep 回收空闲映射与关联，返回回收条数。
func (u *UdpAssociate) Sweep(now time.Time) int {
	return 0
}

// Close 关闭一条关联及其全部映射。
func (u *UdpAssociate) Close(assocID string) error {
	return errNotImplemented
}

// CloseControl 关闭一条控制连接下的全部关联，返回关联数。
func (u *UdpAssociate) CloseControl(controlID string) int {
	return 0
}

// Client 返回关联锁定的客户端端点。
func (u *UdpAssociate) Client(assocID string) (Endpoint, error) {
	return Endpoint{}, errNotImplemented
}

// Mappings 返回关联的目标映射列表。
func (u *UdpAssociate) Mappings(assocID string) ([]Endpoint, error) {
	return nil, errNotImplemented
}

// Snapshot 导出关联表与计数。
func (u *UdpAssociate) Snapshot() (RelayState, error) {
	return RelayState{}, errNotImplemented
}

// Restore 原子恢复关联表与计数。
func (u *UdpAssociate) Restore(s RelayState) error {
	return errNotImplemented
}

// Stats 返回中继计数。
func (u *UdpAssociate) Stats() RelayStats {
	return RelayStats{}
}
