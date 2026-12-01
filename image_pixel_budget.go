package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
	// ErrInvalidFormat 表示格式名称为空。
	ErrInvalidFormat = errors.New("invalid image format name")
	// ErrFormatExists 表示格式已经登记过。
	ErrFormatExists = errors.New("image format already registered")
	// ErrInvalidTier 表示降采样档位不是正整数集合或不含 1 档。
	ErrInvalidTier = errors.New("invalid subsample tier set")
	// ErrInvalidDescriptor 表示图像描述缺编号、尺寸或帧数。
	ErrInvalidDescriptor = errors.New("invalid image descriptor")
	// ErrUnknownFormat 表示格式未登记。
	ErrUnknownFormat = errors.New("unknown image format")
	// ErrTooManyFrames 表示帧数超过上限。
	ErrTooManyFrames = errors.New("frame count above limit")
	// ErrFramePixels 表示单帧像素超过上限。
	ErrFramePixels = errors.New("single frame pixels above limit")
	// ErrPixelBudget 表示多帧合计像素超过整图预算。
	ErrPixelBudget = errors.New("total frame pixels above image budget")
	// ErrNoViableSubsample 表示该格式没有能把像素压进预算的档位。
	ErrNoViableSubsample = errors.New("no viable subsample tier")
	// ErrRequestBudget 表示整批预留超过请求像素预算。
	ErrRequestBudget = errors.New("request pixel budget exceeded")
	// ErrReservationConflict 表示同一编号已按不同几何尺寸预留。
	ErrReservationConflict = errors.New("reservation conflicts with existing plan")
	// ErrUnknownReservation 表示编号没有对应的预留。
	ErrUnknownReservation = errors.New("unknown reservation")
	// ErrStateMismatch 表示快照版本不受支持。
	ErrStateMismatch = errors.New("state version mismatch")
)

// BudgetConfig 是像素预算配置。
type BudgetConfig struct {
	MaxFramePixels int64
	MaxFrames      int
	MaxTotalPixels int64
	RequestPixels  int64
}

// ImageDescriptor 是解码前从容器里读到的图像描述。
type ImageDescriptor struct {
	ID     string
	Format string
	Width  int
	Height int
	Frames int
}

// Plan 是一张图的解码计划。
type Plan struct {
	ID       string
	Format   string
	Tier     int
	Width    int
	Height   int
	Frames   int
	Reserved int64
}

// FormatSpec 是一个格式及其降采样档位。
type FormatSpec struct {
	Name  string
	Tiers []int
}

// PixelState 是可持久化的预算状态。
type PixelState struct {
	Version      int
	Formats      []FormatSpec
	Reservations []Plan
	Released     int
	Rejected     int
}

// PixelStats 汇总预留与拒绝。
type PixelStats struct {
	Formats      int
	Reservations int
	Released     int
	Rejected     int
	Reserved     int64
}

// PixelBudget 在解码前做像素预算与档位选择。
type PixelBudget struct {
	mu       sync.Mutex
	cfg      BudgetConfig
	formats  map[string][]int
	plans    map[string]Plan
	used     int64
	released int
	rejected int
}

// NewPixelBudget 创建像素预算器。
func NewPixelBudget(cfg BudgetConfig) *PixelBudget {
	return &PixelBudget{
		cfg:     cfg,
		formats: make(map[string][]int),
		plans:   make(map[string]Plan),
	}
}

