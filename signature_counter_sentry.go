package task

import (
	"errors"
	"fmt"
	"sync"
)

// sentrySnapshotVersion 是当前快照格式版本；Restore 只接受该版本。
const sentrySnapshotVersion = 1

var (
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

// CounterSentry 维护每个凭据的签名计数器高水位、冻结状态与成功次数。
type CounterSentry struct {
	mu    sync.Mutex
	rpID  string
	creds map[string]*CredentialStatus
}

// NewCounterSentry 为给定 RPID 创建校验器。
func NewCounterSentry(rpID string) *CounterSentry {
	return &CounterSentry{
		rpID:  rpID,
		creds: make(map[string]*CredentialStatus),
	}
}

// Register 登记一个凭据及其初始签名计数。
func (s *CounterSentry) Register(credentialID string, signCount uint32) error {
	if credentialID == "" {
		return ErrInvalidInput
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.creds == nil {
		s.creds = make(map[string]*CredentialStatus)
	}
	if _, exists := s.creds[credentialID]; exists {
		return ErrCredentialExists
	}

	s.creds[credentialID] = &CredentialStatus{
		CredentialID: credentialID,
		HighWater:    signCount,
	}
	return nil
}

// Verify 校验一次断言并推进计数器水位。
//
// 计数比较、回退冻结写入与成功计数都在同一把锁的临界区内完成，因此冻结
// 对并发校验立即可见，且不会出现只冻结一半的中间状态；失败校验不会抬高
// 水位，水位只允许单调前进。
func (s *CounterSentry) Verify(a Assertion) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	cred, ok := s.creds[a.CredentialID]
	if !ok {
		return ErrUnknownCredential
	}
	if a.RPID != s.rpID {
		return ErrRPIDMismatch
	}
	if !a.UserPresent {
		return ErrUserPresenceRequired
	}
	if cred.Frozen {
		return ErrCredentialFrozen
	}

	if a.SignCount > cred.HighWater {
		cred.HighWater = a.SignCount
		cred.Asserts++
		cred.LastUV = a.UserVerified
		return nil
	}

	// 注册初始计数为 0 的认证器，如果后续断言始终上报 0，属于无计数器
	// 认证器的正常形态，必须持续放行，不能判成回退。
	if a.SignCount == cred.HighWater && cred.HighWater == 0 {
		cred.Asserts++
		cred.LastUV = a.UserVerified
		return nil
	}

	// 计数等于非零水位或小于水位都是克隆/回退迹象：在同一临界区内冻结
	// 凭据并留痕，本次调用不计入成功次数、不抬高水位。
	cred.Frozen = true
	cred.Reason = counterRegressReason(a.SignCount, cred.HighWater)
	return ErrCounterRegressed
}

// counterRegressReason 生成写明计数未前进/回退的可查原因。
func counterRegressReason(reported, highWater uint32) string {
	if reported == highWater {
		return fmt.Sprintf(
			"signature counter did not advance: reported SignCount=%d equals HighWater=%d; suspected cloned authenticator",
			reported, highWater,
		)
	}
	return fmt.Sprintf(
		"signature counter regressed backwards: reported SignCount=%d is below HighWater=%d; suspected cloned authenticator",
		reported, highWater,
	)
}

// Freeze 人工冻结一个凭据并记录原因。
func (s *CounterSentry) Freeze(credentialID, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	cred, ok := s.creds[credentialID]
	if !ok {
		return ErrUnknownCredential
	}
	cred.Frozen = true
	cred.Reason = reason
	return nil
}

// Unfreeze 解除冻结，清掉冻结标记与原因，但保留水位与成功次数。
func (s *CounterSentry) Unfreeze(credentialID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	cred, ok := s.creds[credentialID]
	if !ok {
		return ErrUnknownCredential
	}
	cred.Frozen = false
	cred.Reason = ""
	return nil
}

// Status 返回凭据的当前状态。
func (s *CounterSentry) Status(credentialID string) (CredentialStatus, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cred, ok := s.creds[credentialID]
	if !ok {
		return CredentialStatus{}, false
	}
	return *cred, true
}

// HighWater 返回凭据当前的计数水位。
func (s *CounterSentry) HighWater(credentialID string) (uint32, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cred, ok := s.creds[credentialID]
	if !ok {
		return 0, false
	}
	return cred.HighWater, true
}

// FreezeReason 返回冻结原因；凭据未登记或未冻结时返回空串。
func (s *CounterSentry) FreezeReason(credentialID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	cred, ok := s.creds[credentialID]
	if !ok {
		return ""
	}
	return cred.Reason
}

// FrozenCount 返回当前冻结的凭据数量。
func (s *CounterSentry) FrozenCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	count := 0
	for _, cred := range s.creds {
		if cred.Frozen {
			count++
		}
	}
	return count
}

// Snapshot 导出带版本号的状态深拷贝，包含水位、冻结标记、原因与成功次数。
func (s *CounterSentry) Snapshot() SentrySnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()

	snap := SentrySnapshot{
		Version:     sentrySnapshotVersion,
		RPID:        s.rpID,
		Credentials: make(map[string]CredentialStatus, len(s.creds)),
	}
	for credentialID, cred := range s.creds {
		status := *cred
		status.CredentialID = credentialID
		snap.Credentials[credentialID] = status
	}
	return snap
}

// Restore 从快照恢复状态。只接受版本 1 且 RPID 与实例一致的快照，
// 否则返回 ErrInvalidInput 且不改动当前状态。
func (s *CounterSentry) Restore(snap SentrySnapshot) error {
	if snap.Version != sentrySnapshotVersion {
		return ErrInvalidInput
	}
	if snap.RPID != s.rpID {
		return ErrInvalidInput
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	restored := make(map[string]*CredentialStatus, len(snap.Credentials))
	for credentialID, status := range snap.Credentials {
		status.CredentialID = credentialID
		entry := status
		restored[credentialID] = &entry
	}
	s.creds = restored
	return nil
}

// Remove 删除一个凭据及其状态；删除已冻结凭据会同步减少冻结计数。
func (s *CounterSentry) Remove(credentialID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.creds[credentialID]; !ok {
		return ErrUnknownCredential
	}
	delete(s.creds, credentialID)
	return nil
}
