package task

import (
	"errors"
	"sync"
)

var (
	// ErrInvalidInput 表示身份三元组、清单项或快照字段不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDenied 表示这次身份转换不被允许清单放行。
	ErrDenied = errors.New("transition denied")
)

// snapshotVersion 是 TransitionSnapshot 的固定版本号。
const snapshotVersion = 1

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
type TransitionAllowlist struct {
	mu sync.Mutex

	uid Identity
	gid Identity

	uidPairs  []IDPair
	gidPairs  []IDPair
	uidLoaded bool
	gidLoaded bool

	stats TransitionStats
}

// NewTransitionAllowlist 创建受控身份转换模块。两个三元组是初始的
// 真实、有效、保存身份，任一为负都返回 ErrInvalidInput。
func NewTransitionAllowlist(uid, gid Identity) (*TransitionAllowlist, error) {
	if !identityValid(uid) || !identityValid(gid) {
		return nil, ErrInvalidInput
	}
	return &TransitionAllowlist{uid: uid, gid: gid}, nil
}

func identityValid(id Identity) bool {
	return id.Real >= 0 && id.Effective >= 0 && id.Saved >= 0
}

func pairsValid(pairs []IDPair) bool {
	for _, pair := range pairs {
		if pair.Parent < 0 || pair.Child < 0 {
			return false
		}
	}
	return true
}

func clonePairs(pairs []IDPair) []IDPair {
	return append([]IDPair(nil), pairs...)
}

// checkTarget 裁决单个目标身份。未加载对应清单时一律放行；受控状态下
// 目标等于当前有效身份（自转换）一律放行，其余目标必须命中一条
// “当前有效身份 -> 目标身份”的父子条目。父项始终取上一次转换之后的
// 有效身份，而不是进程最早的真实身份。
func checkTarget(loaded bool, pairs []IDPair, currentEffective, target int) bool {
	if !loaded {
		return true
	}
	if target == currentEffective {
		return true
	}
	for _, pair := range pairs {
		if pair.Parent == currentEffective && pair.Child == target {
			return true
		}
	}
	return false
}

// LoadUID 加载或整体替换 uid 允许清单。整批条目先校验，任一父子为负时
// 返回 ErrInvalidInput，已加载标记与旧清单保持原样。
func (a *TransitionAllowlist) LoadUID(pairs []IDPair) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !pairsValid(pairs) {
		return ErrInvalidInput
	}
	next := clonePairs(pairs)
	a.uidPairs = next
	a.uidLoaded = true
	a.stats.UIDEntries = len(next)
	return nil
}

// LoadGID 加载或整体替换 gid 允许清单，规则与 LoadUID 相同。
func (a *TransitionAllowlist) LoadGID(pairs []IDPair) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !pairsValid(pairs) {
		return ErrInvalidInput
	}
	next := clonePairs(pairs)
	a.gidPairs = next
	a.gidLoaded = true
	a.stats.GIDEntries = len(next)
	return nil
}

// UIDPolicyLoaded 报告 uid 清单是否已加载。
func (a *TransitionAllowlist) UIDPolicyLoaded() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.uidLoaded
}

// GIDPolicyLoaded 报告 gid 清单是否已加载。
func (a *TransitionAllowlist) GIDPolicyLoaded() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.gidLoaded
}

// SetUID 执行一次 setuid 转换。裁决通过后真实、有效、保存三个身份
// 一起写成目标值；被拒时身份三元组保持不变，仅拒绝计数加一。
func (a *TransitionAllowlist) SetUID(target int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.applyUIDSingle(target)
}

// SetGID 执行一次 setgid 转换，对 gid 三元组做与 SetUID 相同的处理。
func (a *TransitionAllowlist) SetGID(target int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.applyGIDSingle(target)
}

// Exec 模拟一次执行后的身份继承，目标身份同样按 uid 清单裁决，
// 成功时 uid 三个身份一起收敛到目标值。
func (a *TransitionAllowlist) Exec(target int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.applyUIDSingle(target)
}

