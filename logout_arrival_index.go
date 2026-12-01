package task

import (
	"errors"
	"sort"
	"sync"
	"time"
)

var (
	// ErrInvalidInput 表示参数缺失或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDuplicateIssuer 表示发行方已经登记过。
	ErrDuplicateIssuer = errors.New("issuer exists")
	// ErrUnknownIssuer 表示发行方没有登记。
	ErrUnknownIssuer = errors.New("unknown issuer")
	// ErrSessionExists 表示会话标识已经存在。
	ErrSessionExists = errors.New("session exists")
	// ErrSessionLoggedOut 表示会话在建的时候就命中了墓碑，直接进入撤销态。
	ErrSessionLoggedOut = errors.New("session logged out")
)

// IssuerInfo 描述一个后通道登出发行方。
type IssuerInfo struct {
	Issuer       string
	RegisteredAt time.Time
}

// LogoutToken 是一条后通道登出令牌里与索引相关的字段。
type LogoutToken struct {
	Issuer   string
	JTI      string
	SID      string
	Sub      string
	IssuedAt time.Time
}

// ApplyResult 是一次登出落地的结论。
type ApplyResult struct {
	Applied         bool
	Replayed        bool
	RevokedSessions int
	Tombstones      []string
}

// SessionStatus 描述一个会话的当前状态。
type SessionStatus struct {
	SessionID string
	Issuer    string
	SID       string
	Subject   string
	State     string
	CreatedAt time.Time
	RevokedAt time.Time
}

// TombstoneInfo 描述一条墓碑。
type TombstoneInfo struct {
	Key        string
	JTI        string
	Issuer     string
	RecordedAt time.Time
	Hits       int
}

// AuditEntry 是一条落地的审计记录。
type AuditEntry struct {
	JTI             string
	Issuer          string
	SID             string
	Sub             string
	RecordedAt      time.Time
	Tombstones      []string
	RevokedSessions int
}

// ArrivalStats 汇总发行方、会话、墓碑与落地计数。
type ArrivalStats struct {
	Issuers    int
	Sessions   int
	Active     int
	Revoked    int
	Tombstones int
	Applied    int
	Replayed   int
}

// SessionRecord 是可持久化的会话记录。
type SessionRecord struct {
	SessionID string
	Issuer    string
	SID       string
	Subject   string
	Revoked   bool
	CreatedAt time.Time
	RevokedAt time.Time
}

// TombstoneRecord 是可持久化的墓碑记录。
type TombstoneRecord struct {
	Key        string
	JTI        string
	Issuer     string
	RecordedAt time.Time
	Hits       int
}

// ArrivalSnapshot 是发行方、会话、墓碑与审计的可持久化快照。
type ArrivalSnapshot struct {
	Version    int
	Retention  time.Duration
	Issuers    []IssuerInfo
	Sessions   map[string]SessionRecord
	Tombstones map[string]TombstoneRecord
	SeenJTI    []string
	Audit      []AuditEntry
	Applied    int
	Replayed   int
}

// LogoutArrival 用墓碑索引接住先于会话到达的登出请求。
type LogoutArrival struct {
	mu         sync.Mutex
	retention  time.Duration
	issuers    map[string]IssuerInfo
	sessions   map[string]*sessionState
	tombstones map[string]*TombstoneRecord
	seenJTI    map[string]struct{}
	audit      []AuditEntry
	applied    int
	replayed   int
}

type sessionState struct {
	record SessionRecord
}

const snapshotVersion = 1

const defaultRetention = 24 * time.Hour

// NewLogoutArrival 按墓碑保留窗口创建索引。
func NewLogoutArrival(retention time.Duration) *LogoutArrival {
	if retention <= 0 {
		retention = defaultRetention
	}
	return &LogoutArrival{
		retention:  retention,
		issuers:    make(map[string]IssuerInfo),
		sessions:   make(map[string]*sessionState),
		tombstones: make(map[string]*TombstoneRecord),
		seenJTI:    make(map[string]struct{}),
	}
}

