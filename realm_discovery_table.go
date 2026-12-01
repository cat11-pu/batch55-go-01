package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
	// ErrInvalidInput 表示实体、域名或账号名取值非法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrRealmExists 表示实体标识已经登记。
	ErrRealmExists = errors.New("realm exists")
	// ErrUnknownRealm 表示实体标识没有登记。
	ErrUnknownRealm = errors.New("unknown realm")
	// ErrDomainExists 表示域名已经登记。
	ErrDomainExists = errors.New("domain exists")
	// ErrDomainNotFound 表示域名没有登记。
	ErrDomainNotFound = errors.New("domain not found")
	// ErrInvalidEmail 表示邮箱缺少可用的本地段或域名。
	ErrInvalidEmail = errors.New("invalid email")
	// ErrAccountConflict 表示同名账号已经存在且不能隐式合并。
	ErrAccountConflict = errors.New("account conflict")
	// ErrSubjectTaken 表示外部 subject 已经归属其他账号。
	ErrSubjectTaken = errors.New("subject taken")
	// ErrNoRoute 表示没有可用的身份提供方。
	ErrNoRoute = errors.New("no route")
)

// RealmInfo 是一个身份提供方的登记信息。
type RealmInfo struct {
	EntityID string
	Name     string
}

// DomainRoute 是一条域名到实体的路由。
type DomainRoute struct {
	Domain   string
	EntityID string
	Verified bool
}

// RouteDecision 是一次邮箱路由的结论。
type RouteDecision struct {
	Email         string
	Domain        string
	EntityID      string
	MatchedDomain string
}

// AccountInfo 是一个本地或联合账号。
type AccountInfo struct {
	Name     string
	EntityID string
	Subject  string
	Local    bool
}

// ProvisionResult 是一次首次联合建号的结论。
type ProvisionResult struct {
	Account  string
	EntityID string
	Subject  string
	Created  bool
}

// RealmStats 汇总实体、域名、账号与建号计数。
type RealmStats struct {
	Realms     int
	Domains    int
	Verified   int
	Accounts   int
	Routes     int
	Provisions int
	Conflicts  int
}

// RealmSnapshot 是实体、域名、账号与统计的可持久化快照。
type RealmSnapshot struct {
	Version         int
	DefaultEntityID string
	Realms          []RealmInfo
	Domains         []DomainRoute
	Accounts        []AccountInfo
	Stats           RealmStats
}

// RealmTable 维护邮箱域名到身份提供方的路由。
type RealmTable struct {
	mu sync.RWMutex

	defaultEntityID string

	realms   map[string]RealmInfo
	domains  map[string]DomainRoute
	accounts map[string]AccountInfo
	owners   map[string]string

	routes     int
	provisions int
	conflicts  int
}

// NewRealmTable 按默认实体创建路由表。
func NewRealmTable(defaultEntityID string) *RealmTable {
	return &RealmTable{
		defaultEntityID: defaultEntityID,
		realms:          make(map[string]RealmInfo),
		domains:         make(map[string]DomainRoute),
		accounts:        make(map[string]AccountInfo),
		owners:          make(map[string]string),
	}
}

// normalizeDomain 统一域名的首尾空白并转小写。
func normalizeDomain(domain string) string {
	return strings.ToLower(strings.TrimSpace(domain))
}

// normalizeAccountName 统一账号名的首尾空白并转小写。
func normalizeAccountName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// normalizeEntityID 裁剪实体标识两端空白，保留大小写。
func normalizeEntityID(entityID string) string {
	return strings.TrimSpace(entityID)
}

// parseEmail 解析邮箱，返回 @ 之前的本地段与规范化后的邮箱域。
// 域取最后一个 @ 之后的部分；缺少 @、@ 在首位或末尾、域名不含点号均为非法。
func parseEmail(email string) (string, string, error) {
	at := strings.LastIndexByte(email, '@')
	if at < 0 || at == 0 || at == len(email)-1 {
		return "", "", ErrInvalidEmail
	}
	local := email[:at]
	domain := normalizeDomain(email[at+1:])
	if domain == "" || !strings.ContainsRune(domain, '.') {
		return "", "", ErrInvalidEmail
	}
	return local, domain, nil
}

