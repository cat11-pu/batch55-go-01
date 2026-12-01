package task

import (
	"errors"
	"fmt"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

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
	cfg PasvConfig
}

// NewPasvGuard 按实例配置创建租约管理器。
func NewPasvGuard(cfg PasvConfig) *PasvGuard {
	return &PasvGuard{cfg: cfg}
}

// Request 为控制会话租出一个监听端口。
func (g *PasvGuard) Request(session, peer string, now time.Time) (Lease, error) {
	return Lease{}, errNotImplemented
}

// Accept 处理数据连接的接入校验。
func (g *PasvGuard) Accept(leaseID, peer string, now time.Time) error {
	return errNotImplemented
}

// Release 归还一条租约。
func (g *PasvGuard) Release(leaseID string) error {
	return errNotImplemented
}

// Renew 延长一条租约的存活时间。
func (g *PasvGuard) Renew(leaseID string, now time.Time) error {
	return errNotImplemented
}

// Lookup 按端口查询租约。
func (g *PasvGuard) Lookup(port int) (Lease, bool) {
	return Lease{}, false
}

// Lease 按租约标识查询租约。
func (g *PasvGuard) Lease(leaseID string) (Lease, bool) {
	return Lease{}, false
}

// Expire 回收所有到期的租约。
func (g *PasvGuard) Expire(now time.Time) int {
	return 0
}

// Stats 返回租约与仲裁计数。
func (g *PasvGuard) Stats() PasvStats {
	return PasvStats{}
}

// Snapshot 导出配置、租约与计数。
func (g *PasvGuard) Snapshot() (PasvState, error) {
	return PasvState{}, errNotImplemented
}

// Restore 从快照恢复租约与计数。
func (g *PasvGuard) Restore(s PasvState) error {
	return errNotImplemented
}
