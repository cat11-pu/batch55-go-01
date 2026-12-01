package task

import "errors"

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
type ConsentLedger struct{}

// NewConsentLedger 创建一个空账本。
func NewConsentLedger() *ConsentLedger {
	return &ConsentLedger{}
}

// Grant 把本次请求的 scope 并入记录。
func (l *ConsentLedger) Grant(user, client string, scopes []string) (GrantResult, error) {
	return GrantResult{}, errNotImplemented
}

// RevokeScope 撤回单个 scope。
func (l *ConsentLedger) RevokeScope(user, client, scope string) error {
	return errNotImplemented
}

// RevokeAll 清掉整条同意记录。
func (l *ConsentLedger) RevokeAll(user, client string) error {
	return errNotImplemented
}

// Check 返回本次请求中缺失的 scope。
func (l *ConsentLedger) Check(user, client string, scopes []string) ([]string, error) {
	return nil, errNotImplemented
}

// Granted 返回记录里当前有效的 scope。
func (l *ConsentLedger) Granted(user, client string) []string {
	return nil
}

// Record 查询一条同意记录。
func (l *ConsentLedger) Record(user, client string) (ConsentRecord, bool) {
	return ConsentRecord{}, false
}

// Clients 返回该用户名下的客户端列表。
func (l *ConsentLedger) Clients(user string) []string {
	return nil
}

// Count 返回该用户名下的记录条数。
func (l *ConsentLedger) Count(user string) int {
	return 0
}

// Stats 返回用户、记录、scope 与调用计数。
func (l *ConsentLedger) Stats() ConsentStats {
	return ConsentStats{}
}

// Snapshot 导出全部同意记录。
func (l *ConsentLedger) Snapshot() LedgerSnapshot {
	return LedgerSnapshot{}
}

// Restore 从快照恢复记录。
func (l *ConsentLedger) Restore(snap LedgerSnapshot) error {
	return errNotImplemented
}
