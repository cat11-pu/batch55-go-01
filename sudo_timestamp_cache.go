package task

import (
	"errors"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示用户或终端为空。
	ErrInvalidInput = errors.New("invalid input")
	// ErrNoCredential 表示没有可用的提权凭据。
	ErrNoCredential = errors.New("no credential")
	// ErrExpired 表示凭据已经过期。
	ErrExpired = errors.New("credential expired")
	// ErrRateLimited 表示负缓存命中，重复尝试被限流。
	ErrRateLimited = errors.New("rate limited")
	// ErrNotRequired 表示该用户不需要认证。
	ErrNotRequired = errors.New("authentication not required")
	// ErrCacheDisabled 表示超时为 0，凭据不缓存。
	ErrCacheDisabled = errors.New("credential cache disabled")
)

// SudoConfig 是凭据有效期与失败限流的配置。
type SudoConfig struct {
	Timeout     time.Duration
	MaxFailures int
	Lockout     time.Duration
}

// SudoGrant 是一条凭据记录。
type SudoGrant struct {
	User    string
	TTY     string
	Expires time.Time
}

// SudoFailure 是一条负缓存记录。
type SudoFailure struct {
	User        string
	TTY         string
	Count       int
	LockedUntil time.Time
}

// SudoStats 汇总凭据与限流计数。
type SudoStats struct {
	Grants       int
	Checks       int
	Hits         int
	Misses       int
	Failures     int
	Lockouts     int
	RateLimited  int
	NoAuthPasses int
	Revoked      int
	Expired      int
}

// SudoState 是版本 1 的缓存快照。
type SudoState struct {
	Version  int
	Grants   []SudoGrant
	NoAuth   []string
	Failures []SudoFailure
	Stats    SudoStats
}

// SudoTimestampCache 按用户与终端维护提权凭据。
type SudoTimestampCache struct {
	mu       sync.Mutex
	cfg      SudoConfig
	grants   map[string]SudoGrant
	noAuth   map[string]bool
	failures map[string]SudoFailure
	stats    SudoStats
}

// NewSudoTimestampCache 创建一个凭据缓存。
func NewSudoTimestampCache(cfg SudoConfig) *SudoTimestampCache {
	return &SudoTimestampCache{
		cfg:      cfg,
		grants:   make(map[string]SudoGrant),
		noAuth:   make(map[string]bool),
		failures: make(map[string]SudoFailure),
	}
}

// SetNoAuth 把一个用户加入免认证名单。
func (c *SudoTimestampCache) SetNoAuth(users ...string) error { return errNotImplemented }

// IsNoAuth 返回用户是否免认证。
func (c *SudoTimestampCache) IsNoAuth(user string) bool { return false }

// Grant 在认证成功后发放凭据。
func (c *SudoTimestampCache) Grant(user string, tty string, now time.Time) error {
	return errNotImplemented
}

// Check 校验用户在当前终端上的凭据。
func (c *SudoTimestampCache) Check(user string, tty string, now time.Time) error {
	return errNotImplemented
}

// Fail 记录一次认证失败。
func (c *SudoTimestampCache) Fail(user string, tty string, now time.Time) error {
	return errNotImplemented
}

// LockedOut 返回用户在当前终端上是否仍在限流窗口内。
func (c *SudoTimestampCache) LockedOut(user string, tty string, now time.Time) bool { return false }

// Expiry 返回凭据的过期时刻。
func (c *SudoTimestampCache) Expiry(user string, tty string) (time.Time, bool) {
	return time.Time{}, false
}

// Revoke 删除一条凭据。
func (c *SudoTimestampCache) Revoke(user string, tty string) error { return errNotImplemented }

// PurgeExpired 清理所有已过期凭据。
func (c *SudoTimestampCache) PurgeExpired(now time.Time) int { return 0 }

// Credentials 返回当前凭据数。
func (c *SudoTimestampCache) Credentials() int { return 0 }

// Stats 返回凭据与限流计数。
func (c *SudoTimestampCache) Stats() SudoStats { return SudoStats{} }

// Snapshot 输出版本 1 的快照。
func (c *SudoTimestampCache) Snapshot() (SudoState, error) { return SudoState{}, errNotImplemented }

// Restore 从版本 1 的快照恢复。
func (c *SudoTimestampCache) Restore(state SudoState) error { return errNotImplemented }
