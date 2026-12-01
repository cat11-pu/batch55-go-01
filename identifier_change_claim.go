package task

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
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

// 申请状态取值。
const (
	claimStatePending   = "pending"
	claimStateApplied   = "applied"
	claimStateCancelled = "cancelled"
	claimStateExpired   = "expired"
	snapshotVersion     = 1
)

// ChangeClaim 管理账号主标识的换绑申请。
//
// 换绑状态表（主标识取值与待定期新标识的登录/找回返回码）：
//
//	| 申请状态               | OldConfirmed | NewConfirmed | IdentifierFor | 新标识 Login/Recover |
//	|------------------------|--------------|--------------|---------------|------------------------|
//	| 只确认新标识（待定）   | false        | true         | 旧标识        | ErrIdentifierNotActive |
//	| 只确认旧标识（待定）   | true         | false        | 旧标识        | ErrIdentifierNotActive |
//	| 两侧齐备（applied）   | true         | true         | 新标识        | 正常返回账号           |
//
// 待定期间无论确认到哪一侧，生效主标识始终是旧标识；新标识处于冻结状态，
// 登录与找回一律返回 ErrIdentifierNotActive。
type ChangeClaim struct {
	mu  sync.Mutex
	cfg ClaimConfig
	now func() time.Time

	accounts  map[string]string       // 账号 -> 当前生效主标识
	codes     map[string]string       // 标识 -> 确认凭据
	claims    map[string]PendingClaim // 申请 ID -> 申请记录（申请表）
	byAccount map[string]string       // 账号 -> 待定申请 ID
	frozen    map[string]string       // 冻结的新标识 -> 待定申请 ID
	seq       int
	stats     ClaimStats
}

// NewChangeClaim 按实例配置创建换绑服务。
func NewChangeClaim(cfg ClaimConfig) *ChangeClaim {
	clock := cfg.Clock
	if clock == nil {
		clock = time.Now
	}
	return &ChangeClaim{
		cfg:       cfg,
		now:       clock,
		accounts:  make(map[string]string),
		codes:     make(map[string]string),
		claims:    make(map[string]PendingClaim),
		byAccount: make(map[string]string),
		frozen:    make(map[string]string),
	}
}

func (c *ChangeClaim) currentTime() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// ensureLocked 惰性初始化内部表，保证零值 ChangeClaim 也可直接使用。
// 调用方必须持有 c.mu。
func (c *ChangeClaim) ensureLocked() {
	if c.now == nil {
		c.now = time.Now
	}
	if c.accounts == nil {
		c.accounts = make(map[string]string)
	}
	if c.codes == nil {
		c.codes = make(map[string]string)
	}
	if c.claims == nil {
		c.claims = make(map[string]PendingClaim)
	}
	if c.byAccount == nil {
		c.byAccount = make(map[string]string)
	}
	if c.frozen == nil {
		c.frozen = make(map[string]string)
	}
}

// accountForIdentifierLocked 返回标识当前对应的生效账号。
// 调用方必须持有 c.mu。
func (c *ChangeClaim) accountForIdentifierLocked(identifier string) (string, bool) {
	for account, primary := range c.accounts {
		if primary == identifier {
			return account, true
		}
	}
	return "", false
}

// identifierTakenLocked 判断标识是否已被其他账号的生效主标识或待定冻结占用。
// 调用方必须持有 c.mu。
func (c *ChangeClaim) identifierTakenLocked(identifier, account string) bool {
	for owner, primary := range c.accounts {
		if primary == identifier && owner != account {
			return true
		}
	}
	if _, ok := c.frozen[identifier]; ok {
		return true
	}
	return false
}

// releaseLocked 是过期撤销与主动取消共用的唯一释放路径：
// 把申请置为终态、移除账号待定索引并解除新标识冻结，不留下悬空冻结项。
// 调用方必须持有 c.mu。
func (c *ChangeClaim) releaseLocked(claim PendingClaim, state string) {
	claim.State = state
	c.claims[claim.ID] = claim
	delete(c.byAccount, claim.Account)
	delete(c.frozen, claim.NewIdentifier)
	switch state {
	case claimStateCancelled:
		c.stats.Cancelled++
	case claimStateExpired:
		c.stats.Expired++
	}
}

// expireIfDueLocked 在申请超过有效期时走统一释放逻辑撤销它。
// 返回撤销后的记录，以及调用后申请是否仍处于待定。
// 调用方必须持有 c.mu。
func (c *ChangeClaim) expireIfDueLocked(claim PendingClaim) (PendingClaim, bool) {
	if claim.State != claimStatePending || !c.currentTime().After(claim.ExpiresAt) {
		return claim, claim.State == claimStatePending
	}
	c.releaseLocked(claim, claimStateExpired)
	return c.claims[claim.ID], false
}

