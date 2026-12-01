package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	// ErrInvalidInput 表示参数为空或取值不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownProcess 表示进程没有登记。
	ErrUnknownProcess = errors.New("unknown process")
	// ErrProcessExists 表示同名进程已经登记。
	ErrProcessExists = errors.New("process exists")
	// ErrBadFD 表示编号不存在或描述已经销毁。
	ErrBadFD = errors.New("bad file descriptor")
	// ErrFDExists 表示编号已被占用。
	ErrFDExists = errors.New("file descriptor exists")
	// ErrHasChildren 表示进程仍有子进程，不能直接退出。
	ErrHasChildren = errors.New("process has children")
)

// ProcessSpec 是一条进程登记信息。
type ProcessSpec struct {
	Name   string
	Parent string
}

// FdEntry 是进程 fd 表中的一条记录。
type FdEntry struct {
	FD          int
	Desc        uint64
	CloseOnExec bool
}

// ExecPolicy 是执行点的编号范围。
type ExecPolicy struct {
	MinFD int
	MaxFD int
}

// ExecResult 是一次执行点的裁剪结果。
type ExecResult struct {
	Inherited []int
	Closed    []int
	Leaks     []int
}

// GraphStats 汇总描述与进程的操作计数。
type GraphStats struct {
	Opens          int
	Closes         int
	Forks          int
	Dups           int
	Execs          int
	Leaks          int
	Exits          int
	DescsCreated   int
	DescsDestroyed int
	Rejected       int
}

// DescState 是一个打开文件描述的可持久化状态。
type DescState struct {
	ID   uint64
	Name string
	Refs int
}

// ProcessState 是一个进程的可持久化状态。
type ProcessState struct {
	Name   string
	Parent string
	FDs    []FdEntry
}

// GraphState 是版本 1 的进程与描述快照。
type GraphState struct {
	Version   int
	NextDesc  uint64
	Processes []ProcessState
	Descs     []DescState
	Stats     GraphStats
}

// FdInheritanceGraph 维护进程树与按引用计数存活的描述。
type FdInheritanceGraph struct {
	mu        sync.Mutex
	nextDesc  uint64
	processes map[string]ProcessState
	descs     map[uint64]DescState
	stats     GraphStats
}

// NewFdInheritanceGraph 创建一个空的进程图。
func NewFdInheritanceGraph() *FdInheritanceGraph {
	return &FdInheritanceGraph{
		nextDesc:  1,
		processes: make(map[string]ProcessState),
		descs:     make(map[uint64]DescState),
	}
}

// AddProcess 登记一个进程。
func (g *FdInheritanceGraph) AddProcess(spec ProcessSpec) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if spec.Name == "" {
		g.stats.Rejected++
		return ErrInvalidInput
	}
	if _, ok := g.processes[spec.Name]; ok {
		g.stats.Rejected++
		return ErrProcessExists
	}
	if spec.Parent != "" {
		if _, ok := g.processes[spec.Parent]; !ok {
			g.stats.Rejected++
			return ErrUnknownProcess
		}
	}
	g.processes[spec.Name] = ProcessState{Name: spec.Name, Parent: spec.Parent}
	return nil
}

// Fork 复制父进程的 fd 表到子进程。
func (g *FdInheritanceGraph) Fork(parent string, child string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if child == "" {
		g.stats.Rejected++
		return ErrInvalidInput
	}
	p, ok := g.processes[parent]
	if !ok {
		g.stats.Rejected++
		return ErrUnknownProcess
	}
	if _, ok := g.processes[child]; ok {
		g.stats.Rejected++
		return ErrProcessExists
	}
	fds := make([]FdEntry, len(p.FDs))
	copy(fds, p.FDs)
	for _, e := range fds {
		g.addRef(e.Desc)
	}
	g.processes[child] = ProcessState{Name: child, Parent: parent, FDs: fds}
	g.stats.Forks++
	return nil
}

