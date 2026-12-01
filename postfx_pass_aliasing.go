package task

import (
	"container/heap"
	"errors"
	"sort"
	"strconv"
	"sync"
)

var (
	// ErrInvalidPass 表示趟的名字或资源声明不合法。
	ErrInvalidPass = errors.New("invalid pass")
	// ErrDuplicatePass 表示趟名重复。
	ErrDuplicatePass = errors.New("duplicate pass")
	// ErrUnknownPass 表示没有这个名字的趟。
	ErrUnknownPass = errors.New("unknown pass")
	// ErrInvalidResource 表示外部资源名称为空。
	ErrInvalidResource = errors.New("invalid resource")
	// ErrCycle 表示读写依赖里存在环。
	ErrCycle = errors.New("dependency cycle")
	// ErrInvalidSnapshot 表示快照版本或字段不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// PassDecl 是一趟后处理的读写声明。
type PassDecl struct {
	Name   string
	Reads  []string
	Writes []string
}

// Alias 是一个临时资源与它共用的物理目标。
type Alias struct {
	Resource string
	Target   string
}

// GraphStats 记录累计统计。
type GraphStats struct {
	Passes    int
	Resources int
	Compiles  int
	Cycles    int
	Aliased   int
}

// GraphSnapshot 是后处理图的完整快照。
type GraphSnapshot struct {
	Version  int
	Passes   []PassDecl
	External []string
	Order    []string
	Aliases  []Alias
	Stats    GraphStats
}

// PassGraph 保存趟列表与上一次成功编译的结果。
type PassGraph struct {
	mu       sync.Mutex
	passes   []PassDecl
	external map[string]bool
	order    []string
	aliases  []Alias
	stats    GraphStats
}

type nameHeap []string

type resourceInterval struct {
	name     string
	start    int
	end      int
	hasWrite bool
}

type physicalTarget struct {
	name    string
	lastEnd int
}

// NewPassGraph 构造一个空的后处理图。
func NewPassGraph() *PassGraph {
	return &PassGraph{external: make(map[string]bool)}
}

func validPass(pass PassDecl) bool {
	if pass.Name == "" || len(pass.Writes) == 0 {
		return false
	}
	for _, resource := range pass.Reads {
		if resource == "" {
			return false
		}
	}
	for _, resource := range pass.Writes {
		if resource == "" {
			return false
		}
	}
	return true
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	result := make([]string, len(values))
	copy(result, values)
	return result
}

func clonePass(pass PassDecl) PassDecl {
	return PassDecl{
		Name:   pass.Name,
		Reads:  cloneStrings(pass.Reads),
		Writes: cloneStrings(pass.Writes),
	}
}

func clonePasses(passes []PassDecl) []PassDecl {
	if passes == nil {
		return nil
	}
	result := make([]PassDecl, len(passes))
	for i, pass := range passes {
		result[i] = clonePass(pass)
	}
	return result
}

func cloneAliases(aliases []Alias) []Alias {
	if aliases == nil {
		return nil
	}
	result := make([]Alias, len(aliases))
	copy(result, aliases)
	return result
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func countResources(passes []PassDecl, external map[string]bool) int {
	seen := make(map[string]struct{})
	for _, pass := range passes {
		for _, resource := range pass.Reads {
			seen[resource] = struct{}{}
		}
		for _, resource := range pass.Writes {
			seen[resource] = struct{}{}
		}
	}
	for resource := range external {
		seen[resource] = struct{}{}
	}
	return len(seen)
}

func (h nameHeap) Len() int { return len(h) }

func (h nameHeap) Less(i, j int) bool { return h[i] < h[j] }

func (h nameHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }

func (h *nameHeap) Push(value any) {
	*h = append(*h, value.(string))
}

func (h *nameHeap) Pop() any {
	old := *h
	last := len(old) - 1
	value := old[last]
	*h = old[:last]
	return value
}

// AddPass 增加一趟后处理。
func (g *PassGraph) AddPass(pass PassDecl) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !validPass(pass) {
		return ErrInvalidPass
	}
	for _, existing := range g.passes {
		if existing.Name == pass.Name {
			return ErrDuplicatePass
		}
	}

	g.passes = append(g.passes, clonePass(pass))
	g.stats.Passes = len(g.passes)
	g.stats.Resources = countResources(g.passes, g.external)
	return nil
}

// RemovePass 删除一趟后处理。
func (g *PassGraph) RemovePass(name string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	index := -1
	for i, pass := range g.passes {
		if pass.Name == name {
			index = i
			break
		}
	}
	if index < 0 {
		return ErrUnknownPass
	}

	g.passes = append(g.passes[:index], g.passes[index+1:]...)
	g.stats.Passes = len(g.passes)
	g.stats.Resources = countResources(g.passes, g.external)
	return nil
}

// Passes 返回已登记的趟。
func (g *PassGraph) Passes() []PassDecl {
	g.mu.Lock()
	defer g.mu.Unlock()
	return clonePasses(g.passes)
}

// SetExternal 设置外部资源清单。
func (g *PassGraph) SetExternal(resources []string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	for _, resource := range resources {
		if resource == "" {
			return ErrInvalidResource
		}
	}

	external := make(map[string]bool, len(resources))
	for _, resource := range resources {
		external[resource] = true
	}
	g.external = external
	g.stats.Resources = countResources(g.passes, g.external)
	return nil
}

// External 返回排序后的外部资源清单。
func (g *PassGraph) External() []string {
	g.mu.Lock()
	defer g.mu.Unlock()

	result := make([]string, 0, len(g.external))
	for resource := range g.external {
		result = append(result, resource)
	}
	sort.Strings(result)
	return result
}

// Compile 重新排序并分配别名。
func (g *PassGraph) Compile() error {
	g.mu.Lock()
	defer g.mu.Unlock()

	order, err := compileOrder(g.passes)
	g.stats.Compiles++
	if err != nil {
		if errors.Is(err, ErrCycle) {
			g.stats.Cycles++
		}
		return err
	}

	aliases, aliased := allocateAliases(order, g.passes, g.external)

	g.order = order
	g.aliases = aliases
	g.stats.Passes = len(g.passes)
	g.stats.Resources = countResources(g.passes, g.external)
	g.stats.Aliased = aliased
	return nil
}

// ExecuteOrder 返回上一次成功编译的执行顺序。
func (g *PassGraph) ExecuteOrder() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return cloneStrings(g.order)
}

