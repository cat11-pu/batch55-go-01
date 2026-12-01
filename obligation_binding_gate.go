package task

import (
	"errors"
	"strconv"
	"strings"
	"sync"
)

var (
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

const (
	phaseCompleted    = "completed"
	phaseFailed       = "failed"
	phaseRevoked      = "revoked"
	categoryMandatory = "mandatory"
	categoryOptional  = "optional"
	outcomePermit     = "Permit"
	outcomeRevoked    = "Revoked"
	tokenIDPrefix     = "tk-"
	snapshotVersion   = 1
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

// tokenRecord 是凭证在网关内部的可变表示。
type tokenRecord struct {
	info TokenInfo
}

// ObligationGate 维护放行凭证与义务执行。
type ObligationGate struct {
	mu       sync.Mutex
	cfg      GateConfig
	now      int64
	nextID   int
	tokens   map[string]*tokenRecord
	order    []string
	audits   []AuditRecord
	auditSeq int
	stats    GateStats
}

// NewObligationGate 创建放行网关，有效期必须为正。
func NewObligationGate(cfg GateConfig) (*ObligationGate, error) {
	if cfg.TTL <= 0 {
		return nil, ErrInvalidInput
	}
	return &ObligationGate{
		cfg:    cfg,
		tokens: make(map[string]*tokenRecord),
	}, nil
}

// appendLengthPrefixed 把单个字段编码为「十进制字节长度 + ':' + 原始字节」。
// 长度前缀让每个键和值都自定界，字段内容中出现 '&'、'=' 或 ':' 也不会改变边界。
func appendLengthPrefixed(builder *strings.Builder, field string) {
	builder.WriteString(strconv.Itoa(len(field)))
	builder.WriteByte(':')
	builder.WriteString(field)
}

// Fingerprint 把参数键和值按长度前缀编码成指纹。
// 每个参数按顺序分别编码键与值两个长度前缀字段后直接拼接，参数顺序参与指纹。
func Fingerprint(params []Param) string {
	var builder strings.Builder
	for _, param := range params {
		appendLengthPrefixed(&builder, param.Key)
		appendLengthPrefixed(&builder, param.Value)
	}
	return builder.String()
}

// cloneStrings 返回切片的独立副本，nil 输入保持 nil。
func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

// cloneTokenInfo 返回凭证绑定信息的深拷贝，义务切片一并复制。
func cloneTokenInfo(info TokenInfo) TokenInfo {
	cloned := info
	cloned.Mandatory = cloneStrings(info.Mandatory)
	cloned.Optional = cloneStrings(info.Optional)
	return cloned
}

// validateObligationNames 校验单次发放的义务名：非空且在强制/可选合并范围内不重复。
func validateObligationNames(mandatory, optional []string) error {
	seen := make(map[string]struct{}, len(mandatory)+len(optional))
	for _, name := range mandatory {
		if name == "" {
			return ErrInvalidInput
		}
		if _, duplicated := seen[name]; duplicated {
			return ErrDuplicateObligation
		}
		seen[name] = struct{}{}
	}
	for _, name := range optional {
		if name == "" {
			return ErrInvalidInput
		}
		if _, duplicated := seen[name]; duplicated {
			return ErrDuplicateObligation
		}
		seen[name] = struct{}{}
	}
	return nil
}

// validateGrantRequest 校验发放请求的绑定字段、参数键与义务声明。
func validateGrantRequest(req GrantRequest) error {
	if req.Subject == "" || req.Resource == "" || req.Action == "" {
		return ErrInvalidInput
	}
	paramKeys := make(map[string]struct{}, len(req.Params))
	for _, param := range req.Params {
		if param.Key == "" {
			return ErrInvalidInput
		}
		if _, duplicated := paramKeys[param.Key]; duplicated {
			return ErrInvalidInput
		}
		paramKeys[param.Key] = struct{}{}
	}
	return validateObligationNames(req.Mandatory, req.Optional)
}

// tokenSequence 解析 tk-N 编号中的序号，无法解析时返回 false。
func tokenSequence(id string) (int, bool) {
	if !strings.HasPrefix(id, tokenIDPrefix) {
		return 0, false
	}
	suffix := strings.TrimPrefix(id, tokenIDPrefix)
	if suffix == "" {
		return 0, false
	}
	sequence, err := strconv.Atoi(suffix)
	if err != nil || sequence <= 0 {
		return 0, false
	}
	return sequence, true
}

// Tick 设置当前逻辑刻度。
func (g *ObligationGate) Tick(now int64) error {
	if now < 0 {
		return ErrInvalidTick
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
	return nil
}

// Now 返回当前逻辑刻度。
func (g *ObligationGate) Now() int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.now
}

// Grant 发放一张绑定主体、资源、动作与参数指纹的凭证。
func (g *ObligationGate) Grant(req GrantRequest) (string, error) {
	if err := validateGrantRequest(req); err != nil {
		return "", err
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.nextID++
	id := tokenIDPrefix + strconv.Itoa(g.nextID)
	info := TokenInfo{
		ID:          id,
		Subject:     req.Subject,
		Resource:    req.Resource,
		Action:      req.Action,
		Fingerprint: Fingerprint(req.Params),
		IssuedAt:    g.now,
		ExpiresAt:   g.now + g.cfg.TTL,
		Consumed:    false,
		Mandatory:   cloneStrings(req.Mandatory),
		Optional:    cloneStrings(req.Optional),
	}
	g.tokens[id] = &tokenRecord{info: info}
	g.order = append(g.order, id)
	g.stats.Grants++
	return id, nil
}

// Authorize 校验凭证并执行强制与可选义务。
func (g *ObligationGate) Authorize(token string, req PermitRequest, outcomes map[string]bool) (Verdict, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.stats.Authorizes++

	record, exists := g.tokens[token]
	if !exists {
		return Verdict{}, ErrUnknownToken
	}
	info := &record.info

	if info.Consumed {
		g.stats.Replayed++
		return Verdict{}, ErrReplayed
	}

	// 整数刻度边界：发放时刻 t、TTL 30 时，now <= t+30 有效，now == t+31 过期。
	if g.now > info.ExpiresAt {
		g.stats.Expired++
		return Verdict{}, ErrExpired
	}

	// 四项绑定逐一比对，任一不匹配即脱离：不消耗凭证，补齐后可继续使用。
	if req.Subject != info.Subject ||
		req.Resource != info.Resource ||
		req.Action != info.Action ||
		Fingerprint(req.Params) != info.Fingerprint {
		g.stats.Detached++
		return Verdict{}, ErrDetached
	}

	// 绑定检查、凭证消耗与义务执行处于同一次加锁的临界区内：
	// 凭证在执行义务前即标记已用，并发请求不可能同时通过绑定。
	info.Consumed = true

	verdict := Verdict{Outcome: outcomePermit}
	callAudits := make([]AuditRecord, 0)
	appendAudit := func(name, phase, category string) AuditRecord {
		g.auditSeq++
		audit := AuditRecord{
			Seq:        g.auditSeq,
			Obligation: name,
			Phase:      phase,
			Detail:     category,
		}
		g.audits = append(g.audits, audit)
		callAudits = append(callAudits, audit)
		return audit
	}

	// 强制义务按声明顺序执行；任一失败即停止并撤销放行。
	completedMandatory := make([]string, 0, len(info.Mandatory))
	for _, name := range info.Mandatory {
		if outcomes[name] {
			completedMandatory = append(completedMandatory, name)
			appendAudit(name, phaseCompleted, categoryMandatory)
			continue
		}

		appendAudit(name, phaseFailed, categoryMandatory)

		// 补偿队列：已完成的强制项按完成顺序的逆序入队。
		compensations := make([]string, 0, len(completedMandatory))
		for index := len(completedMandatory) - 1; index >= 0; index-- {
			compensations = append(compensations, completedMandatory[index])
		}
		g.stats.Compensated += len(compensations)
		g.stats.Revoked++

		// 撤销事件紧随失败项记录，审计序列为：已完成项、失败项、撤销事件。
		appendAudit(name, phaseRevoked, categoryMandatory)

		verdict.Outcome = outcomeRevoked
		verdict.Reason = "mandatory obligation " + name + " failed"
		verdict.Compensations = compensations
		verdict.Audit = callAudits
		return verdict, nil
	}

	// 全部强制义务成功后才执行可选义务；可选失败只记一条失败审计，结论仍为 Permit。
	for _, name := range info.Optional {
		if outcomes[name] {
			appendAudit(name, phaseCompleted, categoryOptional)
		} else {
			appendAudit(name, phaseFailed, categoryOptional)
		}
	}

	g.stats.Permits++
	verdict.Audit = callAudits
	return verdict, nil
}

// Token 返回凭证的绑定信息（深拷贝）。
func (g *ObligationGate) Token(id string) (TokenInfo, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, exists := g.tokens[id]
	if !exists {
		return TokenInfo{}, ErrUnknownToken
	}
	return cloneTokenInfo(record.info), nil
}

// Tokens 返回已发放的凭证编号，顺序为发放顺序（副本）。
func (g *ObligationGate) Tokens() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.order...)
}

// Audits 返回全部审计记录（副本），按全局序号递增。
func (g *ObligationGate) Audits() []AuditRecord {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]AuditRecord(nil), g.audits...)
}

