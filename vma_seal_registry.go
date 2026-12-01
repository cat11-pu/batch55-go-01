package task

import "errors"

const (
	// ProtRead 表示区间可读。
	ProtRead = 1 << 0
	// ProtWrite 表示区间可写。
	ProtWrite = 1 << 1
	// ProtExec 表示区间可执行。
	ProtExec = 1 << 2
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示快照版本或结构不符合约定。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidRange 表示区间起止不合法。
	ErrInvalidRange = errors.New("invalid range")
	// ErrOverlap 表示新映射与已有区间重叠。
	ErrOverlap = errors.New("range overlap")
	// ErrNoOverlap 表示请求的范围没有被完整映射。
	ErrNoOverlap = errors.New("no mapping")
	// ErrSealed 表示操作落在已封印的区间上。
	ErrSealed = errors.New("range sealed")
	// ErrSealMerge 表示合并跨越了封印与未封印的边界。
	ErrSealMerge = errors.New("seal merge rejected")
	// ErrIncompatible 表示待合并区间的保护位或来源不一致。
	ErrIncompatible = errors.New("incompatible regions")
)

// Region 描述一段虚拟内存区间。
type Region struct {
	Start  uintptr
	End    uintptr
	Prot   int
	Sealed bool
	Origin string
}

// RangeInfo 是一次范围查询的结论。
type RangeInfo struct {
	Start   uintptr
	End     uintptr
	Prot    int
	Sealed  bool
	Regions int
}

// SealStats 汇总区间与操作计数。
type SealStats struct {
	Maps      int
	Seals     int
	Unmaps    int
	Mprotects int
	Remaps    int
	Merges    int
	Rejects   int
	Regions   int
}

// SealSnapshot 是区间表的可持久化快照。
type SealSnapshot struct {
	Version int
	Regions []Region
}

// VmaSealRegistry 维护区间表与封印位。
type VmaSealRegistry struct{}

// NewVmaSealRegistry 创建一个空的区间表。
func NewVmaSealRegistry() *VmaSealRegistry {
	return &VmaSealRegistry{}
}

// Map 建立一段新的内存映射。
func (v *VmaSealRegistry) Map(start, end uintptr, prot int, origin string) error {
	return errNotImplemented
}

// Seal 对交集区间加封印，返回本次新封印的区间数。
func (v *VmaSealRegistry) Seal(start, end uintptr) (int, error) {
	return 0, errNotImplemented
}

// Query 查询一段范围是否被完整映射以及是否全部封印。
func (v *VmaSealRegistry) Query(start, end uintptr) (RangeInfo, bool) {
	return RangeInfo{}, false
}

// Unmap 解除一段未封印的映射。
func (v *VmaSealRegistry) Unmap(start, end uintptr) error {
	return errNotImplemented
}

// Mprotect 修改一段未封印区间的保护位。
func (v *VmaSealRegistry) Mprotect(start, end uintptr, prot int) error {
	return errNotImplemented
}

// Remap 用新的保护位与来源替换一段未封印区间。
func (v *VmaSealRegistry) Remap(start, end uintptr, prot int, origin string) error {
	return errNotImplemented
}

// Split 在地址处把所在区间一分为二，封印位随两段继承。
func (v *VmaSealRegistry) Split(addr uintptr) error {
	return errNotImplemented
}

// Merge 合并一段由连续区间完整覆盖的范围。
func (v *VmaSealRegistry) Merge(start, end uintptr) error {
	return errNotImplemented
}

// Fork 派生一个复制当前区间表的新实例。
func (v *VmaSealRegistry) Fork() *VmaSealRegistry {
	return nil
}

// Regions 按起始地址返回区间副本。
func (v *VmaSealRegistry) Regions() []Region {
	return nil
}

// Count 返回区间数量。
func (v *VmaSealRegistry) Count() int {
	return 0
}

// Stats 返回操作计数。
func (v *VmaSealRegistry) Stats() SealStats {
	return SealStats{}
}

// Snapshot 导出区间表。
func (v *VmaSealRegistry) Snapshot() SealSnapshot {
	return SealSnapshot{}
}

// Restore 从快照恢复状态。
func (v *VmaSealRegistry) Restore(snap SealSnapshot) error {
	return errNotImplemented
}
