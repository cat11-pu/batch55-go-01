package task

import (
	"errors"
	"sort"
	"sync"
)

var (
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
type LoginAttribution struct {
	mu    sync.RWMutex
	procs map[int]ProcInfo
}

// NewLoginAttribution 创建一个空的归属管理器。
func NewLoginAttribution() *LoginAttribution {
	return &LoginAttribution{procs: make(map[int]ProcInfo)}
}

// Create 登记一个初始进程。
func (a *LoginAttribution) Create(pid, parentPID, uid int) error {
	if pid <= 0 || uid < 0 {
		return ErrInvalidInput
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if _, exists := a.procs[pid]; exists {
		return ErrDuplicateProcess
	}
	if parentPID != 0 {
		if _, exists := a.procs[parentPID]; !exists {
			return ErrUnknownProcess
		}
	}

	if a.procs == nil {
		a.procs = make(map[int]ProcInfo)
	}
	a.procs[pid] = ProcInfo{
		PID:       pid,
		ParentPID: parentPID,
		UID:       uid,
	}
	return nil
}

// Fork 按父进程派生子进程并复制派生时刻的归属值。
func (a *LoginAttribution) Fork(parentPID, childPID int) error {
	if childPID <= 0 {
		return ErrInvalidInput
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	parent, exists := a.procs[parentPID]
	if !exists {
		return ErrUnknownProcess
	}
	if _, exists := a.procs[childPID]; exists {
		return ErrDuplicateProcess
	}

	if a.procs == nil {
		a.procs = make(map[int]ProcInfo)
	}
	a.procs[childPID] = ProcInfo{
		PID:          childPID,
		ParentPID:    parentPID,
		UID:          parent.UID,
		Loginuid:     parent.Loginuid,
		Session:      parent.Session,
		LoginuidSet:  parent.LoginuidSet,
		SessionSet:   parent.SessionSet,
		Source:       "inherit",
		RewriteCount: 0,
	}
	return nil
}

// Exec 模拟执行新程序。
func (a *LoginAttribution) Exec(pid int) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if _, exists := a.procs[pid]; !exists {
		return ErrUnknownProcess
	}
	return nil
}

// SetLoginuid 写入登录标识。
func (a *LoginAttribution) SetLoginuid(pid, value int, privileged bool) error {
	if value < 0 {
		return ErrInvalidInput
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	proc, exists := a.procs[pid]
	if !exists {
		return ErrUnknownProcess
	}

	wasSet := proc.LoginuidSet
	if wasSet && !privileged {
		return ErrLoginuidLocked
	}

	proc.Loginuid = value
	proc.LoginuidSet = true
	if wasSet {
		proc.Source = "audit"
	} else {
		proc.Source = "self"
	}
	proc.RewriteCount++
	a.procs[pid] = proc
	return nil
}

// SetSession 写入审计会话标识。
func (a *LoginAttribution) SetSession(pid, value int, privileged bool) error {
	if value < 0 {
		return ErrInvalidInput
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	proc, exists := a.procs[pid]
	if !exists {
		return ErrUnknownProcess
	}
	if proc.SessionSet {
		return ErrSessionLocked
	}

	proc.Session = value
	proc.SessionSet = true
	proc.RewriteCount++
	a.procs[pid] = proc
	return nil
}

// Loginuid 查询登录标识。
func (a *LoginAttribution) Loginuid(pid int) (int, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	proc, exists := a.procs[pid]
	if !exists || !proc.LoginuidSet {
		return 0, false
	}
	return proc.Loginuid, true
}

// Session 查询审计会话标识。
func (a *LoginAttribution) Session(pid int) (int, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	proc, exists := a.procs[pid]
	if !exists || !proc.SessionSet {
		return 0, false
	}
	return proc.Session, true
}

// IsSet 判断登录标识是否已经设置。
func (a *LoginAttribution) IsSet(pid int) bool {
	a.mu.RLock()
	defer a.mu.RUnlock()

	proc, exists := a.procs[pid]
	return exists && proc.LoginuidSet
}

// Info 查询进程的完整归属信息。
func (a *LoginAttribution) Info(pid int) (ProcInfo, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	proc, exists := a.procs[pid]
	return proc, exists
}

// RewriteCount 返回进程的成功写入次数。
func (a *LoginAttribution) RewriteCount(pid int) int {
	a.mu.RLock()
	defer a.mu.RUnlock()

	return a.procs[pid].RewriteCount
}

// BySession 按会话标识汇总进程号。
func (a *LoginAttribution) BySession(session int) []int {
	a.mu.RLock()
	defer a.mu.RUnlock()

	var pids []int
	for pid, proc := range a.procs {
		if proc.SessionSet && proc.Session == session {
			pids = append(pids, pid)
		}
	}
	sort.Ints(pids)
	return pids
}

// Stats 返回进程、归属与改写计数。
func (a *LoginAttribution) Stats() AttributionStats {
	a.mu.RLock()
	defer a.mu.RUnlock()

	var stats AttributionStats
	for _, proc := range a.procs {
		stats.Processes++
		if proc.LoginuidSet {
			stats.LoginuidSet++
		}
		if proc.SessionSet {
			stats.SessionSet++
		}
		stats.Rewrites += proc.RewriteCount
		if proc.ParentPID != 0 {
			stats.Forked++
		}
	}
	return stats
}

// Snapshot 导出进程归属表。
func (a *LoginAttribution) Snapshot() AttributionSnapshot {
	a.mu.RLock()
	defer a.mu.RUnlock()

	procs := make([]ProcInfo, 0, len(a.procs))
	for _, proc := range a.procs {
		procs = append(procs, proc)
	}
	sort.Slice(procs, func(i, j int) bool {
		return procs[i].PID < procs[j].PID
	})

	return AttributionSnapshot{
		Version: 1,
		Procs:   procs,
	}
}

// Restore 从快照恢复状态。
func (a *LoginAttribution) Restore(snap AttributionSnapshot) error {
	if snap.Version != 1 {
		return ErrInvalidInput
	}

	procs := make(map[int]ProcInfo, len(snap.Procs))
	for _, proc := range snap.Procs {
		if proc.PID <= 0 || proc.UID < 0 || proc.RewriteCount < 0 {
			return ErrInvalidInput
		}
		if _, exists := procs[proc.PID]; exists {
			return ErrInvalidInput
		}
		procs[proc.PID] = proc
	}
	for _, proc := range procs {
		if proc.ParentPID != 0 {
			if _, exists := procs[proc.ParentPID]; !exists {
				return ErrInvalidInput
			}
		}
	}

	a.mu.Lock()
	a.procs = procs
	a.mu.Unlock()
	return nil
}
