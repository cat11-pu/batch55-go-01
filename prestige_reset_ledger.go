package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidConfig 表示转生分段表不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidInput 表示请求号、角色号或数值不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownCharacter 表示角色尚未登记。
	ErrUnknownCharacter = errors.New("unknown character")
	// ErrDuplicateCharacter 表示角色号重复登记。
	ErrDuplicateCharacter = errors.New("duplicate character")
	// ErrRequestConflict 表示请求号已经结算在别的角色上。
	ErrRequestConflict = errors.New("request conflict")
	// ErrFrozen 表示角色正在转生，暂时不接受成长写入。
	ErrFrozen = errors.New("character frozen")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// PrestigeSegment 是一段等级的转生点换算规则。
type PrestigeSegment struct {
	MinLevel       int64
	MaxLevel       int64
	PointsPerLevel int64
}

// PrestigeConfig 是转生换算的分段表。
type PrestigeConfig struct {
	Segments []PrestigeSegment
}

// PrestigeResult 是一次转生结算的结果。
type PrestigeResult struct {
	ReqID       string
	CharacterID string
	Points      int64
	TotalPoints int64
	Level       int64
	ClearedKeys []string
	KeptKeys    []string
}

// PrestigeState 是快照里的角色转生状态。
type PrestigeState struct {
	Version     int
	Level       int64
	Exp         int64
	Points      int64
	Wallet      map[string]int64
	Settlements map[string]PrestigeResult
}

// PrestigeStats 是转生台账的汇总指标。
type PrestigeStats struct {
	Characters  int
	Settlements int
	TotalPoints int64
	Frozen      int
}

// PrestigeRun 维护角色等级、转生点与保留白名单。
type PrestigeRun struct {
	mu  sync.Mutex
	cfg PrestigeConfig
}

// NewPrestigeRun 按分段表建立转生台账。
func NewPrestigeRun(cfg PrestigeConfig) *PrestigeRun {
	return &PrestigeRun{cfg: cfg}
}

// RegisterCharacter 登记一个角色的等级、经验与钱包。
func (p *PrestigeRun) RegisterCharacter(id string, level, exp int64, wallet map[string]int64) error {
	return errNotImplemented
}

// Preview 只换算转生点，不改变任何状态。
func (p *PrestigeRun) Preview(level int64) (int64, error) {
	return 0, errNotImplemented
}

// Commit 用请求号发起一次转生结算。
func (p *PrestigeRun) Commit(reqID, charID string) (PrestigeResult, error) {
	return PrestigeResult{}, errNotImplemented
}

// Status 按请求号回查结算结果。
func (p *PrestigeRun) Status(reqID string) (PrestigeResult, bool) {
	return PrestigeResult{}, false
}

// Points 返回角色累计的转生点。
func (p *PrestigeRun) Points(charID string) int64 {
	return 0
}

// Wallet 返回角色当前钱包的副本。
func (p *PrestigeRun) Wallet(charID string) map[string]int64 {
	return nil
}

// SetWhitelist 设置重置时保留的货币键。
func (p *PrestigeRun) SetWhitelist(keys []string) error {
	return errNotImplemented
}

// GainExp 给角色增加经验。
func (p *PrestigeRun) GainExp(charID string, amount int64) (int64, error) {
	return 0, errNotImplemented
}

// Snapshot 导出一个角色的转生状态。
func (p *PrestigeRun) Snapshot(charID string) (PrestigeState, error) {
	return PrestigeState{}, errNotImplemented
}

// Restore 用一个角色的转生状态覆盖台账。
func (p *PrestigeRun) Restore(charID string, st PrestigeState) error {
	return errNotImplemented
}

// Stats 返回转生台账汇总指标。
func (p *PrestigeRun) Stats() PrestigeStats {
	return PrestigeStats{}
}
