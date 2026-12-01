package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	// ErrInvalidConfig 表示段长、段数或关键帧间隔配置不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidInput 表示输入里出现负帧号等无法裁决的内容。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// PlannerConfig 是切片任务侧的静态配置。
type PlannerConfig struct {
	SegmentFrames int
	Segments      int
	MinGop        int
	MaxGop        int
}

// PlanResult 是一次关键帧裁决的结果。
type PlanResult struct {
	Keyframes []int
	Deferred  []int
	Inserted  int
	Ignored   int
}

// PlannerState 是快照里的计划状态。
type PlannerState struct {
	Planned   bool
	Keyframes []int
	Deferred  []int
	Inserted  int
	Ignored   int
}

// PlannerStats 是累计统计。
type PlannerStats struct {
	Plans    int
	Cuts     int
	Inserted int
	Deferred int
	Ignored  int
}

// PlannerSnapshot 是一份关键帧计划快照。
type PlannerSnapshot struct {
	Version int
	State   PlannerState
	Stats   PlannerStats
}

// GopBoundaryPlanner 负责把场景切换帧号裁成满足约束的关键帧表。
type GopBoundaryPlanner struct {
	mu    sync.Mutex
	cfg   PlannerConfig
	state PlannerState
	stats PlannerStats
}

func isSegmentBoundary(frame, segmentFrames, total int) bool {
	return frame >= 0 && frame <= total && frame%segmentFrames == 0
}

// NewGopBoundaryPlanner 校验配置并建立计划器。
func NewGopBoundaryPlanner(cfg PlannerConfig) (*GopBoundaryPlanner, error) {
	if cfg.SegmentFrames <= 0 || cfg.Segments < 1 || cfg.MinGop <= 0 || cfg.MaxGop < cfg.MinGop {
		return nil, ErrInvalidConfig
	}
	return &GopBoundaryPlanner{cfg: cfg}, nil
}

// Config 返回配置副本。
func (p *GopBoundaryPlanner) Config() PlannerConfig {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cfg
}

// TotalFrames 返回总帧数。
func (p *GopBoundaryPlanner) TotalFrames() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cfg.SegmentFrames * p.cfg.Segments
}

// Plan 用一批场景切换帧号重算关键帧表。
func (p *GopBoundaryPlanner) Plan(cuts []int) (PlanResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	total := p.cfg.SegmentFrames * p.cfg.Segments

	uniqueCuts := make(map[int]struct{}, len(cuts))
	outOfRange := make(map[int]struct{})
	for _, cut := range cuts {
		if cut < 0 {
			return PlanResult{}, ErrInvalidInput
		}
		if cut <= total {
			uniqueCuts[cut] = struct{}{}
		} else {
			outOfRange[cut] = struct{}{}
		}
	}

	sortedCuts := make([]int, 0, len(uniqueCuts))
	for cut := range uniqueCuts {
		sortedCuts = append(sortedCuts, cut)
	}
	sort.Ints(sortedCuts)

	keyframes := make([]int, 0, p.cfg.Segments+1)
	for frame := 0; frame <= total; frame += p.cfg.SegmentFrames {
		keyframes = append(keyframes, frame)
	}

	contains := func(frame int) bool {
		idx := sort.SearchInts(keyframes, frame)
		return idx < len(keyframes) && keyframes[idx] == frame
	}
	insertSorted := func(frame int) {
		idx := sort.SearchInts(keyframes, frame)
		if idx < len(keyframes) && keyframes[idx] == frame {
			return
		}
		keyframes = append(keyframes, 0)
		copy(keyframes[idx+1:], keyframes[idx:])
		keyframes[idx] = frame
	}

	deferred := make([]int, 0)
	ignored := len(outOfRange)

	// 第一阶段：逐条裁决场景切换帧。
	for _, cut := range sortedCuts {
		idx := sort.SearchInts(keyframes, cut)
		if idx < len(keyframes) && keyframes[idx] == cut {
			// 帧号已被段边界或前序裁决占用，直接并入，不额外插帧。
			continue
		}
		prev := keyframes[idx-1]
		if cut-prev >= p.cfg.MinGop {
			insertSorted(cut)
			continue
		}
		deferred = append(deferred, cut)
		shifted := prev + p.cfg.MinGop
		if shifted > total || isSegmentBoundary(shifted, p.cfg.SegmentFrames, total) {
			continue
		}
		insertSorted(shifted)
	}

	// 第二阶段：扫描相邻关键帧，只对超过 1.5 倍最大间隔的空隙段内补帧。
	inserted := 0
	for idx := 0; idx+1 < len(keyframes); {
		left := keyframes[idx]
		right := keyframes[idx+1]
		gap := right - left
		if gap*2 <= p.cfg.MaxGop*3 {
			idx++
			continue
		}
		candidate := left + p.cfg.MaxGop
		if candidate >= right || contains(candidate) || isSegmentBoundary(candidate, p.cfg.SegmentFrames, total) {
			idx++
			continue
		}
		insertSorted(candidate)
		inserted++
	}

	result := PlanResult{
		Keyframes: append([]int(nil), keyframes...),
		Deferred:  append([]int(nil), deferred...),
		Inserted:  inserted,
		Ignored:   ignored,
	}

	// 裁决完成后一次性提交，保证状态与统计来自同一次裁决。
	p.state = PlannerState{
		Planned:   true,
		Keyframes: result.Keyframes,
		Deferred:  result.Deferred,
		Inserted:  result.Inserted,
		Ignored:   result.Ignored,
	}
	p.stats.Plans++
	p.stats.Cuts += len(sortedCuts)
	p.stats.Inserted += inserted
	p.stats.Deferred += len(deferred)
	p.stats.Ignored += ignored

	return result, nil
}

