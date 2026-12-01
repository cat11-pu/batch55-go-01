package task

import (
	"errors"
	"sort"
	"sync"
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

const (
	// tunnelStateSCCRQ 是新隧道的首个协商状态。
	tunnelStateSCCRQ = "sccrq"
	// tunnelStateSCCRP 是对端响应后的协商状态。
	tunnelStateSCCRP = "sccrp"
	// tunnelStateEstablished 是协商完成、可承载会话的状态。
	tunnelStateEstablished = "established"

	// snapshotVersion 是 Snapshot/Restore 支持的唯一快照版本。
	snapshotVersion = 1

	// defaultSessionIDHigh 是未配置会话编号上限时的默认上界。
	defaultSessionIDHigh uint16 = 65535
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

// tunnelEntry 是 TunnelRegistry 内部持有的可变隧道账目。
type tunnelEntry struct {
	local      uint16
	remote     uint16
	state      string
	limit      uint16
	openedAt   time.Time
	lastActive time.Time
	keepalives int
	sessions   map[uint16]Session // 以本端会话编号为键
}

// TunnelRegistry 管理 L2TP 隧道与会话标识。
type TunnelRegistry struct {
	cfg TunnelConfig

	mu sync.Mutex

	// tunnels 以本端隧道编号为键，只保留尚未关闭的隧道。
	tunnels map[uint16]*tunnelEntry
	// remoteOwners 记录对端隧道编号到持有它的本端编号，保证同一对端
	// 标识同一时刻只被一条活动隧道占用。
	remoteOwners map[uint16]uint16
	// closedLocal 是已关闭本端隧道编号的墓碑集合，只增不减，
	// 只有 Restore（模拟进程重启）才会整体替换。
	closedLocal map[uint16]struct{}

	keepaliveTotal int
	expiredTotal   int
}

// NewTunnelRegistry 按实例配置创建登记表。
func NewTunnelRegistry(cfg TunnelConfig) *TunnelRegistry {
	return &TunnelRegistry{
		cfg:          cfg,
		tunnels:      make(map[uint16]*tunnelEntry),
		remoteOwners: make(map[uint16]uint16),
		closedLocal:  make(map[uint16]struct{}),
	}
}

// sessionLimit 返回隧道声明的对端会话编号上限；配置为零时用默认值。
func (r *TunnelRegistry) sessionLimit() uint16 {
	if r.cfg.SessionIDHigh != 0 {
		return r.cfg.SessionIDHigh
	}
	return defaultSessionIDHigh
}

// tunnelViewLocked 生成隧道的对外值副本；调用方必须持有 r.mu。
func tunnelViewLocked(entry *tunnelEntry) Tunnel {
	return Tunnel{
		Local:        entry.local,
		Remote:       entry.remote,
		State:        entry.state,
		SessionLimit: entry.limit,
		OpenedAt:     entry.openedAt,
		LastActive:   entry.lastActive,
		Sessions:     len(entry.sessions),
		Keepalives:   entry.keepalives,
	}
}

// sessionsViewLocked 返回按本端会话编号排序的会话副本；调用方必须持有 r.mu。
func sessionsViewLocked(entry *tunnelEntry) []Session {
	sessions := make([]Session, 0, len(entry.sessions))
	for _, session := range entry.sessions {
		sessions = append(sessions, session)
	}
	sort.Slice(sessions, func(i, j int) bool {
		if sessions[i].Local != sessions[j].Local {
			return sessions[i].Local < sessions[j].Local
		}
		return sessions[i].Remote < sessions[j].Remote
	})
	return sessions
}

// removeTunnelLocked 摘除隧道占用并级联回收全部会话，同时写入本端编号墓碑。
// 调用方必须持有 r.mu。
func (r *TunnelRegistry) removeTunnelLocked(tunnelID uint16) {
	entry := r.tunnels[tunnelID]
	delete(r.tunnels, tunnelID)
	if owner, ok := r.remoteOwners[entry.remote]; ok && owner == tunnelID {
		delete(r.remoteOwners, entry.remote)
	}
	for sessionID := range entry.sessions {
		delete(entry.sessions, sessionID)
	}
	r.closedLocal[tunnelID] = struct{}{}
}

// lookupTunnelLocked 按本端编号解析隧道，并区分墓碑（已关闭）与未知编号。
// 调用方必须持有 r.mu。
func (r *TunnelRegistry) lookupTunnelLocked(tunnelID uint16) (*tunnelEntry, error) {
	if entry, ok := r.tunnels[tunnelID]; ok {
		return entry, nil
	}
	if _, closed := r.closedLocal[tunnelID]; closed {
		return nil, ErrTunnelClosed
	}
	return nil, ErrUnknownTunnel
}

// OpenTunnel 登记一条隧道控制连接。
func (r *TunnelRegistry) OpenTunnel(local, remote uint16, now time.Time) (Tunnel, error) {
	if local == 0 || remote == 0 {
		return Tunnel{}, ErrInvalidInput
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	// 墓碑编号在本次进程内（或恢复后的实例内）不得重新领取。
	if _, tombstoned := r.closedLocal[local]; tombstoned {
		return Tunnel{}, ErrIDNotReusable
	}
	// 同一本端编号尚未拆除。
	if _, exists := r.tunnels[local]; exists {
		return Tunnel{}, ErrTunnelConflict
	}
	// 同一对端编号已被另一条活动隧道持有。
	if owner, busy := r.remoteOwners[remote]; busy && owner != local {
		return Tunnel{}, ErrTunnelConflict
	}

	entry := &tunnelEntry{
		local:      local,
		remote:     remote,
		state:      tunnelStateSCCRQ,
		limit:      r.sessionLimit(),
		openedAt:   now,
		lastActive: now,
		sessions:   make(map[uint16]Session),
	}
	r.tunnels[local] = entry
	r.remoteOwners[remote] = local
	return tunnelViewLocked(entry), nil
}

// Advance 推进一次隧道协商步骤。
func (r *TunnelRegistry) Advance(tunnelID uint16) (Tunnel, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, err := r.lookupTunnelLocked(tunnelID)
	if err != nil {
		return Tunnel{}, err
	}

	switch entry.state {
	case tunnelStateSCCRQ:
		entry.state = tunnelStateSCCRP
	case tunnelStateSCCRP:
		entry.state = tunnelStateEstablished
	case tunnelStateEstablished:
		return Tunnel{}, ErrInvalidState
	default:
		return Tunnel{}, ErrInvalidState
	}
	return tunnelViewLocked(entry), nil
}

// OpenSession 在隧道内登记一条会话。
func (r *TunnelRegistry) OpenSession(tunnelID, local, remote uint16) (Session, error) {
	if local == 0 || remote == 0 {
		return Session{}, ErrInvalidInput
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	entry, ok := r.tunnels[tunnelID]
	if !ok {
		// 规则 4：隧道已经关闭（编号在墓碑中）时返回 ErrIDNotReusable。
		if _, closed := r.closedLocal[tunnelID]; closed {
			return Session{}, ErrIDNotReusable
		}
		return Session{}, ErrUnknownTunnel
	}
	if entry.state != tunnelStateEstablished {
		return Session{}, ErrTunnelNotEstablished
	}
	if remote > entry.limit {
		return Session{}, ErrSessionOwnerMismatch
	}
	if _, duplicated := entry.sessions[local]; duplicated {
		return Session{}, ErrSessionConflict
	}
	for _, existing := range entry.sessions {
		if existing.Remote == remote {
			return Session{}, ErrSessionConflict
		}
	}

	session := Session{
		Tunnel:  tunnelID,
		Local:   local,
		Remote:  remote,
		Created: time.Now(),
	}
	entry.sessions[local] = session
	return session, nil
}

// Keepalive 刷新隧道的最后活跃时间。
func (r *TunnelRegistry) Keepalive(tunnelID uint16, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, err := r.lookupTunnelLocked(tunnelID)
	if err != nil {
		return err
	}
	if entry.state != tunnelStateEstablished {
		return ErrTunnelNotEstablished
	}

	// 保活与超时共用 entry.lastActive 这一份时间，不另建时钟账本。
	entry.lastActive = now
	entry.keepalives++
	r.keepaliveTotal++
	return nil
}

// CloseSession 删除一条会话。
func (r *TunnelRegistry) CloseSession(tunnelID, sessionID uint16) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, err := r.lookupTunnelLocked(tunnelID)
	if err != nil {
		// 规则 9：对已关闭隧道调用 CloseSession 返回 ErrTunnelClosed。
		if errors.Is(err, ErrTunnelClosed) {
			return ErrTunnelClosed
		}
		return err
	}
	if _, ok := entry.sessions[sessionID]; !ok {
		return ErrUnknownSession
	}
	delete(entry.sessions, sessionID)
	return nil
}

// CloseTunnel 关闭隧道并级联回收会话。
func (r *TunnelRegistry) CloseTunnel(tunnelID uint16) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.tunnels[tunnelID]; !ok {
		if _, closed := r.closedLocal[tunnelID]; closed {
			return ErrTunnelClosed
		}
		return ErrUnknownTunnel
	}
	r.removeTunnelLocked(tunnelID)
	return nil
}

// Active 返回隧道当前的会话数。
func (r *TunnelRegistry) Active(tunnelID uint16) int {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, ok := r.tunnels[tunnelID]
	if !ok {
		return 0
	}
	return len(entry.sessions)
}

// Tunnel 按本端编号查询隧道。
func (r *TunnelRegistry) Tunnel(tunnelID uint16) (Tunnel, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, ok := r.tunnels[tunnelID]
	if !ok {
		return Tunnel{}, false
	}
	return tunnelViewLocked(entry), true
}

// Sessions 返回隧道内的会话列表。
func (r *TunnelRegistry) Sessions(tunnelID uint16) []Session {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, ok := r.tunnels[tunnelID]
	if !ok {
		return nil
	}
	return sessionsViewLocked(entry)
}

// Expire 关闭空闲超时的隧道。
func (r *TunnelRegistry) Expire(now time.Time) int {
	r.mu.Lock()
	defer r.mu.Unlock()

	expired := 0
	for tunnelID, entry := range r.tunnels {
		deadline := entry.lastActive.Add(r.cfg.IdleTimeout)
		if now.Before(deadline) {
			continue
		}
		r.removeTunnelLocked(tunnelID)
		r.expiredTotal++
		expired++
	}
	return expired
}

// Stats 返回隧道与会话计数。
func (r *TunnelRegistry) Stats() RegistryStats {
	r.mu.Lock()
	defer r.mu.Unlock()

	stats := RegistryStats{
		Tunnels:    len(r.tunnels),
		Closed:     len(r.closedLocal),
		Tombstones: len(r.closedLocal),
		Keepalives: r.keepaliveTotal,
		Expired:    r.expiredTotal,
	}
	for _, entry := range r.tunnels {
		stats.Sessions += len(entry.sessions)
		if entry.state == tunnelStateEstablished {
			stats.Established++
		}
	}
	return stats
}

// Snapshot 导出隧道、会话与已关闭编号。
func (r *TunnelRegistry) Snapshot() (RegistryState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	tunnels := make([]TunnelRecord, 0, len(r.tunnels))
	for _, entry := range r.tunnels {
		tunnels = append(tunnels, TunnelRecord{
			Local:        entry.local,
			Remote:       entry.remote,
			State:        entry.state,
			SessionLimit: entry.limit,
			OpenedAt:     entry.openedAt,
			LastActive:   entry.lastActive,
			Keepalives:   entry.keepalives,
			Sessions:     sessionsViewLocked(entry),
		})
	}
	sort.Slice(tunnels, func(i, j int) bool {
		return tunnels[i].Local < tunnels[j].Local
	})

	closedLocal := make([]uint16, 0, len(r.closedLocal))
	for tunnelID := range r.closedLocal {
		closedLocal = append(closedLocal, tunnelID)
	}
	sort.Slice(closedLocal, func(i, j int) bool {
		return closedLocal[i] < closedLocal[j]
	})

	return RegistryState{
		Version:     snapshotVersion,
		Config:      r.cfg,
		Tunnels:     tunnels,
		ClosedLocal: closedLocal,
		Keepalives:  r.keepaliveTotal,
		Expired:     r.expiredTotal,
	}, nil
}

// Restore 从快照恢复隧道与会话。
func (r *TunnelRegistry) Restore(state RegistryState) error {
	if state.Version != snapshotVersion {
		return ErrInvalidInput
	}
	if state.Config != r.cfg {
		return ErrInvalidInput
	}
	if state.Keepalives < 0 || state.Expired < 0 {
		return ErrInvalidInput
	}

	closedLocal := make(map[uint16]struct{}, len(state.ClosedLocal))
	for _, tunnelID := range state.ClosedLocal {
		if tunnelID == 0 {
			return ErrInvalidInput
		}
		if _, duplicated := closedLocal[tunnelID]; duplicated {
			return ErrInvalidInput
		}
		closedLocal[tunnelID] = struct{}{}
	}

	limit := r.sessionLimit()
	tunnels := make(map[uint16]*tunnelEntry, len(state.Tunnels))
	remoteOwners := make(map[uint16]uint16, len(state.Tunnels))

	for index := range state.Tunnels {
		record := state.Tunnels[index]
		if record.Local == 0 || record.Remote == 0 {
			return ErrInvalidInput
		}
		if _, duplicated := tunnels[record.Local]; duplicated {
			return ErrInvalidInput
		}
		if owner, busy := remoteOwners[record.Remote]; busy && owner != record.Local {
			return ErrInvalidInput
		}
		if _, tombstoned := closedLocal[record.Local]; tombstoned {
			return ErrInvalidInput
		}
		switch record.State {
		case tunnelStateSCCRQ, tunnelStateSCCRP, tunnelStateEstablished:
		default:
			return ErrInvalidInput
		}

		sessionLimit := record.SessionLimit
		if sessionLimit == 0 {
			sessionLimit = limit
		}
		sessions := make(map[uint16]Session, len(record.Sessions))
		remoteSessionIDs := make(map[uint16]struct{}, len(record.Sessions))
		for _, session := range record.Sessions {
			if session.Local == 0 || session.Remote == 0 {
				return ErrInvalidInput
			}
			if _, duplicated := sessions[session.Local]; duplicated {
				return ErrInvalidInput
			}
			if _, duplicated := remoteSessionIDs[session.Remote]; duplicated {
				return ErrInvalidInput
			}
			if session.Remote > sessionLimit {
				return ErrInvalidInput
			}
			session.Tunnel = record.Local
			sessions[session.Local] = session
			remoteSessionIDs[session.Remote] = struct{}{}
		}

		tunnels[record.Local] = &tunnelEntry{
			local:      record.Local,
			remote:     record.Remote,
			state:      record.State,
			limit:      sessionLimit,
			openedAt:   record.OpenedAt,
			lastActive: record.LastActive,
			keepalives: record.Keepalives,
			sessions:   sessions,
		}
		remoteOwners[record.Remote] = record.Local
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.tunnels = tunnels
	r.remoteOwners = remoteOwners
	r.closedLocal = closedLocal
	r.keepaliveTotal = state.Keepalives
	r.expiredTotal = state.Expired
	return nil
}
