package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidUser 表示主体名为空。
	ErrInvalidUser = errors.New("invalid subject")
	// ErrInvalidAuthority 表示目标不是合法的 host:port。
	ErrInvalidAuthority = errors.New("invalid authority")
	// ErrPortDenied 表示目标端口不在白名单。
	ErrPortDenied = errors.New("target port denied")
	// ErrUserNotAllowed 表示主体没有 ACL 条目。
	ErrUserNotAllowed = errors.New("subject not allowed")
	// ErrTargetNotAllowed 表示目标域不在主体允许列表。
	ErrTargetNotAllowed = errors.New("target not allowed")
	// ErrLiteralIPDenied 表示策略不允许字面 IP 目标。
	ErrLiteralIPDenied = errors.New("literal ip denied")
	// ErrTunnelLimit 表示主体并发隧道已满。
	ErrTunnelLimit = errors.New("tunnel limit reached")
	// ErrUnknownTunnel 表示隧道编号没有登记。
	ErrUnknownTunnel = errors.New("unknown tunnel")
	// ErrResolvedTargetDenied 表示解析结果落入禁止地址段。
	ErrResolvedTargetDenied = errors.New("resolved target denied")
	// ErrInvalidAddress 表示解析结果不是合法地址。
	ErrInvalidAddress = errors.New("invalid resolved address")
	// ErrTunnelNotReady 表示隧道还没有完成解析裁决。
	ErrTunnelNotReady = errors.New("tunnel not ready")
	// ErrGrantRevoked 表示重新裁决后隧道不再放行。
	ErrGrantRevoked = errors.New("grant revoked")
	// ErrSnapshotVersion 表示快照版本号不可识别。
	ErrSnapshotVersion = errors.New("unsupported snapshot version")
)

// TunnelConfig 是代理准入策略。
type TunnelConfig struct {
	AllowedPorts   []int
	ACL            map[string][]string
	DenyCIDRs      []string
	AllowLiteralIP bool
	MaxPerUser     int
	IdleTimeout    time.Duration
}

// TunnelGrant 是一条隧道的对外视图。
type TunnelGrant struct {
	ID           string
	User         string
	Authority    string
	Host         string
	Port         int
	State        string
	GrantedAt    time.Time
	LastActivity time.Time
}

// TunnelRecord 是可持久化的隧道记录。
type TunnelRecord struct {
	ID           string
	User         string
	Authority    string
	Host         string
	Port         int
	State        string
	GrantedAt    time.Time
	LastActivity time.Time
	ResolvedIPs  []string
}

// TunnelStats 是准入计数。
type TunnelStats struct {
	Granted   int
	Denied    int
	Resolved  int
	Released  int
	Revoked   int
	Swept     int
	Allocated int
}

// TunnelState 是隧道台账快照。
type TunnelState struct {
	Version int
	NextID  int
	Tunnels []TunnelRecord
	Stats   TunnelStats
}

// TunnelArbiter 管理 CONNECT 目标的两轮裁决与隧道生命周期。
type TunnelArbiter struct {
	cfg TunnelConfig
}

// NewTunnelArbiter 按配置创建准入器。
func NewTunnelArbiter(cfg TunnelConfig) *TunnelArbiter {
	return &TunnelArbiter{cfg: cfg}
}

// Grant 做第一轮裁决并登记一条临时隧道。
func (t *TunnelArbiter) Grant(user string, authority string, now time.Time) (TunnelGrant, error) {
	return TunnelGrant{}, errNotImplemented
}

// ResolveHook 用解析结果做第二轮裁决。
func (t *TunnelArbiter) ResolveHook(authority string, ips []string) error {
	return errNotImplemented
}

// Revalidate 按当前 ACL 重新裁决已建立隧道。
func (t *TunnelArbiter) Revalidate(id string) error {
	return errNotImplemented
}

// Release 归还一条隧道及其名额。
func (t *TunnelArbiter) Release(id string) error {
	return errNotImplemented
}

// SweepIdle 回收超过空闲时长的隧道并返回编号。
func (t *TunnelArbiter) SweepIdle(now time.Time) []string {
	return nil
}

// Active 返回某主体已建立的隧道数。
func (t *TunnelArbiter) Active(user string) int {
	return 0
}

// Touch 用数据活动刷新空闲计时。
func (t *TunnelArbiter) Touch(id string, now time.Time) error {
	return errNotImplemented
}

// RebuildControl 登记控制连接重建，但不刷新空闲计时。
func (t *TunnelArbiter) RebuildControl(id string, now time.Time) error {
	return errNotImplemented
}

// SetACL 热更新某主体的目标域允许列表。
func (t *TunnelArbiter) SetACL(user string, patterns []string) error {
	return errNotImplemented
}

// Inspect 返回一条隧道的当前视图。
func (t *TunnelArbiter) Inspect(id string) (TunnelGrant, error) {
	return TunnelGrant{}, errNotImplemented
}

// Snapshot 导出台账与计数。
func (t *TunnelArbiter) Snapshot() (TunnelState, error) {
	return TunnelState{}, errNotImplemented
}

// Restore 原子恢复台账与计数。
func (t *TunnelArbiter) Restore(s TunnelState) error {
	return errNotImplemented
}

// Stats 返回准入计数。
func (t *TunnelArbiter) Stats() TunnelStats {
	return TunnelStats{}
}

// Reset 清空台账、编号与计数。
func (t *TunnelArbiter) Reset() {
}
