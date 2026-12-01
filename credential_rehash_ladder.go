package task

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
)

var (
	// ErrInvalidInput 表示参数缺失或代际取值非法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrAccountExists 表示账号已经存在记录。
	ErrAccountExists = errors.New("account exists")
	// ErrUnknownAccount 表示账号没有任何记录。
	ErrUnknownAccount = errors.New("unknown account")
	// ErrPasswordMismatch 表示口令与存储的哈希不匹配。
	ErrPasswordMismatch = errors.New("password mismatch")
	// ErrGenerationRetired 表示存储代际低于支持下限，必须重置口令。
	ErrGenerationRetired = errors.New("generation retired")
	// ErrGenerationRegress 表示当前代不允许回退。
	ErrGenerationRegress = errors.New("generation regress")
	// ErrGenerationAhead 表示存储代际高于当前代。
	ErrGenerationAhead = errors.New("generation ahead")
)

// RehashConfig 保存当前代与支持下限。
type RehashConfig struct {
	CurrentGeneration int
	MinGeneration     int
}

// StoredCredential 是一条口令哈希记录。
type StoredCredential struct {
	Account    string
	Salt       string
	Hash       string
	Generation int
}

// VerifyResult 是一次校验的结论。
type VerifyResult struct {
	Account    string
	Generation int
	Upgraded   bool
}

// LadderStats 汇总账号、代际、升级与失败计数。
type LadderStats struct {
	Accounts    int
	Generations int
	Upgrades    int
	Failures    int
}

// LadderSnapshot 是代际配置与全部记录的可持久化快照。
type LadderSnapshot struct {
	Version  int
	Current  int
	Min      int
	Records  []StoredCredential
	Upgrades map[string]int
}

// RehashLadder 负责口令哈希的代际迁移。
type RehashLadder struct {
	mu       sync.Mutex
	current  int
	min      int
	records  map[string]StoredCredential
	upgrades map[string]int
	failures int
}

// NewRehashLadder 按配置创建代际阶梯。
// 代际从 1 起算：小于 1 的取值按 1 处理；下限高于当前代时把当前代抬到下限。
func NewRehashLadder(cfg RehashConfig) *RehashLadder {
	min := cfg.MinGeneration
	if min < 1 {
		min = 1
	}
	current := cfg.CurrentGeneration
	if current < 1 {
		current = 1
	}
	if current < min {
		current = min
	}
	return &RehashLadder{
		current:  current,
		min:      min,
		records:  make(map[string]StoredCredential),
		upgrades: make(map[string]int),
	}
}

// HashPassword 按口令、盐与代际派生十六进制哈希。
//
// 派生基于 HMAC-SHA256，迭代次数随代际线性增加（每代 1000 轮），
// 因此同一口令/盐/代际结果稳定，而代际或口令任一变化都会得到不同结果。
// sha256 输出固定为 32 字节，即 64 个十六进制字符。
func HashPassword(secret, salt string, generation int) string {
	gen := generation
	if gen < 1 {
		gen = 1
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(salt))
	digest := mac.Sum(nil)
	for i := 0; i < gen*1000; i++ {
		stage := hmac.New(sha256.New, []byte(secret))
		stage.Write(digest)
		stage.Write([]byte(salt))
		digest = stage.Sum(nil)
	}
	return hex.EncodeToString(digest)
}

// CurrentGeneration 返回当前代。
func (l *RehashLadder) CurrentGeneration() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.current
}

// MinGeneration 返回支持下限。
func (l *RehashLadder) MinGeneration() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.min
}

// SetCurrentGeneration 把当前代推进到指定值。
// 低于支持下限返回 ErrInvalidInput，回退返回 ErrGenerationRegress，相等时幂等。
func (l *RehashLadder) SetCurrentGeneration(gen int) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if gen < l.min {
		return ErrInvalidInput
	}
	if gen < l.current {
		return ErrGenerationRegress
	}
	l.current = gen
	return nil
}