func (a *TransitionAllowlist) applyUIDSingle(target int) error {
	if checkTarget(a.uidLoaded, a.uidPairs, a.uid.Effective, target) {
		a.uid = Identity{Real: target, Effective: target, Saved: target}
		a.stats.Allowed++
		return nil
	}
	a.stats.Denied++
	return ErrDenied
}

func (a *TransitionAllowlist) applyGIDSingle(target int) error {
	if checkTarget(a.gidLoaded, a.gidPairs, a.gid.Effective, target) {
		a.gid = Identity{Real: target, Effective: target, Saved: target}
		a.stats.Allowed++
		return nil
	}
	a.stats.Denied++
	return ErrDenied
}

// SetResUID 执行一次 setresuid 转换。真实、有效、保存三个目标分别按
// uid 清单裁决（保存身份同样不能跳过），任一不通过就整体返回 ErrDenied
// 且三元组一个字段都不改；整次调用只计一次放行或拒绝。
func (a *TransitionAllowlist) SetResUID(real, effective, saved int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	currentEffective := a.uid.Effective
	if !checkTarget(a.uidLoaded, a.uidPairs, currentEffective, real) ||
		!checkTarget(a.uidLoaded, a.uidPairs, currentEffective, effective) ||
		!checkTarget(a.uidLoaded, a.uidPairs, currentEffective, saved) {
		a.stats.Denied++
		return ErrDenied
	}
	a.uid = Identity{Real: real, Effective: effective, Saved: saved}
	a.stats.Allowed++
	return nil
}

// SetResGID 执行一次 setresgid 转换，整体裁决与原子写入规则同 SetResUID，
// 只使用 gid 清单，与 uid 清单互不影响。
func (a *TransitionAllowlist) SetResGID(real, effective, saved int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	currentEffective := a.gid.Effective
	if !checkTarget(a.gidLoaded, a.gidPairs, currentEffective, real) ||
		!checkTarget(a.gidLoaded, a.gidPairs, currentEffective, effective) ||
		!checkTarget(a.gidLoaded, a.gidPairs, currentEffective, saved) {
		a.stats.Denied++
		return ErrDenied
	}
	a.gid = Identity{Real: real, Effective: effective, Saved: saved}
	a.stats.Allowed++
	return nil
}

// Identities 返回当前 uid 与 gid 三元组。
func (a *TransitionAllowlist) Identities() (Identity, Identity) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.uid, a.gid
}

// Stats 返回放行、拒绝与两张清单的当前条目数。
func (a *TransitionAllowlist) Stats() TransitionStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stats
}

// Snapshot 导出固定版本 1 的清单、身份与计数快照；切片做副本，
// 调用方后续修改快照不会影响当前对象。
func (a *TransitionAllowlist) Snapshot() TransitionSnapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	return TransitionSnapshot{
		Version:   snapshotVersion,
		UIDPairs:  clonePairs(a.uidPairs),
		GIDPairs:  clonePairs(a.gidPairs),
		UIDLoaded: a.uidLoaded,
		GIDLoaded: a.gidLoaded,
		UID:       a.uid,
		GID:       a.gid,
		Stats:     a.stats,
	}
}

// Restore 从版本 1 快照恢复两张清单、身份与计数。版本不符、任一身份为负
// 或任一清单项父子为负时返回 ErrInvalidInput，且在校验全部通过前不触碰
// 当前状态。
func (a *TransitionAllowlist) Restore(snap TransitionSnapshot) error {
	if snap.Version != snapshotVersion {
		return ErrInvalidInput
	}
	if !identityValid(snap.UID) || !identityValid(snap.GID) {
		return ErrInvalidInput
	}
	if !pairsValid(snap.UIDPairs) || !pairsValid(snap.GIDPairs) {
		return ErrInvalidInput
	}

	uidPairs := clonePairs(snap.UIDPairs)
	gidPairs := clonePairs(snap.GIDPairs)

	a.mu.Lock()
	defer a.mu.Unlock()
	a.uid = snap.UID
	a.gid = snap.GID
	a.uidPairs = uidPairs
	a.gidPairs = gidPairs
	a.uidLoaded = snap.UIDLoaded
	a.gidLoaded = snap.GIDLoaded
	a.stats = snap.Stats
	return nil
}
