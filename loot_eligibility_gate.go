package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidConfig 表示拾取规则配置不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidInput 表示名单或掉落参数不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDuplicateDrop 表示掉落编号重复。
	ErrDuplicateDrop = errors.New("duplicate drop")
	// ErrUnknownDrop 表示掉落编号不存在。
	ErrUnknownDrop = errors.New("unknown drop")
	// ErrNoEligible 表示没有任何成员具备资格。
	ErrNoEligible = errors.New("no eligible member")
	// ErrDropResolved 表示该掉落已经结算过。
	ErrDropResolved = errors.New("drop already resolved")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// LootConfig 是拾取资格筛选项。
type LootConfig struct {
	MaxDistance  int
	MaxLevelDiff int
}

// RosterMember 是队伍名单里的一名成员，顺序即加入序。
type RosterMember struct {
	ID       string
	Level    int
	Distance int
}

// Drop 是一件待分配的掉落。
type Drop struct {
	ID      string
	Dungeon string
	Level   int
	Count   int
	Unique  string
	Slot    string
}

// Item 是成员背包里的物品。
type Item struct {
	ID   string
	Slot string
}

// Award 是一名成员分到的数量。
type Award struct {
	MemberID string
	Quantity int
}

// AssignResult 描述一次掉落的分配结果。
type AssignResult struct {
	DropID    string
	Awards    []Award
	Shortfall int
}

// Lockout 是成员在一个副本里的锁定记录。
type Lockout struct {
	Dungeon string
	Drops   int
}

// LootState 是一份资格与分配状态快照。
type LootState struct {
	Version  int
	Roster   []RosterMember
	Rotation int
	Held     map[string][]Item
	Lockouts map[string][]Lockout
	Drops    []Drop
	Resolved []string
	Awards   int
}

// LootStats 是拾取台账的汇总指标。
type LootStats struct {
	RosterSize    int
	Drops         int
	Resolved      int
	Awards        int
	LockedMembers int
}

// LootEligibility 维护队伍名单、掉落与轮转分配。
type LootEligibility struct {
	mu  sync.Mutex
	cfg LootConfig
}

// NewLootEligibility 校验配置并建立拾取台账。
func NewLootEligibility(cfg LootConfig) (*LootEligibility, error) {
	return nil, errNotImplemented
}

// SetRoster 用加入序重新设置队伍名单。
func (l *LootEligibility) SetRoster(members []RosterMember) error {
	return errNotImplemented
}

// AddDrop 登记一件待分配的掉落。
func (l *LootEligibility) AddDrop(d Drop) error {
	return errNotImplemented
}

// Eligible 返回某件掉落在当前状态下的候选成员。
func (l *LootEligibility) Eligible(dropID string) ([]string, error) {
	return nil, errNotImplemented
}

// Assign 按轮转把掉落的数量分给候选成员并写回锁定与持有。
func (l *LootEligibility) Assign(dropID string) (AssignResult, error) {
	return AssignResult{}, errNotImplemented
}

// Lockouts 返回成员的副本锁定记录。
func (l *LootEligibility) Lockouts(memberID string) []Lockout {
	return nil
}

// Held 返回成员持有的唯一物品。
func (l *LootEligibility) Held(memberID string) []Item {
	return nil
}

// Snapshot 导出一份拾取状态快照。
func (l *LootEligibility) Snapshot() LootState {
	return LootState{}
}

// Restore 从快照恢复拾取状态。
func (l *LootEligibility) Restore(st LootState) error {
	return errNotImplemented
}

// Stats 返回拾取台账汇总指标。
func (l *LootEligibility) Stats() LootStats {
	return LootStats{}
}
