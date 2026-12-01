package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示会话、端点、SSRC 或载荷类型不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrSessionExists 表示同一会话号已经登记。
	ErrSessionExists = errors.New("session already registered")
	// ErrSsrcInUse 表示 SSRC 已被其他活动会话或墓碑占用。
	ErrSsrcInUse = errors.New("ssrc in use")
	// ErrNoSession 表示活动会话不存在。
	ErrNoSession = errors.New("no session")
	// ErrStateVersion 表示快照版本不受支持。
	ErrStateVersion = errors.New("unsupported state version")
)

// 媒体包裁决的分类。
const (
	VerdictForwarded       = "forwarded"
	VerdictUnknownSsrc     = "unknown_ssrc"
	VerdictPayloadRejected = "payload_rejected"
	VerdictTombstoned      = "tombstoned"
	VerdictSessionUnknown  = "session_unknown"
)

// RTPConfig 是墓碑时长与会话空闲超时。
type RTPConfig struct {
	TombstoneFor   time.Duration
	SessionTimeout time.Duration
}

// RTPPacket 是一个待裁决的媒体包。
type RTPPacket struct {
	Endpoint    string
	SSRC        uint32
	PayloadType uint8
}

// RTPReport 是一次媒体包裁决的结论。
type RTPReport struct {
	Verdict   string
	Session   string
	Endpoint  string
	SSRC      uint32
	Forwarded bool
}

// Session 是一路媒体源的登记信息。
type Session struct {
	ID           string
	Endpoint     string
	SSRCs        []uint32
	PayloadTypes []uint8
	LastSeen     time.Time
}

// TombstoneRecord 是会话注销后的冷却记录。
type TombstoneRecord struct {
	Session   string
	Endpoint  string
	SSRCs     []uint32
	RevokedAt time.Time
	ExpiresAt time.Time
}

// RTPStats 汇总媒体源账本计数。
type RTPStats struct {
	Binds           int
	BindRejected    int
	Rtps            int
	Forwarded       int
	UnknownSsrc     int
	PayloadRejected int
	Tombstoned      int
	SessionUnknown  int
	Revokes         int
	Expired         int
}

// RTPState 是可导出的媒体源账本状态。
type RTPState struct {
	Version    int
	Sessions   []Session
	Tombstones []TombstoneRecord
	Stats      RTPStats
}

// SsrcAdmission 负责媒体源登记与 RTP 准入。
type SsrcAdmission struct {
	cfg RTPConfig
}

// NewSsrcAdmission 按墓碑与超时策略创建账本。
func NewSsrcAdmission(cfg RTPConfig) *SsrcAdmission {
	return &SsrcAdmission{cfg: cfg}
}

// Bind 在 PLAY 时登记会话、端点、SSRC 与载荷类型。
func (s *SsrcAdmission) Bind(sessionID, endpoint string, ssrcs []uint32, payloadTypes []uint8, now time.Time) error {
	return errNotImplemented
}

// Revoke 注销会话并写入墓碑。
func (s *SsrcAdmission) Revoke(sessionID string, now time.Time) error {
	return errNotImplemented
}

// OnRTP 裁决一个到达的媒体包。
func (s *SsrcAdmission) OnRTP(packet RTPPacket, now time.Time) (RTPReport, error) {
	return RTPReport{}, errNotImplemented
}

// Lookup 返回活动会话的登记信息。
func (s *SsrcAdmission) Lookup(sessionID string) (Session, bool) {
	return Session{}, false
}

// Owner 返回某个 SSRC 的归属会话。
func (s *SsrcAdmission) Owner(ssrc uint32) (string, bool) {
	return "", false
}

// SetPayloadTypes 替换会话允许的载荷类型。
func (s *SsrcAdmission) SetPayloadTypes(sessionID string, types []uint8, now time.Time) error {
	return errNotImplemented
}

// Expire 回收空闲超时的会话并返回数量。
func (s *SsrcAdmission) Expire(now time.Time) int {
	return 0
}

// Tombstones 返回当前仍在有效期内的墓碑。
func (s *SsrcAdmission) Tombstones(now time.Time) []TombstoneRecord {
	return nil
}

// Sessions 返回活动会话号。
func (s *SsrcAdmission) Sessions() []string {
	return nil
}

// Stats 返回累计计数。
func (s *SsrcAdmission) Stats() RTPStats {
	return RTPStats{}
}

// Snapshot 导出媒体源账本。
func (s *SsrcAdmission) Snapshot() (RTPState, error) {
	return RTPState{}, errNotImplemented
}

// Restore 从快照恢复媒体源账本。
func (s *SsrcAdmission) Restore(st RTPState) error {
	return errNotImplemented
}
