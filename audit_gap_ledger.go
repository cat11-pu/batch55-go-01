package task

import (
	"errors"
	"sort"
	"sync"
)

var (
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
	mu sync.Mutex

	cfg LedgerConfig

	epoch int
	next  uint64

	records []Entry
	markers []GapMarker
	ranges  []GapMarker

	delivered     []uint64
	deliveredSet  map[uint64]struct{}
	markerSet     map[uint64]struct{}
	lastDelivered uint64

	dropped int
	skipped int
}

// NewGapLedger 创建审计缓冲。
func NewGapLedger(cfg LedgerConfig) *GapLedger {
	if cfg.Capacity <= 0 {
		cfg.Capacity = 8
	}
	return &GapLedger{
		cfg:          cfg,
		next:         1,
		records:      make([]Entry, 0),
		markers:      make([]GapMarker, 0),
		ranges:       make([]GapMarker, 0),
		delivered:    make([]uint64, 0),
		deliveredSet: make(map[uint64]struct{}),
		markerSet:    make(map[uint64]struct{}),
	}
}

// Append 写入一条审计记录并返回分配到的序号。
func (l *GapLedger) Append(level Level, payload string) (uint64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if level < LevelInfo || level > LevelCritical {
		return 0, ErrInvalidLevel
	}

	if len(l.records) >= l.cfg.Capacity {
		victim := l.victimIndexLocked()
		if victim < 0 {
			return 0, ErrOverflow
		}

		dropped := l.records[victim]
		l.records = append(l.records[:victim], l.records[victim+1:]...)

		marker := GapMarker{
			Seq:  l.next,
			From: dropped.Seq,
			To:   dropped.Seq,
		}
		l.next++
		l.markers = append(l.markers, marker)
		l.insertRangeLocked(marker)
		l.markerSet[marker.Seq] = struct{}{}
		l.dropped++
	}

	seq := l.next
	l.next++
	l.records = append(l.records, Entry{Seq: seq, Level: level, Payload: payload})
	return seq, nil
}

// Read 按最旧优先交付至多 n 条记录。
func (l *GapLedger) Read(n int) ([]Entry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	out := make([]Entry, 0)
	if n <= 0 || len(l.records) == 0 {
		return out, nil
	}

	previous := l.lastDelivered
	for _, entry := range l.records {
		if entry.Seq == 0 || entry.Seq <= previous {
			return nil, ErrSeqRegression
		}
		if _, covered := l.coveringMarkerLocked(entry.Seq); covered {
			return nil, ErrSealOverlap
		}
		if _, occupied := l.markerSet[entry.Seq]; occupied {
			return nil, ErrSeqRegression
		}
		previous = entry.Seq
	}

	expected := l.lastDelivered + 1
	consumed := 0
	localSkipped := 0
	delivered := make([]uint64, 0, n)

	for len(out) < n && consumed < len(l.records) {
		entry := l.records[consumed]

		for expected < entry.Seq {
			if marker, covered := l.coveringMarkerLocked(expected); covered {
				to := marker.To
				if to >= entry.Seq {
					to = entry.Seq - 1
				}
				localSkipped += int(to - expected + 1)
				expected = to + 1
				continue
			}
			if _, occupied := l.markerSet[expected]; occupied {
				expected++
				continue
			}
			return nil, ErrTampered
		}

		out = append(out, entry)
		delivered = append(delivered, entry.Seq)
		consumed++
		expected = entry.Seq + 1
	}

	remaining := make([]Entry, len(l.records)-consumed)
	copy(remaining, l.records[consumed:])
	l.records = remaining
	l.delivered = append(l.delivered, delivered...)
	for _, seq := range delivered {
		l.deliveredSet[seq] = struct{}{}
		l.lastDelivered = seq
	}
	l.skipped += localSkipped

	return out, nil
}

// Peek 返回当前缓冲里的记录副本，不消耗。
func (l *GapLedger) Peek() []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()

	out := make([]Entry, len(l.records))
	copy(out, l.records)
	return out
}

// Markers 返回缺口标记列表。
func (l *GapLedger) Markers() []GapMarker {
	l.mu.Lock()
	defer l.mu.Unlock()

	out := make([]GapMarker, len(l.markers))
	copy(out, l.markers)
	return out
}

// NextSeq 返回下一个将分配的序号。
func (l *GapLedger) NextSeq() uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.next
}

// Dropped 返回累计丢弃条数。
func (l *GapLedger) Dropped() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.dropped
}

