package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示用户、客户端或 scope 取值非法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrEmptyScope 表示本次请求没有携带任何 scope。
	ErrEmptyScope = errors.New("empty scope request")
	// ErrNotGranted 表示没有可撤回的同意记录或 scope。
	ErrNotGranted = errors.New("consent not granted")
)

// ConsentRecord 是同一用户与客户端的一条同意记录。
type ConsentRecord struct {
	User   string
	Client string
	Scopes []string
}

// GrantResult 是一次授权合并的结果。
type GrantResult struct {
	User   string
	Client string
	Added  []string
	Scopes []string
}

// ConsentStats 汇总用户、记录、scope 与调用计数。
type ConsentStats struct {
	Users       int
	Records     int
	Scopes      int
	GrantCalls  int
	Revocations int
}

// LedgerSnapshot 是全部同意记录的可持久化快照。
type LedgerSnapshot struct {
	Version int
	Records []ConsentRecord
}

// ConsentLedger 记录用户对客户端的 scope 同意。
type ConsentLedger struct {
	mu          sync.RWMutex
	records     map[string]map[string]map[string]struct{}
	grantCalls  int
	revocations int
}

// NewConsentLedger 创建一个空账本。
func NewConsentLedger() *ConsentLedger {
	return &ConsentLedger{
		records: make(map[string]map[string]map[string]struct{}),
	}
}