// RegisterIssuer 登记一个登出发行方。
func (l *LogoutArrival) RegisterIssuer(issuer string, now time.Time) error {
	if issuer == "" {
		return ErrInvalidInput
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.issuers[issuer]; ok {
		return ErrDuplicateIssuer
	}
	l.issuers[issuer] = IssuerInfo{Issuer: issuer, RegisteredAt: now}
	return nil
}

// Issuer 查询发行方的登记信息。
func (l *LogoutArrival) Issuer(issuer string) (IssuerInfo, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	info, ok := l.issuers[issuer]
	return info, ok
}

func jtiKey(issuer, jti string) string {
	return issuer + "\x00" + jti
}

func tombstoneKeys(token LogoutToken) []string {
	keys := make([]string, 0, 2)
	if token.SID != "" {
		keys = append(keys, "sid:"+token.SID)
	}
	if token.Sub != "" {
		keys = append(keys, "sub:"+token.Sub)
	}
	return keys
}

// Apply 落地一条登出令牌。
func (l *LogoutArrival) Apply(token LogoutToken, now time.Time) (ApplyResult, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if _, ok := l.issuers[token.Issuer]; !ok {
		return ApplyResult{}, ErrUnknownIssuer
	}
	if token.JTI == "" || (token.SID == "" && token.Sub == "") {
		return ApplyResult{}, ErrInvalidInput
	}

	if _, ok := l.seenJTI[jtiKey(token.Issuer, token.JTI)]; ok {
		l.replayed++
		return ApplyResult{Applied: false, Replayed: true}, nil
	}
	l.seenJTI[jtiKey(token.Issuer, token.JTI)] = struct{}{}

	keys := tombstoneKeys(token)
	for _, key := range keys {
		if rec, ok := l.tombstones[key]; ok {
			rec.Hits++
			continue
		}
		l.tombstones[key] = &TombstoneRecord{
			Key:        key,
			JTI:        token.JTI,
			Issuer:     token.Issuer,
			RecordedAt: now,
			Hits:       1,
		}
	}

	revoked := 0
	for _, sess := range l.sessions {
		if sess.record.Revoked {
			continue
		}
		match := false
		if token.SID != "" {
			match = sess.record.SID == token.SID
		} else {
			match = sess.record.Subject == token.Sub
		}
		if !match {
			continue
		}
		sess.record.Revoked = true
		sess.record.RevokedAt = now
		revoked++
	}

	l.audit = append(l.audit, AuditEntry{
		JTI:             token.JTI,
		Issuer:          token.Issuer,
		SID:             token.SID,
		Sub:             token.Sub,
		RecordedAt:      now,
		Tombstones:      append([]string(nil), keys...),
		RevokedSessions: revoked,
	})
	l.applied++

	return ApplyResult{
		Applied:         true,
		Replayed:        false,
		RevokedSessions: revoked,
		Tombstones:      append([]string(nil), keys...),
	}, nil
}

// StartSession 建会话，并在建之前检查墓碑。
func (l *LogoutArrival) StartSession(sessionID, issuer, sid, subject string, now time.Time) error {
	if sessionID == "" || issuer == "" || sid == "" || subject == "" {
		return ErrInvalidInput
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	if _, ok := l.issuers[issuer]; !ok {
		return ErrUnknownIssuer
	}
	if _, ok := l.sessions[sessionID]; ok {
		return ErrSessionExists
	}

	record := SessionRecord{
		SessionID: sessionID,
		Issuer:    issuer,
		SID:       sid,
		Subject:   subject,
		CreatedAt: now,
	}

	_, sidHit := l.tombstones["sid:"+sid]
	_, subHit := l.tombstones["sub:"+subject]
	if sidHit || subHit {
		record.Revoked = true
		record.RevokedAt = now
		l.sessions[sessionID] = &sessionState{record: record}
		return ErrSessionLoggedOut
	}

	l.sessions[sessionID] = &sessionState{record: record}
	return nil
}

// SessionState 查询会话状态。
func (l *LogoutArrival) SessionState(sessionID string) (SessionStatus, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	sess, ok := l.sessions[sessionID]
	if !ok {
		return SessionStatus{}, false
	}
	state := "active"
	if sess.record.Revoked {
		state = "revoked"
	}
	return SessionStatus{
		SessionID: sess.record.SessionID,
		Issuer:    sess.record.Issuer,
		SID:       sess.record.SID,
		Subject:   sess.record.Subject,
		State:     state,
		CreatedAt: sess.record.CreatedAt,
		RevokedAt: sess.record.RevokedAt,
	}, true
}

// Tombstone 按墓碑键查询记录。
func (l *LogoutArrival) Tombstone(key string) (TombstoneInfo, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rec, ok := l.tombstones[key]
	if !ok {
		return TombstoneInfo{}, false
	}
	return TombstoneInfo{
		Key:        rec.Key,
		JTI:        rec.JTI,
		Issuer:     rec.Issuer,
		RecordedAt: rec.RecordedAt,
		Hits:       rec.Hits,
	}, true
}

// Prune 按保留窗口清理墓碑，返回清理数量。
func (l *LogoutArrival) Prune(now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	pruned := 0
	for key, rec := range l.tombstones {
		if rec.RecordedAt.After(now) {
			continue
		}
		if now.Sub(rec.RecordedAt) <= l.retention {
			continue
		}
		delete(l.tombstones, key)
		pruned++
	}
	return pruned
}

// Audit 返回审计记录。
func (l *LogoutArrival) Audit() []AuditEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]AuditEntry, len(l.audit))
	for i, entry := range l.audit {
		entry.Tombstones = append([]string(nil), entry.Tombstones...)
		out[i] = entry
	}
	return out
}