// Register 在当前代登记一条口令。
func (l *RehashLadder) Register(account, secret, salt string) error {
	if account == "" || secret == "" || salt == "" {
		return ErrInvalidInput
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.records[account]; ok {
		return ErrAccountExists
	}
	l.records[account] = StoredCredential{
		Account:    account,
		Salt:       salt,
		Hash:       HashPassword(secret, salt, l.current),
		Generation: l.current,
	}
	return nil
}

// Import 放入一条外部迁移来的记录，原样保留其哈希与代际（代际允许为 0）。
func (l *RehashLadder) Import(rec StoredCredential) error {
	if rec.Account == "" || rec.Salt == "" || rec.Hash == "" {
		return ErrInvalidInput
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.records[rec.Account]; ok {
		return ErrAccountExists
	}
	l.records[rec.Account] = StoredCredential{
		Account:    rec.Account,
		Salt:       rec.Salt,
		Hash:       rec.Hash,
		Generation: rec.Generation,
	}
	return nil
}

// Verify 校验口令并在成功后按当前代重算。
//
// 升级写回前会在锁内再次比较存储代际是否仍等于读出时的值（CAS 语义），
// 因此并发成功校验最多产生一次真实写入，升级计数只加一，代际也绝不回退。
// 失败路径（未知账号、口令不匹配）只累加失败计数，不触碰任何存储记录。
func (l *RehashLadder) Verify(account, secret string) (VerifyResult, error) {
	l.mu.Lock()
	rec, ok := l.records[account]
	if !ok {
		l.failures++
		l.mu.Unlock()
		return VerifyResult{}, ErrUnknownAccount
	}
	switch {
	case rec.Generation < l.min:
		l.mu.Unlock()
		return VerifyResult{}, ErrGenerationRetired
	case rec.Generation > l.current:
		l.mu.Unlock()
		return VerifyResult{}, ErrGenerationAhead
	}
	candidate := HashPassword(secret, rec.Salt, rec.Generation)
	if !hmac.Equal([]byte(candidate), []byte(rec.Hash)) {
		l.failures++
		l.mu.Unlock()
		return VerifyResult{}, ErrPasswordMismatch
	}

	upgraded := false
	if rec.Generation < l.current {
		// 写回前确认存储代际仍等于读出时的值，防止并发把新哈希覆盖回旧参数。
		live, stillThere := l.records[account]
		if stillThere && live.Generation == rec.Generation {
			l.records[account] = StoredCredential{
				Account:    rec.Account,
				Salt:       rec.Salt,
				Hash:       HashPassword(secret, rec.Salt, l.current),
				Generation: l.current,
			}
			l.upgrades[account]++
			rec = l.records[account]
			upgraded = true
		} else {
			rec = live
		}
	}
	result := VerifyResult{
		Account:    account,
		Generation: rec.Generation,
		Upgraded:   upgraded,
	}
	l.mu.Unlock()
	return result, nil
}

// Stored 查询账号的存储记录。
func (l *RehashLadder) Stored(account string) (StoredCredential, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rec, ok := l.records[account]
	return rec, ok
}

// UpgradeCount 返回账号的升级写入次数。
func (l *RehashLadder) UpgradeCount(account string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.upgrades[account]
}

// Stats 返回账号、代际、升级与失败计数。
func (l *RehashLadder) Stats() LadderStats {
	l.mu.Lock()
	defer l.mu.Unlock()
	totalUpgrades := 0
	for _, count := range l.upgrades {
		totalUpgrades += count
	}
	return LadderStats{
		Accounts:    len(l.records),
		Generations: l.current,
		Upgrades:    totalUpgrades,
		Failures:    l.failures,
	}
}

// Snapshot 导出代际配置、记录与升级计数。
func (l *RehashLadder) Snapshot() LadderSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()
	records := make([]StoredCredential, 0, len(l.records))
	for _, rec := range l.records {
		records = append(records, rec)
	}
	upgrades := make(map[string]int, len(l.upgrades))
	for account, count := range l.upgrades {
		upgrades[account] = count
	}
	return LadderSnapshot{
		Version:  1,
		Current:  l.current,
		Min:      l.min,
		Records:  records,
		Upgrades: upgrades,
	}
}

// Restore 从快照恢复状态，只接受版本 1，记录代际与升级计数与快照保持一致。
func (l *RehashLadder) Restore(snap LadderSnapshot) error {
	if snap.Version != 1 {
		return ErrInvalidInput
	}
	min := snap.Min
	if min < 1 {
		min = 1
	}
	current := snap.Current
	if current < 1 {
		current = 1
	}
	if current < min {
		current = min
	}
	records := make(map[string]StoredCredential, len(snap.Records))
	for _, rec := range snap.Records {
		records[rec.Account] = StoredCredential{
			Account:    rec.Account,
			Salt:       rec.Salt,
			Hash:       rec.Hash,
			Generation: rec.Generation,
		}
	}
	upgrades := make(map[string]int, len(snap.Upgrades))
	for account, count := range snap.Upgrades {
		upgrades[account] = count
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.current = current
	l.min = min
	l.records = records
	l.upgrades = upgrades
	l.failures = 0
	return nil
}
