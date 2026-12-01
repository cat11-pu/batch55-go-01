package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var (
	// ErrInvalidInput 表示会话标识或绑定地址缺失。
	ErrInvalidInput = errors.New("invalid input")
	// ErrNoPort 表示端口段里已经没有可租出的端口。
	ErrNoPort = errors.New("no port available")
	// ErrUnknownLease 表示租约标识没有登记。
	ErrUnknownLease = errors.New("unknown lease")
	// ErrLeaseExpired 表示租约已经超过过期时间。
	ErrLeaseExpired = errors.New("lease expired")
	// ErrDataPeerMismatch 表示数据连接来源与租约绑定地址不一致。
	ErrDataPeerMismatch = errors.New("data peer mismatch")
	// ErrLeaseInUse 表示租约已经建立过数据连接。
	ErrLeaseInUse = errors.New("lease in use")
)

// PasvConfig 是端口段、租约存活时间等实例配置。
type PasvConfig struct {
	PortLow  int
	PortHigh int
	TTL      time.Duration
}

// Lease 描述一条被动模式端口租约。
type Lease struct {
	ID       string
	Port     int
	Session  string
	Peer     string
	Bound    bool
	Expires  time.Time
	Renewals int
}

// PasvStats 汇总租约、会话与仲裁计数。
type PasvStats struct {
	Leases     int
	Bound      int
	Sessions   int
	Accepted   int
	Rejected   int
	Expired    int
	Exhausted  int
	RenewCalls int
}

// PasvState 是租约与计数的可持久化快照。
type PasvState struct {
	Version  int
	Config   PasvConfig
	Leases   []Lease
	Accepted int
	Rejected int
	Expired  int
}

// NoPortError 在端口耗尽时携带最早可回收租约的剩余时间。
type NoPortError struct {
	Earliest time.Duration
}

// Error 实现 error 接口。
func (e *NoPortError) Error() string {
	return fmt.Sprintf("no port available, earliest reclaim in %s", e.Earliest)
}

// Unwrap 让 errors.Is 能匹配 ErrNoPort。
func (e *NoPortError) Unwrap() error {
	return ErrNoPort
}

// PasvGuard 管理控制会话的被动模式端口租约。
type PasvGuard struct {
	mu sync.Mutex

	cfg       PasvConfig
	leases    map[string]Lease
	byPort    map[int]string
	bySession map[string]string

	accepted   int
	rejected   int
	expired    int
	exhausted  int
	renewCalls int
}

// NewPasvGuard 按实例配置创建租约管理器。
func NewPasvGuard(cfg PasvConfig) *PasvGuard {
	return &PasvGuard{
		cfg:       cfg,
		leases:    make(map[string]Lease),
		byPort:    make(map[int]string),
		bySession: make(map[string]string),
	}
}

// Request 为控制会话租出一个监听端口。
func (g *PasvGuard) Request(session, peer string, now time.Time) (Lease, error) {
	if session == "" || peer == "" {
		return Lease{}, ErrInvalidInput
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	if oldID, ok := g.bySession[session]; ok {
		g.releaseLocked(oldID)
	}

	port := 0
	found := false
	for candidate := g.cfg.PortLow; candidate <= g.cfg.PortHigh; candidate++ {
		if _, used := g.byPort[candidate]; used {
			continue
		}
		port = candidate
		found = true
		break
	}
	if !found {
		g.exhausted++
		earliest := time.Duration(0)
		haveEarliest := false
		for _, lease := range g.leases {
			remaining := lease.Expires.Sub(now)
			if !haveEarliest || remaining < earliest {
				earliest = remaining
				haveEarliest = true
			}
		}
		return Lease{}, &NoPortError{Earliest: earliest}
	}

	lease := Lease{
		ID:      fmt.Sprintf("lease-%d", port),
		Port:    port,
		Session: session,
		Peer:    peer,
		Expires: now.Add(g.cfg.TTL),
	}
	g.putLocked(lease)
	return lease, nil
}

// Accept 处理数据连接的接入校验。
func (g *PasvGuard) Accept(leaseID, peer string, now time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	lease, ok := g.leases[leaseID]
	if !ok {
		g.rejected++
		return ErrUnknownLease
	}
	if lease.Bound {
		g.rejected++
		return ErrLeaseInUse
	}
	if !now.Before(lease.Expires) {
		g.rejected++
		return ErrLeaseExpired
	}
	if peer != lease.Peer {
		g.rejected++
		return ErrDataPeerMismatch
	}

	lease.Bound = true
	g.leases[leaseID] = lease
	g.accepted++
	return nil
}

// Release 归还一条租约。
func (g *PasvGuard) Release(leaseID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	if !g.releaseLocked(leaseID) {
		return ErrUnknownLease
	}
	return nil
}

// Renew 延长一条租约的存活时间。
func (g *PasvGuard) Renew(leaseID string, now time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	lease, ok := g.leases[leaseID]
	if !ok {
		return ErrUnknownLease
	}
	if !now.Before(lease.Expires) {
		return ErrLeaseExpired
	}

	lease.Expires = now.Add(g.cfg.TTL)
	lease.Renewals++
	g.leases[leaseID] = lease
	g.renewCalls++
	return nil
}

// Lookup 按端口查询租约。
func (g *PasvGuard) Lookup(port int) (Lease, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	id, ok := g.byPort[port]
	if !ok {
		return Lease{}, false
	}
	lease, ok := g.leases[id]
	if !ok {
		return Lease{}, false
	}
	return lease, true
}

// Lease 按租约标识查询租约。
func (g *PasvGuard) Lease(leaseID string) (Lease, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	lease, ok := g.leases[leaseID]
	if !ok {
		return Lease{}, false
	}
	return lease, true
}

// Expire 回收所有到期的租约。
func (g *PasvGuard) Expire(now time.Time) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	reclaimed := 0
	for leaseID, lease := range g.leases {
		if lease.Expires.After(now) {
			continue
		}
		g.releaseLocked(leaseID)
		reclaimed++
	}
	g.expired += reclaimed
	return reclaimed
}

