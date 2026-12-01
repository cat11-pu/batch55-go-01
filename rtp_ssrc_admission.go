package task

import (
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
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

const (
	defaultTombstoneDuration = 30 * time.Second
	defaultSessionTimeout    = 60 * time.Second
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
	mu             sync.Mutex
	tombstoneFor   time.Duration
	sessionTimeout time.Duration
	sessions       map[string]*sessionRecord
	endpoints      map[string]string
	ssrcOwners     map[uint32]string
	tombstones     []TombstoneRecord
	stats          RTPStats
}

type sessionRecord struct {
	session    Session
	ssrcSet    map[uint32]struct{}
	payloadSet map[uint8]struct{}
}

// NewSsrcAdmission 按墓碑与超时策略创建账本。
func NewSsrcAdmission(cfg RTPConfig) *SsrcAdmission {
	if cfg.TombstoneFor <= 0 {
		cfg.TombstoneFor = defaultTombstoneDuration
	}
	if cfg.SessionTimeout <= 0 {
		cfg.SessionTimeout = defaultSessionTimeout
	}
	return &SsrcAdmission{
		tombstoneFor:   cfg.TombstoneFor,
		sessionTimeout: cfg.SessionTimeout,
		sessions:       make(map[string]*sessionRecord),
		endpoints:      make(map[string]string),
		ssrcOwners:     make(map[uint32]string),
	}
}

// Bind 在 PLAY 时登记会话、端点、SSRC 与载荷类型。
func (s *SsrcAdmission) Bind(sessionID, endpoint string, ssrcs []uint32, payloadTypes []uint8, now time.Time) error {
	if err := validateBindInput(sessionID, endpoint, ssrcs, payloadTypes); err != nil {
		s.mu.Lock()
		s.stats.BindRejected++
		s.mu.Unlock()
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.purgeTombstonesLocked(now)

	if _, exists := s.sessions[sessionID]; exists {
		s.stats.BindRejected++
		return fmt.Errorf("%w: session %q", ErrSessionExists, sessionID)
	}
	if owner, exists := s.endpoints[endpoint]; exists {
		s.stats.BindRejected++
		return fmt.Errorf("%w: endpoint %q is owned by session %q", ErrInvalidInput, endpoint, owner)
	}
	for _, ssrc := range ssrcs {
		if owner, exists := s.ssrcOwners[ssrc]; exists {
			s.stats.BindRejected++
			return fmt.Errorf("%w: ssrc %d is owned by session %q", ErrSsrcInUse, ssrc, owner)
		}
		for _, tombstone := range s.tombstones {
			if containsUint32(tombstone.SSRCs, ssrc) {
				s.stats.BindRejected++
				return fmt.Errorf("%w: ssrc %d is in tombstone of session %q", ErrSsrcInUse, ssrc, tombstone.Session)
			}
		}
	}

	storedSSRCs := cloneUint32s(ssrcs)
	storedPayloadTypes := cloneUint8s(payloadTypes)
	record := &sessionRecord{
		session: Session{
			ID:           sessionID,
			Endpoint:     endpoint,
			SSRCs:        storedSSRCs,
			PayloadTypes: storedPayloadTypes,
			LastSeen:     now,
		},
		ssrcSet:    makeUint32Set(storedSSRCs),
		payloadSet: makeUint8Set(storedPayloadTypes),
	}

	s.sessions[sessionID] = record
	s.endpoints[endpoint] = sessionID
	for _, ssrc := range storedSSRCs {
		s.ssrcOwners[ssrc] = sessionID
	}
	s.stats.Binds++
	return nil
}

// Revoke 注销会话并写入墓碑。
func (s *SsrcAdmission) Revoke(sessionID string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.purgeTombstonesLocked(now)
	record, exists := s.sessions[sessionID]
	if !exists {
		return fmt.Errorf("%w: session %q", ErrNoSession, sessionID)
	}

	session := record.session
	delete(s.sessions, sessionID)
	delete(s.endpoints, session.Endpoint)
	for _, ssrc := range session.SSRCs {
		delete(s.ssrcOwners, ssrc)
	}

	s.tombstones = append(s.tombstones, TombstoneRecord{
		Session:   session.ID,
		Endpoint:  session.Endpoint,
		SSRCs:     cloneUint32s(session.SSRCs),
		RevokedAt: now,
		ExpiresAt: now.Add(s.tombstoneFor),
	})
	s.stats.Revokes++
	return nil
}

// OnRTP 裁决一个到达的媒体包。
func (s *SsrcAdmission) OnRTP(packet RTPPacket, now time.Time) (RTPReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.stats.Rtps++
	s.purgeTombstonesLocked(now)

	report := RTPReport{
		Endpoint: packet.Endpoint,
		SSRC:     packet.SSRC,
	}

	if sessionID, exists := s.endpoints[packet.Endpoint]; exists {
		record := s.sessions[sessionID]
		session := record.session
		report.Session = session.ID

		if _, ok := record.ssrcSet[packet.SSRC]; !ok {
			s.stats.UnknownSsrc++
			report.Verdict = VerdictUnknownSsrc
			return report, nil
		}
		if _, ok := record.payloadSet[packet.PayloadType]; !ok {
			s.stats.PayloadRejected++
			report.Verdict = VerdictPayloadRejected
			return report, nil
		}

		record.session.LastSeen = now
		s.stats.Forwarded++
		report.Verdict = VerdictForwarded
		report.Forwarded = true
		return report, nil
	}

	if tombstone, exists := s.tombstoneForEndpointLocked(packet.Endpoint); exists {
		s.stats.Tombstoned++
		report.Session = tombstone.Session
		report.Verdict = VerdictTombstoned
		return report, nil
	}

	s.stats.SessionUnknown++
	report.Verdict = VerdictSessionUnknown
	return report, nil
}

// Lookup 返回活动会话的登记信息。
func (s *SsrcAdmission) Lookup(sessionID string) (Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, exists := s.sessions[sessionID]
	if !exists {
		return Session{}, false
	}
	return cloneSession(record.session), true
}

// Owner 返回某个 SSRC 的归属会话。
func (s *SsrcAdmission) Owner(ssrc uint32) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	owner, exists := s.ssrcOwners[ssrc]
	return owner, exists
}

// SetPayloadTypes 替换会话允许的载荷类型。
func (s *SsrcAdmission) SetPayloadTypes(sessionID string, types []uint8, now time.Time) error {
	if len(types) == 0 {
		return ErrInvalidInput
	}
	for _, payloadType := range types {
		if payloadType > 127 {
			return ErrInvalidInput
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.purgeTombstonesLocked(now)
	record, exists := s.sessions[sessionID]
	if !exists {
		return fmt.Errorf("%w: session %q", ErrNoSession, sessionID)
	}

	record.session.PayloadTypes = cloneUint8s(types)
	record.payloadSet = makeUint8Set(record.session.PayloadTypes)
	return nil
}

// Expire 回收空闲超时的会话并返回数量。
func (s *SsrcAdmission) Expire(now time.Time) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.purgeTombstonesLocked(now)
	expiredCount := 0

	for sessionID, record := range s.sessions {
		if now.Sub(record.session.LastSeen) <= s.sessionTimeout {
			continue
		}

		session := record.session
		delete(s.sessions, sessionID)
		delete(s.endpoints, session.Endpoint)
		for _, ssrc := range session.SSRCs {
			delete(s.ssrcOwners, ssrc)
		}

		s.tombstones = append(s.tombstones, TombstoneRecord{
			Session:   session.ID,
			Endpoint:  session.Endpoint,
			SSRCs:     cloneUint32s(session.SSRCs),
			RevokedAt: now,
			ExpiresAt: now.Add(s.tombstoneFor),
		})
		s.stats.Expired++
		expiredCount++
	}

	return expiredCount
}

// Tombstones 返回当前仍在有效期内的墓碑。
func (s *SsrcAdmission) Tombstones(now time.Time) []TombstoneRecord {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.purgeTombstonesLocked(now)
	result := make([]TombstoneRecord, 0, len(s.tombstones))
	for _, tombstone := range s.tombstones {
		result = append(result, cloneTombstone(tombstone))
	}
	sort.SliceStable(result, func(i, j int) bool {
		if !result[i].ExpiresAt.Equal(result[j].ExpiresAt) {
			return result[i].ExpiresAt.Before(result[j].ExpiresAt)
		}
		if result[i].Session != result[j].Session {
			return result[i].Session < result[j].Session
		}
		return result[i].Endpoint < result[j].Endpoint
	})
	return result
}

// Sessions 返回活动会话号。
func (s *SsrcAdmission) Sessions() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	result := make([]string, 0, len(s.sessions))
	for sessionID := range s.sessions {
		result = append(result, sessionID)
	}
	sort.Strings(result)
	return result
}

// Stats 返回累计计数。
func (s *SsrcAdmission) Stats() RTPStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

// Snapshot 导出媒体源账本。
func (s *SsrcAdmission) Snapshot() (RTPState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state := RTPState{
		Version: 1,
		Stats:   s.stats,
	}
	state.Sessions = make([]Session, 0, len(s.sessions))
	for _, record := range s.sessions {
		state.Sessions = append(state.Sessions, cloneSession(record.session))
	}
	sort.Slice(state.Sessions, func(i, j int) bool {
		return state.Sessions[i].ID < state.Sessions[j].ID
	})

	state.Tombstones = make([]TombstoneRecord, 0, len(s.tombstones))
	for _, tombstone := range s.tombstones {
		state.Tombstones = append(state.Tombstones, cloneTombstone(tombstone))
	}
	sort.SliceStable(state.Tombstones, func(i, j int) bool {
		if !state.Tombstones[i].ExpiresAt.Equal(state.Tombstones[j].ExpiresAt) {
			return state.Tombstones[i].ExpiresAt.Before(state.Tombstones[j].ExpiresAt)
		}
		if state.Tombstones[i].Session != state.Tombstones[j].Session {
			return state.Tombstones[i].Session < state.Tombstones[j].Session
		}
		return state.Tombstones[i].Endpoint < state.Tombstones[j].Endpoint
	})

	return state, nil
}

// Restore 从快照恢复媒体源账本。
func (s *SsrcAdmission) Restore(st RTPState) error {
	if st.Version != 1 {
		return fmt.Errorf("%w: %d", ErrStateVersion, st.Version)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	sessions := make(map[string]*sessionRecord, len(st.Sessions))
	endpoints := make(map[string]string, len(st.Sessions))
	ssrcOwners := make(map[uint32]string)
	tombstones := make([]TombstoneRecord, 0, len(st.Tombstones))
	tombstoneSSRCs := make(map[uint32]string)

	for _, restored := range st.Sessions {
		if err := validateBindInput(restored.ID, restored.Endpoint, restored.SSRCs, restored.PayloadTypes); err != nil {
			return ErrInvalidInput
		}
		if _, exists := sessions[restored.ID]; exists {
			return ErrInvalidInput
		}
		if _, exists := endpoints[restored.Endpoint]; exists {
			return ErrInvalidInput
		}
		for _, ssrc := range restored.SSRCs {
			if _, exists := ssrcOwners[ssrc]; exists {
				return ErrInvalidInput
			}
			if _, exists := tombstoneSSRCs[ssrc]; exists {
				return ErrInvalidInput
			}
		}

		storedSSRCs := cloneUint32s(restored.SSRCs)
		storedPayloadTypes := cloneUint8s(restored.PayloadTypes)
		sessions[restored.ID] = &sessionRecord{
			session: Session{
				ID:           restored.ID,
				Endpoint:     restored.Endpoint,
				SSRCs:        storedSSRCs,
				PayloadTypes: storedPayloadTypes,
				LastSeen:     restored.LastSeen,
			},
			ssrcSet:    makeUint32Set(storedSSRCs),
			payloadSet: makeUint8Set(storedPayloadTypes),
		}
		endpoints[restored.Endpoint] = restored.ID
		for _, ssrc := range storedSSRCs {
			ssrcOwners[ssrc] = restored.ID
		}
	}

	for _, restored := range st.Tombstones {
		if strings.TrimSpace(restored.Session) == "" {
			return ErrInvalidInput
		}
		if _, err := parseEndpoint(restored.Endpoint); err != nil {
			return ErrInvalidInput
		}
		if len(restored.SSRCs) == 0 || !uniqueNonZeroUint32(restored.SSRCs) {
			return ErrInvalidInput
		}
		for _, ssrc := range restored.SSRCs {
			if _, exists := ssrcOwners[ssrc]; exists {
				return ErrInvalidInput
			}
			if _, exists := tombstoneSSRCs[ssrc]; exists {
				return ErrInvalidInput
			}
			tombstoneSSRCs[ssrc] = restored.Session
		}
		tombstones = append(tombstones, cloneTombstone(restored))
	}

	s.sessions = sessions
	s.endpoints = endpoints
	s.ssrcOwners = ssrcOwners
	s.tombstones = tombstones
	s.stats = st.Stats
	return nil
}

func (s *SsrcAdmission) purgeTombstonesLocked(now time.Time) {
	if len(s.tombstones) == 0 {
		return
	}
	kept := make([]TombstoneRecord, 0, len(s.tombstones))
	for _, tombstone := range s.tombstones {
		if now.Before(tombstone.ExpiresAt) {
			kept = append(kept, tombstone)
		}
	}
	s.tombstones = kept
}

func (s *SsrcAdmission) tombstoneForEndpointLocked(endpoint string) (TombstoneRecord, bool) {
	for i := len(s.tombstones) - 1; i >= 0; i-- {
		if s.tombstones[i].Endpoint == endpoint {
			return s.tombstones[i], true
		}
	}
	return TombstoneRecord{}, false
}

func validateBindInput(sessionID, endpoint string, ssrcs []uint32, payloadTypes []uint8) error {
	if strings.TrimSpace(sessionID) == "" {
		return ErrInvalidInput
	}
	if _, err := parseEndpoint(endpoint); err != nil {
		return ErrInvalidInput
	}
	if len(ssrcs) == 0 || !uniqueNonZeroUint32(ssrcs) {
		return ErrInvalidInput
	}
	if len(payloadTypes) == 0 {
		return ErrInvalidInput
	}
	for _, payloadType := range payloadTypes {
		if payloadType > 127 {
			return ErrInvalidInput
		}
	}
	return nil
}

func parseEndpoint(endpoint string) (string, error) {
	host, portText, err := net.SplitHostPort(endpoint)
	if err != nil {
		return "", err
	}
	if host == "" || strings.TrimSpace(host) != host || strings.ContainsAny(host, " \t\r\n") {
		return "", ErrInvalidInput
	}
	if portText == "" || strings.TrimSpace(portText) != portText {
		return "", ErrInvalidInput
	}
	port, err := strconv.ParseUint(portText, 10, 16)
	if err != nil || port == 0 || port > 65535 {
		return "", ErrInvalidInput
	}
	return endpoint, nil
}

func uniqueNonZeroUint32(values []uint32) bool {
	seen := make(map[uint32]struct{}, len(values))
	for _, value := range values {
		if value == 0 {
			return false
		}
		if _, exists := seen[value]; exists {
			return false
		}
		seen[value] = struct{}{}
	}
	return true
}

func containsUint32(values []uint32, target uint32) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func makeUint32Set(values []uint32) map[uint32]struct{} {
	result := make(map[uint32]struct{}, len(values))
	for _, value := range values {
		result[value] = struct{}{}
	}
	return result
}

func makeUint8Set(values []uint8) map[uint8]struct{} {
	result := make(map[uint8]struct{}, len(values))
	for _, value := range values {
		result[value] = struct{}{}
	}
	return result
}

func cloneUint32s(values []uint32) []uint32 {
	if values == nil {
		return nil
	}
	result := make([]uint32, len(values))
	copy(result, values)
	return result
}

func cloneUint8s(values []uint8) []uint8 {
	if values == nil {
		return nil
	}
	result := make([]uint8, len(values))
	copy(result, values)
	return result
}

func cloneSession(session Session) Session {
	session.SSRCs = cloneUint32s(session.SSRCs)
	session.PayloadTypes = cloneUint8s(session.PayloadTypes)
	return session
}

func cloneTombstone(tombstone TombstoneRecord) TombstoneRecord {
	tombstone.SSRCs = cloneUint32s(tombstone.SSRCs)
	return tombstone
}
