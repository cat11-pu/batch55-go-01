package task

import (
	"errors"
	"sync"
	"time"
)

var (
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

func sudoKey(user string, tty string) string { return user + "\x00" + tty }

// NewSudoTimestampCache 创建一个凭据缓存。
func NewSudoTimestampCache(cfg SudoConfig) *SudoTimestampCache {
	if cfg.MaxFailures <= 0 {
		cfg.MaxFailures = 3
	}
	if cfg.Lockout <= 0 {
		cfg.Lockout = 5 * time.Minute
	}
	return &SudoTimestampCache{
		cfg:      cfg,
		grants:   make(map[string]SudoGrant),
		noAuth:   make(map[string]bool),
		failures: make(map[string]SudoFailure),
	}
}

// SetNoAuth 把一个用户加入免认证名单。
func (c *SudoTimestampCache) SetNoAuth(users ...string) error {
	for _, user := range users {
		if user == "" {
			return ErrInvalidInput
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, user := range users {
		c.noAuth[user] = true
	}
	return nil
}

// IsNoAuth 返回用户是否免认证。
func (c *SudoTimestampCache) IsNoAuth(user string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.noAuth[user]
}

// Grant 在认证成功后发放凭据。
func (c *SudoTimestampCache) Grant(user string, tty string, now time.Time) error {
	if user == "" || tty == "" {
		return ErrInvalidInput
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cfg.Timeout == 0 {
		return ErrCacheDisabled
	}
	if c.noAuth[user] {
		return ErrNotRequired
	}
	c.grants[sudoKey(user, tty)] = SudoGrant{User: user, TTY: tty, Expires: now.Add(c.cfg.Timeout)}
	c.stats.Grants++
	return nil
}

// Check 校验用户在当前终端上的凭据。
func (c *SudoTimestampCache) Check(user string, tty string, now time.Time) error {
	if user == "" || tty == "" {
		return ErrInvalidInput
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stats.Checks++
	if c.noAuth[user] {
		c.stats.NoAuthPasses++
		return nil
	}
	key := sudoKey(user, tty)
	if failure, ok := c.failures[key]; ok && failure.LockedUntil.After(now) {
		c.stats.RateLimited++
		return ErrRateLimited
	}
	grant, ok := c.grants[key]
	if !ok {
		c.stats.Misses++
		return ErrNoCredential
	}
	if !now.Before(grant.Expires) {
		delete(c.grants, key)
		c.stats.Expired++
		c.stats.Misses++
		return ErrExpired
	}
	c.stats.Hits++
	return nil
}

// Fail 记录一次认证失败。
func (c *SudoTimestampCache) Fail(user string, tty string, now time.Time) error {
	if user == "" || tty == "" {
		return ErrInvalidInput
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	key := sudoKey(user, tty)
	if _, ok := c.grants[key]; ok {
		delete(c.grants, key)
		c.stats.Revoked++
	}
	c.stats.Failures++
	failure := c.failures[key]
	failure.User = user
	failure.TTY = tty
	failure.Count++
	if failure.Count >= c.cfg.MaxFailures {
		failure.LockedUntil = now.Add(c.cfg.Lockout)
		failure.Count = 0
		c.stats.Lockouts++
	}
	c.failures[key] = failure
	return nil
}

// LockedOut 返回用户在当前终端上是否仍在限流窗口内。
func (c *SudoTimestampCache) LockedOut(user string, tty string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	failure, ok := c.failures[sudoKey(user, tty)]
	return ok && failure.LockedUntil.After(now)
}

// Expiry 返回凭据的过期时刻。
func (c *SudoTimestampCache) Expiry(user string, tty string) (time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	grant, ok := c.grants[sudoKey(user, tty)]
	if !ok {
		return time.Time{}, false
	}
	return grant.Expires, true
}

// Revoke 删除一条凭据。
func (c *SudoTimestampCache) Revoke(user string, tty string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := sudoKey(user, tty)
	if _, ok := c.grants[key]; !ok {
		return ErrNoCredential
	}
	delete(c.grants, key)
	c.stats.Revoked++
	return nil
}

// PurgeExpired 清理所有已过期凭据。
func (c *SudoTimestampCache) PurgeExpired(now time.Time) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	purged := 0
	for key, grant := range c.grants {
		if !now.Before(grant.Expires) {
			delete(c.grants, key)
			purged++
		}
	}
	c.stats.Expired += purged
	return purged
}

// Credentials 返回当前凭据数。
func (c *SudoTimestampCache) Credentials() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.grants)
}

// Stats 返回凭据与限流计数。
func (c *SudoTimestampCache) Stats() SudoStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stats
}

// Snapshot 输出版本 1 的快照。
func (c *SudoTimestampCache) Snapshot() (SudoState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	state := SudoState{
		Version:  1,
		Grants:   make([]SudoGrant, 0, len(c.grants)),
		NoAuth:   make([]string, 0, len(c.noAuth)),
		Failures: make([]SudoFailure, 0, len(c.failures)),
		Stats:    c.stats,
	}
	for _, grant := range c.grants {
		state.Grants = append(state.Grants, grant)
	}
	for user := range c.noAuth {
		state.NoAuth = append(state.NoAuth, user)
	}
	for _, failure := range c.failures {
		state.Failures = append(state.Failures, failure)
	}
	return state, nil
}

// Restore 从版本 1 的快照恢复。
func (c *SudoTimestampCache) Restore(state SudoState) error {
	if state.Version != 1 {
		return ErrInvalidInput
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.grants = make(map[string]SudoGrant, len(state.Grants))
	for _, grant := range state.Grants {
		c.grants[sudoKey(grant.User, grant.TTY)] = grant
	}
	c.noAuth = make(map[string]bool, len(state.NoAuth))
	for _, user := range state.NoAuth {
		c.noAuth[user] = true
	}
	c.failures = make(map[string]SudoFailure, len(state.Failures))
	for _, failure := range state.Failures {
		c.failures[sudoKey(failure.User, failure.TTY)] = failure
	}
	c.stats = state.Stats
	return nil
}
