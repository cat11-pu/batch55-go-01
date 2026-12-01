package task

import (
	"errors"
	"fmt"
	"strings"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示入参为空或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidPredicate 表示谓词节点的形状不符合约定。
	ErrInvalidPredicate = errors.New("invalid predicate")
	// ErrUnknownRef 表示引用指向了不存在的节点或任务。
	ErrUnknownRef = errors.New("unknown reference")
	// ErrDuplicateQuest 表示任务标识重复。
	ErrDuplicateQuest = errors.New("duplicate quest")
	// ErrUnknownQuest 表示任务标识没有登记。
	ErrUnknownQuest = errors.New("unknown quest")
	// ErrCycle 表示条件图里存在环。
	ErrCycle = errors.New("cycle detected")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// PredKind 是谓词节点的种类。
type PredKind int

const (
	// PredFact 是事实叶子。
	PredFact PredKind = iota
	// PredAnd 是与节点，子节点全部满足才满足。
	PredAnd
	// PredOr 是或节点，任一子节点满足即满足。
	PredOr
	// PredNot 是取反节点，只能套在事实叶子上。
	PredNot
	// PredRef 是指向另一个节点的引用。
	PredRef
)

// Predicate 是条件树里的一个节点。
type Predicate struct {
	NodeID   string
	Kind     PredKind
	Fact     string
	Ref      string
	Children []Predicate
}

// QuestSpec 描述一个任务的前置条件与解锁授予。
type QuestSpec struct {
	ID     string
	Root   Predicate
	Grants []string
}

// QuestGap 是一个仍锁定任务的缺口。
type QuestGap struct {
	Quest string
	Gap   []string
}

// FrontierReport 是一批求值的结果。
type FrontierReport struct {
	Batch    int
	Unlocked []string
	Locked   []QuestGap
	Granted  []string
}

// FrontierStats 是当前读数。
type FrontierStats struct {
	Quests   int
	Facts    int
	Batches  int
	Unlocked int
	Pending  int
}

// FrontierState 是可持久化的条件图与求值状态。
type FrontierState struct {
	Version  int
	Quests   []QuestSpec
	Facts    []string
	Pending  []string
	Unlocked []string
	Batch    int
	Last     FrontierReport
}

// CycleError 是带环上节点路径的环错误。
type CycleError struct {
	Path []string
}

// Error 实现 error 接口。
func (e *CycleError) Error() string {
	return fmt.Sprintf("%v: %s", ErrCycle, strings.Join(e.Path, " -> "))
}

// Unwrap 让 errors.Is 能匹配 ErrCycle。
func (e *CycleError) Unwrap() error { return ErrCycle }

// UnlockFrontier 维护任务前置条件图并按批求值缺口。
type UnlockFrontier struct {
	mu sync.Mutex
}

// NewUnlockFrontier 创建一张空的条件图。
func NewUnlockFrontier() *UnlockFrontier {
	return &UnlockFrontier{}
}

// AddQuest 登记一个任务并立即校验整张条件图。
func (f *UnlockFrontier) AddQuest(id string, root Predicate, grants []string) error {
	return errNotImplemented
}

// Load 一次性登记一组任务，全部合法才生效。
func (f *UnlockFrontier) Load(specs []QuestSpec) error {
	return errNotImplemented
}

// RemoveQuest 移除一个任务。
func (f *UnlockFrontier) RemoveQuest(id string) error {
	return errNotImplemented
}

// QuestCount 返回已登记任务数。
func (f *UnlockFrontier) QuestCount() int {
	return 0
}

// SetFact 设置一个事实的取值。
func (f *UnlockFrontier) SetFact(name string, on bool) error {
	return errNotImplemented
}

// ClearFact 移除一个事实。
func (f *UnlockFrontier) ClearFact(name string) error {
	return errNotImplemented
}

// Facts 返回当前为真的事实，按字典序排列。
func (f *UnlockFrontier) Facts() []string {
	return nil
}

// Advance 按进入时的事实快照求值一批任务。
func (f *UnlockFrontier) Advance() (FrontierReport, error) {
	return FrontierReport{}, errNotImplemented
}

// Commit 把上一批排队的授予事实写入事实集。
func (f *UnlockFrontier) Commit() int {
	return 0
}

// Report 返回最近一批的求值结果。
func (f *UnlockFrontier) Report() FrontierReport {
	return FrontierReport{}
}

// Gaps 返回某个任务当前的缺口。
func (f *UnlockFrontier) Gaps(questID string) ([]string, bool) {
	return nil, false
}

// Snapshot 导出条件图与求值状态。
func (f *UnlockFrontier) Snapshot() FrontierState {
	return FrontierState{}
}

// Restore 从快照恢复条件图与求值状态。
func (f *UnlockFrontier) Restore(st FrontierState) error {
	return errNotImplemented
}

// Stats 返回任务、事实与批次读数。
func (f *UnlockFrontier) Stats() FrontierStats {
	return FrontierStats{}
}
