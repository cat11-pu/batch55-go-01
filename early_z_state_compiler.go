package task

import (
	"errors"
	"math"
	"sort"
	"sync"
)

var (
	// ErrInvalidInput 表示绘制描述或配置不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDuplicateDraw 表示绘制 ID 已经提交过。
	ErrDuplicateDraw = errors.New("duplicate draw")
	// ErrCapacityExceeded 表示提交条数超过容量上限。
	ErrCapacityExceeded = errors.New("capacity exceeded")
	// ErrUnknownDraw 表示查询的绘制 ID 不存在。
	ErrUnknownDraw = errors.New("unknown draw")
	// ErrInvalidState 表示快照版本或内容不合法。
	ErrInvalidState = errors.New("invalid state")
)

// DrawState 是一个绘制提交时的深度状态描述。
type DrawState struct {
	ID         string
	Depth      float64
	DepthTest  bool
	DepthWrite bool
	DepthFunc  string
	AlphaTest  bool
	Discard    bool
	Blend      bool
}

// SegmentConfig 是编译器容量与深度缓冲初值配置。
type SegmentConfig struct {
	MaxDraws   int
	ClearDepth float64
}

// SegmentKey 是早段分段的键。
type SegmentKey struct {
	DepthFunc  string
	DepthWrite bool
}

// Segment 是一段按深度排序后的绘制集合。
type Segment struct {
	Key      SegmentKey
	Draws    []string
	MinDepth float64
}

// CompiledPlan 是编译后的段计划。
type CompiledPlan struct {
	Segments []Segment
	Tail     []string
	Total    int
}

// DrawExplanation 说明单个绘制的归类结果。
type DrawExplanation struct {
	ID       string
	Early    bool
	Segment  int
	Reason   string
	Position int
}

// SegmentStats 是提交与编译的计数视图。
type SegmentStats struct {
	Submitted int
	Qualified int
	Tail      int
	Segments  int
}

// SegmentState 是编译器快照。
type SegmentState struct {
	Version int
	Draws   []DrawState
}

// EarlyZSegment 把绘制状态编译成分段提交计划。
type EarlyZSegment struct {
	mu    sync.Mutex
	cfg   SegmentConfig
	clear float64

	draws []DrawState
	byID  map[string]int
}

// NewEarlyZSegment 用给定配置建立编译器。
func NewEarlyZSegment(cfg SegmentConfig) *EarlyZSegment {
	clearDepth := cfg.ClearDepth
	if clearDepth == 0 {
		clearDepth = 1
	}
	return &EarlyZSegment{
		cfg:   cfg,
		clear: clearDepth,
		byID:  make(map[string]int),
	}
}

const snapshotVersion = 1

var validDepthFuncs = map[string]bool{
	"less":    true,
	"lequal":  true,
	"greater": true,
	"geq":     true,
	"never":   true,
	"always":  true,
}

func validateDraw(draw DrawState) error {
	if draw.ID == "" {
		return ErrInvalidInput
	}
	if math.IsNaN(draw.Depth) || math.IsInf(draw.Depth, 0) || draw.Depth < 0 || draw.Depth > 1 {
		return ErrInvalidInput
	}
	if !validDepthFuncs[draw.DepthFunc] {
		return ErrInvalidInput
	}
	return nil
}

func isEarlyQualified(draw DrawState) bool {
	return draw.DepthTest && !draw.AlphaTest && !draw.Discard && !draw.Blend
}

func classifyReason(draw DrawState) string {
	switch {
	case !draw.DepthTest:
		return "no-depth-test"
	case draw.AlphaTest || draw.Discard:
		return "alpha"
	case draw.Blend:
		return "blend"
	default:
		return "ok"
	}
}

// Submit 提交一条绘制状态。
func (e *EarlyZSegment) Submit(draw DrawState) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := validateDraw(draw); err != nil {
		return err
	}
	if _, exists := e.byID[draw.ID]; exists {
		return ErrDuplicateDraw
	}
	if e.cfg.MaxDraws > 0 && len(e.draws) >= e.cfg.MaxDraws {
		return ErrCapacityExceeded
	}

	e.byID[draw.ID] = len(e.draws)
	e.draws = append(e.draws, draw)
	return nil
}

// Count 返回已提交的绘制条数。
func (e *EarlyZSegment) Count() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.draws)
}

// Compile 把已提交的绘制编译成段计划。
func (e *EarlyZSegment) Compile() (CompiledPlan, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.buildPlanLocked(), nil
}

