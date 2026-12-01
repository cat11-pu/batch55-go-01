package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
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

const snapshotVersion = 1

const (
	reasonSessionRevoked         = "session revoked"
	reasonACRInsufficient        = "acr insufficient"
	reasonFactorInsufficient     = "factor insufficient"
	reasonAuthenticationExpired  = "authentication expired"
	reasonAuthenticationInFuture = "authentication time in the future"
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
	mu sync.RWMutex

	levels  []string
	maxSkew time.Duration

	requirements map[string]RequirementSpec
	sessions     map[string]SessionContext
	revoked      map[string]struct{}

	allowed int
	stepUps int
	denied  int
}

// NewContextLadder 按由弱到强的等级阶梯创建裁决器。
func NewContextLadder(levels []string, maxSkew time.Duration) *ContextLadder {
	if maxSkew < 0 {
		maxSkew = 0
	}
	return &ContextLadder{
		levels:       append([]string(nil), levels...),
		maxSkew:      maxSkew,
		requirements: make(map[string]RequirementSpec),
		sessions:     make(map[string]SessionContext),
		revoked:      make(map[string]struct{}),
	}
}

// String 返回裁决结果的可读名称。
func (d Decision) String() string {
	switch d {
	case DecisionAllow:
		return "allow"
	case DecisionStepUp:
		return "step_up"
	case DecisionDeny:
		return "deny"
	default:
		return "unknown"
	}
}

// DefineRequirement 为一个操作登记最低认证强度与最大认证年龄。
func (c *ContextLadder) DefineRequirement(operation string, spec RequirementSpec) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.initLocked()
	if strings.TrimSpace(operation) == "" {
		return ErrInvalidInput
	}
	if _, ok := c.rankOfLocked(spec.MinACR); !ok {
		return ErrInvalidInput
	}
	if spec.MinFactor < 0 || spec.MinFactor > 3 || spec.MaxAge <= 0 {
		return ErrInvalidInput
	}
	if _, exists := c.requirements[operation]; exists {
		return ErrDuplicateRequirement
	}

	c.requirements[operation] = spec
	return nil
}

// BindContext 绑定或替换一个会话的认证上下文。
func (c *ContextLadder) BindContext(sessionID string, ctx SessionContext) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if strings.TrimSpace(sessionID) == "" || strings.TrimSpace(ctx.ACR) == "" {
		return ErrInvalidInput
	}
	if _, revoked := c.revoked[sessionID]; revoked {
		return ErrSessionRevoked
	}

	c.initLocked()
	ctx.AMR = cloneStrings(ctx.AMR)
	c.sessions[sessionID] = ctx
	return nil
}

// Evaluate 裁决会话能否执行某个操作。
func (c *ContextLadder) Evaluate(sessionID, operation string, now time.Time) (Evaluation, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	req, ok := c.requirements[operation]
	if !ok {
		return Evaluation{}, ErrUnknownOperation
	}
	ctx, ok := c.sessions[sessionID]
	if !ok {
		return Evaluation{}, ErrUnknownSession
	}

	ev := Evaluation{SessionID: sessionID, Operation: operation}
	if _, revoked := c.revoked[sessionID]; revoked {
		ev.Decision = DecisionDeny
		ev.Reason = reasonSessionRevoked
		c.denied++
		return ev, nil
	}

	acrRank, acrKnown := c.rankOfLocked(ctx.ACR)
	minACRRank, minACRKnown := c.rankOfLocked(req.MinACR)
	if !acrKnown || !minACRKnown || acrRank < minACRRank {
		ev.Decision = DecisionStepUp
		ev.Reason = reasonACRInsufficient
		c.stepUps++
		return ev, nil
	}

	if strongestFactorRank(ctx.AMR) < req.MinFactor {
		ev.Decision = DecisionStepUp
		ev.Reason = reasonFactorInsufficient
		c.stepUps++
		return ev, nil
	}

	if now.Sub(ctx.AuthTime) > req.MaxAge {
		ev.Decision = DecisionStepUp
		ev.Reason = reasonAuthenticationExpired
		c.stepUps++
		return ev, nil
	}
	if ctx.AuthTime.Sub(now) > c.maxSkew {
		ev.Decision = DecisionStepUp
		ev.Reason = reasonAuthenticationInFuture
		c.stepUps++
		return ev, nil
	}

	ev.Decision = DecisionAllow
	c.allowed++
	return ev, nil
}

// Revoke 撤销一个会话。
func (c *ContextLadder) Revoke(sessionID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if strings.TrimSpace(sessionID) == "" {
		return ErrInvalidInput
	}
	if _, ok := c.sessions[sessionID]; !ok {
		return ErrUnknownSession
	}

	c.initLocked()
	c.revoked[sessionID] = struct{}{}
	return nil
}

