package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
	defaultEntityID string
}

// NewRealmTable 按默认实体创建路由表。
func NewRealmTable(defaultEntityID string) *RealmTable {
	return &RealmTable{defaultEntityID: defaultEntityID}
}

// RegisterRealm 登记一个身份提供方。
func (r *RealmTable) RegisterRealm(entityID, name string) error {
	return errNotImplemented
}

// Realm 查询一个身份提供方。
func (r *RealmTable) Realm(entityID string) (RealmInfo, bool) {
	return RealmInfo{}, false
}

// AddDomain 把域名挂到实体上。
func (r *RealmTable) AddDomain(domain, entityID string) error {
	return errNotImplemented
}

// VerifyDomain 把域名置为已验证。
func (r *RealmTable) VerifyDomain(domain string) error {
	return errNotImplemented
}

// Domain 查询一条域名路由。
func (r *RealmTable) Domain(domain string) (DomainRoute, bool) {
	return DomainRoute{}, false
}

// Route 把邮箱路由到身份提供方。
func (r *RealmTable) Route(email string) (RouteDecision, error) {
	return RouteDecision{}, errNotImplemented
}

// AddLocalAccount 登记一个本地账号名。
func (r *RealmTable) AddLocalAccount(name string) error {
	return errNotImplemented
}

// Provision 在首次联合登录时建号并绑定 subject。
func (r *RealmTable) Provision(email, subject string) (ProvisionResult, error) {
	return ProvisionResult{}, errNotImplemented
}

// Owner 返回 subject 当前归属的账号名。
func (r *RealmTable) Owner(subject string) (string, bool) {
	return "", false
}

// Lookup 查询账号信息。
func (r *RealmTable) Lookup(account string) (AccountInfo, bool) {
	return AccountInfo{}, false
}

// Accounts 返回全部账号名。
func (r *RealmTable) Accounts() []string {
	return nil
}

// Stats 返回实体、域名、账号与建号计数。
func (r *RealmTable) Stats() RealmStats {
	return RealmStats{}
}

// Snapshot 导出实体、域名、账号与统计。
func (r *RealmTable) Snapshot() RealmSnapshot {
	return RealmSnapshot{}
}

// Restore 从快照恢复状态。
func (r *RealmTable) Restore(snap RealmSnapshot) error {
	return errNotImplemented
}