// Stats 返回租约与仲裁计数。
func (g *PasvGuard) Stats() PasvStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	stats := PasvStats{
		Leases:     len(g.leases),
		Sessions:   len(g.bySession),
		Accepted:   g.accepted,
		Rejected:   g.rejected,
		Expired:    g.expired,
		Exhausted:  g.exhausted,
		RenewCalls: g.renewCalls,
	}
	for _, lease := range g.leases {
		if lease.Bound {
			stats.Bound++
		}
	}
	return stats
}

// Snapshot 导出配置、租约与计数。
func (g *PasvGuard) Snapshot() (PasvState, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	leases := make([]Lease, 0, len(g.leases))
	for _, lease := range g.leases {
		leases = append(leases, lease)
	}
	sort.Slice(leases, func(i, j int) bool {
		return leases[i].Port < leases[j].Port
	})

	return PasvState{
		Version:  1,
		Config:   g.cfg,
		Leases:   leases,
		Accepted: g.accepted,
		Rejected: g.rejected,
		Expired:  g.expired,
	}, nil
}

// Restore 从快照恢复租约与计数。
func (g *PasvGuard) Restore(s PasvState) error {
	if s.Version != 1 || s.Config != g.cfg {
		return ErrInvalidInput
	}

	leases := make(map[string]Lease, len(s.Leases))
	byPort := make(map[int]string, len(s.Leases))
	bySession := make(map[string]string, len(s.Leases))
	for _, lease := range s.Leases {
		if lease.Port < g.cfg.PortLow || lease.Port > g.cfg.PortHigh {
			return ErrInvalidInput
		}
		if lease.ID != fmt.Sprintf("lease-%d", lease.Port) {
			return ErrInvalidInput
		}
		if lease.Session == "" || lease.Peer == "" || lease.Renewals < 0 {
			return ErrInvalidInput
		}
		if _, exists := leases[lease.ID]; exists {
			return ErrInvalidInput
		}
		if _, exists := byPort[lease.Port]; exists {
			return ErrInvalidInput
		}
		if _, exists := bySession[lease.Session]; exists {
			return ErrInvalidInput
		}
		leases[lease.ID] = lease
		byPort[lease.Port] = lease.ID
		bySession[lease.Session] = lease.ID
	}
	if s.Accepted < 0 || s.Rejected < 0 || s.Expired < 0 {
		return ErrInvalidInput
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()
	g.leases = leases
	g.byPort = byPort
	g.bySession = bySession
	g.accepted = s.Accepted
	g.rejected = s.Rejected
	g.expired = s.Expired
	g.exhausted = 0
	g.renewCalls = 0
	return nil
}

func (g *PasvGuard) initLocked() {
	if g.leases == nil {
		g.leases = make(map[string]Lease)
	}
	if g.byPort == nil {
		g.byPort = make(map[int]string)
	}
	if g.bySession == nil {
		g.bySession = make(map[string]string)
	}
}

func (g *PasvGuard) putLocked(lease Lease) {
	g.leases[lease.ID] = lease
	g.byPort[lease.Port] = lease.ID
	g.bySession[lease.Session] = lease.ID
}

func (g *PasvGuard) releaseLocked(leaseID string) bool {
	lease, ok := g.leases[leaseID]
	if !ok {
		return false
	}
	delete(g.leases, leaseID)
	if id, ok := g.byPort[lease.Port]; ok && id == leaseID {
		delete(g.byPort, lease.Port)
	}
	if id, ok := g.bySession[lease.Session]; ok && id == leaseID {
		delete(g.bySession, lease.Session)
	}
	return true
}
