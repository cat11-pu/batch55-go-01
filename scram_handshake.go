package task

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

var (
	// ErrInvalidInput 表示参数缺失或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownUser 表示账户还没有配置口令。
	ErrUnknownUser = errors.New("unknown user")
	// ErrClientFirstInvalid 表示 client-first 消息格式不符合约定。
	ErrClientFirstInvalid = errors.New("client first invalid")
	// ErrUnknownSession 表示会话标识不存在。
	ErrUnknownSession = errors.New("unknown session")
	// ErrSessionClosed 表示会话已经终结，不能再提交消息。
	ErrSessionClosed = errors.New("session closed")
	// ErrSessionExpired 表示会话超过存活时间。
	ErrSessionExpired = errors.New("session expired")
	// ErrClientFinalInvalid 表示 client-final 消息格式不符合约定。
	ErrClientFinalInvalid = errors.New("client final invalid")
	// ErrNonceMismatch 表示 client-final 里的 nonce 不是服务端 nonce 的延伸。
	ErrNonceMismatch = errors.New("nonce mismatch")
	// ErrChannelBindingMismatch 表示 client-final 的通道绑定声明与会话协商不符。
	ErrChannelBindingMismatch = errors.New("channel binding mismatch")
	// ErrProofInvalid 表示 client proof 校验没有通过。
	ErrProofInvalid = errors.New("proof invalid")
)

const (
	stateStarted    = "started"
	stateFinished   = "finished"
	stateAborted    = "aborted"
	stateTerminated = "terminated"

	reasonNone     = ""
	reasonExpired  = "expired"
	reasonRejected = "rejected"

	channelBindingNone      = "none"
	channelBindingTLSUnique = "tls-unique"
)

// ScramConfig 保存握手实例的迭代数、会话存活时间与时钟。
type ScramConfig struct {
	Iterations     int
	SessionTTL     time.Duration
	ChannelBinding string
	Now            func() time.Time
}

// ScramOffer 是 Start 返回给客户端的服务端首包。
type ScramOffer struct {
	SessionID   string
	User        string
	ServerNonce string
	Salt        string
	Iterations  int
}

// ScramFinish 是 Continue 校验通过后返回的服务端签名。
type ScramFinish struct {
	SessionID       string
	User            string
	ServerSignature string
}

// SessionInfo 描述一条握手会话的当前状态。
type SessionInfo struct {
	ID          string
	User        string
	ClientNonce string
	ServerNonce string
	State       string
	CreatedAt   time.Time
	ExpiresAt   time.Time
}

// ScramStats 汇总会话计数。
type ScramStats struct {
	Created  int
	Finished int
	Aborted  int
	Rejected int
	Active   int
}

// UserRecord 是账户口令派生出的可持久化材料。
type UserRecord struct {
	Salt       string
	Iterations int
	StoredKey  string
	ServerKey  string
}

// SessionRecord 是一条可持久化的会话记录。
type SessionRecord struct {
	ID          string
	User        string
	ClientNonce string
	ServerNonce string
	ClientFirst string
	State       string
	CreatedAt   time.Time
	ExpiresAt   time.Time
}

// ScramSnapshot 是账户材料与会话表的可持久化快照。
type ScramSnapshot struct {
	Version  int
	Users    map[string]UserRecord
	Sessions map[string]SessionRecord
}

type scramSession struct {
	record         SessionRecord
	user           UserRecord
	channelBinding string
	terminalReason string
	expiryReported bool
}

// ScramHandshake 承载 SCRAM-SHA-256 的服务端会话表。
type ScramHandshake struct {
	mu       sync.RWMutex
	cfg      ScramConfig
	users    map[string]UserRecord
	sessions map[string]*scramSession
	stats    ScramStats
}

// NewScramHandshake 按实例配置创建握手服务。
func NewScramHandshake(cfg ScramConfig) *ScramHandshake {
	cfg = normalizeConfig(cfg)
	return &ScramHandshake{
		cfg:      cfg,
		users:    make(map[string]UserRecord),
		sessions: make(map[string]*scramSession),
	}
}

// SetPassword 为账户登记口令派生的材料。
func (h *ScramHandshake) SetPassword(user, password string) error {
	if user == "" || password == "" {
		return ErrInvalidInput
	}

	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}

	saltedPassword := pbkdf2SHA256([]byte(password), salt, h.cfg.Iterations, sha256.Size)
	clientKey := hmacSHA256(saltedPassword, "Client Key")
	storedKey := sha256.Sum256(clientKey)
	serverKey := hmacSHA256(saltedPassword, "Server Key")

	record := UserRecord{
		Salt:       base64.StdEncoding.EncodeToString(salt),
		Iterations: h.cfg.Iterations,
		StoredKey:  base64.StdEncoding.EncodeToString(storedKey[:]),
		ServerKey:  base64.StdEncoding.EncodeToString(serverKey),
	}

	h.mu.Lock()
	h.users[user] = record
	h.mu.Unlock()
	return nil
}

