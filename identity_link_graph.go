package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示账号、提供方或外部标识缺失。
	ErrInvalidInput = errors.New("invalid input")
	// ErrAlreadyLinked 表示同一账号已经绑定了该外部标识。
	ErrAlreadyLinked = errors.New("link already exists")
	// ErrSubjectTaken 表示外部标识已经归属其他账号。
	ErrSubjectTaken = errors.New("subject already bound")
	// ErrQuarantined 表示外部标识处于解绑后的检疫期。
	ErrQuarantined = errors.New("subject in quarantine")
	// ErrNotLinked 表示账号与该外部标识之间没有绑定。
	ErrNotLinked = errors.New("link not found")
	// ErrLastCredential 表示解绑会让账号失去最后一种登录方式。
	ErrLastCredential = errors.New("last login credential")
)

// LinkConfig 保存检疫期参数与取时函数。
type LinkConfig struct {
	QuarantineTTL      time.Duration
	QuarantineCapacity int
	Now                func() time.Time
}

// Link 是一条账号与外部标识的绑定。
type Link struct {
	AccountID string
	Provider  string
	Subject   string
}

// QuarantineEntry 是解绑后进入检疫期的一条记录。
type QuarantineEntry struct {
	AccountID  string
	Provider   string
	Subject    string
	ReleasedAt time.Time
	ExpiresAt  time.Time
}

// GraphStats 汇总账号、绑定、检疫与拒绝计数。
type GraphStats struct {
	Accounts    int
	Links       int
	Quarantined int
	Rejected    int
}

// LinkRecord 是可持久化的绑定或检疫条目。
type LinkRecord struct {
	AccountID  string
	Provider   string
	Subject    string
	ReleasedAt time.Time
	ExpiresAt  time.Time
}

// GraphSnapshot 是绑定、口令标记与检疫记录的可持久化快照。
type GraphSnapshot struct {
	Version    int
	Links      []LinkRecord
	Passwords  []string
	Quarantine []LinkRecord
}

// LinkGraph 维护外部标识到本地账号的单射绑定。
type LinkGraph struct {
	cfg LinkConfig
}

// NewLinkGraph 按配置创建绑定图。
func NewLinkGraph(cfg LinkConfig) *LinkGraph {
	return &LinkGraph{cfg: cfg}
}

// Link 把外部标识绑定到账号。
func (g *LinkGraph) Link(accountID, provider, subject string) error {
	return errNotImplemented
}

// Unlink 解除账号与外部标识的绑定。
func (g *LinkGraph) Unlink(accountID, provider, subject string) error {
	return errNotImplemented
}

// Owner 返回外部标识当前归属的账号。
func (g *LinkGraph) Owner(provider, subject string) (string, bool) {
	return "", false
}

// ListLinks 返回账号下的全部绑定。
func (g *LinkGraph) ListLinks(accountID string) []Link {
	return nil
}

// SetPassword 记录账号是否设有本地口令。
func (g *LinkGraph) SetPassword(accountID string, enabled bool) error {
	return errNotImplemented
}

// HasPassword 报告账号是否设有本地口令。
func (g *LinkGraph) HasPassword(accountID string) bool {
	return false
}

// QuarantineList 按解绑时间返回仍在检疫期内的记录。
func (g *LinkGraph) QuarantineList() []QuarantineEntry {
	return nil
}

// IsQuarantined 报告外部标识是否仍在检疫期内。
func (g *LinkGraph) IsQuarantined(provider, subject string) bool {
	return false
}

// Count 返回绑定总数。
func (g *LinkGraph) Count() int {
	return 0
}

// Stats 返回账号、绑定、检疫与拒绝计数。
func (g *LinkGraph) Stats() GraphStats {
	return GraphStats{}
}

// Snapshot 导出绑定、口令标记与检疫记录。
func (g *LinkGraph) Snapshot() GraphSnapshot {
	return GraphSnapshot{}
}

// Restore 从快照恢复状态。
func (g *LinkGraph) Restore(snap GraphSnapshot) error {
	return errNotImplemented
}
