package task

import (
	"errors"
	"sort"
	"sync"
)

var (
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

type pageState struct {
	number     int
	capacity   int
	used       int
	sealed     bool
	lastFrame  int
	nextSlot   int
	placements map[string]int
}

// PageLifecycle 管理图集页的开页、封印、跨帧携带与驱逐。
type PageLifecycle struct {
	mu sync.Mutex

	cfg PageConfig

	pages      map[int]*pageState
	placements map[string]Placement
	nextPage   int

	frameOpen    bool
	frameNumber  int
	currentPage  int
	frameUsed    map[int]struct{}
	draws        []DrawItem
	batches      []int
	frameUploads int

	stats AtlasStats
}

// NewPageLifecycle 校验参数并创建图集管理器。
func NewPageLifecycle(cfg PageConfig) (*PageLifecycle, error) {
	if cfg.PageArea <= 0 || cfg.PageBudget <= 0 {
		return nil, ErrInvalidConfig
	}
	return &PageLifecycle{
		cfg:        cfg,
		pages:      make(map[int]*pageState),
		placements: make(map[string]Placement),
		nextPage:   1,
		frameUsed:  make(map[int]struct{}),
	}, nil
}

// BeginFrame 打开新的一帧并返回帧号。
func (p *PageLifecycle) BeginFrame() (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.frameOpen {
		return 0, ErrFrameOpen
	}
	p.frameOpen = true
	p.frameNumber++
	p.currentPage = 0
	p.frameUsed = make(map[int]struct{})
	p.draws = nil
	p.batches = nil
	p.frameUploads = 0
	return p.frameNumber, nil
}

// Submit 按提交顺序放置或复用精灵并返回绘制项。
func (p *PageLifecycle) Submit(spr Sprite) (DrawItem, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if !p.frameOpen {
		return DrawItem{}, ErrNoFrame
	}
	if spr.ID == "" || spr.Area <= 0 {
		return DrawItem{}, ErrInvalidSprite
	}
	if spr.Area > p.cfg.PageArea {
		return DrawItem{}, ErrSpriteTooLarge
	}

	if place, ok := p.placements[spr.ID]; ok {
		if page, exists := p.pages[place.Page]; exists {
			return p.appendDrawLocked(page, place.Slot, spr.ID), nil
		}
		delete(p.placements, spr.ID)
	}

	page := p.pages[p.currentPage]
	if page == nil || page.sealed || spr.Area > page.capacity-page.used {
		var err error
		page, err = p.prepareNewPageLocked()
		if err != nil {
			return DrawItem{}, err
		}
	}

	slot := page.nextSlot
	page.nextSlot++
	page.used += spr.Area
	page.lastFrame = p.frameNumber
	page.placements[spr.ID] = slot
	p.placements[spr.ID] = Placement{Sprite: spr.ID, Page: page.number, Slot: slot}
	p.frameUsed[page.number] = struct{}{}
	p.frameUploads += spr.Area
	p.stats.Uploads += spr.Area
	p.stats.Misses++

	return p.appendDrawLocked(page, slot, spr.ID), nil
}

// prepareNewPageLocked 封印放不下的当前页，必要时驱逐空闲页，再开新页。
func (p *PageLifecycle) prepareNewPageLocked() (*pageState, error) {
	if len(p.pages) >= p.cfg.PageBudget {
		victim, ok := p.idleVictimLocked()
		if !ok {
			return nil, ErrAtlasFull
		}
		p.evictLocked(victim)
	}

	if page := p.pages[p.currentPage]; page != nil && !page.sealed {
		page.sealed = true
	}

	number := p.nextPage
	p.nextPage++
	page := &pageState{
		number:     number,
		capacity:   p.cfg.PageArea,
		nextSlot:   0,
		lastFrame:  p.frameNumber,
		placements: make(map[string]int),
	}
	p.pages[number] = page
	p.currentPage = number
	return page, nil
}

func (p *PageLifecycle) idleVictimLocked() (int, bool) {
	best := 0
	for number, page := range p.pages {
		if _, referenced := p.frameUsed[number]; referenced {
			continue
		}
		if best == 0 || page.lastFrame < p.pages[best].lastFrame ||
			(page.lastFrame == p.pages[best].lastFrame && number < best) {
			best = number
		}
	}
	return best, best != 0
}

func (p *PageLifecycle) evictLocked(number int) {
	page := p.pages[number]
	for id := range page.placements {
		delete(p.placements, id)
	}
	delete(p.pages, number)
	delete(p.frameUsed, number)
	p.stats.Evictions++
}

func (p *PageLifecycle) appendDrawLocked(page *pageState, slot int, id string) DrawItem {
	page.lastFrame = p.frameNumber
	p.frameUsed[page.number] = struct{}{}

	item := DrawItem{Sprite: id, Page: page.number, Slot: slot}
	p.draws = append(p.draws, item)
	if len(p.draws) == 1 || p.draws[len(p.draws)-2].Page != item.Page {
		p.batches = append(p.batches, item.Page)
	}
	p.stats.Draws++
	return item
}

// EndFrame 封印本帧用到的页并返回结算结果。
func (p *PageLifecycle) EndFrame() (FrameStats, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if !p.frameOpen {
		return FrameStats{}, ErrNoFrame
	}

	for number := range p.frameUsed {
		if page := p.pages[number]; page != nil {
			page.sealed = true
		}
	}

	result := FrameStats{
		Frame:       p.frameNumber,
		Draws:       len(p.draws),
		Batches:     len(p.batches),
		UploadBytes: p.frameUploads,
		Pages:       len(p.pages),
	}
	p.frameOpen = false
	p.currentPage = 0
	p.stats.Frames++
	return result, nil
}

// Draws 返回当前帧的绘制序列副本。
func (p *PageLifecycle) Draws() []DrawItem {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]DrawItem(nil), p.draws...)
}

