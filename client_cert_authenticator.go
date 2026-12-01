package task

import (
	"errors"
	"sync"
	"time"
)

var (
	// ErrInvalidInput 表示参数缺失或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrChainBroken 表示链上相邻证书的签发者与主体对不上，或中间证书不具备 CA 资格。
	ErrChainBroken = errors.New("chain broken")
	// ErrUntrustedChain 表示链末端没有落到内置信任锚。
	ErrUntrustedChain = errors.New("untrusted chain")
	// ErrCertExpired 表示证书在验证时刻已经过期。
	ErrCertExpired = errors.New("certificate expired")
	// ErrCertNotYetValid 表示证书在验证时刻还没有生效。
	ErrCertNotYetValid = errors.New("certificate not yet valid")
	// ErrExtKeyUsage 表示叶子证书没有声明客户端认证用途。
	ErrExtKeyUsage = errors.New("extended key usage invalid")
	// ErrRevocationUnknown 表示证书指纹没有吊销状态记录。
	ErrRevocationUnknown = errors.New("revocation unknown")
	// ErrRevocationStale 表示吊销状态记录越过宽限窗口仍未刷新。
	ErrRevocationStale = errors.New("revocation stale")
	// ErrCertRevoked 表示证书在有效状态下被标记为已吊销。
	ErrCertRevoked = errors.New("certificate revoked")
	// ErrAccountTaken 表示证书指纹已经绑定到另一个账号。
	ErrAccountTaken = errors.New("account taken")
)

// CertConfig 保存缓存与吊销状态的时间参数及时钟。
type CertConfig struct {
	CacheTTL        time.Duration
	RevocationTTL   time.Duration
	RevocationGrace time.Duration
	Clock           func() time.Time
}

// CertRecord 是一条已经解析好的证书元数据。
type CertRecord struct {
	Fingerprint string
	Subject     string
	Issuer      string
	IsCA        bool
	NotBefore   time.Time
	NotAfter    time.Time
	ExtKeyUsage []string
}

// ChainVerdict 是一条链通过认证后的结论。
type ChainVerdict struct {
	Fingerprint   string
	Account       string
	ChainLength   int
	AnchorSubject string
	Cached        bool
}

// RevocationInfo 是一条吊销状态缓存记录。
type RevocationInfo struct {
	Fingerprint string
	Revoked     bool
	FetchedAt   time.Time
	ExpiresAt   time.Time
	GraceUntil  time.Time
}

// CertStats 汇总认证与绑定计数。
type CertStats struct {
	Verifications int
	Allowed       int
	Rejected      int
	Cached        int
	Bindings      int
}

// CacheEntry 是一条链校验结果的缓存。
type CacheEntry struct {
	AnchorSubject string
	GrantedAt     time.Time
}

// CertSnapshot 是信任锚、吊销状态、绑定与缓存的快照。
type CertSnapshot struct {
	Version     int
	Anchors     map[string]CertRecord
	Revocations map[string]RevocationInfo
	Bindings    map[string]string
	Cache       map[string]CacheEntry
}

// CertAuthenticator 用信任锚、用途与吊销状态裁决客户端证书。
type CertAuthenticator struct {
	cfg CertConfig

	mu          sync.RWMutex
	anchors     map[string]CertRecord
	revocations map[string]RevocationInfo
	bindings    map[string]string
	cache       map[string]CacheEntry

	verifications int
	allowed       int
	rejected      int
	cached        int
}

// NewCertAuthenticator 按实例配置创建认证器。
func NewCertAuthenticator(cfg CertConfig) *CertAuthenticator {
	return &CertAuthenticator{
		cfg:         cfg,
		anchors:     make(map[string]CertRecord),
		revocations: make(map[string]RevocationInfo),
		bindings:    make(map[string]string),
		cache:       make(map[string]CacheEntry),
	}
}

const snapshotVersion = 1