// SetChannelBinding 设置会话协商的通道绑定模式。
func (h *ScramHandshake) SetChannelBinding(mode string) error {
	if mode != channelBindingNone && mode != channelBindingTLSUnique {
		return ErrInvalidInput
	}

	h.mu.Lock()
	h.cfg.ChannelBinding = mode
	h.mu.Unlock()
	return nil
}

// Start 处理 client-first 并返回服务端首包。
func (h *ScramHandshake) Start(user, clientFirst string) (ScramOffer, error) {
	_, messageUser, clientNonce, ok := parseClientFirst(clientFirst)
	if !ok || user == "" || messageUser != user {
		return ScramOffer{}, ErrClientFirstInvalid
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	userRecord, ok := h.users[user]
	if !ok {
		return ScramOffer{}, ErrUnknownUser
	}

	sessionID, err := h.uniqueSessionIDLocked()
	if err != nil {
		return ScramOffer{}, err
	}
	nonceSuffix, err := randomToken(18)
	if err != nil {
		return ScramOffer{}, err
	}

	now := h.cfg.Now()
	session := &scramSession{
		record: SessionRecord{
			ID:          sessionID,
			User:        user,
			ClientNonce: clientNonce,
			ServerNonce: clientNonce + nonceSuffix,
			ClientFirst: clientFirst,
			State:       stateStarted,
			CreatedAt:   now,
			ExpiresAt:   now.Add(h.cfg.SessionTTL),
		},
		user:           userRecord,
		channelBinding: h.cfg.ChannelBinding,
		terminalReason: reasonNone,
	}
	h.sessions[sessionID] = session
	h.stats.Created++

	return ScramOffer{
		SessionID:   sessionID,
		User:        user,
		ServerNonce: session.record.ServerNonce,
		Salt:        userRecord.Salt,
		Iterations:  userRecord.Iterations,
	}, nil
}

// Continue 处理 client-final 并返回服务端签名。
func (h *ScramHandshake) Continue(sessionID, clientFinal string) (ScramFinish, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	session, ok := h.sessions[sessionID]
	if !ok {
		return ScramFinish{}, ErrUnknownSession
	}

	if session.record.State != stateStarted {
		if session.terminalReason == reasonExpired && !session.expiryReported {
			session.expiryReported = true
			return ScramFinish{}, ErrSessionExpired
		}
		return ScramFinish{}, ErrSessionClosed
	}

	now := h.cfg.Now()
	if !now.Before(session.record.ExpiresAt) {
		h.terminateLocked(session, reasonExpired)
		session.expiryReported = true
		h.stats.Rejected++
		return ScramFinish{}, ErrSessionExpired
	}

	final, ok := parseClientFinal(clientFinal)
	if !ok {
		h.rejectLocked(session)
		return ScramFinish{}, ErrClientFinalInvalid
	}

	proof, err := decodeBase64(final.proof)
	if err != nil || len(proof) != sha256.Size {
		h.rejectLocked(session)
		return ScramFinish{}, ErrClientFinalInvalid
	}

	binding, ok := gs2ChannelBinding(final.channelBinding)
	if !ok {
		h.rejectLocked(session)
		return ScramFinish{}, ErrClientFinalInvalid
	}
	if binding != session.channelBinding {
		h.rejectLocked(session)
		return ScramFinish{}, ErrChannelBindingMismatch
	}

	if !strings.HasPrefix(final.nonce, session.record.ServerNonce) {
		h.rejectLocked(session)
		return ScramFinish{}, ErrNonceMismatch
	}

	firstBare := strings.TrimPrefix(session.record.ClientFirst, "n,,")
	serverFirst := fmt.Sprintf(
		"r=%s,s=%s,i=%d",
		session.record.ServerNonce,
		session.user.Salt,
		session.user.Iterations,
	)
	authMessage := firstBare + "," + serverFirst + "," + final.withoutProof

	serverSignature, ok := verifyClientProof(session.user, authMessage, proof)
	if !ok {
		h.rejectLocked(session)
		return ScramFinish{}, ErrProofInvalid
	}

	session.record.State = stateFinished
	h.stats.Finished++
	return ScramFinish{
		SessionID:       session.record.ID,
		User:            session.record.User,
		ServerSignature: base64.StdEncoding.EncodeToString(serverSignature),
	}, nil
}

// Abort 主动终止一条尚未完成的会话。
func (h *ScramHandshake) Abort(sessionID string) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	session, ok := h.sessions[sessionID]
	if !ok {
		return ErrUnknownSession
	}
	if session.record.State != stateStarted {
		if session.terminalReason == reasonExpired && !session.expiryReported {
			session.expiryReported = true
			return ErrSessionExpired
		}
		return ErrSessionClosed
	}

	if !h.cfg.Now().Before(session.record.ExpiresAt) {
		h.terminateLocked(session, reasonExpired)
		session.expiryReported = true
		h.stats.Rejected++
		return ErrSessionExpired
	}

	session.record.State = stateAborted
	h.stats.Aborted++
	return nil
}