// Batches 返回当前帧按页切出的批次页号。
func (p *PageLifecycle) Batches() []int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]int(nil), p.batches...)
}

// PageCount 返回现存页数。
func (p *PageLifecycle) PageCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.pages)
}

// Page 返回指定页的状态。
func (p *PageLifecycle) Page(number int) (PageInfo, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	page, ok := p.pages[number]
	if !ok {
		return PageInfo{}, false
	}
	return PageInfo{
		Page:      page.number,
		Used:      page.used,
		Capacity:  page.capacity,
		Sealed:    page.sealed,
		LastFrame: page.lastFrame,
	}, true
}

// Pages 按页号升序返回所有页的状态。
func (p *PageLifecycle) Pages() []PageInfo {
	p.mu.Lock()
	defer p.mu.Unlock()

	result := make([]PageInfo, 0, len(p.pages))
	for _, page := range p.pages {
		result = append(result, PageInfo{
			Page:      page.number,
			Used:      page.used,
			Capacity:  page.capacity,
			Sealed:    page.sealed,
			LastFrame: page.lastFrame,
		})
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Page < result[j].Page
	})
	return result
}

// Placement 返回精灵当前的落位。
func (p *PageLifecycle) Placement(id string) (Placement, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	place, ok := p.placements[id]
	return place, ok
}

// Stats 返回累计计数。
func (p *PageLifecycle) Stats() AtlasStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stats
}

// Reset 清空所有页、落位与计数。
func (p *PageLifecycle) Reset() {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.pages = make(map[int]*pageState)
	p.placements = make(map[string]Placement)
	p.nextPage = 1
	p.frameOpen = false
	p.frameNumber = 0
	p.currentPage = 0
	p.frameUsed = make(map[int]struct{})
	p.draws = nil
	p.batches = nil
	p.frameUploads = 0
	p.stats = AtlasStats{}
}
