package task

import (
	"errors"
	"sort"
	"sync"
)

const (
	// ProtRead 表示区间可读。
	ProtRead = 1 << 0
	// ProtWrite 表示区间可写。
	ProtWrite = 1 << 1
	// ProtExec 表示区间可执行。
	ProtExec = 1 << 2
)

var (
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
type VmaSealRegistry struct {
	mu      sync.RWMutex
	regions []Region
	stats   SealStats
}

// NewVmaSealRegistry 创建一个空的区间表。
func NewVmaSealRegistry() *VmaSealRegistry {
	return &VmaSealRegistry{regions: make([]Region, 0)}
}

// Map 建立一段新的内存映射。
func (v *VmaSealRegistry) Map(start, end uintptr, prot int, origin string) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	if start >= end {
		v.rejectLocked()
		return ErrInvalidRange
	}
	for _, r := range v.regions {
		if start < r.End && end > r.Start {
			v.rejectLocked()
			return ErrOverlap
		}
	}
	if origin == "" {
		origin = "anon"
	}

	region := Region{
		Start:  start,
		End:    end,
		Prot:   prot,
		Origin: origin,
	}
	index := sort.Search(len(v.regions), func(i int) bool {
		return v.regions[i].Start >= start
	})
	v.regions = append(v.regions, Region{})
	copy(v.regions[index+1:], v.regions[index:])
	v.regions[index] = region
	v.stats.Maps++
	return nil
}

// Seal 对交集区间加封印，返回本次新封印的区间数。
func (v *VmaSealRegistry) Seal(start, end uintptr) (int, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	if start >= end {
		v.rejectLocked()
		return 0, ErrInvalidRange
	}

	next := make([]Region, 0, len(v.regions)+2)
	changed := 0
	found := false
	for _, r := range v.regions {
		if r.End <= start || r.Start >= end {
			next = append(next, r)
			continue
		}
		found = true
		if r.Sealed {
			next = append(next, r)
			continue
		}

		lower := max(start, r.Start)
		upper := min(end, r.End)
		if r.Start < lower {
			left := r
			left.End = lower
			next = append(next, left)
		}
		middle := r
		middle.Start = lower
		middle.End = upper
		middle.Sealed = true
		next = append(next, middle)
		if upper < r.End {
			right := r
			right.Start = upper
			next = append(next, right)
		}
		changed++
	}

	if !found {
		v.rejectLocked()
		return 0, ErrNoOverlap
	}
	v.regions = next
	v.stats.Seals++
	return changed, nil
}

// Query 查询一段范围是否被完整映射以及是否全部封印。
func (v *VmaSealRegistry) Query(start, end uintptr) (RangeInfo, bool) {
	if start >= end {
		return RangeInfo{}, false
	}

	v.mu.RLock()
	defer v.mu.RUnlock()

	info := RangeInfo{
		Start:  start,
		End:    end,
		Sealed: true,
	}
	position := start
	for _, r := range v.regions {
		if r.End <= position {
			continue
		}
		if r.Start > position {
			return RangeInfo{}, false
		}
		info.Prot |= r.Prot
		if !r.Sealed {
			info.Sealed = false
		}
		info.Regions++
		if r.End >= end {
			return info, true
		}
		position = r.End
	}
	return RangeInfo{}, false
}

// Unmap 解除一段未封印的映射。
func (v *VmaSealRegistry) Unmap(start, end uintptr) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	if start >= end {
		v.rejectLocked()
		return ErrInvalidRange
	}
	covered, sealed := inspectCoverage(v.regions, start, end)
	if !covered {
		v.rejectLocked()
		return ErrNoOverlap
	}
	if sealed {
		v.rejectLocked()
		return ErrSealed
	}

	next := make([]Region, 0, len(v.regions)+1)
	for _, r := range v.regions {
		if r.End <= start || r.Start >= end {
			next = append(next, r)
			continue
		}
		if r.Start < start {
			left := r
			left.End = start
			next = append(next, left)
		}
		if r.End > end {
			right := r
			right.Start = end
			next = append(next, right)
		}
	}
	v.regions = next
	v.stats.Unmaps++
	return nil
}

// Mprotect 修改一段未封印区间的保护位。
func (v *VmaSealRegistry) Mprotect(start, end uintptr, prot int) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	if start >= end {
		v.rejectLocked()
		return ErrInvalidRange
	}
	covered, sealed := inspectCoverage(v.regions, start, end)
	if !covered {
		v.rejectLocked()
		return ErrNoOverlap
	}
	if sealed {
		v.rejectLocked()
		return ErrSealed
	}

	next := make([]Region, 0, len(v.regions)+2)
	for _, r := range v.regions {
		if r.End <= start || r.Start >= end {
			next = append(next, r)
			continue
		}
		if r.Start < start {
			left := r
			left.End = start
			next = append(next, left)
		}
		middle := r
		middle.Start = max(start, r.Start)
		middle.End = min(end, r.End)
		middle.Prot = prot
		next = append(next, middle)
		if r.End > end {
			right := r
			right.Start = end
			next = append(next, right)
		}
	}
	v.regions = next
	v.stats.Mprotects++
	return nil
}

