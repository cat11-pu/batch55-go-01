package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
	cfg RehashConfig
}

// NewRehashLadder 按配置创建代际阶梯。
func NewRehashLadder(cfg RehashConfig) *RehashLadder {
	return &RehashLadder{cfg: cfg}
}

// HashPassword 按口令、盐与代际派生十六进制哈希。
func HashPassword(secret, salt string, generation int) string {
	return ""
}

// CurrentGeneration 返回当前代。
func (l *RehashLadder) CurrentGeneration() int {
	return 0
}

// MinGeneration 返回支持下限。
func (l *RehashLadder) MinGeneration() int {
	return 0
}

// SetCurrentGeneration 把当前代推进到指定值。
func (l *RehashLadder) SetCurrentGeneration(gen int) error {
	return errNotImplemented
}

// Register 在当前代登记一条口令。
func (l *RehashLadder) Register(account, secret, salt string) error {
	return errNotImplemented
}

// Import 放入一条外部迁移来的记录。
func (l *RehashLadder) Import(rec StoredCredential) error {
	return errNotImplemented
}

// Verify 校验口令并在成功后按当前代重算。
func (l *RehashLadder) Verify(account, secret string) (VerifyResult, error) {
	return VerifyResult{}, errNotImplemented
}

// Stored 查询账号的存储记录。
func (l *RehashLadder) Stored(account string) (StoredCredential, bool) {
	return StoredCredential{}, false
}

// UpgradeCount 返回账号的升级写入次数。
func (l *RehashLadder) UpgradeCount(account string) int {
	return 0
}

// Stats 返回账号、代际、升级与失败计数。
func (l *RehashLadder) Stats() LadderStats {
	return LadderStats{}
}

// Snapshot 导出代际配置、记录与升级计数。
func (l *RehashLadder) Snapshot() LadderSnapshot {
	return LadderSnapshot{}
}

// Restore 从快照恢复状态。
func (l *RehashLadder) Restore(snap LadderSnapshot) error {
	return errNotImplemented
}
