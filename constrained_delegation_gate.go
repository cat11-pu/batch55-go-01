package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数缺失或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidSPN 表示服务主体名称格式不符合约定。
	ErrInvalidSPN = errors.New("invalid spn")
	// ErrServiceExists 表示服务主体名称已经登记过。
	ErrServiceExists = errors.New("service exists")
	// ErrServiceUnknown 表示服务主体名称没有登记。
	ErrServiceUnknown = errors.New("service unknown")
	// ErrTargetNotAllowed 表示目标不在该服务的可委派列表里。
	ErrTargetNotAllowed = errors.New("target not allowed")
	// ErrTicketNotForwardable 表示票据没有可转发标志。
	ErrTicketNotForwardable = errors.New("ticket not forwardable")
	// ErrDelegationDepth 表示委派链深超过一跳。
	ErrDelegationDepth = errors.New("delegation depth exceeded")
)

// DelegationConfig 保存审计日志容量。
type DelegationConfig struct {
	MaxAudit int
}

// Ticket 是一张待用于委派的票据。
type Ticket struct {
	ID          string
	Principal   string
	Forwardable bool
	Delegated   bool
	Depth       int
}

// DelegationRequest 是一次受限委派请求。
type DelegationRequest struct {
	Service   string
	Target    string
	Ticket    Ticket
	Principal string
}

// DelegationResult 是委派成功后签发的票据信息。
type DelegationResult struct {
	TicketID  string
	Service   string
	Target    string
	Principal string
	Depth     int
}

// AuditEntry 是一条委派审计记录。
type AuditEntry struct {
	Service   string
	Target    string
	Principal string
	Allowed   bool
	Reason    string
	Depth     int
	At        time.Time
}

// DelegationStats 汇总委派与拒绝计数。
type DelegationStats struct {
	Delegations int
	Rejections  int
	Services    int
}

// DelegationSnapshot 是服务登记与审计日志的快照。
type DelegationSnapshot struct {
	Version  int
	Services map[string][]string
	Audit    []AuditEntry
	Seq      int
}

// DelegationTargets 维护服务与其可委派目标的对应关系。
type DelegationTargets struct {
	cfg DelegationConfig
}

// NewDelegationTargets 按实例配置创建委派准入表。
func NewDelegationTargets(cfg DelegationConfig) *DelegationTargets {
	return &DelegationTargets{cfg: cfg}
}

// RegisterService 登记服务与其可委派目标。
func (d *DelegationTargets) RegisterService(spn string, targets []string) error {
	return errNotImplemented
}

// UnregisterService 注销一个服务。
func (d *DelegationTargets) UnregisterService(spn string) error {
	return errNotImplemented
}

// Targets 返回服务的可委派目标列表。
func (d *DelegationTargets) Targets(spn string) ([]string, bool) {
	return nil, false
}

// Services 返回已登记的服务主体名称，按字节升序。
func (d *DelegationTargets) Services() []string {
	return nil
}

// Delegate 校验票据与目标后签发委派票据。
func (d *DelegationTargets) Delegate(req DelegationRequest) (DelegationResult, error) {
	return DelegationResult{}, errNotImplemented
}

// AuditLog 返回委派审计记录。
func (d *DelegationTargets) AuditLog() []AuditEntry {
	return nil
}

// Stats 返回委派与拒绝计数。
func (d *DelegationTargets) Stats() DelegationStats {
	return DelegationStats{}
}

// Count 返回已登记的服务数量。
func (d *DelegationTargets) Count() int {
	return 0
}

// Snapshot 导出服务登记与审计日志。
func (d *DelegationTargets) Snapshot() DelegationSnapshot {
	return DelegationSnapshot{}
}

// Restore 从快照恢复服务登记与审计日志。
func (d *DelegationTargets) Restore(snap DelegationSnapshot) error {
	return errNotImplemented
}
