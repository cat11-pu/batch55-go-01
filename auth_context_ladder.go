package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数缺失或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDuplicateRequirement 表示操作要求已经定义过。
	ErrDuplicateRequirement = errors.New("requirement already defined")
	// ErrUnknownOperation 表示操作没有定义要求。
	ErrUnknownOperation = errors.New("unknown operation")
	// ErrUnknownSession 表示会话从未绑定过上下文。
	ErrUnknownSession = errors.New("unknown session")
	// ErrSessionRevoked 表示会话已被撤销。
	ErrSessionRevoked = errors.New("session revoked")
)

// Decision 是裁决结果的三种取值。
type Decision int

const (
	// DecisionAllow 表示当前上下文满足操作要求。
	DecisionAllow Decision = iota
	// DecisionStepUp 表示需要补充认证后再试。
	DecisionStepUp
	// DecisionDeny 表示直接拒绝。
	DecisionDeny
)

// RequirementSpec 描述一个操作所需的认证强度与新鲜度。
type RequirementSpec struct {
	MinACR    string
	MinFactor int
	MaxAge    time.Duration
}

// SessionContext 是会话最近一次绑定的认证上下文。
type SessionContext struct {
	ACR      string
	AMR      []string
	AuthTime time.Time
}

// Evaluation 是一次裁决结果。
type Evaluation struct {
	SessionID string
	Operation string
	Decision  Decision
	Reason    string
}

// LadderStats 汇总会话、要求与裁决计数。
type LadderStats struct {
	Sessions     int
	Requirements int
	Allowed      int
	StepUps      int
	Denied       int
}

// LadderSnapshot 是阶梯、要求与会话状态的可持久化快照。
type LadderSnapshot struct {
	Version      int
	Levels       []string
	Requirements map[string]RequirementSpec
	Sessions     map[string]SessionContext
	Revoked      []string
}

// ContextLadder 按认证强度阶梯裁决敏感操作。
type ContextLadder struct {
	levels  []string
	maxSkew time.Duration
}

// NewContextLadder 按由弱到强的等级阶梯创建裁决器。
func NewContextLadder(levels []string, maxSkew time.Duration) *ContextLadder {
	return &ContextLadder{levels: levels, maxSkew: maxSkew}
}

// String 返回裁决结果的可读名称。
func (d Decision) String() string {
	return ""
}

// DefineRequirement 为一个操作登记最低认证强度与最大认证年龄。
func (c *ContextLadder) DefineRequirement(operation string, spec RequirementSpec) error {
	return errNotImplemented
}

// BindContext 绑定或替换一个会话的认证上下文。
func (c *ContextLadder) BindContext(sessionID string, ctx SessionContext) error {
	return errNotImplemented
}

// Evaluate 裁决会话能否执行某个操作。
func (c *ContextLadder) Evaluate(sessionID, operation string, now time.Time) (Evaluation, error) {
	return Evaluation{}, errNotImplemented
}

// Revoke 撤销一个会话。
func (c *ContextLadder) Revoke(sessionID string) error {
	return errNotImplemented
}

// RankOf 返回 acr 在阶梯里的名次。
func (c *ContextLadder) RankOf(acr string) (int, bool) {
	return 0, false
}

// FactorRank 返回认证因子的强度名次。
func (c *ContextLadder) FactorRank(method string) int {
	return 0
}

// SessionContextOf 返回会话当前绑定的上下文。
func (c *ContextLadder) SessionContextOf(sessionID string) (SessionContext, bool) {
	return SessionContext{}, false
}

// RequirementFor 返回操作当前的要求。
func (c *ContextLadder) RequirementFor(operation string) (RequirementSpec, bool) {
	return RequirementSpec{}, false
}

// Stats 返回会话、要求与裁决计数。
func (c *ContextLadder) Stats() LadderStats {
	return LadderStats{}
}

// Snapshot 导出阶梯、要求与会话状态。
func (c *ContextLadder) Snapshot() LadderSnapshot {
	return LadderSnapshot{}
}

// Restore 从快照恢复状态。
func (c *ContextLadder) Restore(snap LadderSnapshot) error {
	return errNotImplemented
}

// Sessions 返回当前会话数量。
func (c *ContextLadder) Sessions() int {
	return 0
}
