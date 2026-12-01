package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示身份三元组、清单项或快照字段不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDenied 表示这次身份转换不被允许清单放行。
	ErrDenied = errors.New("transition denied")
)

// Identity 是真实、有效、保存身份组成的三元组。
type Identity struct {
	Real      int
	Effective int
	Saved     int
}

// IDPair 是允许清单里的一条父到子转换。
type IDPair struct {
	Parent int
	Child  int
}

// TransitionStats 汇总放行、拒绝与清单条数。
type TransitionStats struct {
	Allowed    int
	Denied     int
	UIDEntries int
	GIDEntries int
}

// TransitionSnapshot 是清单、身份与计数的可持久化快照。
type TransitionSnapshot struct {
	Version   int
	UIDPairs  []IDPair
	GIDPairs  []IDPair
	UIDLoaded bool
	GIDLoaded bool
	UID       Identity
	GID       Identity
	Stats     TransitionStats
}

// TransitionAllowlist 用父子清单约束进程身份转换。
type TransitionAllowlist struct{}

// NewTransitionAllowlist 创建受控身份转换模块。
func NewTransitionAllowlist(uid, gid Identity) (*TransitionAllowlist, error) {
	return &TransitionAllowlist{}, errNotImplemented
}

// LoadUID 加载或替换 uid 允许清单。
func (a *TransitionAllowlist) LoadUID(pairs []IDPair) error {
	return errNotImplemented
}

// LoadGID 加载或替换 gid 允许清单。
func (a *TransitionAllowlist) LoadGID(pairs []IDPair) error {
	return errNotImplemented
}

// UIDPolicyLoaded 报告 uid 清单是否已加载。
func (a *TransitionAllowlist) UIDPolicyLoaded() bool {
	return false
}

// GIDPolicyLoaded 报告 gid 清单是否已加载。
func (a *TransitionAllowlist) GIDPolicyLoaded() bool {
	return false
}

// SetUID 执行一次 setuid 转换。
func (a *TransitionAllowlist) SetUID(target int) error {
	return errNotImplemented
}

// SetGID 执行一次 setgid 转换。
func (a *TransitionAllowlist) SetGID(target int) error {
	return errNotImplemented
}

// SetResUID 执行一次 setresuid 转换，三个目标身份都要通过 uid 清单。
func (a *TransitionAllowlist) SetResUID(real, effective, saved int) error {
	return errNotImplemented
}

// SetResGID 执行一次 setresgid 转换，三个目标身份都要通过 gid 清单。
func (a *TransitionAllowlist) SetResGID(real, effective, saved int) error {
	return errNotImplemented
}

// Exec 模拟一次执行后的身份继承，目标身份同样按 uid 清单裁决。
func (a *TransitionAllowlist) Exec(target int) error {
	return errNotImplemented
}

// Identities 返回当前 uid 与 gid 三元组。
func (a *TransitionAllowlist) Identities() (Identity, Identity) {
	return Identity{}, Identity{}
}

// Stats 返回放行、拒绝与清单条数。
func (a *TransitionAllowlist) Stats() TransitionStats {
	return TransitionStats{}
}

// Snapshot 导出清单、身份与计数。
func (a *TransitionAllowlist) Snapshot() TransitionSnapshot {
	return TransitionSnapshot{}
}

// Restore 从快照恢复清单、身份与计数。
func (a *TransitionAllowlist) Restore(snap TransitionSnapshot) error {
	return errNotImplemented
}
