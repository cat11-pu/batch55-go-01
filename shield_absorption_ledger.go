package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidConfig 表示护盾配置不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidInput 表示目标、来源或数值不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownTarget 表示目标尚未登记。
	ErrUnknownTarget = errors.New("unknown target")
	// ErrDuplicateTarget 表示目标重复登记。
	ErrDuplicateTarget = errors.New("duplicate target")
	// ErrExpired 表示要挂的层已经过期。
	ErrExpired = errors.New("layer expired")
	// ErrLayerLimit 表示层数超过配置上限。
	ErrLayerLimit = errors.New("layer limit reached")
	// ErrInvalidSnapshot 表示快照行不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// ShieldConfig 是多层护盾的静态配置。
type ShieldConfig struct {
	MaxLayers int
}

// LayerView 是描述一层护盾的只读视图。
type LayerView struct {
	Source   string
	Amount   int64
	ExpireAt int64
	Seq      int64
}

// ShieldRow 是快照里的一层护盾。
type ShieldRow struct {
	Source   string
	Amount   int64
	ExpireAt int64
	Seq      int64
}

// LayerConsume 是一层护盾本次被扣掉的量。
type LayerConsume struct {
	Source string
	Amount int64
}

// AbsorbResult 是一次受击的逐层消耗与溢出。
type AbsorbResult struct {
	Absorbed int64
	Overflow int64
	Consumed []LayerConsume
}

// ShieldStats 是多层护盾台账的汇总指标。
type ShieldStats struct {
	Targets       int
	Layers        int
	TotalAbsorbed int64
	Purged        int
}

// ShieldLayers 维护每个目标身上的多层护盾。
type ShieldLayers struct {
	mu  sync.Mutex
	cfg ShieldConfig
}

// NewShieldLayers 按配置建立多层护盾台账。
func NewShieldLayers(cfg ShieldConfig) *ShieldLayers {
	return &ShieldLayers{cfg: cfg}
}

// Register 登记一个受击目标。
func (s *ShieldLayers) Register(target string) error {
	return errNotImplemented
}

// Add 给目标挂一层护盾。
func (s *ShieldLayers) Add(target, source string, amount, expireAt, now int64) error {
	return errNotImplemented
}

// Absorb 结算一次受击。
func (s *ShieldLayers) Absorb(target string, damage, now int64) (AbsorbResult, error) {
	return AbsorbResult{}, errNotImplemented
}

// Remaining 返回目标当前护盾总量。
func (s *ShieldLayers) Remaining(target string) int64 {
	return 0
}

// Layers 按消耗顺序返回目标当前各层。
func (s *ShieldLayers) Layers(target string) []LayerView {
	return nil
}

// Purge 清理所有严格早于 now 的层。
func (s *ShieldLayers) Purge(now int64) int {
	return 0
}

// RemoveSource 移除目标身上某个来源的全部层。
func (s *ShieldLayers) RemoveSource(target, source string) int {
	return 0
}

// Snapshot 按层序导出目标的护盾行。
func (s *ShieldLayers) Snapshot(target string) ([]ShieldRow, error) {
	return nil, errNotImplemented
}

// Restore 用快照行恢复目标的护盾层。
func (s *ShieldLayers) Restore(target string, rows []ShieldRow) error {
	return errNotImplemented
}

// Stats 返回台账汇总指标。
func (s *ShieldLayers) Stats() ShieldStats {
	return ShieldStats{}
}