// Skipped 返回读取时按标记跳过的序号个数。
func (l *GapLedger) Skipped() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.skipped
}

// Verify 核验序号连续性与标记区间。
func (l *GapLedger) Verify() error {
	l.mu.Lock()
	defer l.mu.Unlock()

	previous := uint64(0)
	for _, entry := range l.records {
		if entry.Seq == 0 || entry.Seq <= previous {
			return ErrSeqRegression
		}
		previous = entry.Seq
	}

	previous = 0
	for _, seq := range l.delivered {
		if seq == 0 || seq <= previous {
			return ErrSeqRegression
		}
		previous = seq
	}

	for _, entry := range l.records {
		if _, delivered := l.deliveredSet[entry.Seq]; delivered {
			return ErrSeqRegression
		}
		if l.next == 0 || entry.Seq >= l.next {
			return ErrTampered
		}
	}
	for _, seq := range l.delivered {
		if l.next == 0 || seq >= l.next {
			return ErrTampered
		}
	}

	seenMarkerSeq := make(map[uint64]struct{}, len(l.markers))
	for _, marker := range l.markers {
		if marker.Seq == 0 {
			return ErrSeqRegression
		}
		if l.next == 0 || marker.Seq >= l.next {
			return ErrTampered
		}
		if _, exists := seenMarkerSeq[marker.Seq]; exists {
			return ErrSeqRegression
		}
		if _, exists := l.markerSet[marker.Seq]; !exists {
			return ErrTampered
		}
		seenMarkerSeq[marker.Seq] = struct{}{}
		if marker.From == 0 || marker.From > marker.To || marker.To >= l.next {
			return ErrTampered
		}
	}

	for _, entry := range l.records {
		if _, exists := seenMarkerSeq[entry.Seq]; exists {
			return ErrSeqRegression
		}
	}
	for _, seq := range l.delivered {
		if _, exists := seenMarkerSeq[seq]; exists {
			return ErrSeqRegression
		}
	}

	for i := 1; i < len(l.ranges); i++ {
		if l.ranges[i].From <= l.ranges[i-1].To {
			return ErrSealOverlap
		}
	}
	for _, marker := range l.ranges {
		for _, entry := range l.records {
			if marker.From <= entry.Seq && entry.Seq <= marker.To {
				return ErrSealOverlap
			}
		}
		for _, seq := range l.delivered {
			if marker.From <= seq && seq <= marker.To {
				return ErrSealOverlap
			}
		}
		for seq := range seenMarkerSeq {
			if marker.From <= seq && seq <= marker.To {
				return ErrSealOverlap
			}
		}
	}

	if l.next == 0 {
		return ErrTampered
	}
	occupied := make(map[uint64]struct{}, len(l.records)+len(l.delivered)+len(l.markers))
	for _, entry := range l.records {
		occupied[entry.Seq] = struct{}{}
	}
	for _, seq := range l.delivered {
		occupied[seq] = struct{}{}
	}
	for seq := range seenMarkerSeq {
		occupied[seq] = struct{}{}
	}
	occupiedSeqs := make([]uint64, 0, len(occupied))
	for seq := range occupied {
		occupiedSeqs = append(occupiedSeqs, seq)
	}
	sort.Slice(occupiedSeqs, func(i, j int) bool { return occupiedSeqs[i] < occupiedSeqs[j] })

	rangeIndex, occupiedIndex := 0, 0
	for seq := uint64(1); seq < l.next; {
		if rangeIndex < len(l.ranges) && l.ranges[rangeIndex].To < seq {
			rangeIndex++
			continue
		}
		if rangeIndex < len(l.ranges) &&
			l.ranges[rangeIndex].From <= seq &&
			seq <= l.ranges[rangeIndex].To {
			seq = l.ranges[rangeIndex].To + 1
			continue
		}
		if occupiedIndex < len(occupiedSeqs) && occupiedSeqs[occupiedIndex] == seq {
			occupiedIndex++
			seq++
			continue
		}
		return ErrTampered
	}

	totalDropped := uint64(0)
	for _, marker := range l.markers {
		totalDropped += marker.To - marker.From + 1
	}
	if totalDropped != uint64(l.dropped) || l.skipped < 0 || l.skipped > l.dropped {
		return ErrTampered
	}

	return nil
}

