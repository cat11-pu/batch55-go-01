package task

import (
	"errors"
	"sort"
	"strconv"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数为空或取值范围不对。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidKind 表示命名空间类型不受支持。
	ErrInvalidKind = errors.New("invalid namespace kind")
	// ErrNamespaceExists 表示同类型同 inode 的命名空间已经登记。
	ErrNamespaceExists = errors.New("namespace exists")
	// ErrNoNamespace 表示命名空间不存在或已回收。
	ErrNoNamespace = errors.New("no such namespace")
	// ErrPermission 表示调用者缺少管理能力。
	ErrPermission = errors.New("permission denied")
	// ErrNotOwner 表示调用者不在该命名空间的属主链上。
	ErrNotOwner = errors.New("not in owner chain")
	// ErrNoMember 表示 PID 不是该命名空间的成员。
	ErrNoMember = errors.New("no such member")
	// ErrMemberLimit 表示命名空间成员数已达上限。
	ErrMemberLimit = errors.New("member limit reached")
)

// NsKind 是命名空间类型。
type NsKind string

const (
	// NsUser 表示 user 命名空间，参与属主链。
	NsUser NsKind = "user"
	// NsPID 表示 pid 命名空间。
	NsPID NsKind = "pid"
	// NsMnt 表示 mount 命名空间。
	NsMnt NsKind = "mnt"
	// NsNet 表示 network 命名空间。
	NsNet NsKind = "net"
)

// NamespaceRef 是命名空间的类型与 inode 组合。
type NamespaceRef struct {
	Kind  NsKind
	Inode uint64
}

// NamespaceSpec 是一条命名空间登记信息。
type NamespaceSpec struct {
	Ref   NamespaceRef
	Owner NamespaceRef
}

// Caller 是发起 join 的进程上下文。
type Caller struct {
	PID     int
	UserNS  NamespaceRef
	Capable bool
}

// NamespaceInfo 是查询返回的命名空间信息。
type NamespaceInfo struct {
	Ref     NamespaceRef
	Owner   NamespaceRef
	Members int
}

// RegistryConfig 是注册表的容量配置。
type RegistryConfig struct {
	MaxMembers int
}

// NamespaceRecord 是一条可持久化的命名空间记录。
type NamespaceRecord struct {
	Ref     NamespaceRef
	Owner   NamespaceRef
	Members []int
}

// RegistryStats 汇总创建、加入、退出与回收计数。
type RegistryStats struct {
	Created    int
	Joined     int
	Exited     int
	Reclaimed  int
	Denied     int
	Namespaces int
	Members    int
}

// RegistryState 是注册表的可持久化快照。
type RegistryState struct {
	Version    int
	Namespaces map[string]NamespaceRecord
	Stats      RegistryStats
}

// NamespaceOwnerRegistry 登记命名空间成员并校验 user 命名空间属主链。
type NamespaceOwnerRegistry struct {
	cfg        RegistryConfig
	maxMembers int

	mu         sync.Mutex
	namespaces map[NamespaceRef]*namespaceEntry
	stats      RegistryStats
}

type namespaceEntry struct {
	ref     NamespaceRef
	owner   NamespaceRef
	members map[int]struct{}
}

// NewNamespaceOwnerRegistry 按配置创建注册表。
func NewNamespaceOwnerRegistry(cfg RegistryConfig) *NamespaceOwnerRegistry {
	if cfg.MaxMembers <= 0 {
		cfg.MaxMembers = 64
	}
	return &NamespaceOwnerRegistry{
		cfg:        cfg,
		maxMembers: cfg.MaxMembers,
		namespaces: make(map[NamespaceRef]*namespaceEntry),
	}
}

// Create 登记一个命名空间。
func (r *NamespaceOwnerRegistry) Create(spec NamespaceSpec) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !validKind(spec.Ref.Kind) {
		return r.rejectLocked(ErrInvalidKind)
	}
	if spec.Ref.Inode == 0 {
		return r.rejectLocked(ErrInvalidInput)
	}
	if _, ok := r.namespaces[spec.Ref]; ok {
		return r.rejectLocked(ErrNamespaceExists)
	}

	if spec.Ref.Kind == NsUser {
		if spec.Owner != (NamespaceRef{}) {
			if spec.Owner.Kind != NsUser {
				return r.rejectLocked(ErrInvalidKind)
			}
			if _, ok := r.namespaces[spec.Owner]; !ok {
				return r.rejectLocked(ErrNoNamespace)
			}
		}
	} else {
		if spec.Owner.Kind != NsUser {
			return r.rejectLocked(ErrInvalidKind)
		}
		if _, ok := r.namespaces[spec.Owner]; !ok {
			return r.rejectLocked(ErrNoNamespace)
		}
	}

	r.namespaces[spec.Ref] = &namespaceEntry{
		ref:     spec.Ref,
		owner:   spec.Owner,
		members: make(map[int]struct{}),
	}
	r.stats.Created++
	return nil
}