// SessionState 查询一条会话的当前状态。
func (h *ScramHandshake) SessionState(sessionID string) (SessionInfo, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	session, ok := h.sessions[sessionID]
	if !ok {
		return SessionInfo{}, false
	}
	return sessionInfo(session.record), true
}

// SessionCount 返回仍处于 started 状态的会话数量。
func (h *ScramHandshake) SessionCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()

	count := 0
	for _, session := range h.sessions {
		if session.record.State == stateStarted {
			count++
		}
	}
	return count
}

// Sweep 清理超过存活时间的会话并返回清理数量。
func (h *ScramHandshake) Sweep() int {
	h.mu.Lock()
	defer h.mu.Unlock()

	now := h.cfg.Now()
	count := 0
	for _, session := range h.sessions {
		if session.record.State != stateStarted || now.Before(session.record.ExpiresAt) {
			continue
		}
		h.terminateLocked(session, reasonExpired)
		h.stats.Rejected++
		count++
	}
	return count
}

// Stats 返回会话计数。
func (h *ScramHandshake) Stats() ScramStats {
	h.mu.RLock()
	defer h.mu.RUnlock()

	stats := h.stats
	for _, session := range h.sessions {
		if session.record.State == stateStarted {
			stats.Active++
		}
	}
	return stats
}

// Snapshot 导出账户材料与会话表。
func (h *ScramHandshake) Snapshot() ScramSnapshot {
	h.mu.RLock()
	defer h.mu.RUnlock()

	users := make(map[string]UserRecord, len(h.users))
	for user, record := range h.users {
		users[user] = record
	}
	sessions := make(map[string]SessionRecord, len(h.sessions))
	for id, session := range h.sessions {
		sessions[id] = session.record
	}
	return ScramSnapshot{
		Version:  1,
		Users:    users,
		Sessions: sessions,
	}
}

