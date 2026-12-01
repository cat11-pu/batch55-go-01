package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示配置或参数不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownStage 表示关卡没有记录。
	ErrUnknownStage = errors.New("unknown stage")
	// ErrNotCleared 表示本次结果没有通关。
	ErrNotCleared = errors.New("stage not cleared")
	// ErrInvalidTier 表示奖励档位不在配置里。
	ErrInvalidTier = errors.New("invalid reward tier")
	// ErrRewardLocked 表示历史最高星还没到该档。
	ErrRewardLocked = errors.New("reward locked")
	// ErrAlreadyClaimed 表示该档奖励已经领过。
	ErrAlreadyClaimed = errors.New("reward already claimed")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// ClearResult 是一把通关结算的三个条件。
type ClearResult struct {
	Cleared    bool
	WithinTime bool
	NoDeaths   bool
}

// RatingConfig 是奖励档位配置。
type RatingConfig struct {
	RewardTiers []int
}

// StageRecord 是一关的星级与奖励状态。
type StageRecord struct {
	StageID    string
	BestStar   int
	SeasonStar int
	FirstClear bool
	Claims     []int
}

// RatingSnapshot 是一份星级评定快照。
type RatingSnapshot struct {
	Version int
	Stages  []StageRecord
}

// StarRating 维护每关的历史最高星、本赛季星级、首通与奖励领取位。
type StarRating struct {
	mu     sync.Mutex
	cfg    RatingConfig
	stages map[string]*StageRecord
}

// NewStarRating 按配置建立一份空的星级记录。
func NewStarRating(cfg RatingConfig) (*StarRating, error) {
	return nil, errNotImplemented
}

// SubmitClear 提交一把通关结算，返回这一把的星级。
func (s *StarRating) SubmitClear(stageID string, result ClearResult) (int, error) {
	return 0, errNotImplemented
}

// BestStar 返回一关的历史最高星。
func (s *StarRating) BestStar(stageID string) (int, error) {
	return 0, errNotImplemented
}

// SeasonStar 返回一关的本赛季星级。
func (s *StarRating) SeasonStar(stageID string) (int, error) {
	return 0, errNotImplemented
}

// FirstClear 返回一关是否已经首通。
func (s *StarRating) FirstClear(stageID string) (bool, error) {
	return false, errNotImplemented
}

// ClaimReward 领取指定档位的星级奖励。
func (s *StarRating) ClaimReward(stageID string, tier int) error {
	return errNotImplemented
}

// RewardClaimed 返回指定档位奖励是否已经领取。
func (s *StarRating) RewardClaimed(stageID string, tier int) (bool, error) {
	return false, errNotImplemented
}

// RewardCount 返回一关已经领取的奖励档数。
func (s *StarRating) RewardCount(stageID string) (int, error) {
	return 0, errNotImplemented
}

// StageCount 返回已经有通关记录的关卡数。
func (s *StarRating) StageCount() int {
	return 0
}

// ListStages 返回有记录的关卡标识。
func (s *StarRating) ListStages() []string {
	return nil
}

// SeasonReset 清空本赛季星级。
func (s *StarRating) SeasonReset() {}

// Snapshot 导出一份星级快照。
func (s *StarRating) Snapshot() RatingSnapshot {
	return RatingSnapshot{}
}

// Restore 用快照替换整份星级记录。
func (s *StarRating) Restore(snap RatingSnapshot) error {
	return errNotImplemented
}
