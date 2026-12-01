package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示隧道或会话编号缺失。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidState 表示隧道已经走过该协商步骤。
	ErrInvalidState = errors.New("invalid state")
	// ErrTunnelConflict 表示隧道标识已经占用。
	ErrTunnelConflict = errors.New("tunnel conflict")
	// ErrIDNotReusable 表示编号在本次进程内已经关闭过。
	ErrIDNotReusable = errors.New("id not reusable")
	// ErrUnknownTunnel 表示隧道标识没有登记。
	ErrUnknownTunnel = errors.New("unknown tunnel")
	// ErrTunnelNotEstablished 表示隧道还没有进入 established。
	ErrTunnelNotEstablished = errors.New("tunnel not established")
	// ErrTunnelClosed 表示隧道已经关闭。
	ErrTunnelClosed = errors.New("tunnel closed")
	// ErrSessionConflict 表示会话编号在隧道内重复。
	ErrSessionConflict = errors.New("session conflict")
	// ErrSessionOwnerMismatch 表示对端会话编号超出隧道声明的范围。
	ErrSessionOwnerMismatch = errors.New("session owner mismatch")
	// ErrUnknownSession 表示会话编号没有登记。
	ErrUnknownSession = errors.New("unknown session")
)

// TunnelConfig 是会话编号上限与空闲超时配置。
type TunnelConfig struct {
	SessionIDHigh uint16
	IdleTimeout   time.Duration
}

// Tunnel 描述一条隧道控制连接的当前状态。
type Tunnel struct {
	Local        uint16
	Remote       uint16
	State        string
	SessionLimit uint16
	OpenedAt     time.Time
	LastActive   time.Time
	Sessions     int
	Keepalives   int
}

// Session 描述一条隧道内的会话。
type Session struct {
	Tunnel  uint16
	Local   uint16
	Remote  uint16
	Created time.Time
}

// RegistryStats 汇总隧道、会话与回收计数。
type RegistryStats struct {
	Tunnels     int
	Established int
	Sessions    int
	Closed      int
	Tombstones  int
	Keepalives  int
	Expired     int
}

// TunnelRecord 是可持久化的隧道记录。
type TunnelRecord struct {
	Local        uint16
	Remote       uint16
	State        string
	SessionLimit uint16
	OpenedAt     time.Time
	LastActive   time.Time
	Keepalives   int
	Sessions     []Session
}

// RegistryState 是隧道、会话与已关闭编号的可持久化快照。
type RegistryState struct {
	Version     int
	Config      TunnelConfig
	Tunnels     []TunnelRecord
	ClosedLocal []uint16
	Keepalives  int
	Expired     int
}

// TunnelRegistry 管理 L2TP 隧道与会话标识。
type TunnelRegistry struct {
	cfg TunnelConfig
}

// NewTunnelRegistry 按实例配置创建登记表。
func NewTunnelRegistry(cfg TunnelConfig) *TunnelRegistry {
	return &TunnelRegistry{cfg: cfg}
}

// OpenTunnel 登记一条隧道控制连接。
func (r *TunnelRegistry) OpenTunnel(local, remote uint16, now time.Time) (Tunnel, error) {
	return Tunnel{}, errNotImplemented
}

// Advance 推进一次隧道协商步骤。
func (r *TunnelRegistry) Advance(tunnelID uint16) (Tunnel, error) {
	return Tunnel{}, errNotImplemented
}

// OpenSession 在隧道内登记一条会话。
func (r *TunnelRegistry) OpenSession(tunnelID, local, remote uint16) (Session, error) {
	return Session{}, errNotImplemented
}

// Keepalive 刷新隧道的最后活跃时间。
func (r *TunnelRegistry) Keepalive(tunnelID uint16, now time.Time) error {
	return errNotImplemented
}

// CloseSession 删除一条会话。
func (r *TunnelRegistry) CloseSession(tunnelID, sessionID uint16) error {
	return errNotImplemented
}

// CloseTunnel 关闭隧道并级联回收会话。
func (r *TunnelRegistry) CloseTunnel(tunnelID uint16) error {
	return errNotImplemented
}

// Active 返回隧道当前的会话数。
func (r *TunnelRegistry) Active(tunnelID uint16) int {
	return 0
}

// Tunnel 按本端编号查询隧道。
func (r *TunnelRegistry) Tunnel(tunnelID uint16) (Tunnel, bool) {
	return Tunnel{}, false
}

// Sessions 返回隧道内的会话列表。
func (r *TunnelRegistry) Sessions(tunnelID uint16) []Session {
	return nil
}

// Expire 关闭空闲超时的隧道。
func (r *TunnelRegistry) Expire(now time.Time) int {
	return 0
}

// Stats 返回隧道与会话计数。
func (r *TunnelRegistry) Stats() RegistryStats {
	return RegistryStats{}
}

// Snapshot 导出隧道、会话与已关闭编号。
func (r *TunnelRegistry) Snapshot() (RegistryState, error) {
	return RegistryState{}, errNotImplemented
}

// Restore 从快照恢复隧道与会话。
func (r *TunnelRegistry) Restore(s RegistryState) error {
	return errNotImplemented
}
