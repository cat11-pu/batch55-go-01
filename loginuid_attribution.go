package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示进程号、用户号或标识取值越界。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownProcess 表示进程号没有登记。
	ErrUnknownProcess = errors.New("unknown process")
	// ErrDuplicateProcess 表示进程号已经登记过。
	ErrDuplicateProcess = errors.New("process exists")
	// ErrLoginuidLocked 表示登录标识已经设置，当前调用没有审计控制能力。
	ErrLoginuidLocked = errors.New("loginuid locked")
	// ErrSessionLocked 表示会话标识已经设置，不允许改写。
	ErrSessionLocked = errors.New("session locked")
)

// ProcInfo 描述一个进程的审计归属信息。
type ProcInfo struct {
	PID          int
	ParentPID    int
	UID          int
	Loginuid     int
	Session      int
	LoginuidSet  bool
	SessionSet   bool
	Source       string
	RewriteCount int
}

// AttributionStats 汇总进程与改写计数。
type AttributionStats struct {
	Processes   int
	LoginuidSet int
	SessionSet  int
	Rewrites    int
	Forked      int
}

// AttributionSnapshot 是进程归属表的可持久化快照。
type AttributionSnapshot struct {
	Version int
	Procs   []ProcInfo
}

// LoginAttribution 维护进程的登录标识与会话标识归属。
type LoginAttribution struct{}

// NewLoginAttribution 创建一个空的归属管理器。
func NewLoginAttribution() *LoginAttribution {
	return &LoginAttribution{}
}

// Create 登记一个初始进程。
func (a *LoginAttribution) Create(pid, parentPID, uid int) error {
	return errNotImplemented
}

// Fork 按父进程派生子进程并复制派生时刻的归属值。
func (a *LoginAttribution) Fork(parentPID, childPID int) error {
	return errNotImplemented
}

// Exec 模拟执行新程序。
func (a *LoginAttribution) Exec(pid int) error {
	return errNotImplemented
}

// SetLoginuid 写入登录标识。
func (a *LoginAttribution) SetLoginuid(pid, value int, privileged bool) error {
	return errNotImplemented
}

// SetSession 写入审计会话标识。
func (a *LoginAttribution) SetSession(pid, value int, privileged bool) error {
	return errNotImplemented
}

// Loginuid 查询登录标识。
func (a *LoginAttribution) Loginuid(pid int) (int, bool) {
	return 0, false
}

// Session 查询审计会话标识。
func (a *LoginAttribution) Session(pid int) (int, bool) {
	return 0, false
}

// IsSet 判断登录标识是否已经设置。
func (a *LoginAttribution) IsSet(pid int) bool {
	return false
}

// Info 查询进程的完整归属信息。
func (a *LoginAttribution) Info(pid int) (ProcInfo, bool) {
	return ProcInfo{}, false
}

// RewriteCount 返回进程的成功写入次数。
func (a *LoginAttribution) RewriteCount(pid int) int {
	return 0
}

// BySession 按会话标识汇总进程号。
func (a *LoginAttribution) BySession(session int) []int {
	return nil
}

// Stats 返回进程、归属与改写计数。
func (a *LoginAttribution) Stats() AttributionStats {
	return AttributionStats{}
}

// Snapshot 导出进程归属表。
func (a *LoginAttribution) Snapshot() AttributionSnapshot {
	return AttributionSnapshot{}
}

// Restore 从快照恢复状态。
func (a *LoginAttribution) Restore(snap AttributionSnapshot) error {
	return errNotImplemented
}
