package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidConfig 表示页面积或页预算不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrNoFrame 表示当前没有打开的帧。
	ErrNoFrame = errors.New("no active frame")
	// ErrFrameOpen 表示上一帧还没有结束。
	ErrFrameOpen = errors.New("frame already open")
	// ErrInvalidSprite 表示精灵编号为空或面积不为正。
	ErrInvalidSprite = errors.New("invalid sprite")
	// ErrSpriteTooLarge 表示精灵比一整页还大。
	ErrSpriteTooLarge = errors.New("sprite larger than page")
	// ErrAtlasFull 表示页预算已满且没有可驱逐的空闲页。
	ErrAtlasFull = errors.New("atlas full")
)

// PageConfig 是页面积与页预算。
type PageConfig struct {
	PageArea   int
	PageBudget int
}

// Sprite 是一次提交的精灵与占用面积。
type Sprite struct {
	ID   string
	Area int
}

// DrawItem 是一条绘制记录。
type DrawItem struct {
	Sprite string
	Page   int
	Slot   int
}

// FrameStats 是一帧的结算结果。
type FrameStats struct {
	Frame       int
	Draws       int
	Batches     int
	UploadBytes int
	Pages       int
}

// PageInfo 是一页的当前状态。
type PageInfo struct {
	Page      int
	Used      int
	Capacity  int
	Sealed    bool
	LastFrame int
}

// Placement 是精灵落在哪一页哪个槽位。
type Placement struct {
	Sprite string
	Page   int
	Slot   int
}

// AtlasStats 是累计计数。
type AtlasStats struct {
	Frames    int
	Draws     int
	Uploads   int
	Evictions int
	Misses    int
}

// PageLifecycle 管理图集页的开页、封印、跨帧携带与驱逐。
type PageLifecycle struct {
	cfg PageConfig
}

// NewPageLifecycle 校验参数并创建图集管理器。
func NewPageLifecycle(cfg PageConfig) (*PageLifecycle, error) {
	return nil, errNotImplemented
}

// BeginFrame 打开新的一帧并返回帧号。
func (p *PageLifecycle) BeginFrame() (int, error) {
	return 0, errNotImplemented
}

// Submit 按提交顺序放置或复用精灵并返回绘制项。
func (p *PageLifecycle) Submit(spr Sprite) (DrawItem, error) {
	return DrawItem{}, errNotImplemented
}

// EndFrame 封印本帧用到的页并返回结算结果。
func (p *PageLifecycle) EndFrame() (FrameStats, error) {
	return FrameStats{}, errNotImplemented
}

// Draws 返回当前帧的绘制序列副本。
func (p *PageLifecycle) Draws() []DrawItem {
	return nil
}

// Batches 返回当前帧按页切出的批次页号。
func (p *PageLifecycle) Batches() []int {
	return nil
}

// PageCount 返回现存页数。
func (p *PageLifecycle) PageCount() int {
	return 0
}

// Page 返回指定页的状态。
func (p *PageLifecycle) Page(number int) (PageInfo, bool) {
	return PageInfo{}, false
}

// Pages 按页号升序返回所有页的状态。
func (p *PageLifecycle) Pages() []PageInfo {
	return nil
}

// Placement 返回精灵当前的落位。
func (p *PageLifecycle) Placement(id string) (Placement, bool) {
	return Placement{}, false
}

// Stats 返回累计计数。
func (p *PageLifecycle) Stats() AtlasStats {
	return AtlasStats{}
}

// Reset 清空所有页、落位与计数。
func (p *PageLifecycle) Reset() {}
