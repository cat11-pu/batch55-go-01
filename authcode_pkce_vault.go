package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示签发参数缺失或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrCodeUnknown 表示授权码不存在。
	ErrCodeUnknown = errors.New("authorization code unknown")
	// ErrCodeExpired 表示授权码已经过期。
	ErrCodeExpired = errors.New("authorization code expired")
	// ErrCodeBurned 表示授权码已被报废。
	ErrCodeBurned = errors.New("authorization code burned")
	// ErrClientMismatch 表示兑换请求的 client 与签发时不一致。
	ErrClientMismatch = errors.New("client mismatch")
	// ErrRedirectMismatch 表示兑换请求的回跳地址与签发时不一致。
	ErrRedirectMismatch = errors.New("redirect uri mismatch")
	// ErrVerifierMismatch 表示 PKCE 校验值不匹配。
	ErrVerifierMismatch = errors.New("verifier mismatch")
	// ErrChallengeMethodMismatch 表示兑换时使用的校验方法与注册时不一致。
	ErrChallengeMethodMismatch = errors.New("challenge method mismatch")
	// ErrVaultFull 表示保管的授权码数量已经达到上限。
	ErrVaultFull = errors.New("code vault full")
)

// AuthCodeRequest 是签发授权码所需的绑定信息。
type AuthCodeRequest struct {
	ClientID    string
	RedirectURI string
	Challenge   string
	Method      string
	Subject     string
	TTL         time.Duration
}

// RedeemRequest 是一次授权码兑换请求。
type RedeemRequest struct {
	Code        string
	ClientID    string
	RedirectURI string
	Verifier    string
}

// Token 是兑换成功后返回的访问令牌。
type Token struct {
	AccessToken string
	Subject     string
	ClientID    string
	IssuedAt    time.Time
	ExpiresAt   time.Time
}

// CodeInfo 描述一个授权码的绑定信息与状态。
type CodeInfo struct {
	ClientID    string
	RedirectURI string
	Method      string
	Challenge   string
	Subject     string
	Burned      bool
	BurnReason  string
	ExpiresAt   time.Time
}

// VaultStats 汇总签发、兑换、报废与清理计数。
type VaultStats struct {
	Issued   int
	Redeemed int
	Burned   int
	Purged   int
}

// VaultSnapshot 是授权码保管状态的可持久化快照。
type VaultSnapshot struct {
	Version int
	Next    int
	Entries map[string]CodeInfo
	Stats   VaultStats
}

// CodeVault 保管授权码并负责兑换。
type CodeVault struct {
	capacity int
}

// NewCodeVault 按容量上限创建保管器。
func NewCodeVault(capacity int) *CodeVault {
	return &CodeVault{capacity: capacity}
}

// Issue 签发一个授权码。
func (v *CodeVault) Issue(req AuthCodeRequest, now time.Time) (string, error) {
	return "", errNotImplemented
}

// Redeem 兑换授权码。
func (v *CodeVault) Redeem(rr RedeemRequest, now time.Time) (Token, error) {
	return Token{}, errNotImplemented
}

// Revoke 主动报废一个授权码。
func (v *CodeVault) Revoke(code string) error {
	return errNotImplemented
}

// Inspect 查询授权码的绑定信息与状态。
func (v *CodeVault) Inspect(code string) (CodeInfo, bool) {
	return CodeInfo{}, false
}

// S256Challenge 计算 PKCE 的 S256 校验值。
func (v *CodeVault) S256Challenge(verifier string) string {
	return ""
}

// Stats 返回保管器的计数。
func (v *CodeVault) Stats() VaultStats {
	return VaultStats{}
}

// Snapshot 导出保管状态。
func (v *CodeVault) Snapshot() VaultSnapshot {
	return VaultSnapshot{}
}

// Restore 从快照恢复保管状态。
func (v *CodeVault) Restore(s VaultSnapshot) error {
	return errNotImplemented
}

// Count 返回当前保管的授权码数量。
func (v *CodeVault) Count() int {
	return 0
}

// PurgeExpired 清理已过期的授权码，返回清理数量。
func (v *CodeVault) PurgeExpired(now time.Time) int {
	return 0
}