// Aliases 返回上一次成功编译的共享资源别名表。
func (g *PassGraph) Aliases() []Alias {
	g.mu.Lock()
	defer g.mu.Unlock()
	return cloneAliases(g.aliases)
}

// Stats 返回累计统计。
func (g *PassGraph) Stats() GraphStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stats
}

// Snapshot 返回后处理图的完整快照。
func (g *PassGraph) Snapshot() GraphSnapshot {
	g.mu.Lock()
	defer g.mu.Unlock()

	external := make([]string, 0, len(g.external))
	for resource := range g.external {
		external = append(external, resource)
	}
	sort.Strings(external)

	return GraphSnapshot{
		Version:  1,
		Passes:   clonePasses(g.passes),
		External: external,
		Order:    cloneStrings(g.order),
		Aliases:  cloneAliases(g.aliases),
		Stats:    g.stats,
	}
}

// Restore 用快照替换当前状态。
func (g *PassGraph) Restore(snap GraphSnapshot) error {
	if err := validateSnapshot(snap); err != nil {
		return err
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	external := make(map[string]bool, len(snap.External))
	for _, resource := range snap.External {
		external[resource] = true
	}

	g.passes = clonePasses(snap.Passes)
	g.external = external
	g.order = cloneStrings(snap.Order)
	g.aliases = cloneAliases(snap.Aliases)
	g.stats = snap.Stats
	return nil
}

// Reset 清空趟列表、外部资源与编译结果。
func (g *PassGraph) Reset() {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.passes = nil
	g.external = make(map[string]bool)
	g.order = nil
	g.aliases = nil
	g.stats = GraphStats{}
}

func compileOrder(passes []PassDecl) ([]string, error) {
	if len(passes) == 0 {
		return []string{}, nil
	}

	names := make([]string, 0, len(passes))
	for _, pass := range passes {
		names = append(names, pass.Name)
	}
	sort.Strings(names)

	dependents := make(map[string]map[string]struct{}, len(names))
	indegree := make(map[string]int, len(names))
	for _, name := range names {
		dependents[name] = make(map[string]struct{})
		indegree[name] = 0
	}

	writers := make(map[string][]string)
	readers := make(map[string][]string)
	for _, pass := range passes {
		for _, resource := range uniqueStrings(pass.Writes) {
			writers[resource] = append(writers[resource], pass.Name)
		}
		for _, resource := range uniqueStrings(pass.Reads) {
			readers[resource] = append(readers[resource], pass.Name)
		}
	}

	for resource, writerNames := range writers {
		sort.Strings(writerNames)
		readerNames := uniqueStrings(readers[resource])
		sort.Strings(readerNames)
		for _, writer := range writerNames {
			for _, reader := range readerNames {
				if writer == reader {
					continue
				}
				if _, exists := dependents[writer][reader]; exists {
					continue
				}
				dependents[writer][reader] = struct{}{}
				indegree[reader]++
			}
		}
	}

	ready := &nameHeap{}
	for _, name := range names {
		if indegree[name] == 0 {
			heap.Push(ready, name)
		}
	}

	order := make([]string, 0, len(names))
	for ready.Len() > 0 {
		name := heap.Pop(ready).(string)
		order = append(order, name)

		nextNames := make([]string, 0, len(dependents[name]))
		for next := range dependents[name] {
			nextNames = append(nextNames, next)
		}
		sort.Strings(nextNames)

		for _, next := range nextNames {
			indegree[next]--
			if indegree[next] == 0 {
				heap.Push(ready, next)
			}
		}
	}

	if len(order) != len(names) {
		return nil, ErrCycle
	}
	return order, nil
}

func allocateAliases(order []string, passes []PassDecl, external map[string]bool) ([]Alias, int) {
	if len(order) == 0 {
		return []Alias{}, 0
	}

	passByName := make(map[string]PassDecl, len(passes))
	for _, pass := range passes {
		passByName[pass.Name] = pass
	}

	lifetimes := make(map[string]*resourceInterval)
	for position, passName := range order {
		pass := passByName[passName]

		for _, resource := range pass.Writes {
			life := lifetimes[resource]
			if life == nil {
				life = &resourceInterval{name: resource, start: position, end: position}
				lifetimes[resource] = life
			}
			if position < life.start {
				life.start = position
			}
			if position > life.end {
				life.end = position
			}
			life.hasWrite = true
		}

		for _, resource := range pass.Reads {
			life := lifetimes[resource]
			if life == nil {
				life = &resourceInterval{name: resource, start: position, end: position}
				lifetimes[resource] = life
			}
			if position > life.end {
				life.end = position
			}
		}
	}

	candidates := make([]*resourceInterval, 0, len(lifetimes))
	for _, life := range lifetimes {
		if life.hasWrite && !external[life.name] {
			candidates = append(candidates, life)
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].start != candidates[j].start {
			return candidates[i].start < candidates[j].start
		}
		return candidates[i].name < candidates[j].name
	})

	targets := make([]physicalTarget, 0)
	members := make(map[string][]string)

	for _, life := range candidates {
		best := -1
		for i := range targets {
			if targets[i].lastEnd >= life.start {
				continue
			}
			if best == -1 || targets[i].lastEnd < targets[best].lastEnd {
				best = i
			}
		}

		if best == -1 {
			targetName := "physical-" + strconv.Itoa(len(targets)+1)
			targets = append(targets, physicalTarget{name: targetName, lastEnd: life.end})
			best = len(targets) - 1
		} else {
			targets[best].lastEnd = life.end
		}

		targetName := targets[best].name
		members[targetName] = append(members[targetName], life.name)
	}

	aliases := make([]Alias, 0)
	for targetName, resourceNames := range members {
		if len(resourceNames) < 2 {
			continue
		}
		for _, resource := range resourceNames {
			aliases = append(aliases, Alias{Resource: resource, Target: targetName})
		}
	}

	sort.Slice(aliases, func(i, j int) bool {
		if aliases[i].Resource != aliases[j].Resource {
			return aliases[i].Resource < aliases[j].Resource
		}
		return aliases[i].Target < aliases[j].Target
	})
	return aliases, len(aliases)
}