// Rotate 进入新纪元。
func (l *GapLedger) Rotate() error {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.epoch++
	l.next = 1
	l.records = make([]Entry, 0)
	l.markers = make([]GapMarker, 0)
	l.ranges = make([]GapMarker, 0)
	l.delivered = make([]uint64, 0)
	l.deliveredSet = make(map[uint64]struct{})
	l.markerSet = make(map[uint64]struct{})
	l.lastDelivered = 0
	l.dropped = 0
	l.skipped = 0
	return nil
}

// Epoch 返回当前纪元编号。
func (l *GapLedger) Epoch() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.epoch
}

// Len 返回当前记录条数。
func (l *GapLedger) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.records)
}

// Capacity 返回生效的容量。
func (l *GapLedger) Capacity() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cfg.Capacity
}

// Stats 返回状态汇总。
func (l *GapLedger) Stats() LedgerStats {
	l.mu.Lock()
	defer l.mu.Unlock()

	return LedgerStats{
		Capacity:  l.cfg.Capacity,
		Len:       len(l.records),
		Next:      l.next,
		Markers:   len(l.markers),
		Dropped:   l.dropped,
		Skipped:   l.skipped,
		Epoch:     l.epoch,
		Delivered: len(l.delivered),
	}
}

// Snapshot 导出当前状态。
func (l *GapLedger) Snapshot() LedgerSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()

	records := make([]Entry, len(l.records))
	copy(records, l.records)
	markers := make([]GapMarker, len(l.markers))
	copy(markers, l.markers)
	delivered := make([]uint64, len(l.delivered))
	copy(delivered, l.delivered)

	return LedgerSnapshot{
		Version:   1,
		Epoch:     l.epoch,
		Next:      l.next,
		Records:   records,
		Markers:   markers,
		Delivered: delivered,
		Dropped:   l.dropped,
		Skipped:   l.skipped,
	}
}

// Restore 从快照恢复状态。
func (l *GapLedger) Restore(snap LedgerSnapshot) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if snap.Version != 1 {
		return ErrInvalidInput
	}

	l.epoch = snap.Epoch
	l.next = snap.Next

	l.records = make([]Entry, len(snap.Records))
	copy(l.records, snap.Records)
	l.markers = make([]GapMarker, len(snap.Markers))
	copy(l.markers, snap.Markers)
	l.ranges = make([]GapMarker, len(l.markers))
	copy(l.ranges, l.markers)
	sort.Slice(l.ranges, func(i, j int) bool {
		if l.ranges[i].From == l.ranges[j].From {
			return l.ranges[i].To < l.ranges[j].To
		}
		return l.ranges[i].From < l.ranges[j].From
	})

	l.delivered = make([]uint64, len(snap.Delivered))
	copy(l.delivered, snap.Delivered)
	l.deliveredSet = make(map[uint64]struct{}, len(l.delivered))
	l.markerSet = make(map[uint64]struct{}, len(l.markers))
	l.lastDelivered = 0
	for _, seq := range l.delivered {
		l.deliveredSet[seq] = struct{}{}
		if seq > l.lastDelivered {
			l.lastDelivered = seq
		}
	}
	for _, marker := range l.markers {
		l.markerSet[marker.Seq] = struct{}{}
	}

	l.dropped = snap.Dropped
	l.skipped = snap.Skipped
	return nil
}

func (l *GapLedger) victimIndexLocked() int {
	index := -1
	lowest := LevelCritical
	for i, entry := range l.records {
		if entry.Level == LevelCritical {
			continue
		}
		if index < 0 || entry.Level < lowest {
			index = i
			lowest = entry.Level
		}
	}
	return index
}

func (l *GapLedger) insertRangeLocked(marker GapMarker) {
	index := sort.Search(len(l.ranges), func(i int) bool {
		if l.ranges[i].From == marker.From {
			return l.ranges[i].To >= marker.To
		}
		return l.ranges[i].From > marker.From
	})
	l.ranges = append(l.ranges, GapMarker{})
	copy(l.ranges[index+1:], l.ranges[index:])
	l.ranges[index] = marker
}

func (l *GapLedger) coveringMarkerLocked(seq uint64) (GapMarker, bool) {
	index := sort.Search(len(l.ranges), func(i int) bool {
		return l.ranges[i].From > seq
	})
	if index == 0 {
		return GapMarker{}, false
	}
	marker := l.ranges[index-1]
	if marker.From <= seq && seq <= marker.To {
		return marker, true
	}
	return GapMarker{}, false
}
