package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidConfig 表示分队配置不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidInput 表示玩家号、评分或队伍成员不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDuplicatePlayer 表示玩家号重复登记。
	ErrDuplicatePlayer = errors.New("duplicate player")
	// ErrUnknownPlayer 表示玩家尚未登记。
	ErrUnknownPlayer = errors.New("unknown player")
	// ErrDuplicateParty 表示队伍号重复提交。
	ErrDuplicateParty = errors.New("duplicate party")
	// ErrAlreadyInParty 表示玩家已经在另一支预组队里。
	ErrAlreadyInParty = errors.New("player already in party")
	// ErrUnbalanced 表示人数无法均分或队伍块超过半场。
	ErrUnbalanced = errors.New("cannot balance")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// SplitConfig 是大厅分队的静态配置。
type SplitConfig struct {
	SwapBudget int
}

// Player 是一名报名玩家。
type Player struct {
	ID     string
	Rating int64
}

// Party 是一支不可拆分的预组队块。
type Party struct {
	ID      string
	Members []string
	Rating  int64
	Size    int
	MinID   string
}

// SplitResult 是一次分队的结果。
type SplitResult struct {
	Left            []string
	Right           []string
	LeftRating      int64
	RightRating     int64
	Diff            int64
	Swaps           int
	StoppedByBudget bool
}

// SplitState 是一份报名与分队状态快照。
type SplitState struct {
	Version int
	Players []Player
	Parties []Party
	History [][2]string
	Last    SplitResult
	Splits  int
	Swaps   int
}

// SplitStats 是大厅分队的汇总指标。
type SplitStats struct {
	Players int
	Parties int
	Splits  int
	Swaps   int
}

// TeamSplit 维护报名玩家、预组队块与分队历史。
type TeamSplit struct {
	mu  sync.Mutex
	cfg SplitConfig
}

// NewTeamSplit 按配置建立分队台账。
func NewTeamSplit(cfg SplitConfig) *TeamSplit {
	return &TeamSplit{cfg: cfg}
}

// Register 登记一名报名玩家的评分。
func (t *TeamSplit) Register(playerID string, rating int64) error {
	return errNotImplemented
}

// SubmitParty 提交一支不可拆分的预组队。
func (t *TeamSplit) SubmitParty(partyID string, members []string) error {
	return errNotImplemented
}

// Balance 执行分队并把结果记为上一份。
func (t *TeamSplit) Balance() (SplitResult, error) {
	return SplitResult{}, errNotImplemented
}

// Preview 只计算分队结果，不改变台账。
func (t *TeamSplit) Preview() (SplitResult, error) {
	return SplitResult{}, errNotImplemented
}

// LastSplit 返回最近一次 Balance 的结果。
func (t *TeamSplit) LastSplit() SplitResult {
	return SplitResult{}
}

// SetHistory 设置上一局同侧的玩家组合。
func (t *TeamSplit) SetHistory(pairs [][2]string) error {
	return errNotImplemented
}

// Snapshot 导出一份分队状态快照。
func (t *TeamSplit) Snapshot() (SplitState, error) {
	return SplitState{}, errNotImplemented
}

// Restore 从快照恢复分队状态。
func (t *TeamSplit) Restore(st SplitState) error {
	return errNotImplemented
}

// Stats 返回分队台账汇总指标。
func (t *TeamSplit) Stats() SplitStats {
	return SplitStats{}
}
