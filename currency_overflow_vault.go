package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	// ErrInvalidInput 表示入参为空或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidAmount 表示发放数量不是正数。
	ErrInvalidAmount = errors.New("invalid amount")
	// ErrDuplicateAccount 表示账户已经登记过。
	ErrDuplicateAccount = errors.New("duplicate account")
	// ErrUnknownAccount 表示账户没有登记。
	ErrUnknownAccount = errors.New("unknown account")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

const snapshotVersion = 1

// VaultConfig 保存溢出仓的静态配置。
type VaultConfig struct {
	EntryTTL int64
}

// VaultEntry 是溢出仓里的一条待领取额度。
type VaultEntry struct {
	Seq       int64
	Amount    int64
	CreatedAt int64
	ExpireAt  int64
}

// GrantResult 是一次发放的结果。
type GrantResult struct {
	Account  string
	Credited int64
	Overflow int64
	Vaulted  bool
	Balance  int64
}

// ClaimResult 是一次领取的结果。
type ClaimResult struct {
	Account   string
	Claimed   int64
	Purged    int64
	Remaining int64
	Balance   int64
}

// VaultStats 是累计统计。
type VaultStats struct {
	Accounts  int
	Grants    int64
	Claims    int64
	Destroyed int64
}

// VaultState 是单个账户的可持久化状态。
type VaultState struct {
	Version      int
	Balance      int64
	Cap          int64
	Seq          int64
	Entries      []VaultEntry
	Destroyed    int64
	GrantedTotal int64
}

// accountState 是单个账户的完整内部状态。
type accountState struct {
	balance      int64
	cap          int64
	seq          int64
	entries      []VaultEntry
	destroyed    int64
	grantedTotal int64
}

// OverflowVault 维护持有量、溢出仓条目与销毁量。
type OverflowVault struct {
	mu       sync.Mutex
	cfg      VaultConfig
	accounts map[string]*accountState
	grants   int64
	claims   int64
}

// NewOverflowVault 创建一张空的溢出仓。
func NewOverflowVault(cfg VaultConfig) *OverflowVault {
	return &OverflowVault{
		cfg:      cfg,
		accounts: make(map[string]*accountState),
	}
}

