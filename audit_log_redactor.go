package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示记录、规则或版本号不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrOutOfOrder 表示显式序号小于当前段已写入的最大序号。
	ErrOutOfOrder = errors.New("sequence out of order")
	// ErrNoSegment 表示段索引不存在。
	ErrNoSegment = errors.New("no such segment")
)

// RedactMode 是字段脱敏方式。
type RedactMode string

const (
	// RedactMask 表示整体替换为固定掩码。
	RedactMask RedactMode = "mask"
	// RedactTail 表示保留末尾若干字符，其余替换为星号。
	RedactTail RedactMode = "tail"
)

// RedactRule 是一条字段脱敏规则。
type RedactRule struct {
	Field  string
	Prefix bool
	Mode   RedactMode
	Keep   int
}

// AuditRecord 是一条结构化审计记录。
type AuditRecord struct {
	Seq    int
	Kind   string
	Fields map[string]string
}

// SegmentConfig 是分段容量与脱敏规则配置。
type SegmentConfig struct {
	MaxRecords int
	Rules      []RedactRule
}

// SegmentInfo 描述一个段的范围。
type SegmentInfo struct {
	Index    int
	Records  int
	FirstSeq int
	LastSeq  int
}

// SeqRange 是一段连续序号的闭区间。
type SeqRange struct {
	From int
	To   int
}

// SegmentStats 汇总写入、重复、脱敏与轮转计数。
type SegmentStats struct {
	Written    int
	Duplicates int
	Redacted   int
	Rotations  int
}

// SegmentState 是写入器的可持久化快照。
type SegmentState struct {
	Version  int
	Segments [][]AuditRecord
	Stats    SegmentStats
}

// AuditSegmentWriter 按段写入脱敏后的审计记录并记账序号连续性。
type AuditSegmentWriter struct {
	cfg SegmentConfig
}

// NewAuditSegmentWriter 按配置创建分段写入器。
func NewAuditSegmentWriter(cfg SegmentConfig) *AuditSegmentWriter {
	return &AuditSegmentWriter{cfg: cfg}
}

// Append 写入一条记录并返回落入的段索引。
func (w *AuditSegmentWriter) Append(rec AuditRecord) (int, error) {
	return 0, errNotImplemented
}

// Segment 返回指定段的元数据。
func (w *AuditSegmentWriter) Segment(index int) (SegmentInfo, bool) {
	return SegmentInfo{}, false
}

// Segments 按索引返回全部段元数据。
func (w *AuditSegmentWriter) Segments() []SegmentInfo {
	return nil
}

// Records 返回指定段内的全部记录。
func (w *AuditSegmentWriter) Records(index int) ([]AuditRecord, error) {
	return nil, errNotImplemented
}

// RecordAt 返回指定段内某个序号的记录。
func (w *AuditSegmentWriter) RecordAt(index, seq int) (AuditRecord, bool) {
	return AuditRecord{}, false
}

// Gaps 返回指定段内缺失的序号区间。
func (w *AuditSegmentWriter) Gaps(index int) []SeqRange {
	return nil
}

// Duplicates 返回被丢弃的重复记录数。
func (w *AuditSegmentWriter) Duplicates() int {
	return 0
}

// Total 返回全部段内已写入的记录数。
func (w *AuditSegmentWriter) Total() int {
	return 0
}

// Current 返回当前段索引，尚未写入时为 -1。
func (w *AuditSegmentWriter) Current() int {
	return 0
}

// Stats 返回写入、重复、脱敏与轮转计数。
func (w *AuditSegmentWriter) Stats() SegmentStats {
	return SegmentStats{}
}

// Snapshot 导出全部段、脱敏后的记录与计数。
func (w *AuditSegmentWriter) Snapshot() (SegmentState, error) {
	return SegmentState{}, errNotImplemented
}

// Restore 从快照恢复全部段与计数。
func (w *AuditSegmentWriter) Restore(state SegmentState) error {
	return errNotImplemented
}

// SetRules 替换脱敏规则集。
func (w *AuditSegmentWriter) SetRules(rules []RedactRule) error {
	return errNotImplemented
}