// buildPlanLocked 是提交序列的纯函数，调用方必须持有 e.mu。
func (e *EarlyZSegment) buildPlanLocked() CompiledPlan {
	groups := make(map[SegmentKey][]int)
	var tail []string

	for seq, draw := range e.draws {
		if isEarlyQualified(draw) {
			key := SegmentKey{DepthFunc: draw.DepthFunc, DepthWrite: draw.DepthWrite}
			groups[key] = append(groups[key], seq)
			continue
		}
		tail = append(tail, draw.ID)
	}

	type builtSegment struct {
		segment     Segment
		earliestSeq int
	}
	built := make([]builtSegment, 0, len(groups))

	for key, seqs := range groups {
		memberSeqs := append([]int(nil), seqs...)
		sort.Slice(memberSeqs, func(i, j int) bool {
			depthI := e.draws[memberSeqs[i]].Depth
			depthJ := e.draws[memberSeqs[j]].Depth
			if depthI != depthJ {
				return depthI < depthJ
			}
			return memberSeqs[i] < memberSeqs[j]
		})

		drawIDs := make([]string, 0, len(memberSeqs))
		minDepth := e.draws[memberSeqs[0]].Depth
		for _, seq := range memberSeqs {
			drawIDs = append(drawIDs, e.draws[seq].ID)
			if depth := e.draws[seq].Depth; depth < minDepth {
				minDepth = depth
			}
		}

		built = append(built, builtSegment{
			segment: Segment{
				Key:      key,
				Draws:    drawIDs,
				MinDepth: minDepth,
			},
			earliestSeq: seqs[0],
		})
	}

	sort.Slice(built, func(i, j int) bool {
		if built[i].segment.MinDepth != built[j].segment.MinDepth {
			return built[i].segment.MinDepth < built[j].segment.MinDepth
		}
		return built[i].earliestSeq < built[j].earliestSeq
	})

	segments := make([]Segment, 0, len(built))
	for _, item := range built {
		segments = append(segments, item.segment)
	}

	return CompiledPlan{
		Segments: segments,
		Tail:     tail,
		Total:    len(e.draws),
	}
}

// Plan 返回当前计划，必要时重新编译。
func (e *EarlyZSegment) Plan() CompiledPlan {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.buildPlanLocked()
}

// Tail 返回尾部绘制的 ID 序列。
func (e *EarlyZSegment) Tail() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	plan := e.buildPlanLocked()
	return append([]string(nil), plan.Tail...)
}

// Explain 说明单个绘制的归类与位置。
func (e *EarlyZSegment) Explain(id string) (DrawExplanation, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	seq, exists := e.byID[id]
	if !exists {
		return DrawExplanation{}, ErrUnknownDraw
	}
	draw := e.draws[seq]
	plan := e.buildPlanLocked()

	explanation := DrawExplanation{
		ID:       id,
		Early:    isEarlyQualified(draw),
		Segment:  -1,
		Reason:   classifyReason(draw),
		Position: -1,
	}

	if explanation.Early {
		for segmentIndex := range plan.Segments {
			for position, drawID := range plan.Segments[segmentIndex].Draws {
				if drawID == id {
					explanation.Segment = segmentIndex
					explanation.Position = position
					explanation.Reason = "ok"
					return explanation, nil
				}
			}
		}
		return DrawExplanation{}, ErrUnknownDraw
	}

	for position, drawID := range plan.Tail {
		if drawID == id {
			explanation.Position = position
			return explanation, nil
		}
	}
	return DrawExplanation{}, ErrUnknownDraw
}

// Simulate 在单个像素上按计划执行深度测试与写入。
func (e *EarlyZSegment) Simulate() (float64, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	plan := e.buildPlanLocked()
	depth := e.clear

	apply := func(id string) {
		draw := e.draws[e.byID[id]]
		if depthTestPassed(draw, depth) && draw.DepthWrite {
			depth = draw.Depth
		}
	}

	for _, segment := range plan.Segments {
		for _, id := range segment.Draws {
			apply(id)
		}
	}
	for _, id := range plan.Tail {
		apply(id)
	}
	return depth, nil
}

func depthTestPassed(draw DrawState, currentDepth float64) bool {
	if !draw.DepthTest {
		return true
	}
	switch draw.DepthFunc {
	case "never":
		return false
	case "always":
		return true
	case "less":
		return draw.Depth < currentDepth
	case "lequal":
		return draw.Depth <= currentDepth
	case "greater":
		return draw.Depth > currentDepth
	case "geq":
		return draw.Depth >= currentDepth
	default:
		return false
	}
}

// Reset 清空已提交的绘制与计划。
func (e *EarlyZSegment) Reset() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.draws = nil
	e.byID = make(map[string]int)
}

// Stats 返回提交、合格与分段计数。
func (e *EarlyZSegment) Stats() SegmentStats {
	e.mu.Lock()
	defer e.mu.Unlock()
	plan := e.buildPlanLocked()
	return SegmentStats{
		Submitted: len(e.draws),
		Qualified: len(e.draws) - len(plan.Tail),
		Tail:      len(plan.Tail),
		Segments:  len(plan.Segments),
	}
}

// Snapshot 输出可恢复的提交序列快照。
func (e *EarlyZSegment) Snapshot() (SegmentState, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	draws := make([]DrawState, len(e.draws))
	copy(draws, e.draws)
	return SegmentState{Version: snapshotVersion, Draws: draws}, nil
}

// Restore 从快照恢复提交序列。
func (e *EarlyZSegment) Restore(st SegmentState) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if st.Version != snapshotVersion {
		return ErrInvalidState
	}

	draws := make([]DrawState, len(st.Draws))
	copy(draws, st.Draws)
	byID := make(map[string]int, len(draws))
	for seq, draw := range draws {
		if err := validateDraw(draw); err != nil {
			return ErrInvalidState
		}
		if _, exists := byID[draw.ID]; exists {
			return ErrInvalidState
		}
		byID[draw.ID] = seq
	}
	if e.cfg.MaxDraws > 0 && len(draws) > e.cfg.MaxDraws {
		return ErrInvalidState
	}

	e.draws = draws
	e.byID = byID
	return nil
}