// Grant 把本次请求的 scope 并入记录。
func (l *ConsentLedger) Grant(user, client string, scopes []string) (GrantResult, error) {
	if !validIdentifier(user) || !validIdentifier(client) {
		return GrantResult{}, ErrInvalidInput
	}
	if len(scopes) == 0 {
		return GrantResult{}, ErrEmptyScope
	}

	normalized, err := normalizeScopes(scopes)
	if err != nil {
		return GrantResult{}, err
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.ensureRecords()
	clients := l.records[user]
	if clients == nil {
		clients = make(map[string]map[string]struct{})
		l.records[user] = clients
	}
	current := clients[client]
	if current == nil {
		current = make(map[string]struct{})
		clients[client] = current
	}

	added := make([]string, 0)
	for _, scope := range normalized {
		if _, ok := current[scope]; !ok {
			added = append(added, scope)
		}
		current[scope] = struct{}{}
	}
	l.grantCalls++

	return GrantResult{
		User:   user,
		Client: client,
		Added:  added,
		Scopes: sortedScopes(current),
	}, nil
}

// RevokeScope 撤回单个 scope。
func (l *ConsentLedger) RevokeScope(user, client, scope string) error {
	if !validIdentifier(user) || !validIdentifier(client) {
		return ErrInvalidInput
	}
	normalized := strings.ToLower(strings.TrimSpace(scope))
	if normalized == "" {
		return ErrInvalidInput
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	clients := l.records[user]
	current := clients[client]
	if _, ok := current[normalized]; !ok {
		return ErrNotGranted
	}

	delete(current, normalized)
	l.revocations++
	if len(current) == 0 {
		delete(clients, client)
	}
	if len(clients) == 0 {
		delete(l.records, user)
	}
	return nil
}

// RevokeAll 清掉整条同意记录。
func (l *ConsentLedger) RevokeAll(user, client string) error {
	if !validIdentifier(user) || !validIdentifier(client) {
		return ErrInvalidInput
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	clients := l.records[user]
	if _, ok := clients[client]; !ok {
		return ErrNotGranted
	}

	delete(clients, client)
	l.revocations++
	if len(clients) == 0 {
		delete(l.records, user)
	}
	return nil
}

// Check 返回本次请求中缺失的 scope。
func (l *ConsentLedger) Check(user, client string, scopes []string) ([]string, error) {
	if !validIdentifier(user) || !validIdentifier(client) {
		return nil, ErrInvalidInput
	}

	normalized, err := normalizeScopes(scopes)
	if err != nil {
		return nil, err
	}

	l.mu.RLock()
	defer l.mu.RUnlock()

	current := l.records[user][client]
	missing := make([]string, 0)
	for _, scope := range normalized {
		if _, ok := current[scope]; !ok {
			missing = append(missing, scope)
		}
	}
	return missing, nil
}

// Granted 返回记录里当前有效的 scope。
func (l *ConsentLedger) Granted(user, client string) []string {
	l.mu.RLock()
	defer l.mu.RUnlock()

	return sortedScopes(l.records[user][client])
}

// Record 查询一条同意记录。
func (l *ConsentLedger) Record(user, client string) (ConsentRecord, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	current := l.records[user][client]
	if current == nil {
		return ConsentRecord{}, false
	}
	return ConsentRecord{
		User:   user,
		Client: client,
		Scopes: sortedScopes(current),
	}, true
}

// Clients 返回该用户名下的客户端列表。
func (l *ConsentLedger) Clients(user string) []string {
	l.mu.RLock()
	defer l.mu.RUnlock()

	clients := l.records[user]
	result := make([]string, 0, len(clients))
	for client := range clients {
		result = append(result, client)
	}
	sort.Strings(result)
	return result
}

// Count 返回该用户名下的记录条数。
func (l *ConsentLedger) Count(user string) int {
	l.mu.RLock()
	defer l.mu.RUnlock()

	return len(l.records[user])
}

// Stats 返回用户、记录、scope 与调用计数。
func (l *ConsentLedger) Stats() ConsentStats {
	l.mu.RLock()
	defer l.mu.RUnlock()

	stats := ConsentStats{
		Users:       len(l.records),
		GrantCalls:  l.grantCalls,
		Revocations: l.revocations,
	}
	for _, clients := range l.records {
		stats.Records += len(clients)
		for _, scopes := range clients {
			stats.Scopes += len(scopes)
		}
	}
	return stats
}

// Snapshot 导出全部同意记录。
func (l *ConsentLedger) Snapshot() LedgerSnapshot {
	l.mu.RLock()
	defer l.mu.RUnlock()

	users := make([]string, 0, len(l.records))
	for user := range l.records {
		users = append(users, user)
	}
	sort.Strings(users)

	snapshot := LedgerSnapshot{
		Version: 1,
		Records: make([]ConsentRecord, 0),
	}
	for _, user := range users {
		clients := make([]string, 0, len(l.records[user]))
		for client := range l.records[user] {
			clients = append(clients, client)
		}
		sort.Strings(clients)

		for _, client := range clients {
			snapshot.Records = append(snapshot.Records, ConsentRecord{
				User:   user,
				Client: client,
				Scopes: sortedScopes(l.records[user][client]),
			})
		}
	}
	return snapshot
}

// Restore 从快照恢复记录。
func (l *ConsentLedger) Restore(snap LedgerSnapshot) error {
	if snap.Version != 1 {
		return ErrInvalidInput
	}

	restored := make(map[string]map[string]map[string]struct{})
	for _, record := range snap.Records {
		if !validIdentifier(record.User) || !validIdentifier(record.Client) || len(record.Scopes) == 0 {
			return ErrInvalidInput
		}

		clients := restored[record.User]
		if clients == nil {
			clients = make(map[string]map[string]struct{})
			restored[record.User] = clients
		}
		if _, exists := clients[record.Client]; exists {
			return ErrInvalidInput
		}

		normalized, err := normalizeScopes(record.Scopes)
		if err != nil {
			return ErrInvalidInput
		}
		current := make(map[string]struct{}, len(normalized))
		for _, scope := range normalized {
			current[scope] = struct{}{}
		}
		clients[record.Client] = current
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.records = restored
	l.grantCalls = 0
	l.revocations = 0
	return nil
}

func (l *ConsentLedger) ensureRecords() {
	if l.records == nil {
		l.records = make(map[string]map[string]map[string]struct{})
	}
}

func validIdentifier(value string) bool {
	return strings.TrimSpace(value) != ""
}

func normalizeScopes(scopes []string) ([]string, error) {
	normalized := make(map[string]struct{}, len(scopes))
	for _, scope := range scopes {
		scope = strings.ToLower(strings.TrimSpace(scope))
		if scope == "" {
			return nil, ErrInvalidInput
		}
		normalized[scope] = struct{}{}
	}

	result := make([]string, 0, len(normalized))
	for scope := range normalized {
		result = append(result, scope)
	}
	sort.Strings(result)
	return result, nil
}

func sortedScopes(scopes map[string]struct{}) []string {
	result := make([]string, 0, len(scopes))
	for scope := range scopes {
		result = append(result, scope)
	}
	sort.Strings(result)
	return result
}
