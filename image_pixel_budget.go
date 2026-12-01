package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
	cfg BudgetConfig
}

// NewPixelBudget 创建像素预算器。
func NewPixelBudget(cfg BudgetConfig) *PixelBudget { return &PixelBudget{cfg: cfg} }

// RegisterFormat 登记格式及其支持的降采样档位。
func (p *PixelBudget) RegisterFormat(name string, tiers []int) error { return errNotImplemented }

// PlanFor 为单张图选择解码档位并计算预留像素。
func (p *PixelBudget) PlanFor(desc ImageDescriptor) (Plan, error) { return Plan{}, errNotImplemented }

// ReserveBatch 按整批成功或整批失败预留像素。
func (p *PixelBudget) ReserveBatch(descs []ImageDescriptor) ([]Plan, error) {
	return nil, errNotImplemented
}

// ReleaseBatch 归还一批预留，返回真正释放的条数。
func (p *PixelBudget) ReleaseBatch(ids []string) int { return 0 }

// BudgetUsed 返回当前已预留像素。
func (p *PixelBudget) BudgetUsed() int64 { return 0 }

// Remaining 返回请求预算的剩余像素。
func (p *PixelBudget) Remaining() int64 { return 0 }

// Explain 返回某编号的预留计划。
func (p *PixelBudget) Explain(id string) (Plan, error) { return Plan{}, errNotImplemented }

// Snapshot 导出预算状态。
func (p *PixelBudget) Snapshot() (PixelState, error) { return PixelState{}, errNotImplemented }

// Restore 从快照恢复预算状态。
func (p *PixelBudget) Restore(st PixelState) error { return errNotImplemented }

// Reset 清空预留与计数，保留格式登记。
func (p *PixelBudget) Reset() {}

// Stats 返回预留汇总。
func (p *PixelBudget) Stats() PixelStats { return PixelStats{} }
