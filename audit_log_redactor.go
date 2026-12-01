package task

import (
	"errors"
	"strings"
	"sync"
)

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
	mu       sync.RWMutex
	cfg      SegmentConfig
	segments []storedSegment
	stats    SegmentStats
}

type storedSegment struct {
	records []AuditRecord
	bySeq   map[int]AuditRecord
	maxSeq  int
}

// NewAuditSegmentWriter 按配置创建分段写入器。
func NewAuditSegmentWriter(cfg SegmentConfig) *AuditSegmentWriter {
	cfg.Rules = append([]RedactRule(nil), cfg.Rules...)
	return &AuditSegmentWriter{cfg: cfg}
}

// Append 写入一条记录并返回落入的段索引。
func (w *AuditSegmentWriter) Append(rec AuditRecord) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if rec.Kind == "" || rec.Seq < 0 {
		return -1, ErrInvalidInput
	}

	current := len(w.segments) - 1
	if current >= 0 && rec.Seq > 0 {
		if _, ok := w.segments[current].bySeq[rec.Seq]; ok {
			w.stats.Duplicates++
			return current, nil
		}
	}

	if current < 0 || len(w.segments[current].records) >= w.maxRecords() {
		w.segments = append(w.segments, storedSegment{bySeq: make(map[int]AuditRecord)})
		if current >= 0 {
			w.stats.Rotations++
		}
		current = len(w.segments) - 1
	}

	seg := &w.segments[current]
	seq := rec.Seq
	if seq == 0 {
		seq = seg.maxSeq + 1
	} else if seq <= seg.maxSeq {
		return -1, ErrOutOfOrder
	}

	fields, redacted := redactFields(rec.Fields, w.cfg.Rules)
	stored := AuditRecord{Seq: seq, Kind: rec.Kind, Fields: fields}
	seg.records = append(seg.records, stored)
	seg.bySeq[seq] = stored
	seg.maxSeq = seq
	w.stats.Written++
	w.stats.Redacted += redacted
	return current, nil
}

// Segment 返回指定段的元数据。
func (w *AuditSegmentWriter) Segment(index int) (SegmentInfo, bool) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if index < 0 || index >= len(w.segments) {
		return SegmentInfo{}, false
	}
	return segmentInfo(index, w.segments[index]), true
}

// Segments 按索引返回全部段元数据。
func (w *AuditSegmentWriter) Segments() []SegmentInfo {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if len(w.segments) == 0 {
		return nil
	}
	result := make([]SegmentInfo, len(w.segments))
	for i, seg := range w.segments {
		result[i] = segmentInfo(i, seg)
	}
	return result
}

// Records 返回指定段内的全部记录。
func (w *AuditSegmentWriter) Records(index int) ([]AuditRecord, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if index < 0 || index >= len(w.segments) {
		return nil, ErrNoSegment
	}
	return cloneRecords(w.segments[index].records), nil
}

// RecordAt 返回指定段内某个序号的记录。
func (w *AuditSegmentWriter) RecordAt(index, seq int) (AuditRecord, bool) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if index < 0 || index >= len(w.segments) {
		return AuditRecord{}, false
	}
	rec, ok := w.segments[index].bySeq[seq]
	if !ok {
		return AuditRecord{}, false
	}
	return cloneRecord(rec), true
}

// Gaps 返回指定段内缺失的序号区间。
func (w *AuditSegmentWriter) Gaps(index int) []SeqRange {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if index < 0 || index >= len(w.segments) {
		return nil
	}
	records := w.segments[index].records
	if len(records) == 0 {
		return nil
	}
	var gaps []SeqRange
	prev := 0
	for _, rec := range records {
		if rec.Seq > prev+1 {
			gaps = append(gaps, SeqRange{From: prev + 1, To: rec.Seq - 1})
		}
		prev = rec.Seq
	}
	return gaps
}

// Duplicates 返回被丢弃的重复记录数。
func (w *AuditSegmentWriter) Duplicates() int {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.stats.Duplicates
}

// Total 返回全部段内已写入的记录数。
func (w *AuditSegmentWriter) Total() int {
	w.mu.RLock()
	defer w.mu.RUnlock()
	total := 0
	for _, seg := range w.segments {
		total += len(seg.records)
	}
	return total
}

