package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示请求字段或快照结构不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidTick 表示逻辑刻度为负。
	ErrInvalidTick = errors.New("invalid tick")
	// ErrUnknownToken 表示凭证编号不存在。
	ErrUnknownToken = errors.New("unknown token")
	// ErrExpired 表示凭证已过期。
	ErrExpired = errors.New("expired")
	// ErrReplayed 表示凭证已经被使用过。
	ErrReplayed = errors.New("replayed")
	// ErrDetached 表示绑定项与凭证不匹配，凭证未消耗。
	ErrDetached = errors.New("detached")
	// ErrDuplicateObligation 表示义务名重复。
	ErrDuplicateObligation = errors.New("duplicate obligation")
)

// Param 是一个请求参数。
type Param struct {
	Key   string
	Value string
}

// GrantRequest 是发放放行凭证的请求。
type GrantRequest struct {
	Subject   string
	Resource  string
	Action    string
	Params    []Param
	Mandatory []string
	Optional  []string
}

// PermitRequest 是使用放行凭证时的请求。
type PermitRequest struct {
	Subject  string
	Resource string
	Action   string
	Params   []Param
}

// AuditRecord 是一条义务或撤销审计。
type AuditRecord struct {
	Seq        int
	Obligation string
	Phase      string
	Detail     string
}

// Verdict 是一次放行判定的结论。
type Verdict struct {
	Outcome       string
	Reason        string
	Compensations []string
	Audit         []AuditRecord
}

// TokenInfo 是一张放行凭证的绑定信息。
type TokenInfo struct {
	ID          string
	Subject     string
	Resource    string
	Action      string
	Fingerprint string
	IssuedAt    int64
	ExpiresAt   int64
	Consumed    bool
	Mandatory   []string
	Optional    []string
}

// GateConfig 是凭证有效期配置，单位为整数刻度。
type GateConfig struct {
	TTL int64
}

// GateStats 汇总发放与判定计数。
type GateStats struct {
	Grants      int
	Authorizes  int
	Permits     int
	Revoked     int
	Detached    int
	Expired     int
	Replayed    int
	Compensated int
}

// GateState 是可持久化的放行状态。
type GateState struct {
	Version int
	Now     int64
	Tokens  []TokenInfo
	Audits  []AuditRecord
	Stats   GateStats
}

// ObligationGate 维护放行凭证与义务执行。
type ObligationGate struct {
	cfg GateConfig
}

// NewObligationGate 创建放行网关，有效期必须为正。
func NewObligationGate(cfg GateConfig) (*ObligationGate, error) {
	return nil, errNotImplemented
}

// Fingerprint 把参数键和值按长度前缀编码成指纹。
func Fingerprint(params []Param) string {
	return ""
}

// Tick 设置当前逻辑刻度。
func (g *ObligationGate) Tick(now int64) error {
	return errNotImplemented
}

// Now 返回当前逻辑刻度。
func (g *ObligationGate) Now() int64 {
	return 0
}

// Grant 发放一张绑定主体、资源、动作与参数指纹的凭证。
func (g *ObligationGate) Grant(req GrantRequest) (string, error) {
	return "", errNotImplemented
}

// Authorize 校验凭证并执行强制与可选义务。
func (g *ObligationGate) Authorize(token string, req PermitRequest, outcomes map[string]bool) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// Token 返回凭证的绑定信息。
func (g *ObligationGate) Token(id string) (TokenInfo, error) {
	return TokenInfo{}, errNotImplemented
}

// Tokens 返回已发放的凭证编号。
func (g *ObligationGate) Tokens() []string {
	return nil
}

// Audits 返回全部审计记录。
func (g *ObligationGate) Audits() []AuditRecord {
	return nil
}

// Snapshot 导出版本 1 的放行状态。
func (g *ObligationGate) Snapshot() (GateState, error) {
	return GateState{}, errNotImplemented
}

// Restore 从快照恢复放行状态。
func (g *ObligationGate) Restore(state GateState) error {
	return errNotImplemented
}

// Stats 返回发放与判定计数。
func (g *ObligationGate) Stats() GateStats {
	return GateStats{}
}
