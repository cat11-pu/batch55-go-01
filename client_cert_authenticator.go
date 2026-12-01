package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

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
}

// NewCertAuthenticator 按实例配置创建认证器。
func NewCertAuthenticator(cfg CertConfig) *CertAuthenticator {
	return &CertAuthenticator{cfg: cfg}
}

// AddAnchor 登记一张信任锚。
func (c *CertAuthenticator) AddAnchor(cert CertRecord) error {
	return errNotImplemented
}

// Anchor 查询一张信任锚。
func (c *CertAuthenticator) Anchor(fingerprint string) (CertRecord, bool) {
	return CertRecord{}, false
}

// Verify 对一条证书链给出认证裁决。
func (c *CertAuthenticator) Verify(chain []CertRecord) (ChainVerdict, error) {
	return ChainVerdict{}, errNotImplemented
}

// BindAccount 把证书指纹绑定到账号。
func (c *CertAuthenticator) BindAccount(fingerprint, account string) error {
	return errNotImplemented
}

// AccountFor 查询指纹绑定的账号。
func (c *CertAuthenticator) AccountFor(fingerprint string) (string, bool) {
	return "", false
}

// RevokeCache 写入一条吊销状态缓存记录。
func (c *CertAuthenticator) RevokeCache(fingerprint string, revoked bool) error {
	return errNotImplemented
}

// RevocationState 查询一条吊销状态缓存记录。
func (c *CertAuthenticator) RevocationState(fingerprint string) (RevocationInfo, bool) {
	return RevocationInfo{}, false
}

// Sweep 清理过期的缓存与吊销记录并返回清理数量。
func (c *CertAuthenticator) Sweep() int {
	return 0
}

// Stats 返回认证与绑定计数。
func (c *CertAuthenticator) Stats() CertStats {
	return CertStats{}
}

// Snapshot 导出信任锚、吊销状态、绑定与缓存。
func (c *CertAuthenticator) Snapshot() CertSnapshot {
	return CertSnapshot{}
}

// Restore 从快照恢复信任锚、吊销状态、绑定与缓存。
func (c *CertAuthenticator) Restore(snap CertSnapshot) error {
	return errNotImplemented
}
