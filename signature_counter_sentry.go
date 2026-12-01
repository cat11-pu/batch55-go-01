package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示调用参数缺失或格式不符合约定。
	ErrInvalidInput = errors.New("invalid input")
	// ErrCredentialExists 表示凭据标识已经登记过。
	ErrCredentialExists = errors.New("credential exists")
	// ErrUnknownCredential 表示凭据标识没有登记。
	ErrUnknownCredential = errors.New("unknown credential")
	// ErrRPIDMismatch 表示断言里的 RPID 与实例配置不一致。
	ErrRPIDMismatch = errors.New("rp id mismatch")
	// ErrUserPresenceRequired 表示断言缺少用户在场标记。
	ErrUserPresenceRequired = errors.New("user presence required")
	// ErrCounterRegressed 表示签名计数器没有前进。
	ErrCounterRegressed = errors.New("signature counter regressed")
	// ErrCredentialFrozen 表示凭据已被冻结，禁止继续使用。
	ErrCredentialFrozen = errors.New("credential frozen")
)

// Assertion 是一次认证器断言里与计数器相关的字段。
type Assertion struct {
	CredentialID string
	RPID         string
	SignCount    uint32
	UserPresent  bool
	UserVerified bool
}

// CredentialStatus 描述单个凭据的计数水位与冻结状态。
type CredentialStatus struct {
	CredentialID string
	HighWater    uint32
	Frozen       bool
	Reason       string
	Asserts      uint64
	LastUV       bool
}

// SentrySnapshot 是冻结状态与计数水位的可持久化快照。
type SentrySnapshot struct {
	Version     int
	RPID        string
	Credentials map[string]CredentialStatus
}

// CounterSentry 维护每个凭据的签名计数器高水位。
type CounterSentry struct {
	rpID string
}

// NewCounterSentry 为给定 RPID 创建校验器。
func NewCounterSentry(rpID string) *CounterSentry {
	return &CounterSentry{rpID: rpID}
}

// Register 登记一个凭据及其初始签名计数。
func (s *CounterSentry) Register(credentialID string, signCount uint32) error {
	return errNotImplemented
}

// Verify 校验一次断言并推进计数器水位。
func (s *CounterSentry) Verify(a Assertion) error {
	return errNotImplemented
}

// Freeze 人工冻结一个凭据并记录原因。
func (s *CounterSentry) Freeze(credentialID, reason string) error {
	return errNotImplemented
}

// Unfreeze 解除冻结，保留水位。
func (s *CounterSentry) Unfreeze(credentialID string) error {
	return errNotImplemented
}

// Status 返回凭据的当前状态。
func (s *CounterSentry) Status(credentialID string) (CredentialStatus, bool) {
	return CredentialStatus{}, false
}

// HighWater 返回凭据当前的计数水位。
func (s *CounterSentry) HighWater(credentialID string) (uint32, bool) {
	return 0, false
}

// FreezeReason 返回冻结原因，未冻结时为空串。
func (s *CounterSentry) FreezeReason(credentialID string) string {
	return ""
}

// FrozenCount 返回当前冻结的凭据数量。
func (s *CounterSentry) FrozenCount() int {
	return 0
}

// Snapshot 导出当前状态快照。
func (s *CounterSentry) Snapshot() SentrySnapshot {
	return SentrySnapshot{}
}

// Restore 从快照恢复状态。
func (s *CounterSentry) Restore(snap SentrySnapshot) error {
	return errNotImplemented
}

// Remove 删除一个凭据及其状态。
func (s *CounterSentry) Remove(credentialID string) error {
	return errNotImplemented
}
