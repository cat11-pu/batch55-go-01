package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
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
	mu  sync.RWMutex
	cfg LinkConfig

	// owners 把 (提供方, 外部标识) 映射到当前归属账号，保证单射。
	owners map[subjectKey]string
	// links 按账号保存绑定，subjectKey -> 占位结构。
	links map[string]map[subjectKey]struct{}
	// passwords 记录设置过本地口令的账号。
	passwords map[string]bool
	// quarantine 按 ReleasedAt 升序保存检疫记录。
	quarantine []QuarantineEntry
	// rejected 统计被拒绝的绑定尝试（ErrSubjectTaken）。
	rejected int
}

type subjectKey struct {
	provider string
	subject  string
}

// NewLinkGraph 按配置创建绑定图。
func NewLinkGraph(cfg LinkConfig) *LinkGraph {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &LinkGraph{
		cfg:       cfg,
		owners:    make(map[subjectKey]string),
		links:     make(map[string]map[subjectKey]struct{}),
		passwords: make(map[string]bool),
	}
}

// normalize 去首尾空白，提供方转小写；返回是否有任一项为空。
func normalize(accountID, provider, subject string) (string, string, string, bool) {
	accountID = strings.TrimSpace(accountID)
	provider = strings.ToLower(strings.TrimSpace(provider))
	subject = strings.TrimSpace(subject)
	if accountID == "" || provider == "" || subject == "" {
		return accountID, provider, subject, false
	}
	return accountID, provider, subject, true
}

// pruneExpiredLocked 丢弃已到期的检疫记录，调用方需持有写锁。
func (g *LinkGraph) pruneExpiredLocked(now time.Time) {
	kept := g.quarantine[:0]
	for _, entry := range g.quarantine {
		if entry.ExpiresAt.After(now) {
			kept = append(kept, entry)
		}
	}
	g.quarantine = kept
}

// pushQuarantineLocked 加入一条检疫记录并维持按解绑时间升序与容量上限。
func (g *LinkGraph) pushQuarantineLocked(entry QuarantineEntry) {
	idx := sort.Search(len(g.quarantine), func(i int) bool {
		return g.quarantine[i].ReleasedAt.After(entry.ReleasedAt)
	})
	g.quarantine = append(g.quarantine, QuarantineEntry{})
	copy(g.quarantine[idx+1:], g.quarantine[idx:])
	g.quarantine[idx] = entry
	if g.cfg.QuarantineCapacity > 0 && len(g.quarantine) > g.cfg.QuarantineCapacity {
		g.quarantine = g.quarantine[1:]
	}
}

// Link 把外部标识绑定到账号。
func (g *LinkGraph) Link(accountID, provider, subject string) error {
	accountID, provider, subject, ok := normalize(accountID, provider, subject)
	if !ok {
		return ErrInvalidInput
	}
	key := subjectKey{provider: provider, subject: subject}

	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.cfg.Now()
	g.pruneExpiredLocked(now)

	if owner, exists := g.owners[key]; exists {
		if owner == accountID {
			return ErrAlreadyLinked
		}
		g.rejected++
		return ErrSubjectTaken
	}
	for _, entry := range g.quarantine {
		if entry.Provider == provider && entry.Subject == subject {
			return ErrQuarantined
		}
	}

	accountLinks, exists := g.links[accountID]
	if !exists {
		accountLinks = make(map[subjectKey]struct{})
		g.links[accountID] = accountLinks
	}
	accountLinks[key] = struct{}{}
	g.owners[key] = accountID
	return nil
}

// Unlink 解除账号与外部标识的绑定。
func (g *LinkGraph) Unlink(accountID, provider, subject string) error {
	accountID, provider, subject, ok := normalize(accountID, provider, subject)
	if !ok {
		return ErrInvalidInput
	}
	key := subjectKey{provider: provider, subject: subject}

	g.mu.Lock()
	defer g.mu.Unlock()

	owner, exists := g.owners[key]
	if !exists || owner != accountID {
		return ErrNotLinked
	}

	if !g.passwords[accountID] && len(g.links[accountID]) == 1 {
		return ErrLastCredential
	}

	now := g.cfg.Now()
	g.pruneExpiredLocked(now)

	delete(g.owners, key)
	delete(g.links[accountID], key)
	if len(g.links[accountID]) == 0 {
		delete(g.links, accountID)
	}

	if g.cfg.QuarantineTTL > 0 {
		g.pushQuarantineLocked(QuarantineEntry{
			AccountID:  accountID,
			Provider:   provider,
			Subject:    subject,
			ReleasedAt: now,
			ExpiresAt:  now.Add(g.cfg.QuarantineTTL),
		})
	}
	return nil
}

// Owner 返回外部标识当前归属的账号。
func (g *LinkGraph) Owner(provider, subject string) (string, bool) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	subject = strings.TrimSpace(subject)
	if provider == "" || subject == "" {
		return "", false
	}

	g.mu.RLock()
	defer g.mu.RUnlock()
	owner, ok := g.owners[subjectKey{provider: provider, subject: subject}]
	return owner, ok
}

// ListLinks 返回账号下的全部绑定。
func (g *LinkGraph) ListLinks(accountID string) []Link {
	accountID = strings.TrimSpace(accountID)

	g.mu.RLock()
	defer g.mu.RUnlock()

	accountLinks := g.links[accountID]
	links := make([]Link, 0, len(accountLinks))
	for key := range accountLinks {
		links = append(links, Link{
			AccountID: accountID,
			Provider:  key.provider,
			Subject:   key.subject,
		})
	}
	sort.Slice(links, func(i, j int) bool {
		if links[i].Provider != links[j].Provider {
			return links[i].Provider < links[j].Provider
		}
		return links[i].Subject < links[j].Subject
	})
	return links
}