// Stats 返回发放与判定计数（值副本）。
func (g *ObligationGate) Stats() GateStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stats
}

// Snapshot 导出版本 1 的当前刻度、凭证、审计与计数（深拷贝）。
func (g *ObligationGate) Snapshot() (GateState, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	tokens := make([]TokenInfo, 0, len(g.order))
	for _, id := range g.order {
		tokens = append(tokens, cloneTokenInfo(g.tokens[id].info))
	}
	return GateState{
		Version: snapshotVersion,
		Now:     g.now,
		Tokens:  tokens,
		Audits:  append([]AuditRecord(nil), g.audits...),
		Stats:   g.stats,
	}, nil
}

// validateSnapshot 在不触碰现有状态的前提下完整校验快照。
func validateSnapshot(state GateState) error {
	if state.Version != snapshotVersion {
		return ErrInvalidInput
	}

	tokenIDs := make(map[string]struct{}, len(state.Tokens))
	for _, token := range state.Tokens {
		if token.ID == "" {
			return ErrInvalidInput
		}
		if _, duplicated := tokenIDs[token.ID]; duplicated {
			return ErrInvalidInput
		}
		tokenIDs[token.ID] = struct{}{}

		if token.Subject == "" || token.Resource == "" || token.Action == "" {
			return ErrInvalidInput
		}
		if token.ExpiresAt < token.IssuedAt {
			return ErrInvalidInput
		}

		obligationNames := make(map[string]struct{}, len(token.Mandatory)+len(token.Optional))
		for _, name := range token.Mandatory {
			if name == "" {
				return ErrInvalidInput
			}
			if _, duplicated := obligationNames[name]; duplicated {
				return ErrInvalidInput
			}
			obligationNames[name] = struct{}{}
		}
		for _, name := range token.Optional {
			if name == "" {
				return ErrInvalidInput
			}
			if _, duplicated := obligationNames[name]; duplicated {
				return ErrInvalidInput
			}
			obligationNames[name] = struct{}{}
		}
	}

	for _, audit := range state.Audits {
		if audit.Phase == "" {
			return ErrInvalidInput
		}
	}

	return nil
}

// Restore 从版本 1 快照恢复放行状态；校验失败时不改动现有状态。
func (g *ObligationGate) Restore(state GateState) error {
	if err := validateSnapshot(state); err != nil {
		return err
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	tokens := make(map[string]*tokenRecord, len(state.Tokens))
	order := make([]string, 0, len(state.Tokens))
	nextID := 0
	for _, token := range state.Tokens {
		copied := cloneTokenInfo(token)
		tokens[copied.ID] = &tokenRecord{info: copied}
		order = append(order, copied.ID)
		if sequence, ok := tokenSequence(copied.ID); ok && sequence > nextID {
			nextID = sequence
		}
	}

	audits := append([]AuditRecord(nil), state.Audits...)
	auditSeq := 0
	for _, audit := range audits {
		if audit.Seq > auditSeq {
			auditSeq = audit.Seq
		}
	}

	g.tokens = tokens
	g.order = order
	g.audits = audits
	g.auditSeq = auditSeq
	g.nextID = nextID
	g.now = state.Now
	g.stats = state.Stats
	return nil
}