func validateSnapshot(snap GraphSnapshot) error {
	if snap.Version != 1 {
		return ErrInvalidSnapshot
	}

	passNames := make(map[string]struct{}, len(snap.Passes))
	for _, pass := range snap.Passes {
		if !validPass(pass) {
			return ErrInvalidSnapshot
		}
		if _, exists := passNames[pass.Name]; exists {
			return ErrInvalidSnapshot
		}
		passNames[pass.Name] = struct{}{}
	}

	external := make(map[string]bool, len(snap.External))
	for _, resource := range snap.External {
		if resource == "" {
			return ErrInvalidSnapshot
		}
		external[resource] = true
	}

	stats := snap.Stats
	if stats.Passes < 0 || stats.Resources < 0 || stats.Compiles < 0 || stats.Cycles < 0 || stats.Aliased < 0 {
		return ErrInvalidSnapshot
	}
	if stats.Passes != len(snap.Passes) {
		return ErrInvalidSnapshot
	}
	if stats.Resources != countResources(snap.Passes, external) {
		return ErrInvalidSnapshot
	}
	if stats.Cycles > stats.Compiles {
		return ErrInvalidSnapshot
	}
	if stats.Aliased != len(snap.Aliases) {
		return ErrInvalidSnapshot
	}

	orderNames := make(map[string]struct{}, len(snap.Order))
	for _, name := range snap.Order {
		if name == "" {
			return ErrInvalidSnapshot
		}
		if _, exists := orderNames[name]; exists {
			return ErrInvalidSnapshot
		}
		orderNames[name] = struct{}{}
	}

	aliasResources := make(map[string]struct{}, len(snap.Aliases))
	targetMembers := make(map[string][]string)
	for _, alias := range snap.Aliases {
		if alias.Resource == "" || alias.Target == "" {
			return ErrInvalidSnapshot
		}
		if _, exists := aliasResources[alias.Resource]; exists {
			return ErrInvalidSnapshot
		}
		aliasResources[alias.Resource] = struct{}{}
		if external[alias.Resource] {
			return ErrInvalidSnapshot
		}
		targetMembers[alias.Target] = append(targetMembers[alias.Target], alias.Resource)
	}

	for _, resources := range targetMembers {
		if len(resources) < 2 {
			return ErrInvalidSnapshot
		}
	}

	if len(snap.Order) == len(snap.Passes) && len(snap.Order) > 0 {
		for _, name := range snap.Order {
			if _, exists := passNames[name]; !exists {
				return ErrInvalidSnapshot
			}
		}
		if !orderSatisfiesDependencies(snap.Passes, snap.Order) {
			return ErrInvalidSnapshot
		}
		if !aliasLifetimesCompatible(snap.Passes, snap.Order, snap.Aliases) {
			return ErrInvalidSnapshot
		}
	}

	return nil
}

