package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidRoot 表示解压根不是绝对路径。
	ErrInvalidRoot = errors.New("invalid root")
	// ErrInvalidName 表示条目名不是根内相对路径。
	ErrInvalidName = errors.New("invalid entry name")
	// ErrInvalidEntry 表示条目类型或目标字段不合法。
	ErrInvalidEntry = errors.New("invalid entry")
	// ErrUnknownEntry 表示按名字查不到条目。
	ErrUnknownEntry = errors.New("unknown entry")
	// ErrEscape 表示链接目标落到了解压根之外。
	ErrEscape = errors.New("link escapes root")
	// ErrLinkCycle 表示符号链接沿引用回到自身。
	ErrLinkCycle = errors.New("link cycle")
	// ErrHardlinkTarget 表示硬链接指向目录或符号链接。
	ErrHardlinkTarget = errors.New("hardlink target not a regular file")
	// ErrHardlinkDangling 表示硬链接指向包内未声明的名字。
	ErrHardlinkDangling = errors.New("hardlink target missing")
	// ErrNameShadowed 表示被覆盖的同名条目仍被其他链接按名字引用。
	ErrNameShadowed = errors.New("entry name shadowed")
	// ErrStateMismatch 表示快照版本不受支持。
	ErrStateMismatch = errors.New("state version mismatch")
)

// EntryKind 是归档条目的类型。
type EntryKind int

const (
	// Dir 是目录。
	Dir EntryKind = iota
	// File 是普通文件。
	File
	// Symlink 是符号链接。
	Symlink
	// Hardlink 是硬链接。
	Hardlink
)

// String 返回条目类型的名字。
func (k EntryKind) String() string { return "" }

// Entry 是一条归档条目声明。
type Entry struct {
	Name   string
	Kind   EntryKind
	Target string
}

// PlannedEntry 是求解后的一项落盘计划。
type PlannedEntry struct {
	Name   string
	Kind   EntryKind
	Path   string
	Target string
}

// LinkError 携带出错的条目与相关链路。
type LinkError struct {
	Code  error
	Entry string
	Chain []string
}

// Error 返回出错的类别、条目与链路。
func (e *LinkError) Error() string { return "" }

// Unwrap 让 errors.Is 能匹配底层错误码。
func (e *LinkError) Unwrap() error { return e.Code }

// TopologyState 是可持久化的拓扑快照。
type TopologyState struct {
	Version int
	Root    string
	Entries []Entry
}

// TopologyStats 按类型统计条目声明次数。
type TopologyStats struct {
	Entries   int
	Dirs      int
	Files     int
	Symlinks  int
	Hardlinks int
}

// LinkTopology 在落盘前整体求解归档链接拓扑。
type LinkTopology struct{}

// NewTopology 创建以 root 为解压根的拓扑求解器。
func NewTopology(root string) *LinkTopology { return &LinkTopology{} }

// Add 声明一条归档条目。
func (t *LinkTopology) Add(e Entry) error { return errNotImplemented }

// Resolve 返回条目最终落到的绝对路径。
func (t *LinkTopology) Resolve(name string) (string, error) { return "", errNotImplemented }

// Plan 两阶段求解全部条目，失败时不返回任何计划项。
func (t *LinkTopology) Plan() ([]PlannedEntry, error) { return nil, errNotImplemented }

// Entries 按登记顺序返回去重后的条目名。
func (t *LinkTopology) Entries() []string { return nil }

// Stats 返回按类型统计的声明次数。
func (t *LinkTopology) Stats() TopologyStats { return TopologyStats{} }

// Snapshot 导出当前声明。
func (t *LinkTopology) Snapshot() (TopologyState, error) { return TopologyState{}, errNotImplemented }

// Restore 从快照恢复声明。
func (t *LinkTopology) Restore(state TopologyState) error { return errNotImplemented }

// Root 返回规范化后的解压根。
func (t *LinkTopology) Root() string { return "" }

// Count 返回声明条数。
func (t *LinkTopology) Count() int { return 0 }