// SetPassword 记录账号是否设有本地口令。
func (g *LinkGraph) SetPassword(accountID string, enabled bool) error {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return ErrInvalidInput
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if enabled {
		g.passwords[accountID] = true
	} else {
		delete(g.passwords, accountID)
	}
	return nil
}

// HasPassword 报告账号是否设有本地口令。
func (g *LinkGraph) HasPassword(accountID string) bool {
	accountID = strings.TrimSpace(accountID)

	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.passwords[accountID]
}

// QuarantineList 按解绑时间返回仍在检疫期内的记录。
func (g *LinkGraph) QuarantineList() []QuarantineEntry {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.pruneExpiredLocked(g.cfg.Now())

	entries := make([]QuarantineEntry, len(g.quarantine))
	copy(entries, g.quarantine)
	return entries
}

// IsQuarantined 报告外部标识是否仍在检疫期内。
func (g *LinkGraph) IsQuarantined(provider, subject string) bool {
	provider = strings.ToLower(strings.TrimSpace(provider))
	subject = strings.TrimSpace(subject)
	if provider == "" || subject == "" {
		return false
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.pruneExpiredLocked(g.cfg.Now())
	for _, entry := range g.quarantine {
		if entry.Provider == provider && entry.Subject == subject {
			return true
		}
	}
	return false
}

// Count 返回绑定总数。
func (g *LinkGraph) Count() int {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return len(g.owners)
}

// Stats 返回账号、绑定、检疫与拒绝计数。
func (g *LinkGraph) Stats() GraphStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.cfg.Now()
	g.pruneExpiredLocked(now)

	accounts := make(map[string]struct{})
	for accountID := range g.links {
		accounts[accountID] = struct{}{}
	}
	for accountID := range g.passwords {
		accounts[accountID] = struct{}{}
	}

	return GraphStats{
		Accounts:    len(accounts),
		Links:       len(g.owners),
		Quarantined: len(g.quarantine),
		Rejected:    g.rejected,
	}
}

// Snapshot 导出绑定、口令标记与检疫记录。
func (g *LinkGraph) Snapshot() GraphSnapshot {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.pruneExpiredLocked(g.cfg.Now())

	linkRecords := make([]LinkRecord, 0, len(g.owners))
	for key, accountID := range g.owners {
		linkRecords = append(linkRecords, LinkRecord{
			AccountID: accountID,
			Provider:  key.provider,
			Subject:   key.subject,
		})
	}
	sort.Slice(linkRecords, func(i, j int) bool {
		if linkRecords[i].AccountID != linkRecords[j].AccountID {
			return linkRecords[i].AccountID < linkRecords[j].AccountID
		}
		if linkRecords[i].Provider != linkRecords[j].Provider {
			return linkRecords[i].Provider < linkRecords[j].Provider
		}
		return linkRecords[i].Subject < linkRecords[j].Subject
	})

	passwords := make([]string, 0, len(g.passwords))
	for accountID, enabled := range g.passwords {
		if enabled {
			passwords = append(passwords, accountID)
		}
	}
	sort.Strings(passwords)

	quarantine := make([]LinkRecord, 0, len(g.quarantine))
	for _, entry := range g.quarantine {
		quarantine = append(quarantine, LinkRecord{
			AccountID:  entry.AccountID,
			Provider:   entry.Provider,
			Subject:    entry.Subject,
			ReleasedAt: entry.ReleasedAt,
			ExpiresAt:  entry.ExpiresAt,
		})
	}

	return GraphSnapshot{
		Version:    1,
		Links:      linkRecords,
		Passwords:  passwords,
		Quarantine: quarantine,
	}
}

// Restore 从快照恢复状态。
func (g *LinkGraph) Restore(snap GraphSnapshot) error {
	if snap.Version != 1 {
		return ErrInvalidInput
	}

	owners := make(map[subjectKey]string)
	links := make(map[string]map[subjectKey]struct{})
	for _, record := range snap.Links {
		accountID, provider, subject, ok := normalize(record.AccountID, record.Provider, record.Subject)
		if !ok {
			return ErrInvalidInput
		}
		key := subjectKey{provider: provider, subject: subject}
		if existing, taken := owners[key]; taken && existing != accountID {
			return ErrInvalidInput
		}
		accountLinks, exists := links[accountID]
		if !exists {
			accountLinks = make(map[subjectKey]struct{})
			links[accountID] = accountLinks
		}
		accountLinks[key] = struct{}{}
		owners[key] = accountID
	}

	passwords := make(map[string]bool)
	for _, accountID := range snap.Passwords {
		accountID = strings.TrimSpace(accountID)
		if accountID == "" {
			return ErrInvalidInput
		}
		passwords[accountID] = true
	}

	quarantine := make([]QuarantineEntry, 0, len(snap.Quarantine))
	for _, record := range snap.Quarantine {
		accountID, provider, subject, ok := normalize(record.AccountID, record.Provider, record.Subject)
		if !ok {
			return ErrInvalidInput
		}
		quarantine = append(quarantine, QuarantineEntry{
			AccountID:  accountID,
			Provider:   provider,
			Subject:    subject,
			ReleasedAt: record.ReleasedAt,
			ExpiresAt:  record.ExpiresAt,
		})
	}
	sort.Slice(quarantine, func(i, j int) bool {
		return quarantine[i].ReleasedAt.Before(quarantine[j].ReleasedAt)
	})

	g.mu.Lock()
	defer g.mu.Unlock()

	g.owners = owners
	g.links = links
	g.passwords = passwords
	g.quarantine = quarantine
	g.rejected = 0
	return nil
}
