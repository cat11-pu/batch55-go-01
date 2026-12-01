package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidClient 表示客户端编号为空。
	ErrInvalidClient = errors.New("invalid client id")
	// ErrClientExists 表示客户端已登记。
	ErrClientExists = errors.New("client already registered")
	// ErrUnknownClient 表示客户端未登记。
	ErrUnknownClient = errors.New("unknown client")
	// ErrInvalidScope 表示作用域不是 service:action 形式或动作不受支持。
	ErrInvalidScope = errors.New("invalid scope")
	// ErrInvalidSubject 表示委托主体为空。
	ErrInvalidSubject = errors.New("invalid subject")
	// ErrUnknownGrant 表示委托编号不存在。
	ErrUnknownGrant = errors.New("unknown grant")
	// ErrDelegationDenied 表示父委托不允许继续下放。
	ErrDelegationDenied = errors.New("delegation not allowed")
	// ErrScopeEscalation 表示申请的作用域超出父委托或客户端上限。
	ErrScopeEscalation = errors.New("scope escalation")
	// ErrCeilingExceeded 表示新增作用域超出节点创建时记下的上限。
	ErrCeilingExceeded = errors.New("scope exceeds ceiling")
	// ErrUpgradeUncovered 表示证据没有覆盖全部新增作用域。
	ErrUpgradeUncovered = errors.New("upgrade not covered by evidence")
	// ErrScopeDenied 表示校验的作用域未被持有。
	ErrScopeDenied = errors.New("scope denied")
	// ErrGrantRevoked 表示委托已撤销。
	ErrGrantRevoked = errors.New("grant revoked")
	// ErrGrantLimit 表示委托数达到容量上限。
	ErrGrantLimit = errors.New("grant limit reached")
	// ErrStateMismatch 表示快照版本不受支持。
	ErrStateMismatch = errors.New("state version mismatch")
)

// CeilingConfig 是委托树配置。
type CeilingConfig struct {
	MaxGrants int
}

// Client 是一个客户端及其作用域上限。
type Client struct {
	ID        string
	MaxScopes []string
}

// Grant 是一次根授权或子委托。
type Grant struct {
	ID          string
	ClientID    string
	Subject     string
	ParentID    string
	Scopes      []string
	Ceiling     []string
	MayDelegate bool
}

// GrantState 是快照里的委托记录。
type GrantState struct {
	ID          string
	ClientID    string
	Subject     string
	ParentID    string
	Scopes      []string
	Ceiling     []string
	MayDelegate bool
	Active      bool
}

// CeilingState 是可持久化的委托树状态。
type CeilingState struct {
	Version int
	Clients []Client
	Grants  []GrantState
	NextSeq int
	Revoked int
	StepUps int
}

// CeilingStats 汇总委托树规模。
type CeilingStats struct {
	Clients int
	Grants  int
	Active  int
	Revoked int
	StepUps int
}

// ScopeCeiling 维护带作用域上限的委托树。
type ScopeCeiling struct {
	cfg CeilingConfig
}

// NewScopeCeiling 创建委托树。
func NewScopeCeiling(cfg CeilingConfig) *ScopeCeiling { return &ScopeCeiling{cfg: cfg} }

// RegisterClient 登记客户端及其作用域上限。
func (s *ScopeCeiling) RegisterClient(clientID string, maxScopes []string) error {
	return errNotImplemented
}

// GrantRoot 为客户端签发根授权。
func (s *ScopeCeiling) GrantRoot(clientID, subject string, scopes []string) (string, error) {
	return "", errNotImplemented
}

// Delegate 在父授权下签发子委托。
func (s *ScopeCeiling) Delegate(parentID, childClient, subject string, scopes []string, mayDelegate bool) (string, error) {
	return "", errNotImplemented
}

// StepUp 按证据为委托补授增量作用域。
func (s *ScopeCeiling) StepUp(grantID string, additions, evidence []string) error {
	return errNotImplemented
}

// Scopes 返回委托当前持有的作用域。
func (s *ScopeCeiling) Scopes(grantID string) ([]string, error) { return nil, errNotImplemented }

// Check 判断委托是否持有指定作用域。
func (s *ScopeCeiling) Check(grantID, required string) error { return errNotImplemented }

// Revoke 撤销委托及其全部子委托。
func (s *ScopeCeiling) Revoke(grantID string) int { return 0 }

// Snapshot 导出委托树状态。
func (s *ScopeCeiling) Snapshot() (CeilingState, error) { return CeilingState{}, errNotImplemented }

// Restore 从快照恢复委托树。
func (s *ScopeCeiling) Restore(st CeilingState) error { return errNotImplemented }

// Stats 返回委托树汇总。
func (s *ScopeCeiling) Stats() CeilingStats { return CeilingStats{} }