// Keyframes 返回关键帧表副本。
func (p *GopBoundaryPlanner) Keyframes() []int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]int(nil), p.state.Keyframes...)
}

// KeyframeCount 返回关键帧数量。
func (p *GopBoundaryPlanner) KeyframeCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.state.Keyframes)
}

// IsKeyframe 判断某帧是否落在关键帧上。
func (p *GopBoundaryPlanner) IsKeyframe(frame int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	idx := sort.SearchInts(p.state.Keyframes, frame)
	return idx < len(p.state.Keyframes) && p.state.Keyframes[idx] == frame
}

// PreviousKeyframe 返回不大于该帧的最近关键帧。
func (p *GopBoundaryPlanner) PreviousKeyframe(frame int) (int, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if frame < 0 || frame > p.cfg.SegmentFrames*p.cfg.Segments || len(p.state.Keyframes) == 0 {
		return 0, false
	}
	idx := sort.Search(len(p.state.Keyframes), func(i int) bool {
		return p.state.Keyframes[i] > frame
	})
	if idx == 0 {
		return 0, false
	}
	return p.state.Keyframes[idx-1], true
}

// NextKeyframe 返回不小于该帧的最近关键帧。
func (p *GopBoundaryPlanner) NextKeyframe(frame int) (int, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if frame < 0 || frame > p.cfg.SegmentFrames*p.cfg.Segments || len(p.state.Keyframes) == 0 {
		return 0, false
	}
	idx := sort.SearchInts(p.state.Keyframes, frame)
	if idx == len(p.state.Keyframes) {
		return 0, false
	}
	return p.state.Keyframes[idx], true
}

// DeferredCuts 返回被顺延的原始场景切换帧号。
func (p *GopBoundaryPlanner) DeferredCuts() []int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]int(nil), p.state.Deferred...)
}

// InsertedCount 返回段内补帧数量。
func (p *GopBoundaryPlanner) InsertedCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state.Inserted
}

// SegmentOf 返回帧号所属段下标。
func (p *GopBoundaryPlanner) SegmentOf(frame int) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	total := p.cfg.SegmentFrames * p.cfg.Segments
	if frame < 0 || frame > total {
		return -1
	}
	if frame == total {
		return p.cfg.Segments - 1
	}
	return frame / p.cfg.SegmentFrames
}

// Stats 返回累计统计副本。
func (p *GopBoundaryPlanner) Stats() PlannerStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stats
}

// Snapshot 输出一份计划快照。
func (p *GopBoundaryPlanner) Snapshot() PlannerSnapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	return PlannerSnapshot{
		Version: 1,
		State: PlannerState{
			Planned:   p.state.Planned,
			Keyframes: append([]int(nil), p.state.Keyframes...),
			Deferred:  append([]int(nil), p.state.Deferred...),
			Inserted:  p.state.Inserted,
			Ignored:   p.state.Ignored,
		},
		Stats: p.stats,
	}
}

// Restore 用快照替换计划结果与统计。
func (p *GopBoundaryPlanner) Restore(snap PlannerSnapshot) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	total := p.cfg.SegmentFrames * p.cfg.Segments
	if snap.Version != 1 {
		return ErrInvalidSnapshot
	}
	frames := snap.State.Keyframes
	if len(frames) < 2 || frames[0] != 0 || frames[len(frames)-1] != total {
		return ErrInvalidSnapshot
	}
	for i, frame := range frames {
		if frame < 0 || frame > total {
			return ErrInvalidSnapshot
		}
		if i > 0 && frame <= frames[i-1] {
			return ErrInvalidSnapshot
		}
	}
	deferred := snap.State.Deferred
	for i, frame := range deferred {
		if i > 0 && frame < deferred[i-1] {
			return ErrInvalidSnapshot
		}
	}

	// 校验全部通过后才提交，失败时原有状态保持不动。
	p.state = PlannerState{
		Planned:   snap.State.Planned,
		Keyframes: append([]int(nil), frames...),
		Deferred:  append([]int(nil), deferred...),
		Inserted:  snap.State.Inserted,
		Ignored:   snap.State.Ignored,
	}
	p.stats = PlannerStats{
		Plans:    snap.Stats.Plans,
		Cuts:     snap.Stats.Cuts,
		Inserted: snap.Stats.Inserted,
		Deferred: snap.Stats.Deferred,
		Ignored:  snap.Stats.Ignored,
	}
	return nil
}

// Reset 清空计划结果与累计统计。
func (p *GopBoundaryPlanner) Reset() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state = PlannerState{}
	p.stats = PlannerStats{}
	return nil
}