// RegisterAccount 登记账户的持有量、上限与初始状态。
func (v *OverflowVault) RegisterAccount(id string, balance, cap int64) error {
	if id == "" || balance < 0 || cap < 0 || balance > cap {
		return ErrInvalidInput
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, ok := v.accounts[id]; ok {
		return ErrDuplicateAccount
	}
	v.accounts[id] = &accountState{
		balance:      balance,
		cap:          cap,
		grantedTotal: balance,
	}
	return nil
}

// SetCap 修改账户的持有上限。
func (v *OverflowVault) SetCap(accountID string, cap int64) error {
	if accountID == "" || cap < 0 {
		return ErrInvalidInput
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	account, ok := v.accounts[accountID]
	if !ok {
		return ErrUnknownAccount
	}
	account.cap = cap
	return nil
}

// Grant 给账户发放货币，超过上限的部分进入溢出仓。
func (v *OverflowVault) Grant(accountID string, amount, now int64) (GrantResult, error) {
	if amount <= 0 {
		return GrantResult{}, ErrInvalidAmount
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	account, ok := v.accounts[accountID]
	if !ok {
		return GrantResult{}, ErrUnknownAccount
	}

	space := account.cap - account.balance
	if space < 0 {
		space = 0
	}
	credited := amount
	if credited > space {
		credited = space
	}
	overflow := amount - credited

	account.balance += credited
	account.grantedTotal += amount

	vaulted := false
	if overflow > 0 {
		account.seq++
		account.entries = append(account.entries, VaultEntry{
			Seq:       account.seq,
			Amount:    overflow,
			CreatedAt: now,
			ExpireAt:  now + v.cfg.EntryTTL,
		})
		sortEntries(account.entries)
		vaulted = true
	}

	v.grants++
	return GrantResult{
		Account:  accountID,
		Credited: credited,
		Overflow: overflow,
		Vaulted:  vaulted,
		Balance:  account.balance,
	}, nil
}

// Claim 先清理过期条目，再按到期顺序把仓内额度领回持有量。
func (v *OverflowVault) Claim(accountID string, now int64) (ClaimResult, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	account, ok := v.accounts[accountID]
	if !ok {
		return ClaimResult{}, ErrUnknownAccount
	}

	v.claims++
	result := ClaimResult{Account: accountID, Balance: account.balance}

	// 持有量已经达到上限：不清理、不领取、不产生销毁。
	if account.balance >= account.cap {
		result.Remaining = entriesSum(account.entries)
		return result, nil
	}

	// 先清理严格早于当前时刻的过期条目并计入销毁。
	if len(account.entries) > 0 {
		kept := account.entries[:0]
		for _, entry := range account.entries {
			if entry.ExpireAt < now {
				account.destroyed += entry.Amount
				result.Purged += entry.Amount
			} else {
				kept = append(kept, entry)
			}
		}
		account.entries = kept
	}

	// 再按到期时刻、入库序号升序领取，单条可部分领回。
	space := account.cap - account.balance
	for i := range account.entries {
		if space <= 0 {
			break
		}
		take := account.entries[i].Amount
		if take > space {
			take = space
		}
		account.entries[i].Amount -= take
		account.balance += take
		space -= take
		result.Claimed += take
	}

	kept := account.entries[:0]
	for _, entry := range account.entries {
		if entry.Amount > 0 {
			kept = append(kept, entry)
		}
	}
	account.entries = kept

	result.Balance = account.balance
	result.Remaining = entriesSum(account.entries)
	return result, nil
}

// Balance 返回账户当前持有量。
func (v *OverflowVault) Balance(accountID string) int64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	if account, ok := v.accounts[accountID]; ok {
		return account.balance
	}
	return 0
}

// Entries 返回账户溢出仓里的条目副本。
func (v *OverflowVault) Entries(accountID string) []VaultEntry {
	v.mu.Lock()
	defer v.mu.Unlock()
	account, ok := v.accounts[accountID]
	if !ok || len(account.entries) == 0 {
		return nil
	}
	entries := make([]VaultEntry, len(account.entries))
	copy(entries, account.entries)
	return entries
}

// Purge 清理所有账户里严格早于当前时刻的条目。
func (v *OverflowVault) Purge(now int64) int64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	total := int64(0)
	for _, account := range v.accounts {
		if len(account.entries) == 0 {
			continue
		}
		kept := account.entries[:0]
		for _, entry := range account.entries {
			if entry.ExpireAt < now {
				account.destroyed += entry.Amount
				total += entry.Amount
			} else {
				kept = append(kept, entry)
			}
		}
		account.entries = kept
	}
	return total
}

// Snapshot 导出单个账户的持有量、条目与销毁量。
func (v *OverflowVault) Snapshot(accountID string) (VaultState, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	account, ok := v.accounts[accountID]
	if !ok {
		return VaultState{}, ErrUnknownAccount
	}
	state := VaultState{
		Version:      snapshotVersion,
		Balance:      account.balance,
		Cap:          account.cap,
		Seq:          account.seq,
		Destroyed:    account.destroyed,
		GrantedTotal: account.grantedTotal,
	}
	if len(account.entries) > 0 {
		state.Entries = make([]VaultEntry, len(account.entries))
		copy(state.Entries, account.entries)
	}
	return state, nil
}

// Restore 用快照替换单个账户的状态。
func (v *OverflowVault) Restore(accountID string, st VaultState) error {
	if st.Version != snapshotVersion {
		return ErrInvalidSnapshot
	}
	if accountID == "" || st.Balance < 0 || st.Cap < 0 || st.Balance > st.Cap ||
		st.Seq < 0 || st.Destroyed < 0 || st.GrantedTotal < 0 {
		return ErrInvalidSnapshot
	}

	entriesSumValue := int64(0)
	seenSeq := make(map[int64]struct{}, len(st.Entries))
	entries := make([]VaultEntry, 0, len(st.Entries))
	for _, entry := range st.Entries {
		if entry.Seq <= 0 || entry.Seq > st.Seq || entry.Amount <= 0 ||
			entry.ExpireAt < entry.CreatedAt {
			return ErrInvalidSnapshot
		}
		if _, dup := seenSeq[entry.Seq]; dup {
			return ErrInvalidSnapshot
		}
		seenSeq[entry.Seq] = struct{}{}
		entriesSumValue += entry.Amount
		entries = append(entries, entry)
	}

	// 复核守恒等式：持有量 + 仓内 + 销毁 == 累计发放。
	if st.Balance+entriesSumValue+st.Destroyed != st.GrantedTotal {
		return ErrInvalidSnapshot
	}

	sortEntries(entries)

	v.mu.Lock()
	defer v.mu.Unlock()
	v.accounts[accountID] = &accountState{
		balance:      st.Balance,
		cap:          st.Cap,
		seq:          st.Seq,
		entries:      entries,
		destroyed:    st.Destroyed,
		grantedTotal: st.GrantedTotal,
	}
	return nil
}

// Stats 返回账户、发放、领取与销毁计数。
func (v *OverflowVault) Stats() VaultStats {
	v.mu.Lock()
	defer v.mu.Unlock()
	stats := VaultStats{
		Accounts: len(v.accounts),
		Grants:   v.grants,
		Claims:   v.claims,
	}
	for _, account := range v.accounts {
		stats.Destroyed += account.destroyed
	}
	return stats
}

func entriesSum(entries []VaultEntry) int64 {
	total := int64(0)
	for _, entry := range entries {
		total += entry.Amount
	}
	return total
}

func sortEntries(entries []VaultEntry) {
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].ExpireAt != entries[j].ExpireAt {
			return entries[i].ExpireAt < entries[j].ExpireAt
		}
		return entries[i].Seq < entries[j].Seq
	})
}
