package task

import (
	"errors"
	"sort"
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
	tiers, err := validateRewardTiers(cfg.RewardTiers)
	if err != nil {
		return nil, err
	}
	return &StarRating{
		cfg:    RatingConfig{RewardTiers: tiers},
		stages: make(map[string]*StageRecord),
	}, nil
}

// SubmitClear 提交一把通关结算，返回这一把的星级。
func (s *StarRating) SubmitClear(stageID string, result ClearResult) (int, error) {
	if stageID == "" {
		return 0, ErrInvalidInput
	}
	if !result.Cleared {
		return 0, ErrNotCleared
	}

	star := 1
	if result.WithinTime {
		star++
	}
	if result.NoDeaths {
		star++
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.stages[stageID]
	if !ok {
		s.stages[stageID] = &StageRecord{
			StageID:    stageID,
			BestStar:   star,
			SeasonStar: star,
			FirstClear: true,
		}
		return star, nil
	}

	if star > rec.BestStar {
		rec.BestStar = star
	}
	if star > rec.SeasonStar {
		rec.SeasonStar = star
	}
	rec.FirstClear = true
	return star, nil
}

// BestStar 返回一关的历史最高星。
func (s *StarRating) BestStar(stageID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.stages[stageID]
	if !ok {
		return 0, ErrUnknownStage
	}
	return rec.BestStar, nil
}

// SeasonStar 返回一关的本赛季星级。
func (s *StarRating) SeasonStar(stageID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.stages[stageID]
	if !ok {
		return 0, ErrUnknownStage
	}
	return rec.SeasonStar, nil
}

// FirstClear 返回一关是否已经首通。
func (s *StarRating) FirstClear(stageID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.stages[stageID]
	if !ok {
		return false, ErrUnknownStage
	}
	return rec.FirstClear, nil
}

// ClaimReward 领取指定档位的星级奖励。
func (s *StarRating) ClaimReward(stageID string, tier int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.stages[stageID]
	if !ok {
		return ErrUnknownStage
	}
	if !s.hasRewardTier(tier) {
		return ErrInvalidTier
	}
	if rec.BestStar < tier {
		return ErrRewardLocked
	}
	if containsInt(rec.Claims, tier) {
		return ErrAlreadyClaimed
	}

	rec.Claims = append(rec.Claims, tier)
	sort.Ints(rec.Claims)
	return nil
}

// RewardClaimed 返回指定档位奖励是否已经领取。
func (s *StarRating) RewardClaimed(stageID string, tier int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.stages[stageID]
	if !ok {
		return false, ErrUnknownStage
	}
	if !s.hasRewardTier(tier) {
		return false, ErrInvalidTier
	}
	return containsInt(rec.Claims, tier), nil
}

// RewardCount 返回一关已经领取的奖励档数。
func (s *StarRating) RewardCount(stageID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.stages[stageID]
	if !ok {
		return 0, ErrUnknownStage
	}
	return len(rec.Claims), nil
}

// StageCount 返回已经有通关记录的关卡数。
func (s *StarRating) StageCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return len(s.stages)
}

// ListStages 返回有记录的关卡标识。
func (s *StarRating) ListStages() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	ids := make([]string, 0, len(s.stages))
	for id := range s.stages {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// SeasonReset 清空本赛季星级。
func (s *StarRating) SeasonReset() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, rec := range s.stages {
		rec.SeasonStar = 0
	}
}

// Snapshot 导出一份星级快照。
func (s *StarRating) Snapshot() RatingSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()

	ids := make([]string, 0, len(s.stages))
	for id := range s.stages {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	stages := make([]StageRecord, 0, len(ids))
	for _, id := range ids {
		rec := s.stages[id]
		claims := append([]int(nil), rec.Claims...)
		sort.Ints(claims)
		stages = append(stages, StageRecord{
			StageID:    rec.StageID,
			BestStar:   rec.BestStar,
			SeasonStar: rec.SeasonStar,
			FirstClear: rec.FirstClear,
			Claims:     claims,
		})
	}

	return RatingSnapshot{Version: 1, Stages: stages}
}

// Restore 用快照替换整份星级记录。
func (s *StarRating) Restore(snap RatingSnapshot) error {
	if snap.Version != 1 {
		return ErrInvalidSnapshot
	}

	stages := make(map[string]*StageRecord, len(snap.Stages))
	for _, record := range snap.Stages {
		if record.StageID == "" {
			return ErrInvalidSnapshot
		}
		if _, exists := stages[record.StageID]; exists {
			return ErrInvalidSnapshot
		}
		if record.BestStar < 1 || record.BestStar > 3 {
			return ErrInvalidSnapshot
		}
		if record.SeasonStar < 0 || record.SeasonStar > 3 {
			return ErrInvalidSnapshot
		}
		if record.SeasonStar > record.BestStar {
			return ErrInvalidSnapshot
		}
		if !record.FirstClear {
			return ErrInvalidSnapshot
		}

		seenClaims := make(map[int]bool, len(record.Claims))
		claims := make([]int, 0, len(record.Claims))
		for _, tier := range record.Claims {
			if !s.hasRewardTier(tier) || seenClaims[tier] || tier > record.BestStar {
				return ErrInvalidSnapshot
			}
			seenClaims[tier] = true
			claims = append(claims, tier)
		}
		sort.Ints(claims)

		stages[record.StageID] = &StageRecord{
			StageID:    record.StageID,
			BestStar:   record.BestStar,
			SeasonStar: record.SeasonStar,
			FirstClear: record.FirstClear,
			Claims:     claims,
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.stages = stages
	return nil
}

func validateRewardTiers(tiers []int) ([]int, error) {
	if len(tiers) == 0 {
		return nil, ErrInvalidInput
	}
	out := append([]int(nil), tiers...)
	for i, tier := range out {
		if tier < 1 || tier > 3 {
			return nil, ErrInvalidInput
		}
		if i > 0 && tier <= out[i-1] {
			return nil, ErrInvalidInput
		}
	}
	return out, nil
}

func (s *StarRating) hasRewardTier(tier int) bool {
	for _, configured := range s.cfg.RewardTiers {
		if configured == tier {
			return true
		}
	}
	return false
}

func containsInt(values []int, target int) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
