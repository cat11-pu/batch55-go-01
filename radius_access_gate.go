package task

import (
	"bytes"
	"crypto/hmac"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"strconv"
	"sync"
)

var (
	// ErrInvalidInput 表示配置或登记参数不符合约定。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDuplicateUser 表示用户名已经登记过。
	ErrDuplicateUser = errors.New("user exists")
	// ErrUnknownUser 表示用户名没有登记。
	ErrUnknownUser = errors.New("user unknown")
	// ErrMalformedPacket 表示报文结构或长度不合法。
	ErrMalformedPacket = errors.New("malformed packet")
	// ErrMalformedPassword 表示 User-Password 的密文长度不合法。
	ErrMalformedPassword = errors.New("malformed password")
	// ErrBadMessageAuthenticator 表示 Message-Authenticator 校验失败。
	ErrBadMessageAuthenticator = errors.New("bad message authenticator")
	// ErrMissingMessageAuthenticator 表示带 EAP 的请求缺少报文鉴权属性。
	ErrMissingMessageAuthenticator = errors.New("missing message authenticator")
	// ErrMissingPassword 表示请求里没有 User-Password 属性。
	ErrMissingPassword = errors.New("missing password")
	// ErrMissingUserName 表示请求里没有 User-Name 属性。
	ErrMissingUserName = errors.New("missing user name")
	// ErrUnknownState 表示请求携带的 State 没有签发过。
	ErrUnknownState = errors.New("unknown state")
	// ErrStateReplayed 表示 State 已经被消费过。
	ErrStateReplayed = errors.New("state replayed")
	// ErrStateUserMismatch 表示 State 绑定的用户与本次请求不一致。
	ErrStateUserMismatch = errors.New("state user mismatch")
)

const (
	codeAccessAccept    = 2
	codeAccessReject    = 3
	codeAccessChallenge = 11

	attrUserName             = 1
	attrUserPassword         = 2
	attrReplyMessage         = 18
	attrState                = 24
	attrEAPMessage           = 79
	attrMessageAuthenticator = 80

	snapshotVersion = 1

	challengeReplyMessage = "challenge"
)

// GateConfig 保存接入服务使用的共享密钥。
type GateConfig struct {
	Secret []byte
}

// UserInfo 描述一个接入账户。
type UserInfo struct {
	UserName         string
	RequireChallenge bool
}

// RequestInfo 是 Access-Request 解析后的视图。
type RequestInfo struct {
	Code                    byte
	Identifier              byte
	Authenticator           [16]byte
	UserName                string
	State                   string
	HasPassword             bool
	HasState                bool
	HasEAP                  bool
	HasMessageAuthenticator bool
}

// GateResult 是一次接入仲裁的结果。
type GateResult struct {
	Code       int
	Identifier byte
	Response   []byte
	UserName   string
	State      string
	Stage      string
	Reason     string
	Cached     bool
}

// GateExplanation 是一次不回写状态的重放结论。
type GateExplanation struct {
	Stage          string
	Reason         string
	UserName       string
	State          string
	WouldChallenge bool
}

// GateStats 汇总账户、挑战与响应计数。
type GateStats struct {
	Users         int
	Challenges    int
	Accepted      int
	Rejected      int
	Retransmitted int
}

// UserRecord 是可持久化的账户记录。
type UserRecord struct {
	UserName         string
	Password         string
	RequireChallenge bool
}

// StateRecord 是可持久化的挑战状态。
type StateRecord struct {
	State    string
	UserName string
	Consumed bool
}

// GateSnapshot 是账户、挑战状态与计数器的可持久化快照。
type GateSnapshot struct {
	Version   int
	Users     map[string]UserRecord
	States    map[string]StateRecord
	NextState int
	Stats     GateStats
}

// RadiusAccessGate 处理 NAS 发来的 Access-Request。
type RadiusAccessGate struct {
	mu        sync.Mutex
	cfg       GateConfig
	users     map[string]UserRecord
	states    map[string]StateRecord
	nextState int
	stats     GateStats
	cache     map[[17]byte]GateResult
}

