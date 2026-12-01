package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示策略行或会话信息缺参、越界。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownMethod 表示实例推导方法不在 user、level、context 之内。
	ErrUnknownMethod = errors.New("unknown method")
	// ErrDuplicateSession 表示同一个会话标识已经开始过。
	ErrDuplicateSession = errors.New("session exists")
	// ErrUnknownSession 表示会话标识没有开始过或已经结束。
	ErrUnknownSession = errors.New("unknown session")
	// ErrUnknownMount 表示挂载标识不在该会话的计划里。
	ErrUnknownMount = errors.New("unknown mount")
)

// PolicyRow 是一条登录目录策略。
type PolicyRow struct {
	PolicyDir      string
	InstancePrefix string
	Method         string
	Users          []string
}

// SessionInfo 描述一次登录会话的上下文。
type SessionInfo struct {
	ID      string
	User    string
	Level   string
	Context string
	HomeDir string
}

// MountPlan 是一条待建立的实例挂载。
type MountPlan struct {
	MountID      string
	PolicyDir    string
	InstanceName string
	PrivatePath  string
	TargetPath   string
	Method       string
	Key          string
}

// SkipRecord 记录一条被跳过的策略行及原因码。
type SkipRecord struct {
	PolicyDir string
	Reason    string
}

// SessionPlan 是一次会话推导出的挂载计划。
type SessionPlan struct {
	SessionID string
	Mounts    []MountPlan
	Skips     []SkipRecord
}

// ReclaimReport 是一次会话结束时的回收结果。
type ReclaimReport struct {
	SessionID string
	Reclaimed []MountPlan
	Kept      []string
}

// PolicyStats 汇总策略与挂载计数。
type PolicyStats struct {
	Policies  int
	Sessions  int
	Planned   int
	Skipped   int
	Mounted   int
	Reclaimed int
}

// PolicySnapshot 是策略、会话、计划与登记表的可持久化快照。
type PolicySnapshot struct {
	Version  int
	Rows     []PolicyRow
	Sessions []SessionInfo
	Plans    []SessionPlan
	Registry map[string][]string
}

// InstancePolicy 为登录会话推导实例名并管理私有挂载登记。
type InstancePolicy struct{}

// NewInstancePolicy 创建一个空的实例策略管理器。
func NewInstancePolicy() *InstancePolicy {
	return &InstancePolicy{}
}

// AddPolicy 追加一条策略行。
func (p *InstancePolicy) AddPolicy(row PolicyRow) error {
	return errNotImplemented
}

// Policies 按加入顺序返回策略行副本。
func (p *InstancePolicy) Policies() []PolicyRow {
	return nil
}

// BeginSession 为一次登录会话推导挂载计划。
func (p *InstancePolicy) BeginSession(sess SessionInfo) (SessionPlan, error) {
	return SessionPlan{}, errNotImplemented
}

// Plan 取回指定会话最近一次推导出的计划。
func (p *InstancePolicy) Plan(sessionID string) (SessionPlan, bool) {
	return SessionPlan{}, false
}

// Register 把计划中的一条挂载登记为已建立。
func (p *InstancePolicy) Register(sessionID, mountID string) error {
	return errNotImplemented
}

// Mounts 返回该会话已登记的挂载。
func (p *InstancePolicy) Mounts(sessionID string) []MountPlan {
	return nil
}

// EndSession 结束会话并按登记表回收本会话的实例。
func (p *InstancePolicy) EndSession(sessionID string) (ReclaimReport, error) {
	return ReclaimReport{}, errNotImplemented
}

// Mounted 判断一个挂载标识当前是否仍有会话持有。
func (p *InstancePolicy) Mounted(mountID string) bool {
	return false
}

// Stats 返回策略、会话与挂载计数。
func (p *InstancePolicy) Stats() PolicyStats {
	return PolicyStats{}
}

// Snapshot 导出策略、会话、计划与登记表。
func (p *InstancePolicy) Snapshot() PolicySnapshot {
	return PolicySnapshot{}
}

// Restore 从快照恢复状态。
func (p *InstancePolicy) Restore(snap PolicySnapshot) error {
	return errNotImplemented
}