// applyLocked 在两侧凭据齐备后切换主标识、结束申请并解除冻结。
// 调用方必须持有 c.mu。
func (c *ChangeClaim) applyLocked(claim PendingClaim) {
	claim.State = claimStateApplied
	claim.OldConfirmed = true
	claim.NewConfirmed = true
	c.claims[claim.ID] = claim
	c.accounts[claim.Account] = claim.NewIdentifier
	delete(c.byAccount, claim.Account)
	delete(c.frozen, claim.NewIdentifier)
	c.stats.Completed++
}

// rebuildIndexesLocked 从申请表重建账号待定索引与冻结关系，供 Restore 使用。
// 调用方必须持有 c.mu。
func (c *ChangeClaim) rebuildIndexesLocked() {
	c.byAccount = make(map[string]string)
	c.frozen = make(map[string]string)
	for id, claim := range c.claims {
		if claim.State == "" {
			claim.State = claimStatePending
			c.claims[id] = claim
		}
		if claim.State != claimStatePending {
			continue
		}
		c.byAccount[claim.Account] = id
		c.frozen[claim.NewIdentifier] = id
	}
}

func cloneStringMap(src map[string]string) map[string]string {
	dst := make(map[string]string, len(src))
	for key, value := range src {
		dst[key] = value
	}
	return dst
}

func cloneClaimMap(src map[string]PendingClaim) map[string]PendingClaim {
	dst := make(map[string]PendingClaim, len(src))
	for key, value := range src {
		dst[key] = value
	}
	return dst
}

