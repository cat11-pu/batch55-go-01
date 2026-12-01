package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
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

	mu          sync.RWMutex
	services    map[string][]string
	audit       []AuditEntry
	seq         int
	delegations int
	rejections  int
}

// NewDelegationTargets 按实例配置创建委派准入表。
func NewDelegationTargets(cfg DelegationConfig) *DelegationTargets {
	return &DelegationTargets{
		cfg:      cfg,
		services: make(map[string][]string),
	}
}

// RegisterService 登记服务与其可委派目标。
func (d *DelegationTargets) RegisterService(spn string, targets []string) error {
	if !validSPN(spn) {
		return ErrInvalidSPN
	}
	if len(targets) == 0 {
		return ErrInvalidInput
	}

	unique := make([]string, 0, len(targets))
	seen := make(map[string]struct{}, len(targets))
	for _, target := range targets {
		if target == "" {
			return ErrInvalidInput
		}
		if _, ok := seen[target]; ok {
			continue
		}
		seen[target] = struct{}{}
		unique = append(unique, target)
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	if _, exists := d.services[spn]; exists {
		return ErrServiceExists
	}
	d.services[spn] = unique
	return nil
}

// UnregisterService 注销一个服务。
func (d *DelegationTargets) UnregisterService(spn string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, exists := d.services[spn]; !exists {
		return ErrServiceUnknown
	}
	delete(d.services, spn)
	return nil
}

// Targets 返回服务的可委派目标列表。
func (d *DelegationTargets) Targets(spn string) ([]string, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	targets, ok := d.services[spn]
	if !ok {
		return nil, false
	}
	return append([]string(nil), targets...), true
}

// Services 返回已登记的服务主体名称，按字节升序。
func (d *DelegationTargets) Services() []string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	services := make([]string, 0, len(d.services))
	for spn := range d.services {
		services = append(services, spn)
	}
	sort.Strings(services)
	return services
}

// Delegate 校验票据与目标后签发委派票据。
func (d *DelegationTargets) Delegate(req DelegationRequest) (DelegationResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	inboundDepth := req.Ticket.Depth
	if inboundDepth < 0 {
		inboundDepth = 0
	}
	if req.Ticket.Delegated && inboundDepth < 1 {
		inboundDepth = 1
	}
	auditDepth := inboundDepth + 1

	reject := func(err error) (DelegationResult, error) {
		d.rejections++
		d.appendAuditLocked(AuditEntry{
			Service:   req.Service,
			Target:    req.Target,
			Principal: req.Principal,
			Allowed:   false,
			Reason:    err.Error(),
			Depth:     auditDepth,
		})
		return DelegationResult{}, err
	}

	allowedTargets, ok := d.services[req.Service]
	if !ok {
		return reject(ErrServiceUnknown)
	}
	if req.Principal == "" {
		return reject(ErrInvalidInput)
	}

	targetAllowed := false
	for _, target := range allowedTargets {
		if target == req.Target {
			targetAllowed = true
			break
		}
	}
	if !targetAllowed {
		return reject(ErrTargetNotAllowed)
	}
	if !req.Ticket.Forwardable {
		return reject(ErrTicketNotForwardable)
	}
	if req.Ticket.Delegated || req.Ticket.Depth > 0 {
		return reject(ErrDelegationDepth)
	}

	d.seq++
	result := DelegationResult{
		TicketID:  fmt.Sprintf("delegated-%d", d.seq),
		Service:   req.Service,
		Target:    req.Target,
		Principal: req.Principal,
		Depth:     1,
	}
	d.delegations++
	d.appendAuditLocked(AuditEntry{
		Service:   req.Service,
		Target:    req.Target,
		Principal: req.Principal,
		Allowed:   true,
		Reason:    "allowed",
		Depth:     1,
	})
	return result, nil
}

// AuditLog 返回委派审计记录。
func (d *DelegationTargets) AuditLog() []AuditEntry {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return append([]AuditEntry(nil), d.audit...)
}

// Stats 返回委派与拒绝计数。
func (d *DelegationTargets) Stats() DelegationStats {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return DelegationStats{
		Delegations: d.delegations,
		Rejections:  d.rejections,
		Services:    len(d.services),
	}
}

// Count 返回已登记的服务数量。
func (d *DelegationTargets) Count() int {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return len(d.services)
}

// Snapshot 导出服务登记与审计日志。
func (d *DelegationTargets) Snapshot() DelegationSnapshot {
	d.mu.RLock()
	defer d.mu.RUnlock()

	services := make(map[string][]string, len(d.services))
	for spn, targets := range d.services {
		services[spn] = append([]string(nil), targets...)
	}
	return DelegationSnapshot{
		Version:  1,
		Services: services,
		Audit:    append([]AuditEntry(nil), d.audit...),
		Seq:      d.seq,
	}
}

// Restore 从快照恢复服务登记与审计日志。
func (d *DelegationTargets) Restore(snap DelegationSnapshot) error {
	if snap.Version != 1 {
		return ErrInvalidInput
	}

	services := make(map[string][]string, len(snap.Services))
	for spn, targets := range snap.Services {
		services[spn] = append([]string(nil), targets...)
	}
	audit := append([]AuditEntry(nil), snap.Audit...)
	audit = trimAudit(audit, d.cfg.MaxAudit)

	delegations := snap.Seq
	if delegations < 0 {
		delegations = 0
	}
	rejections := 0
	for _, entry := range audit {
		if !entry.Allowed {
			rejections++
		}
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	d.services = services
	d.audit = audit
	d.seq = delegations
	d.delegations = delegations
	d.rejections = rejections
	return nil
}

func (d *DelegationTargets) appendAuditLocked(entry AuditEntry) {
	entry.At = time.Now()
	d.audit = append(d.audit, entry)
	d.audit = trimAudit(d.audit, d.cfg.MaxAudit)
}

func trimAudit(audit []AuditEntry, maxAudit int) []AuditEntry {
	if maxAudit < 0 {
		maxAudit = 0
	}
	if len(audit) <= maxAudit {
		return audit
	}
	return audit[len(audit)-maxAudit:]
}

func validSPN(spn string) bool {
	if strings.Count(spn, "/") != 1 {
		return false
	}
	service, host, _ := strings.Cut(spn, "/")
	if service == "" || host == "" {
		return false
	}
	for _, r := range spn {
		if r <= ' ' || r == 0x7f {
			return false
		}
	}
	for _, r := range service {
		if !isSPNServiceRune(r) {
			return false
		}
	}
	for _, r := range host {
		if !isHostRune(r) {
			return false
		}
	}
	return true
}

func isSPNServiceRune(r rune) bool {
	return r >= 'a' && r <= 'z' ||
		r >= 'A' && r <= 'Z' ||
		r >= '0' && r <= '9' ||
		r == '-' || r == '_' || r == '.'
}

func isHostRune(r rune) bool {
	return r >= 'a' && r <= 'z' ||
		r >= 'A' && r <= 'Z' ||
		r >= '0' && r <= '9' ||
		r == '-' || r == '_' || r == '.'
}
