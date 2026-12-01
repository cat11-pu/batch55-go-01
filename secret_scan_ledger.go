package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示扫描配置、路径或豁免登记参数不符合约定。
	ErrInvalidInput = errors.New("invalid input")
)

// ScanConfig 保存熵阈值与发现表容量。
type ScanConfig struct {
	Threshold float64
	Capacity  int
}

// Finding 是一条凭据发现。
type Finding struct {
	Kind        string
	Value       string
	Fingerprint string
	Entropy     float64
	Occurrences int
	Locations   []string
}

// Progress 记录已扫描文件数与跳过文件数。
type Progress struct {
	Files   int
	Scanned int
	Skipped int
}

// LedgerState 是可持久化的发现表与扫描进度。
type LedgerState struct {
	Version  int
	Findings []Finding
	Files    map[string]uint64
	Scanned  []string
	Skipped  int
	Exempted int
	Dropped  int
}

// LedgerStats 汇总发现、扫描、豁免与淘汰的计数。
type LedgerStats struct {
	Findings int
	Scanned  int
	Skipped  int
	Exempted int
	Dropped  int
}

// SecretLedger 扫描仓库里的硬编码凭据并维护跨文件发现表。
type SecretLedger struct {
	cfg ScanConfig
}

// NewLedger 按阈值与容量创建凭据账本。
func NewLedger(cfg ScanConfig) *SecretLedger {
	return &SecretLedger{cfg: cfg}
}

// ScanFile 扫描一个文件的行内容并返回它贡献的发现。
func (l *SecretLedger) ScanFile(path string, lines []string) ([]Finding, error) {
	return nil, errNotImplemented
}

// Entropy 计算字符串的香农熵。
func (l *SecretLedger) Entropy(s string) float64 {
	return 0
}

// Allow 登记一条按路径前缀与值双条件生效的豁免。
func (l *SecretLedger) Allow(pathPrefix, value string) error {
	return errNotImplemented
}

// Findings 返回按熵降序、首次出现路径升序排列的发现。
func (l *SecretLedger) Findings() []Finding {
	return nil
}

// Progress 返回扫描进度。
func (l *SecretLedger) Progress() (Progress, error) {
	return Progress{}, errNotImplemented
}

// MarkScanned 补记一个已扫描文件。
func (l *SecretLedger) MarkScanned(path string) error {
	return errNotImplemented
}

// Snapshot 导出发现表与扫描进度。
func (l *SecretLedger) Snapshot() (LedgerState, error) {
	return LedgerState{}, errNotImplemented
}

// Restore 从快照恢复发现表与扫描进度。
func (l *SecretLedger) Restore(s LedgerState) error {
	return errNotImplemented
}

// Stats 返回发现、扫描、豁免与淘汰的计数。
func (l *SecretLedger) Stats() LedgerStats {
	return LedgerStats{}
}