// Join 把一个进程加入指定命名空间。
func (r *NamespaceOwnerRegistry) Join(ref NamespaceRef, caller Caller) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	target, ok := r.namespaces[ref]
	if !ok {
		return r.rejectLocked(ErrNoNamespace)
	}
	if caller.PID <= 0 {
		return r.rejectLocked(ErrInvalidInput)
	}
	if !caller.Capable {
		return r.rejectLocked(ErrPermission)
	}
	if caller.UserNS.Kind != NsUser {
		return r.rejectLocked(ErrNoNamespace)
	}
	if _, ok := r.namespaces[caller.UserNS]; !ok {
		return r.rejectLocked(ErrNoNamespace)
	}
	if !r.inOwnerChainLocked(target, caller.UserNS) {
		return r.rejectLocked(ErrNotOwner)
	}
	if _, ok := target.members[caller.PID]; ok {
		return nil
	}
	if len(target.members) >= r.maxMembers {
		return r.rejectLocked(ErrMemberLimit)
	}

	target.members[caller.PID] = struct{}{}
	r.stats.Joined++
	return nil
}

// Exit 把一个进程从指定命名空间移除。
func (r *NamespaceOwnerRegistry) Exit(ref NamespaceRef, pid int) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	target, ok := r.namespaces[ref]
	if !ok {
		return r.rejectLocked(ErrNoMember)
	}
	if _, ok := target.members[pid]; !ok {
		return r.rejectLocked(ErrNoMember)
	}

	delete(target.members, pid)
	r.stats.Exited++
	if len(target.members) == 0 {
		r.reclaimLocked(ref)
	}
	return nil
}

// Lookup 查询命名空间信息。
func (r *NamespaceOwnerRegistry) Lookup(ref NamespaceRef) (NamespaceInfo, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	target, ok := r.namespaces[ref]
	if !ok {
		return NamespaceInfo{}, false
	}
	return NamespaceInfo{
		Ref:     target.ref,
		Owner:   target.owner,
		Members: len(target.members),
	}, true
}

// Members 返回命名空间当前成员数。
func (r *NamespaceOwnerRegistry) Members(ref NamespaceRef) int {
	r.mu.Lock()
	defer r.mu.Unlock()

	target, ok := r.namespaces[ref]
	if !ok {
		return 0
	}
	return len(target.members)
}

// Count 返回指定类型的活动命名空间数。
func (r *NamespaceOwnerRegistry) Count(kind NsKind) int {
	r.mu.Lock()
	defer r.mu.Unlock()

	count := 0
	for ref := range r.namespaces {
		if ref.Kind == kind {
			count++
		}
	}
	return count
}

// Active 返回全部活动命名空间的成员总数。
func (r *NamespaceOwnerRegistry) Active() int {
	r.mu.Lock()
	defer r.mu.Unlock()

	total := 0
	for _, target := range r.namespaces {
		total += len(target.members)
	}
	return total
}

// Stats 返回创建、加入、退出与回收计数。
func (r *NamespaceOwnerRegistry) Stats() RegistryStats {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.statsLocked()
}

// Snapshot 导出命名空间表与计数。
func (r *NamespaceOwnerRegistry) Snapshot() (RegistryState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	state := RegistryState{
		Version:    1,
		Namespaces: make(map[string]NamespaceRecord, len(r.namespaces)),
		Stats:      r.statsLocked(),
	}
	for ref, target := range r.namespaces {
		members := make([]int, 0, len(target.members))
		for pid := range target.members {
			members = append(members, pid)
		}
		sort.Ints(members)
		state.Namespaces[namespaceKey(ref)] = NamespaceRecord{
			Ref:     ref,
			Owner:   target.owner,
			Members: members,
		}
	}
	return state, nil
}

