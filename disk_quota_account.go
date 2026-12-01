package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示配额参数、用户组或文件路径不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrBlockHardLimit 表示新块用量会越过硬限。
	ErrBlockHardLimit = errors.New("block hard limit")
	// ErrInodeHardLimit 表示新建条目会越过 inode 硬限。
	ErrInodeHardLimit = errors.New("inode hard limit")
	// ErrBlockGraceExpired 表示块维度软限宽限期已过。
	ErrBlockGraceExpired = errors.New("block grace expired")
	// ErrInodeGraceExpired 表示 inode 维度软限宽限期已过。
	ErrInodeGraceExpired = errors.New("inode grace expired")
	// ErrNoSuchFile 表示账本里没有这条文件记录。
	ErrNoSuchFile = errors.New("no such file")
)

// QuotaSpec 一维配额的上软下限与宽限期，0 表示不限制。
type QuotaSpec struct {
	BlockSoft int64
	BlockHard int64
	InodeSoft int64
	InodeHard int64
	Grace     int64
}

// Usage 是一对用户与组的当前用量。
type Usage struct {
	Blocks int64
	Files  int64
}

// FileRecord 是账本里一条文件记录。
type FileRecord struct {
	User   string
	Group  string
	Path   string
	Blocks int64
}

// GraceState 是一对用户与组在某个判定维度上的宽限期进度。
type GraceState struct {
	User        string
	Group       string
	Scope       string
	BlockStart  int64
	BlockActive bool
	InodeStart  int64
	InodeActive bool
}

// QuotaStats 汇总配额配置与账本计数。
type QuotaStats struct {
	Users    int
	Groups   int
	Files    int
	Blocks   int64
	Rejected int
}

// QuotaSnapshot 是配额配置、文件账本与宽限期进度的可持久化快照。
type QuotaSnapshot struct {
	Version      int
	DefaultGrace int64
	Users        map[string]QuotaSpec
	Groups       map[string]QuotaSpec
	Files        []FileRecord
	Graces       []GraceState
}

// QuotaLedger 按用户与组双维度记账块用量与 inode 数，并在写入前判定配额。
type QuotaLedger struct{}

// NewQuotaLedger 创建空账本，grace 是未在配额里单独指定时的默认宽限期。
func NewQuotaLedger(grace int64) *QuotaLedger {
	return &QuotaLedger{}
}

// SetUserQuota 设置或覆盖一个用户的配额。
func (l *QuotaLedger) SetUserQuota(user string, spec QuotaSpec) error {
	return errNotImplemented
}

// SetGroupQuota 设置或覆盖一个组的配额。
func (l *QuotaLedger) SetGroupQuota(group string, spec QuotaSpec) error {
	return errNotImplemented
}

// UserQuota 返回用户配额。
func (l *QuotaLedger) UserQuota(user string) (QuotaSpec, bool) {
	return QuotaSpec{}, false
}

// GroupQuota 返回组配额。
func (l *QuotaLedger) GroupQuota(group string) (QuotaSpec, bool) {
	return QuotaSpec{}, false
}

// Write 在 now 时刻尝试写入 blocks 个块，必要时新建文件条目。
func (l *QuotaLedger) Write(user, group, path string, blocks int64, now int64) error {
	return errNotImplemented
}

// Remove 删除一条文件记录并释放它的块与 inode 占用。
func (l *QuotaLedger) Remove(user, group, path string) error {
	return errNotImplemented
}

// Usage 返回一对用户与组的当前用量。
func (l *QuotaLedger) Usage(user, group string) Usage {
	return Usage{}
}

// FileSize 返回一条文件记录的块数。
func (l *QuotaLedger) FileSize(user, group, path string) (int64, bool) {
	return 0, false
}

// Files 返回一对用户与组下的文件路径，按字典序排列。
func (l *QuotaLedger) Files(user, group string) []string {
	return nil
}

// Stats 返回配额配置与账本计数。
func (l *QuotaLedger) Stats() QuotaStats {
	return QuotaStats{}
}

// Snapshot 导出配额配置、文件账本与宽限期进度。
func (l *QuotaLedger) Snapshot() QuotaSnapshot {
	return QuotaSnapshot{}
}

// Restore 从快照重建账本。
func (l *QuotaLedger) Restore(snap QuotaSnapshot) error {
	return errNotImplemented
}