func (c *CertAuthenticator) now() time.Time {
	if c.cfg.Clock != nil {
		return c.cfg.Clock()
	}
	return time.Now()
}

func cloneStrings(src []string) []string {
	if src == nil {
		return nil
	}
	dst := make([]string, len(src))
	copy(dst, src)
	return dst
}

// AddAnchor 登记一张信任锚。
func (c *CertAuthenticator) AddAnchor(cert CertRecord) error {
	if cert.Fingerprint == "" || cert.Subject == "" {
		return ErrInvalidInput
	}
	cert.ExtKeyUsage = cloneStrings(cert.ExtKeyUsage)

	c.mu.Lock()
	defer c.mu.Unlock()
	c.anchors[cert.Fingerprint] = cert
	return nil
}

// Anchor 查询一张信任锚。
func (c *CertAuthenticator) Anchor(fingerprint string) (CertRecord, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	cert, ok := c.anchors[fingerprint]
	return cert, ok
}

// Verify 对一条证书链给出认证裁决。
func (c *CertAuthenticator) Verify(chain []CertRecord) (ChainVerdict, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.verifications++

	if len(chain) == 0 || chain[0].Fingerprint == "" {
		c.rejected++
		return ChainVerdict{}, ErrInvalidInput
	}

	now := c.now()
	leafFP := chain[0].Fingerprint
	_, cacheHit := c.cache[leafFP]
	if cacheHit {
		c.cached++
	}

	// 缓存只能省去重复构链的开销，不能跳过任何时效与状态判断。
	for i := 0; i+1 < len(chain); i++ {
		if chain[i].Issuer != chain[i+1].Subject || !chain[i+1].IsCA {
			c.rejected++
			return ChainVerdict{}, ErrChainBroken
		}
	}

	last := chain[len(chain)-1]
	var anchor CertRecord
	anchorFound := false
	for _, candidate := range c.anchors {
		if candidate.Subject == last.Issuer {
			anchor = candidate
			anchorFound = true
			break
		}
	}
	if !anchorFound {
		c.rejected++
		return ChainVerdict{}, ErrUntrustedChain
	}

	for _, cert := range chain {
		if now.Before(cert.NotBefore) {
			c.rejected++
			return ChainVerdict{}, ErrCertNotYetValid
		}
		if now.After(cert.NotAfter) {
			c.rejected++
			return ChainVerdict{}, ErrCertExpired
		}
	}

	leaf := chain[0]
	if !hasClientAuth(leaf.ExtKeyUsage) {
		c.rejected++
		return ChainVerdict{}, ErrExtKeyUsage
	}

	revocation, ok := c.revocations[leafFP]
	if !ok {
		c.rejected++
		return ChainVerdict{}, ErrRevocationUnknown
	}
	if now.After(revocation.GraceUntil) {
		c.rejected++
		return ChainVerdict{}, ErrRevocationStale
	}
	if !now.After(revocation.ExpiresAt) && revocation.Revoked {
		c.rejected++
		return ChainVerdict{}, ErrCertRevoked
	}

	account := c.bindings[leafFP]

	if !cacheHit {
		c.cache[leafFP] = CacheEntry{
			AnchorSubject: anchor.Subject,
			GrantedAt:     now,
		}
	}
	c.allowed++

	return ChainVerdict{
		Fingerprint:   leafFP,
		Account:       account,
		ChainLength:   len(chain),
		AnchorSubject: anchor.Subject,
		Cached:        cacheHit,
	}, nil
}

func hasClientAuth(usages []string) bool {
	for _, usage := range usages {
		if usage == "clientAuth" {
			return true
		}
	}
	return false
}