// RankOf 返回 acr 在阶梯里的名次。
func (c *ContextLadder) RankOf(acr string) (int, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.rankOfLocked(acr)
}

// FactorRank 返回认证因子的强度名次。
func (c *ContextLadder) FactorRank(method string) int {
	switch method {
	case "pwd":
		return 1
	case "otp", "face":
		return 2
	case "hwk":
		return 3
	default:
		return 0
	}
}

// SessionContextOf 返回会话当前绑定的上下文。
func (c *ContextLadder) SessionContextOf(sessionID string) (SessionContext, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	ctx, ok := c.sessions[sessionID]
	if !ok {
		return SessionContext{}, false
	}
	ctx.AMR = cloneStrings(ctx.AMR)
	return ctx, true
}

// RequirementFor 返回操作当前的要求。
func (c *ContextLadder) RequirementFor(operation string) (RequirementSpec, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	spec, ok := c.requirements[operation]
	return spec, ok
}

// Stats 返回会话、要求与裁决计数。
func (c *ContextLadder) Stats() LadderStats {
	c.mu.RLock()
	defer c.mu.RUnlock()

	return LadderStats{
		Sessions:     len(c.sessions),
		Requirements: len(c.requirements),
		Allowed:      c.allowed,
		StepUps:      c.stepUps,
		Denied:       c.denied,
	}
}

// Snapshot 导出阶梯、要求与会话状态。
func (c *ContextLadder) Snapshot() LadderSnapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()

	snap := LadderSnapshot{
		Version:      snapshotVersion,
		Levels:       append([]string(nil), c.levels...),
		Requirements: make(map[string]RequirementSpec, len(c.requirements)),
		Sessions:     make(map[string]SessionContext, len(c.sessions)),
		Revoked:      make([]string, 0, len(c.revoked)),
	}
	for operation, spec := range c.requirements {
		snap.Requirements[operation] = spec
	}
	for sessionID, ctx := range c.sessions {
		ctx.AMR = cloneStrings(ctx.AMR)
		snap.Sessions[sessionID] = ctx
	}
	for sessionID := range c.revoked {
		snap.Revoked = append(snap.Revoked, sessionID)
	}
	sort.Strings(snap.Revoked)
	return snap
}

// Restore 从快照恢复状态。
func (c *ContextLadder) Restore(snap LadderSnapshot) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if snap.Version != snapshotVersion || !sameStrings(c.levels, snap.Levels) {
		return ErrInvalidInput
	}
	for operation, spec := range snap.Requirements {
		if strings.TrimSpace(operation) == "" {
			return ErrInvalidInput
		}
		if _, ok := c.rankOfLocked(spec.MinACR); !ok {
			return ErrInvalidInput
		}
		if spec.MinFactor < 0 || spec.MinFactor > 3 || spec.MaxAge <= 0 {
			return ErrInvalidInput
		}
	}

	requirements := make(map[string]RequirementSpec, len(snap.Requirements))
	for operation, spec := range snap.Requirements {
		requirements[operation] = spec
	}
	sessions := make(map[string]SessionContext, len(snap.Sessions))
	for sessionID, ctx := range snap.Sessions {
		ctx.AMR = cloneStrings(ctx.AMR)
		sessions[sessionID] = ctx
	}
	revoked := make(map[string]struct{}, len(snap.Revoked))
	for _, sessionID := range snap.Revoked {
		revoked[sessionID] = struct{}{}
	}

	c.requirements = requirements
	c.sessions = sessions
	c.revoked = revoked
	c.allowed = 0
	c.stepUps = 0
	c.denied = 0
	return nil
}

// Sessions 返回当前会话数量。
func (c *ContextLadder) Sessions() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.sessions)
}

func (c *ContextLadder) initLocked() {
	if c.requirements == nil {
		c.requirements = make(map[string]RequirementSpec)
	}
	if c.sessions == nil {
		c.sessions = make(map[string]SessionContext)
	}
	if c.revoked == nil {
		c.revoked = make(map[string]struct{})
	}
}

func (c *ContextLadder) rankOfLocked(acr string) (int, bool) {
	for i, level := range c.levels {
		if level == acr {
			return i, true
		}
	}
	return 0, false
}

func strongestFactorRank(methods []string) int {
	strongest := 0
	for _, method := range methods {
		switch method {
		case "pwd":
			if strongest < 1 {
				strongest = 1
			}
		case "otp", "face":
			if strongest < 2 {
				strongest = 2
			}
		case "hwk":
			return 3
		}
	}
	return strongest
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	out := make([]string, len(values))
	copy(out, values)
	return out
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
