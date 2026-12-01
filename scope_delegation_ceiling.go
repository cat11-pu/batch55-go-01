package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var (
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
	active      bool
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

const (
	defaultMaxGrants = 1024
	snapshotVersion  = 1

	actionRead  = "read"
	actionWrite = "write"
	actionAdmin = "admin"
	actionStar  = "*"
)

// actionRank 给出动作的单向蕴含强度：admin > write > read。
var actionRank = map[string]int{
	actionRead:  1,
	actionWrite: 2,
	actionAdmin: 3,
}

// ScopeCeiling 维护带作用域上限的委托树。
type ScopeCeiling struct {
	mu      sync.Mutex
	cfg     CeilingConfig
	clients map[string]Client
	grants  []*Grant
	byID    map[string]*Grant
	nextSeq int
	stepUps int
}

// NewScopeCeiling 创建委托树。
func NewScopeCeiling(cfg CeilingConfig) *ScopeCeiling {
	return &ScopeCeiling{
		cfg:     cfg,
		clients: make(map[string]Client),
		byID:    make(map[string]*Grant),
		nextSeq: 1,
	}
}

func (s *ScopeCeiling) grantLimit() int {
	if s.cfg.MaxGrants == 0 {
		return defaultMaxGrants
	}
	return s.cfg.MaxGrants
}

// normalizeScopeToken 去首尾空白并转小写。
func normalizeScopeToken(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// parseScope 解析并校验一个 service:action 作用域；星号动作原样返回，
// 由 expandScopes 展开。
func parseScope(raw string) (service string, action string, valid bool) {
	token := normalizeScopeToken(raw)
	parts := strings.Split(token, ":")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	switch parts[1] {
	case actionRead, actionWrite, actionAdmin, actionStar:
		return parts[0], parts[1], true
	default:
		return "", "", false
	}
}

// expandScopes 规范化、校验并展开作用域列表：星号展开成同一服务下的
// read、write、admin 三个具体动作；结果去重并按字典序排列。
// allowEmpty 为 true 时允许空列表（用于证据集合）。
func expandScopes(raws []string, allowEmpty bool) ([]string, error) {
	if len(raws) == 0 {
		if allowEmpty {
			return []string{}, nil
		}
		return nil, ErrInvalidScope
	}

	expanded := make([]string, 0, len(raws)*3)
	for _, raw := range raws {
		service, action, valid := parseScope(raw)
		if !valid {
			return nil, ErrInvalidScope
		}
		if action == actionStar {
			expanded = append(expanded,
				service+":"+actionAdmin,
				service+":"+actionRead,
				service+":"+actionWrite,
			)
			continue
		}
		expanded = append(expanded, service+":"+action)
	}

	seen := make(map[string]struct{}, len(expanded))
	out := make([]string, 0, len(expanded))
	for _, scope := range expanded {
		if _, duplicated := seen[scope]; duplicated {
			continue
		}
		seen[scope] = struct{}{}
		out = append(out, scope)
	}
	sort.Strings(out)
	return out, nil
}

// splitConcreteScope 拆出已展开具体作用域的服务与动作。
func splitConcreteScope(scope string) (service string, action string, valid bool) {
	parts := strings.Split(scope, ":")
	if len(parts) != 2 {
		return "", "", false
	}
	if _, known := actionRank[parts[1]]; !known {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// scopeImplies 按同服务动作单向蕴含判断 holder 是否覆盖 required：
// admin 覆盖 write/read，write 覆盖 read，read 不覆盖更高动作。
func scopeImplies(holder, required string) bool {
	holderService, holderAction, holderOK := splitConcreteScope(holder)
	requiredService, requiredAction, requiredOK := splitConcreteScope(required)
	if !holderOK || !requiredOK || holderService != requiredService {
		return false
	}
	return actionRank[holderAction] >= actionRank[requiredAction]
}

// anyImplies 判断 held 中是否存在蕴含 required 的作用域。
func anyImplies(held []string, required string) bool {
	for _, holder := range held {
		if scopeImplies(holder, required) {
			return true
		}
	}
	return false
}

func scopeSet(scopes []string) map[string]struct{} {
	set := make(map[string]struct{}, len(scopes))
	for _, scope := range scopes {
		set[scope] = struct{}{}
	}
	return set
}

// intersectScopes 取两个已规范化具体作用域集合的精确交集，结果按字典序排列。
func intersectScopes(a, b []string) []string {
	bSet := scopeSet(b)
	seen := make(map[string]struct{})
	out := make([]string, 0)
	for _, scope := range a {
		if _, inB := bSet[scope]; !inB {
			continue
		}
		if _, duplicated := seen[scope]; duplicated {
			continue
		}
		seen[scope] = struct{}{}
		out = append(out, scope)
	}
	sort.Strings(out)
	return out
}

// mergeScopes 返回 base 与 extra 并集的字典序切片。
func mergeScopes(base, extra []string) []string {
	set := scopeSet(base)
	for _, scope := range extra {
		set[scope] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for scope := range set {
		out = append(out, scope)
	}
	sort.Strings(out)
	return out
}

func cloneScopes(scopes []string) []string {
	if len(scopes) == 0 {
		return []string{}
	}
	return append([]string(nil), scopes...)
}

// nextGrantIDLocked 生成下一个委托编号并推进序号；调用方须持有 mu。
func (s *ScopeCeiling) nextGrantIDLocked() string {
	id := fmt.Sprintf("grant-%d", s.nextSeq)
	s.nextSeq++
	return id
}

// RegisterClient 登记客户端及其作用域上限。
func (s *ScopeCeiling) RegisterClient(clientID string, maxScopes []string) error {
	id := strings.TrimSpace(clientID)
	if id == "" {
		return ErrInvalidClient
	}
	max, err := expandScopes(maxScopes, false)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.clients[id]; exists {
		return ErrClientExists
	}
	s.clients[id] = Client{ID: id, MaxScopes: max}
	return nil
}

// GrantRoot 为客户端签发根授权。
func (s *ScopeCeiling) GrantRoot(clientID, subject string, scopes []string) (string, error) {
	id := strings.TrimSpace(clientID)
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return "", ErrInvalidSubject
	}
	requested, err := expandScopes(scopes, false)
	if err != nil {
		return "", err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	client, ok := s.clients[id]
	if !ok {
		return "", ErrUnknownClient
	}
	if len(s.grants) >= s.grantLimit() {
		return "", ErrGrantLimit
	}
	for _, scope := range requested {
		if !anyImplies(client.MaxScopes, scope) {
			return "", ErrScopeEscalation
		}
	}

	grant := &Grant{
		ID:          s.nextGrantIDLocked(),
		ClientID:    id,
		Subject:     subject,
		ParentID:    "",
		Scopes:      cloneScopes(requested),
		Ceiling:     cloneScopes(client.MaxScopes),
		MayDelegate: true,
		active:      true,
	}
	s.grants = append(s.grants, grant)
	s.byID[grant.ID] = grant
	return grant.ID, nil
}

// Delegate 在父授权下签发子委托。
func (s *ScopeCeiling) Delegate(parentID, childClient, subject string, scopes []string, mayDelegate bool) (string, error) {
	childID := strings.TrimSpace(childClient)
	subject = strings.TrimSpace(subject)

	s.mu.Lock()
	defer s.mu.Unlock()

	parent, ok := s.byID[parentID]
	if !ok {
		return "", ErrUnknownGrant
	}
	if !parent.active {
		return "", ErrGrantRevoked
	}
	if !parent.MayDelegate {
		return "", ErrDelegationDenied
	}
	client, ok := s.clients[childID]
	if !ok {
		return "", ErrUnknownClient
	}
	if subject == "" {
		return "", ErrInvalidSubject
	}
	requested, err := expandScopes(scopes, false)
	if err != nil {
		return "", err
	}
	if len(s.grants) >= s.grantLimit() {
		return "", ErrGrantLimit
	}
	for _, scope := range requested {
		if !anyImplies(parent.Scopes, scope) {
			return "", ErrScopeEscalation
		}
		if !anyImplies(client.MaxScopes, scope) {
			return "", ErrScopeEscalation
		}
	}

	grant := &Grant{
		ID:          s.nextGrantIDLocked(),
		ClientID:    childID,
		Subject:     subject,
		ParentID:    parent.ID,
		Scopes:      cloneScopes(requested),
		Ceiling:     intersectScopes(parent.Ceiling, client.MaxScopes),
		MayDelegate: mayDelegate,
		active:      true,
	}
	s.grants = append(s.grants, grant)
	s.byID[grant.ID] = grant
	return grant.ID, nil
}

// StepUp 按证据为委托补授增量作用域。
func (s *ScopeCeiling) StepUp(grantID string, additions, evidence []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	grant, ok := s.byID[grantID]
	if !ok {
		return ErrUnknownGrant
	}
	if !grant.active {
		return ErrGrantRevoked
	}

	added, err := expandScopes(additions, false)
	if err != nil {
		return err
	}
	proof, err := expandScopes(evidence, true)
	if err != nil {
		return err
	}

	// 已被当前作用域蕴含的新增项直接跳过，不能再靠当前持有集合充当证据。
	effective := make([]string, 0, len(added))
	for _, scope := range added {
		if anyImplies(grant.Scopes, scope) {
			continue
		}
		effective = append(effective, scope)
	}
	if len(effective) == 0 {
		return nil
	}

	// 新增项必须落在节点创建时抄下的上限快照内。
	for _, scope := range effective {
		if !anyImplies(grant.Ceiling, scope) {
			return ErrCeilingExceeded
		}
	}

	// 证据必须逐项蕴含每个真正新增的作用域，否则整次不生效。
	for _, scope := range effective {
		if !anyImplies(proof, scope) {
			return ErrUpgradeUncovered
		}
	}

	grant.Scopes = mergeScopes(grant.Scopes, effective)
	s.stepUps++
	return nil
}

// Scopes 返回委托当前持有的作用域（字典序具体动作副本）。
func (s *ScopeCeiling) Scopes(grantID string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	grant, ok := s.byID[grantID]
	if !ok {
		return nil, ErrUnknownGrant
	}
	if !grant.active {
		return nil, ErrGrantRevoked
	}
	return cloneScopes(grant.Scopes), nil
}

// Check 判断委托是否持有指定作用域；required 中的星号先展开。
func (s *ScopeCeiling) Check(grantID, required string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	grant, ok := s.byID[grantID]
	if !ok {
		return ErrUnknownGrant
	}
	if !grant.active {
		return ErrGrantRevoked
	}

	needed, err := expandScopes([]string{required}, false)
	if err != nil {
		return err
	}
	for _, scope := range needed {
		if !anyImplies(grant.Scopes, scope) {
			return ErrScopeDenied
		}
	}
	return nil
}

// Revoke 撤销委托及其全部后代，返回本次真正由有效变为撤销的节点数。
func (s *ScopeCeiling) Revoke(grantID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	root, ok := s.byID[grantID]
	if !ok {
		return 0
	}

	children := make(map[string][]*Grant)
	for _, grant := range s.grants {
		if grant.ParentID != "" {
			children[grant.ParentID] = append(children[grant.ParentID], grant)
		}
	}

	revoked := 0
	queue := []*Grant{root}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if current.active {
			current.active = false
			revoked++
		}
		queue = append(queue, children[current.ID]...)
	}
	return revoked
}

// Snapshot 导出委托树状态；持锁复制，保证作用域与撤销状态同一时刻。
func (s *ScopeCeiling) Snapshot() (CeilingState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	clients := make([]Client, 0, len(s.clients))
	for _, client := range s.clients {
		clients = append(clients, Client{
			ID:        client.ID,
			MaxScopes: cloneScopes(client.MaxScopes),
		})
	}
	sort.Slice(clients, func(i, j int) bool { return clients[i].ID < clients[j].ID })

	grants := make([]GrantState, 0, len(s.grants))
	revoked := 0
	for _, grant := range s.grants {
		if !grant.active {
			revoked++
		}
		grants = append(grants, GrantState{
			ID:          grant.ID,
			ClientID:    grant.ClientID,
			Subject:     grant.Subject,
			ParentID:    grant.ParentID,
			Scopes:      cloneScopes(grant.Scopes),
			Ceiling:     cloneScopes(grant.Ceiling),
			MayDelegate: grant.MayDelegate,
			Active:      grant.active,
		})
	}

	return CeilingState{
		Version: snapshotVersion,
		Clients: clients,
		Grants:  grants,
		NextSeq: s.nextSeq,
		Revoked: revoked,
		StepUps: s.stepUps,
	}, nil
}

// Restore 从版本 1 的快照恢复委托树。
func (s *ScopeCeiling) Restore(st CeilingState) error {
	if st.Version != snapshotVersion {
		return ErrStateMismatch
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	clients := make(map[string]Client, len(st.Clients))
	for _, client := range st.Clients {
		clients[client.ID] = Client{
			ID:        client.ID,
			MaxScopes: cloneScopes(client.MaxScopes),
		}
	}

	grants := make([]*Grant, 0, len(st.Grants))
	byID := make(map[string]*Grant, len(st.Grants))
	for _, record := range st.Grants {
		grant := &Grant{
			ID:          record.ID,
			ClientID:    record.ClientID,
			Subject:     record.Subject,
			ParentID:    record.ParentID,
			Scopes:      cloneScopes(record.Scopes),
			Ceiling:     cloneScopes(record.Ceiling),
			MayDelegate: record.MayDelegate,
			active:      record.Active,
		}
		grants = append(grants, grant)
		byID[grant.ID] = grant
	}

	s.clients = clients
	s.grants = grants
	s.byID = byID
	s.nextSeq = st.NextSeq
	s.stepUps = st.StepUps
	return nil
}

// Stats 返回委托树汇总。
func (s *ScopeCeiling) Stats() CeilingStats {
	s.mu.Lock()
	defer s.mu.Unlock()

	stats := CeilingStats{
		Clients: len(s.clients),
		Grants:  len(s.grants),
		StepUps: s.stepUps,
	}
	for _, grant := range s.grants {
		if grant.active {
			stats.Active++
		} else {
			stats.Revoked++
		}
	}
	return stats
}