// BindAccount 把证书指纹绑定到账号。
func (c *CertAuthenticator) BindAccount(fingerprint, account string) error {
	if fingerprint == "" || account == "" {
		return ErrInvalidInput
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.bindings[fingerprint]; ok && existing != account {
		return ErrAccountTaken
	}
	c.bindings[fingerprint] = account
	return nil
}

// AccountFor 查询指纹绑定的账号。
func (c *CertAuthenticator) AccountFor(fingerprint string) (string, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	account, ok := c.bindings[fingerprint]
	return account, ok
}

// RevokeCache 写入一条吊销状态缓存记录。
func (c *CertAuthenticator) RevokeCache(fingerprint string, revoked bool) error {
	if fingerprint == "" {
		return ErrInvalidInput
	}
	now := c.now()
	info := RevocationInfo{
		Fingerprint: fingerprint,
		Revoked:     revoked,
		FetchedAt:   now,
		ExpiresAt:   now.Add(c.cfg.RevocationTTL),
		GraceUntil:  now.Add(c.cfg.RevocationTTL + c.cfg.RevocationGrace),
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.revocations[fingerprint] = info
	return nil
}

// RevocationState 查询一条吊销状态缓存记录。
func (c *CertAuthenticator) RevocationState(fingerprint string) (RevocationInfo, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	info, ok := c.revocations[fingerprint]
	return info, ok
}

// Sweep 清理过期的缓存与吊销记录并返回清理数量。
func (c *CertAuthenticator) Sweep() int {
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()

	removed := 0
	for fingerprint, entry := range c.cache {
		if now.After(entry.GrantedAt.Add(c.cfg.CacheTTL)) {
			delete(c.cache, fingerprint)
			removed++
		}
	}
	for fingerprint, info := range c.revocations {
		if now.After(info.GraceUntil) {
			delete(c.revocations, fingerprint)
			removed++
		}
	}
	return removed
}

// Stats 返回认证与绑定计数。
func (c *CertAuthenticator) Stats() CertStats {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return CertStats{
		Verifications: c.verifications,
		Allowed:       c.allowed,
		Rejected:      c.rejected,
		Cached:        c.cached,
		Bindings:      len(c.bindings),
	}
}

// Snapshot 导出信任锚、吊销状态、绑定与缓存。
func (c *CertAuthenticator) Snapshot() CertSnapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()

	snap := CertSnapshot{
		Version:     snapshotVersion,
		Anchors:     make(map[string]CertRecord, len(c.anchors)),
		Revocations: make(map[string]RevocationInfo, len(c.revocations)),
		Bindings:    make(map[string]string, len(c.bindings)),
		Cache:       make(map[string]CacheEntry, len(c.cache)),
	}
	for fingerprint, cert := range c.anchors {
		cert.ExtKeyUsage = cloneStrings(cert.ExtKeyUsage)
		snap.Anchors[fingerprint] = cert
	}
	for fingerprint, info := range c.revocations {
		snap.Revocations[fingerprint] = info
	}
	for fingerprint, account := range c.bindings {
		snap.Bindings[fingerprint] = account
	}
	for fingerprint, entry := range c.cache {
		snap.Cache[fingerprint] = entry
	}
	return snap
}

// Restore 从快照恢复信任锚、吊销状态、绑定与缓存。
func (c *CertAuthenticator) Restore(snap CertSnapshot) error {
	if snap.Version != snapshotVersion {
		return ErrInvalidInput
	}

	anchors := make(map[string]CertRecord, len(snap.Anchors))
	for fingerprint, cert := range snap.Anchors {
		cert.ExtKeyUsage = cloneStrings(cert.ExtKeyUsage)
		anchors[fingerprint] = cert
	}
	revocations := make(map[string]RevocationInfo, len(snap.Revocations))
	for fingerprint, info := range snap.Revocations {
		revocations[fingerprint] = info
	}
	bindings := make(map[string]string, len(snap.Bindings))
	for fingerprint, account := range snap.Bindings {
		bindings[fingerprint] = account
	}
	cache := make(map[string]CacheEntry, len(snap.Cache))
	for fingerprint, entry := range snap.Cache {
		cache[fingerprint] = entry
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.anchors = anchors
	c.revocations = revocations
	c.bindings = bindings
	c.cache = cache
	return nil
}