// OpenFd 新建描述并装到指定编号。
func (g *FdInheritanceGraph) OpenFd(proc string, fd int, name string) (uint64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if fd <= 0 || name == "" {
		g.stats.Rejected++
		return 0, ErrInvalidInput
	}
	p, ok := g.processes[proc]
	if !ok {
		g.stats.Rejected++
		return 0, ErrUnknownProcess
	}
	if findEntry(p.FDs, fd) >= 0 {
		g.stats.Rejected++
		return 0, ErrFDExists
	}
	id := g.nextDesc
	g.nextDesc++
	g.descs[id] = DescState{ID: id, Name: name, Refs: 1}
	p.FDs = append(p.FDs, FdEntry{FD: fd, Desc: id})
	g.processes[proc] = p
	g.stats.Opens++
	g.stats.DescsCreated++
	return id, nil
}

// CloseFd 释放进程的一份描述引用。
func (g *FdInheritanceGraph) CloseFd(proc string, fd int) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	p, ok := g.processes[proc]
	if !ok {
		g.stats.Rejected++
		return ErrUnknownProcess
	}
	i := findEntry(p.FDs, fd)
	if i < 0 {
		g.stats.Rejected++
		return ErrBadFD
	}
	g.releaseRef(p.FDs[i].Desc)
	p.FDs = append(p.FDs[:i], p.FDs[i+1:]...)
	g.processes[proc] = p
	g.stats.Closes++
	return nil
}

// Dup2 把 to 改指向 from 的描述。
func (g *FdInheritanceGraph) Dup2(proc string, from int, to int) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	p, ok := g.processes[proc]
	if !ok {
		g.stats.Rejected++
		return ErrUnknownProcess
	}
	fi := findEntry(p.FDs, from)
	if fi < 0 {
		g.stats.Rejected++
		return ErrBadFD
	}
	if from == to {
		return nil
	}
	desc := p.FDs[fi].Desc
	ti := findEntry(p.FDs, to)
	if ti >= 0 {
		g.releaseRef(p.FDs[ti].Desc)
		p.FDs[ti] = FdEntry{FD: to, Desc: desc}
	} else {
		p.FDs = append(p.FDs, FdEntry{FD: to, Desc: desc})
	}
	g.addRef(desc)
	g.processes[proc] = p
	g.stats.Dups++
	return nil
}

// MarkCloseOnExec 打开条目的关闭标记。
func (g *FdInheritanceGraph) MarkCloseOnExec(proc string, fd int) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	p, ok := g.processes[proc]
	if !ok {
		g.stats.Rejected++
		return ErrUnknownProcess
	}
	i := findEntry(p.FDs, fd)
	if i < 0 {
		g.stats.Rejected++
		return ErrBadFD
	}
	p.FDs[i].CloseOnExec = true
	g.processes[proc] = p
	return nil
}

// Exec 在执行点重算继承集合并关闭其余条目。
func (g *FdInheritanceGraph) Exec(proc string, policy ExecPolicy) (ExecResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if policy.MinFD < 0 || policy.MaxFD < policy.MinFD {
		g.stats.Rejected++
		return ExecResult{}, ErrInvalidInput
	}
	p, ok := g.processes[proc]
	if !ok {
		g.stats.Rejected++
		return ExecResult{}, ErrUnknownProcess
	}
	var kept []FdEntry
	var result ExecResult
	for _, e := range p.FDs {
		if !e.CloseOnExec && e.FD >= policy.MinFD && e.FD <= policy.MaxFD {
			kept = append(kept, e)
			result.Inherited = append(result.Inherited, e.FD)
			continue
		}
		g.releaseRef(e.Desc)
		result.Closed = append(result.Closed, e.FD)
		if !e.CloseOnExec {
			result.Leaks = append(result.Leaks, e.FD)
		}
	}
	sort.Ints(result.Inherited)
	sort.Ints(result.Closed)
	sort.Ints(result.Leaks)
	p.FDs = kept
	g.processes[proc] = p
	g.stats.Execs++
	g.stats.Leaks += len(result.Leaks)
	return result, nil
}

// Lookup 返回进程 fd 表中的条目。
func (g *FdInheritanceGraph) Lookup(proc string, fd int) (FdEntry, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	p, ok := g.processes[proc]
	if !ok {
		return FdEntry{}, false
	}
	if i := findEntry(p.FDs, fd); i >= 0 {
		return p.FDs[i], true
	}
	return FdEntry{}, false
}