func orderSatisfiesDependencies(passes []PassDecl, order []string) bool {
	position := make(map[string]int, len(order))
	for i, name := range order {
		position[name] = i
	}

	writers := make(map[string][]string)
	readers := make(map[string][]string)
	for _, pass := range passes {
		for _, resource := range uniqueStrings(pass.Writes) {
			writers[resource] = append(writers[resource], pass.Name)
		}
		for _, resource := range uniqueStrings(pass.Reads) {
			readers[resource] = append(readers[resource], pass.Name)
		}
	}

	for resource, writerNames := range writers {
		for _, writer := range writerNames {
			for _, reader := range uniqueStrings(readers[resource]) {
				if writer == reader {
					continue
				}
				if position[writer] >= position[reader] {
					return false
				}
			}
		}
	}
	return true
}

func aliasLifetimesCompatible(passes []PassDecl, order []string, aliases []Alias) bool {
	passByName := make(map[string]PassDecl, len(passes))
	for _, pass := range passes {
		passByName[pass.Name] = pass
	}

	lifetimes := make(map[string]resourceInterval)
	for position, name := range order {
		pass := passByName[name]
		for _, resource := range pass.Writes {
			life, exists := lifetimes[resource]
			if !exists {
				life = resourceInterval{name: resource, start: position, end: position}
			}
			if position < life.start {
				life.start = position
			}
			if position > life.end {
				life.end = position
			}
			lifetimes[resource] = life
		}
		for _, resource := range pass.Reads {
			life, exists := lifetimes[resource]
			if !exists {
				life = resourceInterval{name: resource, start: position, end: position}
			}
			if position > life.end {
				life.end = position
			}
			lifetimes[resource] = life
		}
	}

	byTarget := make(map[string][]Alias)
	for _, alias := range aliases {
		byTarget[alias.Target] = append(byTarget[alias.Target], alias)
	}
	for _, group := range byTarget {
		for i := 0; i < len(group); i++ {
			first, exists := lifetimes[group[i].Resource]
			if !exists {
				continue
			}
			for j := i + 1; j < len(group); j++ {
				second, exists := lifetimes[group[j].Resource]
				if !exists {
					continue
				}
				if !(first.end < second.start || second.end < first.start) {
					return false
				}
			}
		}
	}
	return true
}
