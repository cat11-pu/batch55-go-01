package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示入参不满足基本形态。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidLevel 表示级别不在允许的取值内。
	ErrInvalidLevel = errors.New("invalid audit level")
	// ErrOverflow 表示缓冲里全是不可丢的级别。
	ErrOverflow = errors.New("audit buffer overflow")
	// ErrTampered 表示标记之外出现无法解释的跳号。
	ErrTampered = errors.New("audit stream tampered")
	// ErrSealOverlap 表示标记区间盖住了现存记录或已交付序号。
	ErrSealOverlap = errors.New("gap marker overlap")
	// ErrSeqRegression 表示同一纪元内序号回退或重复。
	ErrSeqRegression = errors.New("sequence regression")
)

// Level 是审计级别，数字越小越可丢。
type Level int

// 审计级别取值。
const (
	LevelInfo Level = iota
	LevelWarn
	LevelCritical
)

// LedgerConfig 保存审计缓冲的容量。
type LedgerConfig struct {
	Capacity int
}

// Entry 是一条审计记录。
type Entry struct {
	Seq     uint64
	Level   Level
	Payload string
}

// GapMarker 是被丢弃区间的标记，自身也占用一个序号。
type GapMarker struct {
	Seq  uint64
	From uint64
	To   uint64
}

// LedgerSnapshot 是导出状态。
type LedgerSnapshot struct {
	Version   int
	Epoch     int
	Next      uint64
	Records   []Entry
	Markers   []GapMarker
	Delivered []uint64
	Dropped   int
	Skipped   int
}

// LedgerStats 汇总当前状态。
type LedgerStats struct {
	Capacity  int
	Len       int
	Next      uint64
	Markers   int
	Dropped   int
	Skipped   int
	Epoch     int
	Delivered int
}

// GapLedger 是带缺口标记的审计流缓冲。
type GapLedger struct {
	cfg LedgerConfig
}

// NewGapLedger 创建审计缓冲。
func NewGapLedger(cfg LedgerConfig) *GapLedger { return &GapLedger{cfg: cfg} }

// Append 写入一条审计记录并返回分配到的序号。
func (l *GapLedger) Append(level Level, payload string) (uint64, error) {
	return 0, errNotImplemented
}

// Read 按最旧优先交付至多 n 条记录。
func (l *GapLedger) Read(n int) ([]Entry, error) { return nil, errNotImplemented }

// Peek 返回当前缓冲里的记录副本，不消耗。
func (l *GapLedger) Peek() []Entry { return nil }

// Markers 返回缺口标记列表。
func (l *GapLedger) Markers() []GapMarker { return nil }

// NextSeq 返回下一个将分配的序号。
func (l *GapLedger) NextSeq() uint64 { return 0 }

// Dropped 返回累计丢弃条数。
func (l *GapLedger) Dropped() int { return 0 }

// Skipped 返回读取时按标记跳过的序号个数。
func (l *GapLedger) Skipped() int { return 0 }

// Verify 核验序号连续性与标记区间。
func (l *GapLedger) Verify() error { return errNotImplemented }

// Rotate 进入新纪元。
func (l *GapLedger) Rotate() error { return errNotImplemented }

// Epoch 返回当前纪元编号。
func (l *GapLedger) Epoch() int { return 0 }

// Len 返回当前记录条数。
func (l *GapLedger) Len() int { return 0 }

// Capacity 返回生效的容量。
func (l *GapLedger) Capacity() int { return 0 }

// Stats 返回状态汇总。
func (l *GapLedger) Stats() LedgerStats { return LedgerStats{} }

// Snapshot 导出当前状态。
func (l *GapLedger) Snapshot() LedgerSnapshot { return LedgerSnapshot{} }

// Restore 从快照恢复状态。
func (l *GapLedger) Restore(snap LedgerSnapshot) error { return errNotImplemented }