// Remap 用新的保护位与来源替换一段未封印区间。
func (v *VmaSealRegistry) Remap(start, end uintptr, prot int, origin string) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	if start >= end {
		v.rejectLocked()
		return ErrInvalidRange
	}
	covered, sealed := inspectCoverage(v.regions, start, end)
	if !covered {
		v.rejectLocked()
		return ErrNoOverlap
	}
	if sealed {
		v.rejectLocked()
		return ErrSealed
	}
	if origin == "" {
		origin = "anon"
	}

	next := make([]Region, 0, len(v.regions)+2)
	inserted := false
	for _, r := range v.regions {
		if r.End <= start || r.Start >= end {
			next = append(next, r)
			continue
		}
		if !inserted {
			if r.Start < start {
				left := r
				left.End = start
				next = append(next, left)
			}
			next = append(next, Region{
				Start:  start,
				End:    end,
				Prot:   prot,
				Origin: origin,
			})
			inserted = true
		}
		if r.End > end {
			right := r
			right.Start = end
			next = append(next, right)
		}
	}
	v.regions = next
	v.stats.Remaps++
	return nil
}

// Split 在地址处把所在区间一分为二，封印位随两段继承。
func (v *VmaSealRegistry) Split(addr uintptr) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	for i, r := range v.regions {
		if r.Start >= addr {
			break
		}
		if addr >= r.End {
			continue
		}

		left := r
		left.End = addr
		right := r
		right.Start = addr

		next := make([]Region, 0, len(v.regions)+1)
		next = append(next, v.regions[:i]...)
		next = append(next, left, right)
		next = append(next, v.regions[i+1:]...)
		v.regions = next
		return nil
	}

	v.rejectLocked()
	return ErrNoOverlap
}

// Merge 合并一段由连续区间完整覆盖的范围。
func (v *VmaSealRegistry) Merge(start, end uintptr) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	if start >= end {
		v.rejectLocked()
		return ErrInvalidRange
	}
	covered, _ := inspectCoverage(v.regions, start, end)
	if !covered {
		v.rejectLocked()
		return ErrNoOverlap
	}

	work := cloneRegions(v.regions)
	work = splitRegionCopy(work, start)
	work = splitRegionCopy(work, end)

	first := -1
	last := -1
	for i, r := range work {
		if r.End <= start {
			continue
		}
		if r.Start >= end {
			break
		}
		if first == -1 {
			first = i
		}
		last = i
	}
	if first == -1 {
		v.rejectLocked()
		return ErrNoOverlap
	}

	reference := work[first]
	for i := first; i <= last; i++ {
		if work[i].Sealed != reference.Sealed {
			v.rejectLocked()
			return ErrSealMerge
		}
	}
	for i := first; i <= last; i++ {
		if work[i].Prot != reference.Prot || work[i].Origin != reference.Origin {
			v.rejectLocked()
			return ErrIncompatible
		}
	}

	merged := Region{
		Start:  start,
		End:    end,
		Prot:   reference.Prot,
		Sealed: reference.Sealed,
		Origin: reference.Origin,
	}
	next := make([]Region, 0, len(work)-(last-first))
	next = append(next, work[:first]...)
	next = append(next, merged)
	next = append(next, work[last+1:]...)
	v.regions = next
	v.stats.Merges++
	return nil
}

// Fork 派生一个复制当前区间表的新实例。
func (v *VmaSealRegistry) Fork() *VmaSealRegistry {
	v.mu.RLock()
	defer v.mu.RUnlock()

	return &VmaSealRegistry{
		regions: cloneRegions(v.regions),
	}
}

// Regions 按起始地址返回区间副本。
func (v *VmaSealRegistry) Regions() []Region {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return cloneRegions(v.regions)
}

// Count 返回区间数量。
func (v *VmaSealRegistry) Count() int {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return len(v.regions)
}

// Stats 返回操作计数。
func (v *VmaSealRegistry) Stats() SealStats {
	v.mu.RLock()
	defer v.mu.RUnlock()
	stats := v.stats
	stats.Regions = len(v.regions)
	return stats
}

// Snapshot 导出区间表。
func (v *VmaSealRegistry) Snapshot() SealSnapshot {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return SealSnapshot{
		Version: 1,
		Regions: cloneRegions(v.regions),
	}
}

// Restore 从快照恢复状态。
func (v *VmaSealRegistry) Restore(snap SealSnapshot) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	if snap.Version != 1 {
		v.rejectLocked()
		return ErrInvalidInput
	}

	regions := cloneRegions(snap.Regions)
	sort.Slice(regions, func(i, j int) bool {
		return regions[i].Start < regions[j].Start
	})
	for i, r := range regions {
		if r.Start >= r.End {
			v.rejectLocked()
			return ErrInvalidInput
		}
		if i > 0 && r.Start < regions[i-1].End {
			v.rejectLocked()
			return ErrInvalidInput
		}
	}

	v.regions = regions
	return nil
}

func (v *VmaSealRegistry) rejectLocked() {
	v.stats.Rejects++
}

func cloneRegions(regions []Region) []Region {
	cloned := make([]Region, len(regions))
	copy(cloned, regions)
	return cloned
}

func inspectCoverage(regions []Region, start, end uintptr) (bool, bool) {
	position := start
	sealed := false
	for _, r := range regions {
		if r.End <= position {
			continue
		}
		if r.Start > position {
			return false, sealed
		}
		if r.Sealed {
			sealed = true
		}
		if r.End >= end {
			return true, sealed
		}
		position = r.End
	}
	return false, sealed
}

func splitRegionCopy(regions []Region, addr uintptr) []Region {
	for i, r := range regions {
		if r.Start >= addr {
			break
		}
		if addr >= r.End {
			continue
		}

		left := r
		left.End = addr
		right := r
		right.Start = addr

		next := make([]Region, 0, len(regions)+1)
		next = append(next, regions[:i]...)
		next = append(next, left, right)
		next = append(next, regions[i+1:]...)
		return next
	}
	return regions
}