// Stats 返回发行方、会话、墓碑与落地计数。
func (l *LogoutArrival) Stats() ArrivalStats {
	l.mu.Lock()
	defer l.mu.Unlock()
	stats := ArrivalStats{
		Issuers:    len(l.issuers),
		Sessions:   len(l.sessions),
		Tombstones: len(l.tombstones),
		Applied:    l.applied,
		Replayed:   l.replayed,
	}
	for _, sess := range l.sessions {
		if sess.record.Revoked {
			stats.Revoked++
		} else {
			stats.Active++
		}
	}
	return stats
}

// Snapshot 导出索引状态。
func (l *LogoutArrival) Snapshot() ArrivalSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()

	issuers := make([]IssuerInfo, 0, len(l.issuers))
	for _, info := range l.issuers {
		issuers = append(issuers, info)
	}
	sort.Slice(issuers, func(i, j int) bool { return issuers[i].Issuer < issuers[j].Issuer })

	sessions := make(map[string]SessionRecord, len(l.sessions))
	for id, sess := range l.sessions {
		sessions[id] = sess.record
	}

	tombstones := make(map[string]TombstoneRecord, len(l.tombstones))
	for key, rec := range l.tombstones {
		tombstones[key] = *rec
	}

	seen := make([]string, 0, len(l.seenJTI))
	for key := range l.seenJTI {
		seen = append(seen, key)
	}
	sort.Strings(seen)

	audit := make([]AuditEntry, len(l.audit))
	for i, entry := range l.audit {
		entry.Tombstones = append([]string(nil), entry.Tombstones...)
		audit[i] = entry
	}

	return ArrivalSnapshot{
		Version:    snapshotVersion,
		Retention:  l.retention,
		Issuers:    issuers,
		Sessions:   sessions,
		Tombstones: tombstones,
		SeenJTI:    seen,
		Audit:      audit,
		Applied:    l.applied,
		Replayed:   l.replayed,
	}
}

// Restore 从快照恢复索引状态。
func (l *LogoutArrival) Restore(snap ArrivalSnapshot) error {
	if snap.Version != snapshotVersion || snap.Retention != l.retention {
		return ErrInvalidInput
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	l.issuers = make(map[string]IssuerInfo, len(snap.Issuers))
	for _, info := range snap.Issuers {
		l.issuers[info.Issuer] = info
	}

	l.sessions = make(map[string]*sessionState, len(snap.Sessions))
	for id, record := range snap.Sessions {
		rec := record
		l.sessions[id] = &sessionState{record: rec}
	}

	l.tombstones = make(map[string]*TombstoneRecord, len(snap.Tombstones))
	for key, record := range snap.Tombstones {
		rec := record
		l.tombstones[key] = &rec
	}

	l.seenJTI = make(map[string]struct{}, len(snap.SeenJTI))
	for _, key := range snap.SeenJTI {
		l.seenJTI[key] = struct{}{}
	}

	l.audit = make([]AuditEntry, len(snap.Audit))
	for i, entry := range snap.Audit {
		entry.Tombstones = append([]string(nil), entry.Tombstones...)
		l.audit[i] = entry
	}

	l.applied = snap.Applied
	l.replayed = snap.Replayed
	return nil
}

// Sessions 返回当前会话数量。
func (l *LogoutArrival) Sessions() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.sessions)
}