func normalizeFormat(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// RegisterFormat 登记格式及其支持的降采样档位。
func (p *PixelBudget) RegisterFormat(name string, tiers []int) error {
	name = normalizeFormat(name)
	if name == "" {
		return ErrInvalidFormat
	}
	if len(tiers) == 0 {
		return ErrInvalidTier
	}
	seen := make(map[int]bool, len(tiers))
	uniq := make([]int, 0, len(tiers))
	for _, t := range tiers {
		if t <= 0 {
			return ErrInvalidTier
		}
		if !seen[t] {
			seen[t] = true
			uniq = append(uniq, t)
		}
	}
	if !seen[1] {
		return ErrInvalidTier
	}
	sort.Ints(uniq)

	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.formats[name]; ok {
		return ErrFormatExists
	}
	p.formats[name] = uniq
	return nil
}

func validateDescriptor(desc ImageDescriptor) error {
	if desc.ID == "" || normalizeFormat(desc.Format) == "" ||
		desc.Width <= 0 || desc.Height <= 0 || desc.Frames < 1 {
		return ErrInvalidDescriptor
	}
	return nil
}

// planFor 不加锁，调用方需持有 p.mu 或保证独占。
func (p *PixelBudget) planFor(desc ImageDescriptor) (Plan, error) {
	if err := validateDescriptor(desc); err != nil {
		return Plan{}, err
	}
	format := normalizeFormat(desc.Format)
	tiers, ok := p.formats[format]
	if !ok {
		return Plan{}, ErrUnknownFormat
	}
	if desc.Frames > p.cfg.MaxFrames {
		return Plan{}, ErrTooManyFrames
	}
	framePixels := int64(desc.Width) * int64(desc.Height)
	if framePixels > p.cfg.MaxFramePixels {
		return Plan{}, ErrFramePixels
	}
	plan := Plan{
		ID:     desc.ID,
		Format: format,
		Tier:   1,
		Width:  desc.Width,
		Height: desc.Height,
		Frames: desc.Frames,
	}
	if desc.Frames > 1 {
		total := int64(desc.Frames) * framePixels
		if total > p.cfg.MaxTotalPixels {
			return Plan{}, ErrPixelBudget
		}
		plan.Reserved = total
		return plan, nil
	}
	if framePixels <= p.cfg.MaxTotalPixels {
		plan.Reserved = framePixels
		return plan, nil
	}
	for _, tier := range tiers {
		w := desc.Width / tier
		h := desc.Height / tier
		if w < 1 || h < 1 {
			continue
		}
		pixels := int64(w) * int64(h)
		if pixels <= p.cfg.MaxTotalPixels {
			plan.Tier = tier
			plan.Width = w
			plan.Height = h
			plan.Reserved = pixels
			return plan, nil
		}
	}
	return Plan{}, ErrNoViableSubsample
}

// PlanFor 为单张图选择解码档位并计算预留像素。
func (p *PixelBudget) PlanFor(desc ImageDescriptor) (Plan, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.planFor(desc)
}

func sameGeometry(a, b Plan) bool {
	return a.Format == b.Format && a.Tier == b.Tier &&
		a.Width == b.Width && a.Height == b.Height &&
		a.Frames == b.Frames && a.Reserved == b.Reserved
}

// ReserveBatch 按整批成功或整批失败预留像素。
func (p *PixelBudget) ReserveBatch(descs []ImageDescriptor) ([]Plan, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	plans := make([]Plan, 0, len(descs))
	pending := make(map[string]Plan)
	var batchPixels int64
	for _, desc := range descs {
		plan, err := p.planFor(desc)
		if err != nil {
			p.rejected++
			return nil, err
		}
		if existing, ok := p.plans[plan.ID]; ok {
			if !sameGeometry(existing, plan) {
				p.rejected++
				return nil, ErrReservationConflict
			}
			plans = append(plans, existing)
			continue
		}
		if dup, ok := pending[plan.ID]; ok {
			if !sameGeometry(dup, plan) {
				p.rejected++
				return nil, ErrReservationConflict
			}
			plans = append(plans, dup)
			continue
		}
		pending[plan.ID] = plan
		batchPixels += plan.Reserved
		plans = append(plans, plan)
	}
	if p.used+batchPixels > p.cfg.RequestPixels {
		p.rejected++
		return nil, ErrRequestBudget
	}
	for id, plan := range pending {
		p.plans[id] = plan
	}
	p.used += batchPixels
	return plans, nil
}

// ReleaseBatch 归还一批预留，返回真正释放的条数。
func (p *PixelBudget) ReleaseBatch(ids []string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	released := 0
	for _, id := range ids {
		plan, ok := p.plans[id]
		if !ok {
			continue
		}
		delete(p.plans, id)
		p.used -= plan.Reserved
		p.released++
		released++
	}
	return released
}

// BudgetUsed 返回当前已预留像素。
func (p *PixelBudget) BudgetUsed() int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.used
}

// Remaining 返回请求预算的剩余像素。
func (p *PixelBudget) Remaining() int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cfg.RequestPixels - p.used
}

// Explain 返回某编号的预留计划。
func (p *PixelBudget) Explain(id string) (Plan, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	plan, ok := p.plans[id]
	if !ok {
		return Plan{}, ErrUnknownReservation
	}
	return plan, nil
}

// Snapshot 导出预算状态。
func (p *PixelBudget) Snapshot() (PixelState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := PixelState{
		Version:  1,
		Released: p.released,
		Rejected: p.rejected,
	}
	names := make([]string, 0, len(p.formats))
	for name := range p.formats {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		tiers := make([]int, len(p.formats[name]))
		copy(tiers, p.formats[name])
		st.Formats = append(st.Formats, FormatSpec{Name: name, Tiers: tiers})
	}
	ids := make([]string, 0, len(p.plans))
	for id := range p.plans {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		st.Reservations = append(st.Reservations, p.plans[id])
	}
	return st, nil
}

// Restore 从快照恢复预算状态。
func (p *PixelBudget) Restore(st PixelState) error {
	if st.Version != 1 {
		return ErrStateMismatch
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.formats = make(map[string][]int, len(st.Formats))
	for _, f := range st.Formats {
		tiers := make([]int, len(f.Tiers))
		copy(tiers, f.Tiers)
		p.formats[normalizeFormat(f.Name)] = tiers
	}
	p.plans = make(map[string]Plan, len(st.Reservations))
	p.used = 0
	for _, plan := range st.Reservations {
		p.plans[plan.ID] = plan
		p.used += plan.Reserved
	}
	p.released = st.Released
	p.rejected = st.Rejected
	return nil
}

// Reset 清空预留与计数，保留格式登记。
func (p *PixelBudget) Reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.plans = make(map[string]Plan)
	p.used = 0
	p.released = 0
	p.rejected = 0
}

// Stats 返回预留汇总。
func (p *PixelBudget) Stats() PixelStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return PixelStats{
		Formats:      len(p.formats),
		Reservations: len(p.plans),
		Released:     p.released,
		Rejected:     p.rejected,
		Reserved:     p.used,
	}
}
