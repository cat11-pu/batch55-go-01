package task

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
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
	mu        sync.Mutex
	cfg       TunnelConfig
	denyCIDRs []netip.Prefix
	nextID    int
	tunnels   map[string]*TunnelRecord
	stats     TunnelStats
}

const snapshotVersion = 1

const (
	statePending     = "pending"
	stateEstablished = "established"
)

// NewTunnelArbiter 按配置创建准入器。
func NewTunnelArbiter(cfg TunnelConfig) *TunnelArbiter {
	t := &TunnelArbiter{
		cfg:     cfg,
		nextID:  1,
		tunnels: make(map[string]*TunnelRecord),
	}
	for _, cidr := range cfg.DenyCIDRs {
		if prefix, err := netip.ParsePrefix(strings.TrimSpace(cidr)); err == nil {
			t.denyCIDRs = append(t.denyCIDRs, prefix)
		}
	}
	return t
}

// parseAuthority 校验并拆分 host:port，主机名统一小写。
func parseAuthority(authority string) (string, int, error) {
	host, portText, err := net.SplitHostPort(strings.TrimSpace(authority))
	if err != nil {
		return "", 0, ErrInvalidAuthority
	}
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return "", 0, ErrInvalidAuthority
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port <= 0 || port > 65535 {
		return "", 0, ErrInvalidAuthority
	}
	return host, port, nil
}

func normalizeAuthority(host string, port int) string {
	return fmt.Sprintf("%s:%d", host, port)
}

func isLiteralIP(host string) bool {
	_, err := netip.ParseAddr(host)
	return err == nil
}

// matchPattern 匹配允许列表条目，*.corp.example 只命中至少多一层标签的名字。
func matchPattern(pattern, host string) bool {
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	if strings.HasPrefix(pattern, "*.") {
		suffix := pattern[1:]
		return strings.HasSuffix(host, suffix) && len(host) > len(suffix)
	}
	return host == pattern
}

func (t *TunnelArbiter) portAllowed(port int) bool {
	for _, allowed := range t.cfg.AllowedPorts {
		if allowed == port {
			return true
		}
	}
	return false
}

// checkTarget 核对主体与目标域，字面 IP 由配置决定是否放行。
func (t *TunnelArbiter) checkTarget(user, host string) error {
	patterns, ok := t.cfg.ACL[user]
	if !ok {
		return ErrUserNotAllowed
	}
	if isLiteralIP(host) {
		if !t.cfg.AllowLiteralIP {
			return ErrLiteralIPDenied
		}
		return nil
	}
	for _, pattern := range patterns {
		if matchPattern(pattern, host) {
			return nil
		}
	}
	return ErrTargetNotAllowed
}

func (t *TunnelArbiter) countUserLocked(user string) int {
	count := 0
	for _, rec := range t.tunnels {
		if rec.User == user {
			count++
		}
	}
	return count
}

func grantView(rec *TunnelRecord) TunnelGrant {
	return TunnelGrant{
		ID:           rec.ID,
		User:         rec.User,
		Authority:    rec.Authority,
		Host:         rec.Host,
		Port:         rec.Port,
		State:        rec.State,
		GrantedAt:    rec.GrantedAt,
		LastActivity: rec.LastActivity,
	}
}

// Grant 做第一轮裁决并登记一条临时隧道。
func (t *TunnelArbiter) Grant(user string, authority string, now time.Time) (TunnelGrant, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if strings.TrimSpace(user) == "" {
		t.stats.Denied++
		return TunnelGrant{}, ErrInvalidUser
	}
	host, port, err := parseAuthority(authority)
	if err != nil {
		t.stats.Denied++
		return TunnelGrant{}, err
	}
	if !t.portAllowed(port) {
		t.stats.Denied++
		return TunnelGrant{}, ErrPortDenied
	}
	if err := t.checkTarget(user, host); err != nil {
		t.stats.Denied++
		return TunnelGrant{}, err
	}
	if t.cfg.MaxPerUser > 0 && t.countUserLocked(user) >= t.cfg.MaxPerUser {
		t.stats.Denied++
		return TunnelGrant{}, ErrTunnelLimit
	}

	rec := &TunnelRecord{
		ID:           fmt.Sprintf("t%d", t.nextID),
		User:         user,
		Authority:    normalizeAuthority(host, port),
		Host:         host,
		Port:         port,
		State:        statePending,
		GrantedAt:    now,
		LastActivity: now,
	}
	t.nextID++
	t.tunnels[rec.ID] = rec
	t.stats.Granted++
	return grantView(rec), nil
}

// ResolveHook 用解析结果做第二轮裁决。
func (t *TunnelArbiter) ResolveHook(authority string, ips []string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	host, port, err := parseAuthority(authority)
	if err != nil {
		return err
	}
	normalized := normalizeAuthority(host, port)
	var pending []*TunnelRecord
	for _, rec := range t.tunnels {
		if rec.State == statePending && rec.Authority == normalized {
			pending = append(pending, rec)
		}
	}
	if len(pending) == 0 {
		return ErrUnknownTunnel
	}

	addrs := make([]netip.Addr, 0, len(ips))
	for _, ip := range ips {
		addr, err := netip.ParseAddr(strings.TrimSpace(ip))
		if err != nil {
			return ErrInvalidAddress
		}
		addrs = append(addrs, addr)
	}
	for _, addr := range addrs {
		for _, cidr := range t.denyCIDRs {
			if cidr.Contains(addr) {
				for _, rec := range pending {
					delete(t.tunnels, rec.ID)
					t.stats.Revoked++
				}
				return ErrResolvedTargetDenied
			}
		}
	}

	for _, rec := range pending {
		rec.State = stateEstablished
		rec.ResolvedIPs = append([]string(nil), ips...)
		t.stats.Resolved++
	}
	return nil
}