// Restore 从快照恢复账户材料与会话表。
func (h *ScramHandshake) Restore(snap ScramSnapshot) error {
	if snap.Version != 1 {
		return ErrInvalidInput
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	users := make(map[string]UserRecord, len(snap.Users))
	for user, record := range snap.Users {
		users[user] = record
	}

	sessions := make(map[string]*scramSession, len(snap.Sessions))
	restoredStats := ScramStats{}
	for id, record := range snap.Sessions {
		if record.ID == "" {
			record.ID = id
		}
		if existing, ok := h.sessions[id]; ok &&
			existing.record.State != stateStarted &&
			record.State == stateStarted {
			sessions[id] = existing
			continue
		}
		sessions[id] = &scramSession{
			record:         record,
			user:           users[record.User],
			channelBinding: h.cfg.ChannelBinding,
			terminalReason: reasonNone,
		}
	}
	restoredStats.Created = len(sessions)
	for _, session := range sessions {
		switch session.record.State {
		case stateFinished:
			restoredStats.Finished++
		case stateAborted:
			restoredStats.Aborted++
		case stateTerminated:
			restoredStats.Rejected++
		}
	}

	h.users = users
	h.sessions = sessions
	h.stats = restoredStats
	return nil
}

func normalizeConfig(cfg ScramConfig) ScramConfig {
	if cfg.Iterations <= 0 {
		cfg.Iterations = 4096
	}
	if cfg.SessionTTL <= 0 {
		cfg.SessionTTL = 5 * time.Minute
	}
	if cfg.ChannelBinding != channelBindingTLSUnique {
		cfg.ChannelBinding = channelBindingNone
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return cfg
}

func parseClientFirst(clientFirst string) (bare, user, nonce string, ok bool) {
	const prefix = "n,,"
	if !strings.HasPrefix(clientFirst, prefix) {
		return "", "", "", false
	}
	bare = clientFirst[len(prefix):]
	if bare == "" {
		return "", "", "", false
	}

	hasUser := false
	hasNonce := false
	for _, field := range strings.Split(bare, ",") {
		equal := strings.IndexByte(field, '=')
		if equal <= 0 {
			return "", "", "", false
		}
		key, value := field[:equal], field[equal+1:]
		switch key {
		case "n":
			if hasUser {
				return "", "", "", false
			}
			hasUser = true
			user = value
		case "r":
			if hasNonce {
				return "", "", "", false
			}
			hasNonce = true
			nonce = value
		case "m":
			return "", "", "", false
		}
	}
	if !hasUser || !hasNonce || user == "" || nonce == "" {
		return "", "", "", false
	}
	return bare, user, nonce, true
}

type clientFinalFields struct {
	channelBinding string
	nonce          string
	proof          string
	withoutProof   string
}

func parseClientFinal(clientFinal string) (clientFinalFields, bool) {
	var result clientFinalFields
	hasC := false
	hasR := false
	hasP := false
	withoutProof := make([]string, 0)

	for _, field := range strings.Split(clientFinal, ",") {
		equal := strings.IndexByte(field, '=')
		if equal <= 0 {
			return clientFinalFields{}, false
		}
		key, value := field[:equal], field[equal+1:]
		switch key {
		case "c":
			if hasC {
				return clientFinalFields{}, false
			}
			hasC = true
			result.channelBinding = value
			withoutProof = append(withoutProof, field)
		case "r":
			if hasR {
				return clientFinalFields{}, false
			}
			hasR = true
			result.nonce = value
			withoutProof = append(withoutProof, field)
		case "p":
			if hasP {
				return clientFinalFields{}, false
			}
			hasP = true
			result.proof = value
		default:
			withoutProof = append(withoutProof, field)
		}
	}
	if !hasC || !hasR || !hasP {
		return clientFinalFields{}, false
	}
	result.withoutProof = strings.Join(withoutProof, ",")
	return result, true
}

func gs2ChannelBinding(encoded string) (string, bool) {
	header, err := decodeBase64(encoded)
	if err != nil {
		return "", false
	}
	switch value := string(header); {
	case value == "n,,":
		return channelBindingNone, true
	case value == "p=tls-unique", strings.HasPrefix(value, "p=tls-unique,"):
		return channelBindingTLSUnique, true
	default:
		return "", false
	}
}

func (h *ScramHandshake) uniqueSessionIDLocked() (string, error) {
	for {
		id, err := randomToken(24)
		if err != nil {
			return "", err
		}
		if _, exists := h.sessions[id]; !exists {
			return id, nil
		}
	}
}

func (h *ScramHandshake) rejectLocked(session *scramSession) {
	h.terminateLocked(session, reasonRejected)
	h.stats.Rejected++
}

func (h *ScramHandshake) terminateLocked(session *scramSession, reason string) {
	if session.record.State != stateStarted {
		return
	}
	session.record.State = stateTerminated
	session.terminalReason = reason
}

func sessionInfo(record SessionRecord) SessionInfo {
	return SessionInfo{
		ID:          record.ID,
		User:        record.User,
		ClientNonce: record.ClientNonce,
		ServerNonce: record.ServerNonce,
		State:       record.State,
		CreatedAt:   record.CreatedAt,
		ExpiresAt:   record.ExpiresAt,
	}
}

func verifyClientProof(record UserRecord, authMessage string, proof []byte) ([]byte, bool) {
	storedKey, err := decodeBase64(record.StoredKey)
	if err != nil || len(storedKey) != sha256.Size {
		return nil, false
	}
	serverKey, err := decodeBase64(record.ServerKey)
	if err != nil || len(serverKey) != sha256.Size {
		return nil, false
	}

	clientSignature := hmacSHA256(storedKey, authMessage)
	if len(proof) != len(clientSignature) {
		return nil, false
	}
	clientKey := make([]byte, len(clientSignature))
	for i := range clientKey {
		clientKey[i] = proof[i] ^ clientSignature[i]
	}
	candidateStoredKey := sha256.Sum256(clientKey)
	if !hmac.Equal(candidateStoredKey[:], storedKey) {
		return nil, false
	}
	return hmacSHA256(serverKey, authMessage), true
}

func hmacSHA256(key []byte, message string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(message))
	return mac.Sum(nil)
}

func decodeBase64(value string) ([]byte, error) {
	decoded, err := base64.StdEncoding.DecodeString(value)
	if err == nil {
		return decoded, nil
	}
	return base64.RawStdEncoding.DecodeString(value)
}

func randomToken(size int) (string, error) {
	raw := make([]byte, size)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func pbkdf2SHA256(password, salt []byte, iterations, keyLen int) []byte {
	const hashLen = sha256.Size
	blocks := (keyLen + hashLen - 1) / hashLen
	output := make([]byte, 0, blocks*hashLen)
	prf := hmac.New(sha256.New, password)

	for block := 1; block <= blocks; block++ {
		prf.Reset()
		_, _ = prf.Write(salt)
		var index [4]byte
		binary.BigEndian.PutUint32(index[:], uint32(block))
		_, _ = prf.Write(index[:])
		u := prf.Sum(nil)
		acc := append([]byte(nil), u...)

		for round := 1; round < iterations; round++ {
			prf.Reset()
			_, _ = prf.Write(u)
			u = prf.Sum(nil)
			for i := range acc {
				acc[i] ^= u[i]
			}
		}
		output = append(output, acc...)
	}
	return output[:keyLen]
}
