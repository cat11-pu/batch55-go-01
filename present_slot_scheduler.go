package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	// ErrInvalidConfig 表示节拍表容量或容差窗口不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidFrame 表示帧的到达时刻或截止期不合法。
	ErrInvalidFrame = errors.New("invalid frame")
	// ErrDuplicateFrame 表示帧序号已经登记过。
	ErrDuplicateFrame = errors.New("frame exists")
	// ErrUnknownReference 表示参考帧序号没有登记。
	ErrUnknownReference = errors.New("unknown reference")
	// ErrLayerMismatch 表示参考层级与参考关系不一致。
	ErrLayerMismatch = errors.New("layer mismatch")
	// ErrSlotTableFull 表示节拍表已到容量上限。
	ErrSlotTableFull = errors.New("slot table full")
	// ErrUnknownFrame 表示帧序号没有登记。
	ErrUnknownFrame = errors.New("unknown frame")
	// ErrFramePresented 表示帧已经显示过。
	ErrFramePresented = errors.New("frame presented")
	// ErrSnapshotMismatch 表示快照版本或配置与当前实例不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

const (
	snapshotVersion = 1

	statePending     = "pending"
	statePresented   = "presented"
	stateInvalidated = "invalidated"
)

// SchedulerConfig 是帧排程器的静态配置。
type SchedulerConfig struct {
	// Slots 是节拍表允许同时挂起的帧数。
	Slots int
	// ToleranceNanos 是同参考层级帧换序的容差窗口。
	ToleranceNanos int64
}

// Frame 是一帧解码输出及其显示截止期。
type Frame struct {
	Seq           int
	ArrivalNanos  int64
	DeadlineNanos int64
	// RefSeq 是参考帧序号，-1 表示不依赖任何帧。
	RefSeq int
	// Layer 是参考层级，独立帧为 0，依赖帧为参考帧层级加一。
	Layer int
}

// ScheduledFrame 是一次出队的结果。
type ScheduledFrame struct {
	Frame
	Slot int64
}

// SlotStats 汇总登记、显示与作废计数。
type SlotStats struct {
	Registered  int
	Presented   int
	Invalidated int
	Rejected    int
}

// SlotSnapshot 是节拍表状态的可持久化快照。
type SlotSnapshot struct {
	Version     int
	Config      SchedulerConfig
	Frames      []Frame
	States      map[int]string
	Presented   []int
	Invalidated []int
	NextSlot    int64
}

// PresentSlotScheduler 按显示节拍给解码帧排程。
type PresentSlotScheduler struct {
	mu sync.Mutex

	cfg    SchedulerConfig
	frames map[int]Frame
	states map[int]string

	nextSlot int64
	stats    SlotStats
}

// NewPresentSlotScheduler 按配置创建排程器。
func NewPresentSlotScheduler(cfg SchedulerConfig) *PresentSlotScheduler {
	return &PresentSlotScheduler{
		cfg:    cfg,
		frames: make(map[int]Frame),
		states: make(map[int]string),
	}
}

func (s *PresentSlotScheduler) validateConfigLocked() error {
	if s.cfg.Slots <= 0 || s.cfg.ToleranceNanos < 0 {
		return ErrInvalidConfig
	}
	return nil
}

func (s *PresentSlotScheduler) pendingCountLocked() int {
	used := 0
	for _, state := range s.states {
		if state == statePending {
			used++
		}
	}
	return used
}

func (s *PresentSlotScheduler) seqsInStateLocked(want string) []int {
	var result []int
	for seq, state := range s.states {
		if state == want {
			result = append(result, seq)
		}
	}
	sort.Ints(result)
	return result
}

// isEligibleLocked 判断挂起帧当前是否允许参与出队：
// 已到达且参考帧（若有）已经显示完成。
func (s *PresentSlotScheduler) isEligibleLocked(f Frame, nowNanos int64) bool {
	if s.states[f.Seq] != statePending || f.ArrivalNanos > nowNanos {
		return false
	}
	if f.RefSeq == -1 {
		return true
	}
	return s.states[f.RefSeq] == statePresented
}

// dependentClosureLocked 返回 seq 及其全部直接、间接依赖帧的序号（升序）。
func (s *PresentSlotScheduler) dependentClosureLocked(seq int) []int {
	seen := map[int]bool{seq: true}
	queue := []int{seq}
	var result []int
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		result = append(result, current)
		for childSeq, frame := range s.frames {
			if frame.RefSeq == current && !seen[childSeq] {
				seen[childSeq] = true
				queue = append(queue, childSeq)
			}
		}
	}
	sort.Ints(result)
	return result
}

// Register 登记一帧的解码输出。
func (s *PresentSlotScheduler) Register(f Frame) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.validateConfigLocked(); err != nil {
		s.stats.Rejected++
		return err
	}
	if f.DeadlineNanos <= 0 || f.ArrivalNanos < 0 {
		s.stats.Rejected++
		return ErrInvalidFrame
	}
	if _, exists := s.frames[f.Seq]; exists {
		s.stats.Rejected++
		return ErrDuplicateFrame
	}
	if f.RefSeq == -1 {
		if f.Layer != 0 {
			s.stats.Rejected++
			return ErrLayerMismatch
		}
	} else {
		ref, ok := s.frames[f.RefSeq]
		if !ok {
			s.stats.Rejected++
			return ErrUnknownReference
		}
		if f.Layer != ref.Layer+1 {
			s.stats.Rejected++
			return ErrLayerMismatch
		}
	}
	if s.pendingCountLocked() >= s.cfg.Slots {
		s.stats.Rejected++
		return ErrSlotTableFull
	}

	s.frames[f.Seq] = f
	s.states[f.Seq] = statePending
	s.stats.Registered++

	// 参考帧已作废时，新登记的依赖帧不可能再等到显示，立即随级联作废。
	if f.RefSeq != -1 && s.states[f.RefSeq] == stateInvalidated {
		for _, invalidSeq := range s.dependentClosureLocked(f.Seq) {
			if s.states[invalidSeq] == statePending {
				s.states[invalidSeq] = stateInvalidated
				s.stats.Invalidated++
			}
		}
	}
	return nil
}