// Revalidate 按当前 ACL 重新裁决已建立隧道。
func (t *TunnelArbiter) Revalidate(id string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	rec, ok := t.tunnels[id]
	if !ok {
		return ErrUnknownTunnel
	}
	if rec.State != stateEstablished {
		return ErrTunnelNotReady
	}
	if err := t.checkTarget(rec.User, rec.Host); err != nil {
		delete(t.tunnels, id)
		t.stats.Revoked++
		return ErrGrantRevoked
	}
	return nil
}

// Release 归还一条隧道及其名额。
func (t *TunnelArbiter) Release(id string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if _, ok := t.tunnels[id]; !ok {
		return ErrUnknownTunnel
	}
	delete(t.tunnels, id)
	t.stats.Released++
	return nil
}

// SweepIdle 回收超过空闲时长的隧道并返回编号。
func (t *TunnelArbiter) SweepIdle(now time.Time) []string {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.cfg.IdleTimeout <= 0 {
		return nil
	}
	var expired []string
	for id, rec := range t.tunnels {
		if now.Sub(rec.LastActivity) > t.cfg.IdleTimeout {
			expired = append(expired, id)
		}
	}
	sort.Slice(expired, func(i, j int) bool {
		return tunnelIDNumber(expired[i]) < tunnelIDNumber(expired[j])
	})
	for _, id := range expired {
		delete(t.tunnels, id)
		t.stats.Swept++
	}
	return expired
}

func tunnelIDNumber(id string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(id, "t"))
	if err != nil {
		return 0
	}
	return n
}

// Active 返回某主体已建立的隧道数。
func (t *TunnelArbiter) Active(user string) int {
	t.mu.Lock()
	defer t.mu.Unlock()

	count := 0
	for _, rec := range t.tunnels {
		if rec.User == user && rec.State == stateEstablished {
			count++
		}
	}
	return count
}

// Touch 用数据活动刷新空闲计时。
func (t *TunnelArbiter) Touch(id string, now time.Time) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	rec, ok := t.tunnels[id]
	if !ok {
		return ErrUnknownTunnel
	}
	rec.LastActivity = now
	return nil
}

// RebuildControl 登记控制连接重建，但不刷新空闲计时。
func (t *TunnelArbiter) RebuildControl(id string, now time.Time) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if _, ok := t.tunnels[id]; !ok {
		return ErrUnknownTunnel
	}
	return nil
}

// SetACL 热更新某主体的目标域允许列表。
func (t *TunnelArbiter) SetACL(user string, patterns []string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.cfg.ACL == nil {
		t.cfg.ACL = make(map[string][]string)
	}
	t.cfg.ACL[user] = append([]string(nil), patterns...)
	return nil
}

// Inspect 返回一条隧道的当前视图。
func (t *TunnelArbiter) Inspect(id string) (TunnelGrant, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	rec, ok := t.tunnels[id]
	if !ok {
		return TunnelGrant{}, ErrUnknownTunnel
	}
	return grantView(rec), nil
}

// Snapshot 导出台账与计数。
func (t *TunnelArbiter) Snapshot() (TunnelState, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	records := make([]TunnelRecord, 0, len(t.tunnels))
	for _, rec := range t.tunnels {
		records = append(records, *rec)
	}
	sort.Slice(records, func(i, j int) bool {
		return tunnelIDNumber(records[i].ID) < tunnelIDNumber(records[j].ID)
	})
	return TunnelState{
		Version: snapshotVersion,
		NextID:  t.nextID,
		Tunnels: records,
		Stats:   t.statsLocked(),
	}, nil
}

// Restore 原子恢复台账与计数。
func (t *TunnelArbiter) Restore(s TunnelState) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if s.Version != snapshotVersion {
		return ErrSnapshotVersion
	}
	tunnels := make(map[string]*TunnelRecord, len(s.Tunnels))
	maxID := 0
	for _, rec := range s.Tunnels {
		copied := rec
		tunnels[copied.ID] = &copied
		if n := tunnelIDNumber(copied.ID); n > maxID {
			maxID = n
		}
	}
	nextID := s.NextID
	if nextID <= maxID {
		nextID = maxID + 1
	}
	t.tunnels = tunnels
	t.nextID = nextID
	t.stats = s.Stats
	t.stats.Allocated = 0
	return nil
}

// Stats 返回准入计数。
func (t *TunnelArbiter) Stats() TunnelStats {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.statsLocked()
}

func (t *TunnelArbiter) statsLocked() TunnelStats {
	stats := t.stats
	stats.Allocated = len(t.tunnels)
	return stats
}

// Reset 清空台账、编号与计数。
func (t *TunnelArbiter) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.tunnels = make(map[string]*TunnelRecord)
	t.nextID = 1
	t.stats = TunnelStats{}
}
