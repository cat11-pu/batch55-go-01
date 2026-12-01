package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数缺失或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownAccount 表示账号没有登记。
	ErrUnknownAccount = errors.New("unknown account")
	// ErrAccountExists 表示账号已经存在。
	ErrAccountExists = errors.New("account exists")
	// ErrIdentifierTaken 表示主标识已经被其他账号或待定申请占用。
	ErrIdentifierTaken = errors.New("identifier taken")
	// ErrSameIdentifier 表示新标识与当前主标识相同。
	ErrSameIdentifier = errors.New("same identifier")
	// ErrClaimPending 表示该账号已经有一条待定申请。
	ErrClaimPending = errors.New("claim pending")
	// ErrUnknownClaim 表示申请标识不存在。
	ErrUnknownClaim = errors.New("unknown claim")
	// ErrClaimClosed 表示申请已经不在待定状态。
	ErrClaimClosed = errors.New("claim closed")
	// ErrClaimExpired 表示申请超过有效期。
	ErrClaimExpired = errors.New("claim expired")
	// ErrIdentifierNotActive 表示标识还没有成为生效主标识。
	ErrIdentifierNotActive = errors.New("identifier not active")
	// ErrProofInvalid 表示确认凭据不正确。
	ErrProofInvalid = errors.New("proof invalid")
)

// ClaimConfig 保存申请有效期与时钟。
type ClaimConfig struct {
	ClaimTTL time.Duration
	Clock    func() time.Time
}

// PendingClaim 是一条换绑申请的当前状态。
type PendingClaim struct {
	ID            string
	Account       string
	OldIdentifier string
	NewIdentifier string
	OldConfirmed  bool
	NewConfirmed  bool
	State         string
	CreatedAt     time.Time
	ExpiresAt     time.Time
}

// ClaimStats 汇总申请计数。
type ClaimStats struct {
	Requests  int
	Completed int
	Cancelled int
	Expired   int
	Rejected  int
}

// ClaimSnapshot 是账号、凭据与申请表的可持久化快照。
type ClaimSnapshot struct {
	Version   int
	Accounts  map[string]string
	Codes     map[string]string
	Claims    map[string]PendingClaim
	ByAccount map[string]string
	Seq       int
}

// ChangeClaim 管理账号主标识的换绑申请。
type ChangeClaim struct {
	cfg ClaimConfig
}

// NewChangeClaim 按实例配置创建换绑服务。
func NewChangeClaim(cfg ClaimConfig) *ChangeClaim {
	return &ChangeClaim{cfg: cfg}
}

// RegisterAccount 登记账号、主标识与确认凭据。
func (c *ChangeClaim) RegisterAccount(account, identifier, code string) error {
	return errNotImplemented
}

// SetCode 为一个标识写入确认凭据。
func (c *ChangeClaim) SetCode(identifier, code string) error {
	return errNotImplemented
}

// IdentifierFor 返回账号当前生效的主标识。
func (c *ChangeClaim) IdentifierFor(account string) (string, bool) {
	return "", false
}

// Request 发起一条换绑申请并返回申请标识。
func (c *ChangeClaim) Request(account, newIdentifier string) (string, error) {
	return "", errNotImplemented
}

// ConfirmOld 用旧标识的确认凭据完成一侧确认。
func (c *ChangeClaim) ConfirmOld(claimID, code string) error {
	return errNotImplemented
}

// ConfirmNew 用新标识的确认凭据完成另一侧确认。
func (c *ChangeClaim) ConfirmNew(claimID, code string) error {
	return errNotImplemented
}

// Cancel 取消一条待定申请。
func (c *ChangeClaim) Cancel(claimID string) error {
	return errNotImplemented
}

// Pending 查询账号当前的待定申请。
func (c *ChangeClaim) Pending(account string) (PendingClaim, bool) {
	return PendingClaim{}, false
}

// Claim 查询一条申请的状态。
func (c *ChangeClaim) Claim(claimID string) (PendingClaim, bool) {
	return PendingClaim{}, false
}

// Login 用标识与确认凭据登录。
func (c *ChangeClaim) Login(identifier, code string) (string, error) {
	return "", errNotImplemented
}

// Recover 用标识发起找回。
func (c *ChangeClaim) Recover(identifier string) (string, error) {
	return "", errNotImplemented
}

// Sweep 撤销超过有效期的申请并返回撤销数量。
func (c *ChangeClaim) Sweep() int {
	return 0
}

// Stats 返回申请计数。
func (c *ChangeClaim) Stats() ClaimStats {
	return ClaimStats{}
}

// Snapshot 导出账号、凭据与申请表。
func (c *ChangeClaim) Snapshot() ClaimSnapshot {
	return ClaimSnapshot{}
}

// Restore 从快照恢复账号、凭据与申请表。
func (c *ChangeClaim) Restore(snap ClaimSnapshot) error {
	return errNotImplemented
}