// Next 取出当前节拍应显示的帧。
func (s *PresentSlotScheduler) Next(nowNanos int64) (ScheduledFrame, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var eligible []Frame
	for _, frame := range s.frames {
		if s.isEligibleLocked(frame, nowNanos) {
			eligible = append(eligible, frame)
		}
	}
	if len(eligible) == 0 {
		return ScheduledFrame{}, false
	}

	// 基准帧：截止期最早，截止期相同则序号最小。
	head := eligible[0]
	for _, frame := range eligible[1:] {
		if frame.DeadlineNanos < head.DeadlineNanos ||
			(frame.DeadlineNanos == head.DeadlineNanos && frame.Seq < head.Seq) {
			head = frame
		}
	}

	// 容差窗口内仅允许同参考层级的帧换序：取窗口内同层级序号最小者。
	chosen := head
	for _, frame := range eligible {
		if frame.Layer != head.Layer {
			continue
		}
		if frame.DeadlineNanos < head.DeadlineNanos ||
			frame.DeadlineNanos-head.DeadlineNanos > s.cfg.ToleranceNanos {
			continue
		}
		if frame.Seq < chosen.Seq {
			chosen = frame
		}
	}

	s.states[chosen.Seq] = statePresented
	s.stats.Presented++
	scheduled := ScheduledFrame{Frame: chosen, Slot: s.nextSlot}
	s.nextSlot++
	return scheduled, true
}

// MarkLate 作废一帧并返回被一起作废的帧序号。
func (s *PresentSlotScheduler) MarkLate(seq int, nowNanos int64) ([]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.frames[seq]; !ok {
		return nil, ErrUnknownFrame
	}
	switch s.states[seq] {
	case statePresented:
		return nil, ErrFramePresented
	case stateInvalidated:
		// 幂等：重复作废不重复计数，返回同一批级联清单。
		return s.dependentClosureLocked(seq), nil
	}

	closure := s.dependentClosureLocked(seq)
	for _, invalidSeq := range closure {
		if s.states[invalidSeq] == statePending {
			s.states[invalidSeq] = stateInvalidated
			s.stats.Invalidated++
		}
	}
	return closure, nil
}

// Pending 返回仍挂起未出队的帧序号。
func (s *PresentSlotScheduler) Pending() []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seqsInStateLocked(statePending)
}

// Presented 返回已经显示的帧序号。
func (s *PresentSlotScheduler) Presented() []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seqsInStateLocked(statePresented)
}

// Invalidated 返回已经作废的帧序号。
func (s *PresentSlotScheduler) Invalidated() []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seqsInStateLocked(stateInvalidated)
}

// Frame 查询一帧的登记信息。
func (s *PresentSlotScheduler) Frame(seq int) (Frame, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	frame, ok := s.frames[seq]
	return frame, ok
}

// Slots 返回节拍表占用与容量。
func (s *PresentSlotScheduler) Slots() (used, capacity int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pendingCountLocked(), s.cfg.Slots
}

// Snapshot 导出节拍表状态。
func (s *PresentSlotScheduler) Snapshot() SlotSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()

	seqs := make([]int, 0, len(s.frames))
	for seq := range s.frames {
		seqs = append(seqs, seq)
	}
	sort.Ints(seqs)

	frames := make([]Frame, 0, len(seqs))
	states := make(map[int]string, len(seqs))
	for _, seq := range seqs {
		frames = append(frames, s.frames[seq])
		states[seq] = s.states[seq]
	}

	return SlotSnapshot{
		Version:     snapshotVersion,
		Config:      s.cfg,
		Frames:      frames,
		States:      states,
		Presented:   s.seqsInStateLocked(statePresented),
		Invalidated: s.seqsInStateLocked(stateInvalidated),
		NextSlot:    s.nextSlot,
	}
}

// Restore 从快照恢复节拍表状态。
func (s *PresentSlotScheduler) Restore(snap SlotSnapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if snap.Version != snapshotVersion || snap.Config != s.cfg {
		return ErrSnapshotMismatch
	}

	frames := make(map[int]Frame, len(snap.Frames))
	states := make(map[int]string, len(snap.States))
	for _, frame := range snap.Frames {
		state, ok := snap.States[frame.Seq]
		if !ok || (state != statePending && state != statePresented && state != stateInvalidated) {
			return ErrSnapshotMismatch
		}
		frames[frame.Seq] = frame
		states[frame.Seq] = state
	}

	s.frames = frames
	s.states = states
	s.nextSlot = snap.NextSlot
	s.stats = SlotStats{
		Registered:  len(frames),
		Presented:   len(s.seqsInStateLocked(statePresented)),
		Invalidated: len(s.seqsInStateLocked(stateInvalidated)),
	}
	return nil
}

// Stats 返回登记、显示与作废计数。
func (s *PresentSlotScheduler) Stats() SlotStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

// Reset 清空节拍表。
func (s *PresentSlotScheduler) Reset() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.frames = make(map[int]Frame)
	s.states = make(map[int]string)
	s.nextSlot = 0
	s.stats = SlotStats{}
	return nil
}