// RegisterRealm 登记一个身份提供方。
func (r *RealmTable) RegisterRealm(entityID, name string) error {
	entityID = normalizeEntityID(entityID)
	name = strings.TrimSpace(name)
	if entityID == "" || name == "" {
		return ErrInvalidInput
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.realms[entityID]; exists {
		return ErrRealmExists
	}
	r.realms[entityID] = RealmInfo{EntityID: entityID, Name: name}
	return nil
}

// Realm 查询一个身份提供方。
func (r *RealmTable) Realm(entityID string) (RealmInfo, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	info, ok := r.realms[normalizeEntityID(entityID)]
	return info, ok
}

// AddDomain 把域名挂到实体上。
func (r *RealmTable) AddDomain(domain, entityID string) error {
	domainKey := normalizeDomain(domain)
	entityKey := normalizeEntityID(entityID)
	if domainKey == "" {
		return ErrInvalidInput
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.realms[entityKey]; !ok {
		return ErrUnknownRealm
	}
	if _, exists := r.domains[domainKey]; exists {
		return ErrDomainExists
	}
	r.domains[domainKey] = DomainRoute{Domain: domainKey, EntityID: entityKey, Verified: false}
	return nil
}

// VerifyDomain 把域名置为已验证；重复验证幂等。
func (r *RealmTable) VerifyDomain(domain string) error {
	key := normalizeDomain(domain)

	r.mu.Lock()
	defer r.mu.Unlock()
	route, ok := r.domains[key]
	if !ok {
		return ErrDomainNotFound
	}
	route.Verified = true
	r.domains[key] = route
	return nil
}

// Domain 查询一条域名路由。
func (r *RealmTable) Domain(domain string) (DomainRoute, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	route, ok := r.domains[normalizeDomain(domain)]
	return route, ok
}

// decideLocked 只在已验证域名中做后缀匹配，并按最长路由域名稳定选择。
// 调用方必须持有 r.mu（读锁或写锁）。
func (r *RealmTable) decideLocked(email, domain string) RouteDecision {
	decision := RouteDecision{Email: email, Domain: domain}

	bestDomain := ""
	bestLength := 0
	for key, route := range r.domains {
		if !route.Verified {
			continue
		}
		if domain != key && !strings.HasSuffix(domain, "."+key) {
			continue
		}
		if len(key) > bestLength || (len(key) == bestLength && key < bestDomain) {
			bestDomain = key
			bestLength = len(key)
		}
	}

	if bestDomain != "" {
		decision.MatchedDomain = bestDomain
		decision.EntityID = r.domains[bestDomain].EntityID
	} else {
		decision.MatchedDomain = ""
		decision.EntityID = r.defaultEntityID
	}
	return decision
}

// Route 把邮箱路由到身份提供方。
func (r *RealmTable) Route(email string) (RouteDecision, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	_, domain, err := parseEmail(email)
	if err != nil {
		return RouteDecision{}, err
	}
	decision := r.decideLocked(email, domain)
	r.routes++
	return decision, nil
}

// AddLocalAccount 预置一个本地账号名；重复预置按幂等处理。
func (r *RealmTable) AddLocalAccount(name string) error {
	key := normalizeAccountName(name)
	if key == "" {
		return ErrInvalidInput
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.accounts[key]; exists {
		return nil
	}
	r.accounts[key] = AccountInfo{Name: key, Local: true}
	return nil
}

// Provision 在首次联合登录时建号并绑定 subject。
// 建号与 subject 绑定在同一把锁内原子完成，任何冲突都不留痕迹。
func (r *RealmTable) Provision(email, subject string) (ProvisionResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	local, domain, err := parseEmail(email)
	if err != nil {
		return ProvisionResult{}, err
	}
	decision := r.decideLocked(email, domain)
	if decision.EntityID == "" {
		return ProvisionResult{}, ErrNoRoute
	}

	accountName := strings.ToLower(local)

	if owner, bound := r.owners[subject]; bound {
		if owner == accountName {
			account := r.accounts[owner]
			return ProvisionResult{
				Account:  owner,
				EntityID: account.EntityID,
				Subject:  subject,
				Created:  false,
			}, nil
		}
		return ProvisionResult{}, ErrSubjectTaken
	}

	if _, exists := r.accounts[accountName]; exists {
		r.conflicts++
		return ProvisionResult{}, ErrAccountConflict
	}

	account := AccountInfo{
		Name:     accountName,
		EntityID: decision.EntityID,
		Subject:  subject,
		Local:    false,
	}
	r.accounts[accountName] = account
	r.owners[subject] = accountName
	r.provisions++
	return ProvisionResult{
		Account:  accountName,
		EntityID: decision.EntityID,
		Subject:  subject,
		Created:  true,
	}, nil
}

// Owner 返回 subject 当前归属的账号名。
func (r *RealmTable) Owner(subject string) (string, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	name, ok := r.owners[subject]
	return name, ok
}

// Lookup 查询账号信息。
func (r *RealmTable) Lookup(account string) (AccountInfo, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	info, ok := r.accounts[normalizeAccountName(account)]
	return info, ok
}

// Accounts 按字典序返回全部账号名。
func (r *RealmTable) Accounts() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.accounts))
	for name := range r.accounts {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// statsLocked 汇总当前计数；调用方须持有锁。
func (r *RealmTable) statsLocked() RealmStats {
	verified := 0
	for _, route := range r.domains {
		if route.Verified {
			verified++
		}
	}
	return RealmStats{
		Realms:     len(r.realms),
		Domains:    len(r.domains),
		Verified:   verified,
		Accounts:   len(r.accounts),
		Routes:     r.routes,
		Provisions: r.provisions,
		Conflicts:  r.conflicts,
	}
}

// Stats 返回实体、域名、已验证、账号、路由、建号与冲突计数。
func (r *RealmTable) Stats() RealmStats {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.statsLocked()
}

// Snapshot 按实体、域名、账号排序导出可持久化快照。
func (r *RealmTable) Snapshot() RealmSnapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()

	realms := make([]RealmInfo, 0, len(r.realms))
	for _, info := range r.realms {
		realms = append(realms, info)
	}
	sort.Slice(realms, func(i, j int) bool { return realms[i].EntityID < realms[j].EntityID })

	domains := make([]DomainRoute, 0, len(r.domains))
	for _, route := range r.domains {
		domains = append(domains, route)
	}
	sort.Slice(domains, func(i, j int) bool { return domains[i].Domain < domains[j].Domain })

	accounts := make([]AccountInfo, 0, len(r.accounts))
	for _, account := range r.accounts {
		accounts = append(accounts, account)
	}
	sort.Slice(accounts, func(i, j int) bool { return accounts[i].Name < accounts[j].Name })

	return RealmSnapshot{
		Version:         1,
		DefaultEntityID: r.defaultEntityID,
		Realms:          realms,
		Domains:         domains,
		Accounts:        accounts,
		Stats:           r.statsLocked(),
	}
}

// Restore 从版本 1 的快照恢复全部状态。
func (r *RealmTable) Restore(snap RealmSnapshot) error {
	if snap.Version != 1 {
		return ErrInvalidInput
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	realms := make(map[string]RealmInfo, len(snap.Realms))
	for _, info := range snap.Realms {
		key := normalizeEntityID(info.EntityID)
		info.EntityID = key
		realms[key] = info
	}

	domains := make(map[string]DomainRoute, len(snap.Domains))
	for _, route := range snap.Domains {
		key := normalizeDomain(route.Domain)
		route.Domain = key
		domains[key] = route
	}

	accounts := make(map[string]AccountInfo, len(snap.Accounts))
	owners := make(map[string]string, len(snap.Accounts))
	for _, account := range snap.Accounts {
		key := normalizeAccountName(account.Name)
		account.Name = key
		accounts[key] = account
		if account.Subject != "" {
			owners[account.Subject] = key
		}
	}

	r.realms = realms
	r.domains = domains
	r.accounts = accounts
	r.owners = owners
	r.defaultEntityID = snap.DefaultEntityID
	r.routes = snap.Stats.Routes
	r.provisions = snap.Stats.Provisions
	r.conflicts = snap.Stats.Conflicts
	return nil
}
