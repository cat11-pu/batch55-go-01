package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
	cfg GateConfig
}

// NewRadiusAccessGate 按共享密钥创建接入服务。
func NewRadiusAccessGate(cfg GateConfig) *RadiusAccessGate {
	return &RadiusAccessGate{cfg: cfg}
}

// RegisterUser 登记一个接入账户。
func (g *RadiusAccessGate) RegisterUser(userName, password string, requireChallenge bool) error {
	return errNotImplemented
}

// User 查询接入账户。
func (g *RadiusAccessGate) User(userName string) (UserInfo, bool) {
	return UserInfo{}, false
}

// RemoveUser 删除接入账户。
func (g *RadiusAccessGate) RemoveUser(userName string) error {
	return errNotImplemented
}

// ParseRequest 解析 Access-Request 的结构与属性。
func (g *RadiusAccessGate) ParseRequest(packet []byte) (RequestInfo, error) {
	return RequestInfo{}, errNotImplemented
}

// Authenticate 处理一条 Access-Request 并给出响应。
func (g *RadiusAccessGate) Authenticate(packet []byte) (GateResult, error) {
	return GateResult{}, errNotImplemented
}

// Explain 重放一条 Access-Request，但不改变任何状态。
func (g *RadiusAccessGate) Explain(packet []byte) (GateExplanation, error) {
	return GateExplanation{}, errNotImplemented
}

// Stats 返回账户、挑战与响应计数。
func (g *RadiusAccessGate) Stats() GateStats {
	return GateStats{}
}

// ActiveStates 返回尚未消费的挑战状态数量。
func (g *RadiusAccessGate) ActiveStates() int {
	return 0
}

// Snapshot 导出账户、挑战状态与计数器。
func (g *RadiusAccessGate) Snapshot() GateSnapshot {
	return GateSnapshot{}
}

// Restore 从快照恢复账户、挑战状态与计数器。
func (g *RadiusAccessGate) Restore(snap GateSnapshot) error {
	return errNotImplemented
}