// RegisterAccount 登记账号、主标识与确认凭据。
func (c *ChangeClaim) RegisterAccount(account, identifier, code string) error {
	if account == "" || identifier == "" || code == "" {
		return ErrInvalidInput
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	c.ensureLocked()

	if _, exists := c.accounts[account]; exists {
		return ErrAccountExists
	}
	if c.identifierTakenLocked(identifier, account) {
		return ErrIdentifierTaken
	}
	c.accounts[account] = identifier
	c.codes[identifier] = code
	return nil
}

// SetCode 为一个标识写入确认凭据。
func (c *ChangeClaim) SetCode(identifier, code string) error {
	if identifier == "" || code == "" {
		return ErrInvalidInput
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureLocked()
	c.codes[identifier] = code
	return nil
}

// IdentifierFor 返回账号当前生效的主标识。
func (c *ChangeClaim) IdentifierFor(account string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureLocked()
	identifier, ok := c.accounts[account]
	return identifier, ok
}

// Request 发起一条换绑申请并返回申请标识。
func (c *ChangeClaim) Request(account, newIdentifier string) (string, error) {
	if account == "" || newIdentifier == "" {
		return "", ErrInvalidInput
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.ensureLocked()

	current, registered := c.accounts[account]
	if !registered {
		return "", ErrUnknownAccount
	}

	// 同一账号只允许一条待定申请；未过期时直接拒绝且不动原申请任何字段。
	if pendingID, hasPending := c.byAccount[account]; hasPending {
		if pending, ok := c.claims[pendingID]; ok && pending.State == claimStatePending {
			if _, stillPending := c.expireIfDueLocked(pending); stillPending {
				return "", ErrClaimPending
			}
		} else {
			delete(c.byAccount, account)
		}
	}

	if newIdentifier == current {
		return "", ErrSameIdentifier
	}
	if _, hasCode := c.codes[newIdentifier]; !hasCode {
		return "", ErrInvalidInput
	}
	if c.identifierTakenLocked(newIdentifier, account) {
		return "", ErrIdentifierTaken
	}

	c.seq++
	claimID := fmt.Sprintf("claim-%d", c.seq)
	now := c.currentTime()
	claim := PendingClaim{
		ID:            claimID,
		Account:       account,
		OldIdentifier: current,
		NewIdentifier: newIdentifier,
		State:         claimStatePending,
		CreatedAt:     now,
		ExpiresAt:     now.Add(c.cfg.ClaimTTL),
	}
	c.claims[claimID] = claim
	c.byAccount[account] = claimID
	c.frozen[newIdentifier] = claimID
	c.stats.Requests++
	return claimID, nil
}

// ConfirmOld 用旧标识的确认凭据完成一侧确认。
func (c *ChangeClaim) ConfirmOld(claimID, code string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureLocked()
	return c.confirmSideLocked(claimID, code, true)
}

// ConfirmNew 用新标识的确认凭据完成另一侧确认。
func (c *ChangeClaim) ConfirmNew(claimID, code string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureLocked()
	return c.confirmSideLocked(claimID, code, false)
}

// confirmSideLocked 核对单侧凭据并点亮该侧；两侧齐备时在同一临界区内切换主标识。
// 调用方必须持有 c.mu，因此读到的申请与凭据来自同一时刻。
func (c *ChangeClaim) confirmSideLocked(claimID, code string, oldSide bool) error {
	claim, ok := c.claims[claimID]
	if !ok {
		return ErrUnknownClaim
	}

	alreadyConfirmed := claim.OldConfirmed
	identifier := claim.OldIdentifier
	if !oldSide {
		alreadyConfirmed = claim.NewConfirmed
		identifier = claim.NewIdentifier
	}
	// 同一侧的重复确认按幂等处理：直接返回，不校验改写、更不会点亮另一侧。
	if alreadyConfirmed {
		return nil
	}

	if claim.State != claimStatePending {
		if claim.State == claimStateExpired {
			return ErrClaimExpired
		}
		return ErrClaimClosed
	}
	if c.currentTime().After(claim.ExpiresAt) {
		c.releaseLocked(claim, claimStateExpired)
		return ErrClaimExpired
	}

	expected, hasCode := c.codes[identifier]
	if !hasCode || expected != code {
		c.stats.Rejected++
		return ErrProofInvalid
	}

	if oldSide {
		claim.OldConfirmed = true
	} else {
		claim.NewConfirmed = true
	}
	if claim.OldConfirmed && claim.NewConfirmed {
		c.applyLocked(claim)
	} else {
		c.claims[claimID] = claim
	}
	return nil
}

// Cancel 取消一条待定申请。
func (c *ChangeClaim) Cancel(claimID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.ensureLocked()

	claim, ok := c.claims[claimID]
	if !ok {
		return ErrUnknownClaim
	}
	if claim.State != claimStatePending {
		if claim.State == claimStateExpired {
			return ErrClaimExpired
		}
		return ErrClaimClosed
	}
	if c.currentTime().After(claim.ExpiresAt) {
		c.releaseLocked(claim, claimStateExpired)
		return ErrClaimExpired
	}
	c.releaseLocked(claim, claimStateCancelled)
	return nil
}

// Pending 查询账号当前的待定申请。
func (c *ChangeClaim) Pending(account string) (PendingClaim, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.ensureLocked()

	claimID, ok := c.byAccount[account]
	if !ok {
		return PendingClaim{}, false
	}
	claim, ok := c.claims[claimID]
	if !ok || claim.State != claimStatePending {
		return PendingClaim{}, false
	}
	claim, stillPending := c.expireIfDueLocked(claim)
	if !stillPending {
		return PendingClaim{}, false
	}
	return claim, true
}

// Claim 查询一条申请的状态。
func (c *ChangeClaim) Claim(claimID string) (PendingClaim, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureLocked()
	claim, ok := c.claims[claimID]
	return claim, ok
}

// Login 用标识与确认凭据登录。
func (c *ChangeClaim) Login(identifier, code string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.ensureLocked()

	account, active := c.accountForIdentifierLocked(identifier)
	if !active {
		// 待定冻结中的新标识尚未成为生效主标识，即使凭据正确也拒绝。
		return "", ErrIdentifierNotActive
	}
	expected, hasCode := c.codes[identifier]
	if !hasCode || expected != code {
		return "", ErrProofInvalid
	}
	return account, nil
}

// Recover 用标识发起找回。
func (c *ChangeClaim) Recover(identifier string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.ensureLocked()

	account, active := c.accountForIdentifierLocked(identifier)
	if !active {
		return "", ErrIdentifierNotActive
	}
	return account, nil
}

// Sweep 撤销超过有效期的申请并返回撤销数量。
func (c *ChangeClaim) Sweep() int {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.ensureLocked()

	expiredIDs := make([]string, 0)
	for claimID, claim := range c.claims {
		if claim.State == claimStatePending && c.currentTime().After(claim.ExpiresAt) {
			expiredIDs = append(expiredIDs, claimID)
		}
	}
	for _, claimID := range expiredIDs {
		c.releaseLocked(c.claims[claimID], claimStateExpired)
	}
	return len(expiredIDs)
}

// Stats 返回申请计数。
func (c *ChangeClaim) Stats() ClaimStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureLocked()
	return c.stats
}

// Snapshot 导出账号、凭据与申请表。
func (c *ChangeClaim) Snapshot() ClaimSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureLocked()
	return ClaimSnapshot{
		Version:   snapshotVersion,
		Accounts:  cloneStringMap(c.accounts),
		Codes:     cloneStringMap(c.codes),
		Claims:    cloneClaimMap(c.claims),
		ByAccount: cloneStringMap(c.byAccount),
		Seq:       c.seq,
	}
}

// Restore 从快照恢复账号、凭据与申请表。
func (c *ChangeClaim) Restore(snap ClaimSnapshot) error {
	if snap.Version != snapshotVersion {
		return ErrInvalidInput
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.accounts = cloneStringMap(snap.Accounts)
	c.codes = cloneStringMap(snap.Codes)
	c.claims = cloneClaimMap(snap.Claims)
	c.byAccount = make(map[string]string)
	c.frozen = make(map[string]string)
	c.seq = snap.Seq
	if c.seq < len(c.claims) {
		c.seq = len(c.claims)
	}
	c.stats = ClaimStats{}
	c.rebuildIndexesLocked()
	return nil
}