// Restore 从快照恢复命名空间表与计数。
func (r *NamespaceOwnerRegistry) Restore(state RegistryState) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if state.Version != 1 {
		return ErrInvalidInput
	}
	if state.Stats.Created < 0 ||
		state.Stats.Joined < 0 ||
		state.Stats.Exited < 0 ||
		state.Stats.Reclaimed < 0 ||
		state.Stats.Denied < 0 {
		return ErrInvalidInput
	}

	namespaces := make(map[NamespaceRef]*namespaceEntry, len(state.Namespaces))
	keys := make([]string, 0, len(state.Namespaces))
	for key := range state.Namespaces {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	for _, key := range keys {
		record := state.Namespaces[key]
		ref := record.Ref
		if !validKind(ref.Kind) {
			return ErrInvalidKind
		}
		if ref.Inode == 0 {
			return ErrInvalidInput
		}
		if _, ok := namespaces[ref]; ok {
			return ErrNamespaceExists
		}

		members := make(map[int]struct{}, len(record.Members))
		for _, pid := range record.Members {
			if pid <= 0 {
				return ErrInvalidInput
			}
			if _, ok := members[pid]; ok {
				return ErrInvalidInput
			}
			members[pid] = struct{}{}
		}
		if len(members) > r.maxMembers {
			return ErrMemberLimit
		}

		if ref.Kind == NsUser {
			if record.Owner != (NamespaceRef{}) {
				if record.Owner.Kind != NsUser {
					return ErrInvalidKind
				}
				if record.Owner.Inode == 0 {
					return ErrInvalidInput
				}
			}
		} else {
			if record.Owner.Kind != NsUser {
				return ErrInvalidKind
			}
			if record.Owner.Inode == 0 {
				return ErrInvalidInput
			}
		}

		namespaces[ref] = &namespaceEntry{
			ref:     ref,
			owner:   record.Owner,
			members: members,
		}
	}

	for _, target := range namespaces {
		if target.ref.Kind != NsUser {
			continue
		}

		seen := make(map[NamespaceRef]struct{})
		cur := target
		for {
			if _, ok := seen[cur.ref]; ok {
				return ErrInvalidInput
			}
			seen[cur.ref] = struct{}{}

			if cur.owner == (NamespaceRef{}) {
				break
			}
			next, ok := namespaces[cur.owner]
			if !ok {
				break
			}
			cur = next
		}
	}

	stats := state.Stats
	stats.Namespaces = len(namespaces)
	stats.Members = 0
	for _, target := range namespaces {
		stats.Members += len(target.members)
	}

	r.namespaces = namespaces
	r.stats = stats
	return nil
}

func validKind(kind NsKind) bool {
	switch kind {
	case NsUser, NsPID, NsMnt, NsNet:
		return true
	default:
		return false
	}
}

func namespaceKey(ref NamespaceRef) string {
	return string(ref.Kind) + ":" + strconv.FormatUint(ref.Inode, 10)
}

func (r *NamespaceOwnerRegistry) rejectLocked(err error) error {
	r.stats.Denied++
	return err
}

func (r *NamespaceOwnerRegistry) statsLocked() RegistryStats {
	stats := r.stats
	stats.Namespaces = len(r.namespaces)
	stats.Members = 0
	for _, target := range r.namespaces {
		stats.Members += len(target.members)
	}
	return stats
}

func (r *NamespaceOwnerRegistry) inOwnerChainLocked(target *namespaceEntry, caller NamespaceRef) bool {
	if target.owner == caller {
		return true
	}
	if target.owner == (NamespaceRef{}) {
		return target.ref.Kind == NsUser && caller == target.ref
	}

	seen := make(map[NamespaceRef]struct{})
	owner := target.owner
	for owner != (NamespaceRef{}) {
		if owner == caller {
			return true
		}
		if _, ok := seen[owner]; ok {
			return false
		}
		seen[owner] = struct{}{}

		parent, ok := r.namespaces[owner]
		if !ok || parent.ref.Kind != NsUser {
			return false
		}
		owner = parent.owner
	}
	return false
}

func (r *NamespaceOwnerRegistry) reclaimLocked(ref NamespaceRef) {
	if _, ok := r.namespaces[ref]; !ok {
		return
	}

	delete(r.namespaces, ref)
	r.stats.Reclaimed++
	if ref.Kind != NsUser {
		return
	}

	children := make([]NamespaceRef, 0)
	for childRef, child := range r.namespaces {
		if childRef.Kind == NsUser && child.owner == ref && len(child.members) == 0 {
			children = append(children, childRef)
		}
	}
	for _, childRef := range children {
		if child, ok := r.namespaces[childRef]; ok && len(child.members) == 0 {
			r.reclaimLocked(childRef)
		}
	}
}
