package task

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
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
	mu       sync.Mutex
	capacity int
	next     int
	codes    map[string]CodeInfo
	stats    VaultStats
}

// NewCodeVault 按容量上限创建保管器。
func NewCodeVault(capacity int) *CodeVault {
	return &CodeVault{
		capacity: capacity,
		next:     1,
		codes:    make(map[string]CodeInfo),
	}
}

// Issue 签发一个授权码。
func (v *CodeVault) Issue(req AuthCodeRequest, now time.Time) (string, error) {
	if req.ClientID == "" || req.RedirectURI == "" || req.Challenge == "" || req.TTL <= 0 {
		return "", ErrInvalidInput
	}
	if req.Method != "S256" && req.Method != "plain" {
		return "", ErrInvalidInput
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	if len(v.codes) >= v.capacity {
		return "", ErrVaultFull
	}

	code := fmt.Sprintf("code-%d", v.next)
	for {
		if _, exists := v.codes[code]; !exists {
			break
		}
		v.next++
		code = fmt.Sprintf("code-%d", v.next)
	}
	v.next++

	v.codes[code] = CodeInfo{
		ClientID:    req.ClientID,
		RedirectURI: req.RedirectURI,
		Method:      req.Method,
		Challenge:   req.Challenge,
		Subject:     req.Subject,
		ExpiresAt:   now.Add(req.TTL),
	}
	v.stats.Issued++

	return code, nil
}

// Redeem 兑换授权码。
func (v *CodeVault) Redeem(rr RedeemRequest, now time.Time) (Token, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	info, ok := v.codes[rr.Code]
	if !ok {
		return Token{}, ErrCodeUnknown
	}
	if info.Burned {
		return Token{}, ErrCodeBurned
	}
	if !now.Before(info.ExpiresAt) {
		v.burnLocked(rr.Code, &info, "expired")
		return Token{}, ErrCodeExpired
	}
	if rr.ClientID != info.ClientID {
		v.burnLocked(rr.Code, &info, ErrClientMismatch.Error())
		return Token{}, ErrClientMismatch
	}
	if rr.RedirectURI != info.RedirectURI {
		v.burnLocked(rr.Code, &info, ErrRedirectMismatch.Error())
		return Token{}, ErrRedirectMismatch
	}

	switch info.Method {
	case "S256":
		if rr.Verifier == info.Challenge {
			v.burnLocked(rr.Code, &info, ErrChallengeMethodMismatch.Error())
			return Token{}, ErrChallengeMethodMismatch
		}
		if v.S256Challenge(rr.Verifier) != info.Challenge {
			v.burnLocked(rr.Code, &info, ErrVerifierMismatch.Error())
			return Token{}, ErrVerifierMismatch
		}
	case "plain":
		if rr.Verifier != info.Challenge {
			v.burnLocked(rr.Code, &info, ErrVerifierMismatch.Error())
			return Token{}, ErrVerifierMismatch
		}
	default:
		v.burnLocked(rr.Code, &info, ErrChallengeMethodMismatch.Error())
		return Token{}, ErrChallengeMethodMismatch
	}

	v.burnLocked(rr.Code, &info, "redeemed")
	v.stats.Redeemed++

	return Token{
		AccessToken: newAccessToken(),
		Subject:     info.Subject,
		ClientID:    info.ClientID,
		IssuedAt:    now,
		ExpiresAt:   now.Add(10 * time.Minute),
	}, nil
}

// Revoke 主动报废一个授权码。
func (v *CodeVault) Revoke(code string) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	info, ok := v.codes[code]
	if !ok {
		return ErrCodeUnknown
	}
	if info.Burned {
		return ErrCodeBurned
	}
	v.burnLocked(code, &info, "revoked")
	return nil
}

// Inspect 查询授权码的绑定信息与状态。
func (v *CodeVault) Inspect(code string) (CodeInfo, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()

	info, ok := v.codes[code]
	return info, ok
}

// S256Challenge 计算 PKCE 的 S256 校验值。
func (v *CodeVault) S256Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// Stats 返回保管器的计数。
func (v *CodeVault) Stats() VaultStats {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.stats
}

// Snapshot 导出保管状态。
func (v *CodeVault) Snapshot() VaultSnapshot {
	v.mu.Lock()
	defer v.mu.Unlock()

	entries := make(map[string]CodeInfo, len(v.codes))
	for code, info := range v.codes {
		entries[code] = info
	}
	return VaultSnapshot{
		Version: 1,
		Next:    v.next,
		Entries: entries,
		Stats:   v.stats,
	}
}

// Restore 从快照恢复保管状态。
func (v *CodeVault) Restore(s VaultSnapshot) error {
	if s.Version != 1 {
		return ErrInvalidInput
	}

	entries := make(map[string]CodeInfo, len(s.Entries))
	for code, info := range s.Entries {
		entries[code] = info
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	v.next = s.Next
	v.codes = entries
	v.stats = s.Stats
	return nil
}

// Count 返回当前保管的授权码数量。
func (v *CodeVault) Count() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(v.codes)
}

// PurgeExpired 清理已过期的授权码，返回清理数量。
func (v *CodeVault) PurgeExpired(now time.Time) int {
	v.mu.Lock()
	defer v.mu.Unlock()

	purged := 0
	for code, info := range v.codes {
		if !now.Before(info.ExpiresAt) {
			delete(v.codes, code)
			purged++
		}
	}
	v.stats.Purged += purged
	return purged
}

func (v *CodeVault) burnLocked(code string, info *CodeInfo, reason string) {
	if info.Burned {
		return
	}
	info.Burned = true
	info.BurnReason = reason
	v.codes[code] = *info
	v.stats.Burned++
}

func newAccessToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}