// Current 返回当前段索引，尚未写入时为 -1。
func (w *AuditSegmentWriter) Current() int {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return len(w.segments) - 1
}

// Stats 返回写入、重复、脱敏与轮转计数。
func (w *AuditSegmentWriter) Stats() SegmentStats {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.stats
}

// Snapshot 导出全部段、脱敏后的记录与计数。
func (w *AuditSegmentWriter) Snapshot() (SegmentState, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	state := SegmentState{Version: 1, Stats: w.stats}
	if len(w.segments) > 0 {
		state.Segments = make([][]AuditRecord, len(w.segments))
		for i, seg := range w.segments {
			state.Segments[i] = cloneRecords(seg.records)
		}
	}
	return state, nil
}

// Restore 从快照恢复全部段与计数。
func (w *AuditSegmentWriter) Restore(state SegmentState) error {
	if state.Version != 1 {
		return ErrInvalidInput
	}

	segments := make([]storedSegment, len(state.Segments))
	maxRecords := w.maxRecords()
	for i, records := range state.Segments {
		if len(records) > maxRecords {
			return ErrInvalidInput
		}
		seg := storedSegment{
			records: make([]AuditRecord, len(records)),
			bySeq:   make(map[int]AuditRecord, len(records)),
		}
		prev := 0
		for j, rec := range records {
			if rec.Kind == "" || rec.Seq <= 0 || rec.Seq <= prev {
				return ErrInvalidInput
			}
			stored := cloneRecord(rec)
			seg.records[j] = stored
			seg.bySeq[stored.Seq] = stored
			prev = stored.Seq
		}
		seg.maxSeq = prev
		segments[i] = seg
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	w.segments = segments
	w.stats = state.Stats
	return nil
}

// SetRules 替换脱敏规则集。
func (w *AuditSegmentWriter) SetRules(rules []RedactRule) error {
	for _, rule := range rules {
		if rule.Field == "" || rule.Keep < 0 {
			return ErrInvalidInput
		}
		if rule.Mode != RedactMask && rule.Mode != RedactTail {
			return ErrInvalidInput
		}
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	w.cfg.Rules = append([]RedactRule(nil), rules...)
	return nil
}

func (w *AuditSegmentWriter) maxRecords() int {
	if w.cfg.MaxRecords <= 0 {
		return 16
	}
	return w.cfg.MaxRecords
}

func segmentInfo(index int, seg storedSegment) SegmentInfo {
	info := SegmentInfo{Index: index, Records: len(seg.records)}
	if len(seg.records) > 0 {
		info.FirstSeq = seg.records[0].Seq
		info.LastSeq = seg.records[len(seg.records)-1].Seq
	}
	return info
}

func cloneRecords(records []AuditRecord) []AuditRecord {
	result := make([]AuditRecord, len(records))
	for i, rec := range records {
		result[i] = cloneRecord(rec)
	}
	return result
}

func cloneRecord(rec AuditRecord) AuditRecord {
	fields := make(map[string]string, len(rec.Fields))
	for key, value := range rec.Fields {
		fields[key] = value
	}
	rec.Fields = fields
	return rec
}

func redactFields(fields map[string]string, rules []RedactRule) (map[string]string, int) {
	result := make(map[string]string, len(fields))
	redacted := 0
	for key, value := range fields {
		for _, rule := range rules {
			matched := key == rule.Field
			if rule.Prefix {
				matched = strings.HasPrefix(key, rule.Field)
			}
			if !matched {
				continue
			}
			switch rule.Mode {
			case RedactMask:
				value = "***"
			case RedactTail:
				value = redactTail(value, rule.Keep)
			default:
				continue
			}
			redacted++
			break
		}
		result[key] = value
	}
	return result, redacted
}

func redactTail(value string, keep int) string {
	if keep < 0 {
		keep = 0
	}
	runes := []rune(value)
	if keep >= len(runes) {
		return value
	}
	return strings.Repeat("*", len(runes)-keep) + string(runes[len(runes)-keep:])
}
