package task

import (
	"errors"
	"sync"
)

var (
	// ErrInvalidConfig 表示容量、目标码率或档位配置不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidInput 表示帧产出、预测序列或目标码率不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrSnapshotMismatch 表示快照版本或配置与当前实例不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

const snapshotVersion = 1

// VbvConfig 是缓冲预算控制器的静态配置。
type VbvConfig struct {
	// Capacity 是缓冲容量的上限。
	Capacity int
	// TargetPerFrame 是每帧目标产出。
	TargetPerFrame int
	// Lookahead 是前瞻窗口长度。
	Lookahead int
	// BaseQ 是无风险时的基准量化档。
	BaseQ int
	// MaxQ 是抬档后的上限。
	MaxQ int
	// LowerBound 是缓冲满度的下限。
	LowerBound int
	// InitialFullness 是启动时的缓冲满度。
	InitialFullness int
}

// FrameRecord 是一帧推进后的账目。
type FrameRecord struct {
	Frame    int
	Produced int
	Fullness int
}

// VbvStats 汇总推进、越界与排空计数。
type VbvStats struct {
	Pushes     int
	Underflows int
	Overflows  int
	Drains     int
	EndFrames  int
}

// VbvSnapshot 是缓冲满度、预测与计数的可持久化快照。
type VbvSnapshot struct {
	Version  int
	Config   VbvConfig
	Fullness int
	Forecast []int
	Frame    int
	Draining bool
	Stats    VbvStats
}

// VbvBudgetController 在缓冲容量约束下给出每帧量化档。
type VbvBudgetController struct {
	mu sync.Mutex

	cfg      VbvConfig
	target   int
	fullness int
	forecast []int
	frame    int
	draining bool
	stats    VbvStats
}

// NewVbvBudgetController 按配置创建预算控制器。
func NewVbvBudgetController(cfg VbvConfig) (*VbvBudgetController, error) {
	if cfg.Capacity <= 0 || cfg.TargetPerFrame <= 0 || cfg.Lookahead <= 0 {
		return nil, ErrInvalidConfig
	}
	if cfg.BaseQ < 1 || cfg.BaseQ > 51 {
		return nil, ErrInvalidConfig
	}
	if cfg.MaxQ < cfg.BaseQ || cfg.MaxQ > 63 {
		return nil, ErrInvalidConfig
	}
	if cfg.LowerBound < 0 || cfg.LowerBound > cfg.Capacity {
		return nil, ErrInvalidConfig
	}
	if cfg.InitialFullness < 0 || cfg.InitialFullness > cfg.Capacity {
		return nil, ErrInvalidConfig
	}
	return &VbvBudgetController{
		cfg:      cfg,
		target:   cfg.TargetPerFrame,
		fullness: cfg.InitialFullness,
	}, nil
}

// Push 记录当前帧的实际产出并推进到下一帧。
func (c *VbvBudgetController) Push(produced int) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.stats.Pushes++
	c.frame++
	if c.draining {
		c.stats.EndFrames++
		c.fullness -= c.target
		if c.fullness < 0 {
			c.fullness = 0
		}
		return nil
	}

	c.fullness += c.target - produced
	if c.fullness < 0 {
		c.fullness = 0
		c.stats.Underflows++
	} else if c.fullness > c.cfg.Capacity {
		c.fullness = c.cfg.Capacity
		c.stats.Overflows++
	}
	return nil
}

// SetForecast 登记接下来若干帧的预测产出。
func (c *VbvBudgetController) SetForecast(predicted []int) error {
	if len(predicted) > c.cfg.Lookahead {
		return ErrInvalidInput
	}
	for _, value := range predicted {
		if value < 0 {
			return ErrInvalidInput
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.forecast = append([]int(nil), predicted...)
	return nil
}

// NextQ 返回下一帧建议的量化档。
func (c *VbvBudgetController) NextQ() int {
	c.mu.Lock()
	defer c.mu.Unlock()

	series := c.projectLocked()
	for _, projected := range series {
		if projected < c.cfg.LowerBound || projected > c.cfg.Capacity {
			if c.cfg.BaseQ >= c.cfg.MaxQ {
				return c.cfg.MaxQ
			}
			return c.cfg.BaseQ + 1
		}
	}
	return c.cfg.BaseQ
}

// Project 按当前预测投影缓冲满度序列。
func (c *VbvBudgetController) Project() ([]int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.projectLocked(), nil
}

// projectLocked 调用方必须持有 mu。
func (c *VbvBudgetController) projectLocked() []int {
	series := make([]int, len(c.forecast))
	fullness := c.fullness
	for i, predicted := range c.forecast {
		if c.draining {
			fullness -= c.target
		} else {
			fullness += c.target - predicted
		}
		series[i] = fullness
	}
	return series
}

// Fullness 返回当前缓冲满度。
func (c *VbvBudgetController) Fullness() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fullness
}

// FrameIndex 返回已经推进的帧数。
func (c *VbvBudgetController) FrameIndex() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.frame
}

// SetTarget 修改每帧目标产出。
func (c *VbvBudgetController) SetTarget(target int) error {
	if target <= 0 {
		return ErrInvalidInput
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.target = target
	return nil
}

// MarkEnd 标记片尾进入排空模式。
func (c *VbvBudgetController) MarkEnd() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.draining {
		c.draining = true
		c.stats.Drains++
	}
	return nil
}

// Draining 返回是否已进入排空模式。
func (c *VbvBudgetController) Draining() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.draining
}

// Snapshot 导出满度、预测与计数。
func (c *VbvBudgetController) Snapshot() VbvSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()

	return VbvSnapshot{
		Version:  snapshotVersion,
		Config:   c.cfg,
		Fullness: c.fullness,
		Forecast: append([]int(nil), c.forecast...),
		Frame:    c.frame,
		Draining: c.draining,
		Stats:    c.stats,
	}
}

// Restore 从快照恢复满度、预测与计数。
func (c *VbvBudgetController) Restore(snap VbvSnapshot) error {
	if snap.Version != snapshotVersion || snap.Config != c.cfg {
		return ErrSnapshotMismatch
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.fullness = snap.Fullness
	c.forecast = append([]int(nil), snap.Forecast...)
	c.frame = snap.Frame
	c.draining = snap.Draining
	c.stats = snap.Stats
	c.target = c.cfg.TargetPerFrame
	return nil
}

// Stats 返回推进、越界与排空计数。
func (c *VbvBudgetController) Stats() VbvStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stats
}

// Reset 回到初始满度并清空预测与计数。
func (c *VbvBudgetController) Reset() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.target = c.cfg.TargetPerFrame
	c.fullness = c.cfg.InitialFullness
	c.forecast = nil
	c.frame = 0
	c.draining = false
	c.stats = VbvStats{}
	return nil
}