// NewRadiusAccessGate 按共享密钥创建接入服务。
func NewRadiusAccessGate(cfg GateConfig) *RadiusAccessGate {
	secret := make([]byte, len(cfg.Secret))
	copy(secret, cfg.Secret)
	return &RadiusAccessGate{
		cfg:       GateConfig{Secret: secret},
		users:     make(map[string]UserRecord),
		states:    make(map[string]StateRecord),
		nextState: 1,
		cache:     make(map[[17]byte]GateResult),
	}
}

// RegisterUser 登记一个接入账户。
func (g *RadiusAccessGate) RegisterUser(userName, password string, requireChallenge bool) error {
	if userName == "" || password == "" {
		return ErrInvalidInput
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.users[userName]; exists {
		return ErrDuplicateUser
	}
	g.users[userName] = UserRecord{
		UserName:         userName,
		Password:         password,
		RequireChallenge: requireChallenge,
	}
	g.stats.Users = len(g.users)
	return nil
}

// User 查询接入账户。
func (g *RadiusAccessGate) User(userName string) (UserInfo, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	record, ok := g.users[userName]
	if !ok {
		return UserInfo{}, false
	}
	return UserInfo{UserName: record.UserName, RequireChallenge: record.RequireChallenge}, true
}

// RemoveUser 删除接入账户。
func (g *RadiusAccessGate) RemoveUser(userName string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.users[userName]; !exists {
		return ErrUnknownUser
	}
	delete(g.users, userName)
	g.stats.Users = len(g.users)
	return nil
}

// parsedRequest 是报文解析后的内部视图，附带 Authenticate 需要的原始片段。
type parsedRequest struct {
	info       RequestInfo
	password   []byte
	maValuePos int
}

func parsePacket(packet []byte) (*parsedRequest, error) {
	if len(packet) < 20 {
		return nil, ErrMalformedPacket
	}
	if int(binary.BigEndian.Uint16(packet[2:4])) != len(packet) {
		return nil, ErrMalformedPacket
	}
	parsed := &parsedRequest{maValuePos: -1}
	parsed.info.Code = packet[0]
	parsed.info.Identifier = packet[1]
	copy(parsed.info.Authenticator[:], packet[4:20])
	for pos := 20; pos < len(packet); {
		if pos+2 > len(packet) {
			return nil, ErrMalformedPacket
		}
		typ := packet[pos]
		attrLen := int(packet[pos+1])
		if attrLen < 2 || pos+attrLen > len(packet) {
			return nil, ErrMalformedPacket
		}
		value := packet[pos+2 : pos+attrLen]
		switch typ {
		case attrUserName:
			if parsed.info.UserName == "" {
				parsed.info.UserName = string(value)
			}
		case attrUserPassword:
			if !parsed.info.HasPassword {
				parsed.info.HasPassword = true
				parsed.password = value
			}
		case attrState:
			if !parsed.info.HasState {
				parsed.info.HasState = true
				parsed.info.State = string(value)
			}
		case attrEAPMessage:
			parsed.info.HasEAP = true
		case attrMessageAuthenticator:
			if len(value) != 16 {
				return nil, ErrMalformedPacket
			}
			parsed.info.HasMessageAuthenticator = true
			if parsed.maValuePos < 0 {
				parsed.maValuePos = pos + 2
			}
		}
		pos += attrLen
	}
	return parsed, nil
}

// ParseRequest 解析 Access-Request 的结构与属性。
func (g *RadiusAccessGate) ParseRequest(packet []byte) (RequestInfo, error) {
	parsed, err := parsePacket(packet)
	if err != nil {
		return RequestInfo{}, err
	}
	return parsed.info, nil
}

// decodeUserPassword 按链式 MD5 还原 User-Password。
func decodeUserPassword(secret, requestAuthenticator, ciphertext []byte) (string, error) {
	if len(ciphertext) == 0 || len(ciphertext)%16 != 0 || len(ciphertext) > 128 {
		return "", ErrMalformedPassword
	}
	plain := make([]byte, 0, len(ciphertext))
	previous := requestAuthenticator
	for i := 0; i < len(ciphertext); i += 16 {
		hash := md5.New()
		hash.Write(secret)
		hash.Write(previous)
		sum := hash.Sum(nil)
		block := make([]byte, 16)
		for j := 0; j < 16; j++ {
			block[j] = ciphertext[i+j] ^ sum[j]
		}
		plain = append(plain, block...)
		previous = ciphertext[i : i+16]
	}
	return string(bytes.TrimRight(plain, "\x00")), nil
}

// verifyMessageAuthenticator 把属性值置零后对整包做 HMAC-MD5 比对。
func verifyMessageAuthenticator(packet, secret []byte, valuePos int) bool {
	zeroed := make([]byte, len(packet))
	copy(zeroed, packet)
	for i := 0; i < 16; i++ {
		zeroed[valuePos+i] = 0
	}
	mac := hmac.New(md5.New, secret)
	mac.Write(zeroed)
	return hmac.Equal(mac.Sum(nil), packet[valuePos:valuePos+16])
}

// evaluation 是一次仲裁的结论，commit 为 false 时不回写任何状态。
type evaluation struct {
	code           int
	stage          string
	reason         string
	state          string
	wouldChallenge bool
	err            error
	attrs          [][]byte
}

func (g *RadiusAccessGate) evaluate(packet []byte, parsed *parsedRequest, commit bool) evaluation {
	info := &parsed.info
	if info.HasEAP && !info.HasMessageAuthenticator {
		return evaluation{stage: "authenticator", reason: "missing-message-authenticator", err: ErrMissingMessageAuthenticator}
	}
	if info.HasMessageAuthenticator && !verifyMessageAuthenticator(packet, g.cfg.Secret, parsed.maValuePos) {
		return evaluation{stage: "authenticator", reason: "bad-message-authenticator", err: ErrBadMessageAuthenticator}
	}
	if info.UserName == "" {
		return evaluation{stage: "packet", reason: "missing-user-name", err: ErrMissingUserName}
	}
	if !info.HasPassword {
		return evaluation{stage: "password", reason: "missing-password", err: ErrMissingPassword}
	}
	password, err := decodeUserPassword(g.cfg.Secret, info.Authenticator[:], parsed.password)
	if err != nil {
		return evaluation{stage: "password", reason: "malformed-password", err: err}
	}
	user, ok := g.users[info.UserName]
	if !ok {
		return evaluation{code: codeAccessReject, stage: "password", reason: "unknown-user"}
	}
	if user.Password != password {
		return evaluation{code: codeAccessReject, stage: "password", reason: "bad-password"}
	}
	if info.HasState {
		record, ok := g.states[info.State]
		if !ok {
			return evaluation{stage: "state", reason: "unknown-state", err: ErrUnknownState}
		}
		if record.Consumed {
			return evaluation{stage: "state", reason: "state-replayed", err: ErrStateReplayed}
		}
		if record.UserName != info.UserName {
			return evaluation{stage: "state", reason: "state-user-mismatch", err: ErrStateUserMismatch}
		}
		if commit {
			record.Consumed = true
			g.states[info.State] = record
			g.stats.Accepted++
		}
		return evaluation{code: codeAccessAccept, stage: "ok", reason: "accepted", state: info.State}
	}
	if user.RequireChallenge {
		state := "S" + strconv.Itoa(g.nextState)
		if commit {
			g.states[state] = StateRecord{State: state, UserName: info.UserName}
			g.nextState++
			g.stats.Challenges++
		}
		return evaluation{
			code:           codeAccessChallenge,
			stage:          "ok",
			reason:         "challenge",
			state:          state,
			wouldChallenge: true,
			attrs: [][]byte{
				makeAttribute(attrReplyMessage, []byte(challengeReplyMessage)),
				makeAttribute(attrState, []byte(state)),
			},
		}
	}
	if commit {
		g.stats.Accepted++
	}
	return evaluation{code: codeAccessAccept, stage: "ok", reason: "accepted"}
}

func makeAttribute(typ byte, value []byte) []byte {
	out := []byte{typ, byte(2 + len(value))}
	return append(out, value...)
}

// buildResponse 组装响应并按 Code+Identifier+Length+Request Authenticator+属性+secret 计算响应认证符。
func (g *RadiusAccessGate) buildResponse(code, identifier byte, requestAuthenticator [16]byte, attrs ...[]byte) []byte {
	length := 20
	for _, attr := range attrs {
		length += len(attr)
	}
	out := make([]byte, length)
	out[0] = code
	out[1] = identifier
	binary.BigEndian.PutUint16(out[2:4], uint16(length))
	pos := 20
	for _, attr := range attrs {
		copy(out[pos:], attr)
		pos += len(attr)
	}
	hash := md5.New()
	hash.Write(out[0:4])
	hash.Write(requestAuthenticator[:])
	hash.Write(out[20:])
	hash.Write(g.cfg.Secret)
	copy(out[4:20], hash.Sum(nil))
	return out
}

func cacheKey(identifier byte, authenticator [16]byte) [17]byte {
	var key [17]byte
	key[0] = identifier
	copy(key[1:], authenticator[:])
	return key
}

// Authenticate 处理一条 Access-Request 并给出响应。
func (g *RadiusAccessGate) Authenticate(packet []byte) (GateResult, error) {
	parsed, err := parsePacket(packet)
	if err != nil {
		return GateResult{Stage: "packet", Reason: "malformed-packet"}, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	key := cacheKey(parsed.info.Identifier, parsed.info.Authenticator)
	if cached, ok := g.cache[key]; ok {
		g.stats.Retransmitted++
		result := cached
		result.Cached = true
		return result, nil
	}
	ev := g.evaluate(packet, parsed, true)
	result := GateResult{
		Code:       ev.code,
		Identifier: parsed.info.Identifier,
		UserName:   parsed.info.UserName,
		State:      ev.state,
		Stage:      ev.stage,
		Reason:     ev.reason,
	}
	if ev.err != nil {
		return result, ev.err
	}
	result.Response = g.buildResponse(byte(ev.code), parsed.info.Identifier, parsed.info.Authenticator, ev.attrs...)
	if ev.code == codeAccessReject {
		g.stats.Rejected++
	}
	g.cache[key] = result
	return result, nil
}

// Explain 重放一条 Access-Request，但不改变任何状态。
func (g *RadiusAccessGate) Explain(packet []byte) (GateExplanation, error) {
	parsed, err := parsePacket(packet)
	if err != nil {
		return GateExplanation{Stage: "packet", Reason: "malformed-packet"}, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	ev := g.evaluate(packet, parsed, false)
	return GateExplanation{
		Stage:          ev.stage,
		Reason:         ev.reason,
		UserName:       parsed.info.UserName,
		State:          ev.state,
		WouldChallenge: ev.wouldChallenge,
	}, ev.err
}

// Stats 返回账户、挑战与响应计数。
func (g *RadiusAccessGate) Stats() GateStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stats
}

// ActiveStates 返回尚未消费的挑战状态数量。
func (g *RadiusAccessGate) ActiveStates() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	active := 0
	for _, record := range g.states {
		if !record.Consumed {
			active++
		}
	}
	return active
}

// Snapshot 导出账户、挑战状态与计数器。
func (g *RadiusAccessGate) Snapshot() GateSnapshot {
	g.mu.Lock()
	defer g.mu.Unlock()
	users := make(map[string]UserRecord, len(g.users))
	for name, record := range g.users {
		users[name] = record
	}
	states := make(map[string]StateRecord, len(g.states))
	for state, record := range g.states {
		states[state] = record
	}
	return GateSnapshot{
		Version:   snapshotVersion,
		Users:     users,
		States:    states,
		NextState: g.nextState,
		Stats:     g.stats,
	}
}

// Restore 从快照恢复账户、挑战状态与计数器。
func (g *RadiusAccessGate) Restore(snap GateSnapshot) error {
	if snap.Version != snapshotVersion {
		return ErrInvalidInput
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	users := make(map[string]UserRecord, len(snap.Users))
	for name, record := range snap.Users {
		users[name] = record
	}
	states := make(map[string]StateRecord, len(snap.States))
	for state, record := range snap.States {
		states[state] = record
	}
	nextState := snap.NextState
	if nextState < 1 {
		nextState = 1
	}
	g.users = users
	g.states = states
	g.nextState = nextState
	g.stats = snap.Stats
	g.stats.Users = len(users)
	g.cache = make(map[[17]byte]GateResult)
	return nil
}