// ReadFd 返回条目指向的描述编号。
func (g *FdInheritanceGraph) ReadFd(proc string, fd int) (uint64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	p, ok := g.processes[proc]
	if !ok {
		return 0, ErrBadFD
	}
	i := findEntry(p.FDs, fd)
	if i < 0 {
		return 0, ErrBadFD
	}
	d, ok := g.descs[p.FDs[i].Desc]
	if !ok || d.Refs <= 0 {
		return 0, ErrBadFD
	}
	return d.ID, nil
}

// DescriptionRefs 返回描述的引用数。
func (g *FdInheritanceGraph) DescriptionRefs(desc uint64) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	if d, ok := g.descs[desc]; ok {
		return d.Refs
	}
	return 0
}

// DescName 返回描述的名称。
func (g *FdInheritanceGraph) DescName(desc uint64) (string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if d, ok := g.descs[desc]; ok {
		return d.Name, true
	}
	return "", false
}

// Exit 释放进程持有的全部引用。
func (g *FdInheritanceGraph) Exit(proc string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	p, ok := g.processes[proc]
	if !ok {
		g.stats.Rejected++
		return ErrUnknownProcess
	}
	for _, other := range g.processes {
		if other.Parent == proc {
			g.stats.Rejected++
			return ErrHasChildren
		}
	}
	for _, e := range p.FDs {
		g.releaseRef(e.Desc)
	}
	delete(g.processes, proc)
	g.stats.Exits++
	return nil
}

// ProcessCount 返回当前进程数。
func (g *FdInheritanceGraph) ProcessCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.processes)
}

// DescCount 返回存活描述数。
func (g *FdInheritanceGraph) DescCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.descs)
}

// Stats 返回操作计数。
func (g *FdInheritanceGraph) Stats() GraphStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stats
}

// Snapshot 输出版本 1 的进程与描述快照。
func (g *FdInheritanceGraph) Snapshot() (GraphState, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	state := GraphState{
		Version:  1,
		NextDesc: g.nextDesc,
		Stats:    g.stats,
	}
	names := make([]string, 0, len(g.processes))
	for name := range g.processes {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		p := g.processes[name]
		fds := make([]FdEntry, len(p.FDs))
		copy(fds, p.FDs)
		sort.Slice(fds, func(i, j int) bool { return fds[i].FD < fds[j].FD })
		state.Processes = append(state.Processes, ProcessState{
			Name:   p.Name,
			Parent: p.Parent,
			FDs:    fds,
		})
	}
	ids := make([]uint64, 0, len(g.descs))
	for id := range g.descs {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		state.Descs = append(state.Descs, g.descs[id])
	}
	return state, nil
}

// Restore 从版本 1 的快照恢复。
func (g *FdInheritanceGraph) Restore(state GraphState) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if state.Version != 1 {
		g.stats.Rejected++
		return ErrInvalidInput
	}
	processes := make(map[string]ProcessState, len(state.Processes))
	for _, p := range state.Processes {
		fds := make([]FdEntry, len(p.FDs))
		copy(fds, p.FDs)
		processes[p.Name] = ProcessState{Name: p.Name, Parent: p.Parent, FDs: fds}
	}
	descs := make(map[uint64]DescState, len(state.Descs))
	for _, d := range state.Descs {
		descs[d.ID] = d
	}
	next := state.NextDesc
	if next == 0 {
		next = 1
	}
	g.nextDesc = next
	g.processes = processes
	g.descs = descs
	g.stats = state.Stats
	return nil
}

// findEntry 返回编号在 fd 表中的下标，不存在时返回 -1。
func findEntry(fds []FdEntry, fd int) int {
	for i, e := range fds {
		if e.FD == fd {
			return i
		}
	}
	return -1
}

// addRef 为描述增加一份引用，调用方必须持有锁。
func (g *FdInheritanceGraph) addRef(id uint64) {
	d, ok := g.descs[id]
	if !ok {
		return
	}
	d.Refs++
	g.descs[id] = d
}

// releaseRef 释放描述的一份引用，归零时销毁描述，调用方必须持有锁。
func (g *FdInheritanceGraph) releaseRef(id uint64) {
	d, ok := g.descs[id]
	if !ok {
		return
	}
	d.Refs--
	if d.Refs <= 0 {
		delete(g.descs, id)
		g.stats.DescsDestroyed++
		return
	}
	g.descs[id] = d
}
