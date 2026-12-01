package task

import (
	"container/heap"
	"errors"
	"strconv"
	"strings"
	"sync"
)

var (
	// ErrInvalidInput 表示快照版本或结构不符合约定。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidEntry 表示卷名或底层设备为空。
	ErrInvalidEntry = errors.New("invalid entry")
	// ErrDuplicateVolume 表示卷名重复。
	ErrDuplicateVolume = errors.New("duplicate volume")
	// ErrKeySourceConflict 表示密钥文件与 keyscript 同时出现。
	ErrKeySourceConflict = errors.New("key source conflict")
	// ErrUnknownOption 表示选项不受支持。
	ErrUnknownOption = errors.New("unknown option")
	// ErrDuplicateOption 表示同一选项出现两次。
	ErrDuplicateOption = errors.New("duplicate option")
	// ErrInvalidOption 表示选项取值不合法。
	ErrInvalidOption = errors.New("invalid option")
	// ErrCycle 表示卷之间的依赖成环。
	ErrCycle = errors.New("dependency cycle")
	// ErrUnknownVolume 表示卷名没有登记。
	ErrUnknownVolume = errors.New("unknown volume")
	// ErrUnlockFailed 表示不带 nofail 的卷解锁失败。
	ErrUnlockFailed = errors.New("unlock failed")
)

// Entry 是卷表里的一条原始记录。
type Entry struct {
	Name      string
	Device    string
	KeyFile   string
	KeyScript string
	Options   []string
}

// KeySource 是解析后的密钥来源。
type KeySource struct {
	Kind   string
	Path   string
	Size   int
	Offset int
}

// PlanStep 是解锁计划里的一步。
type PlanStep struct {
	Name      string
	Device    string
	DependsOn []string
	Source    KeySource
	Options   map[string]string
}

// UnlockPlan 是按依赖排序后的解锁计划。
type UnlockPlan struct {
	Steps []PlanStep
}

// RunResult 是一次解锁执行的结果。
type RunResult struct {
	Order    []string
	Statuses map[string]string
	Unlocked int
	Failed   int
	Skipped  int
}

// PlanState 是卷表的可持久化快照。
type PlanState struct {
	Version int
	Entries []Entry
}

// PlanStats 汇总登记与执行计数。
type PlanStats struct {
	Added      int
	Rejected   int
	Builds     int
	Cycles     int
	Executions int
	Unlocked   int
	Failed     int
	Skipped    int
}

// CrypttabPlan 维护卷表、密钥来源与解锁顺序。
type CrypttabPlan struct {
	mu      sync.Mutex
	entries []Entry
	stats   PlanStats
}

type parsedEntry struct {
	source  KeySource
	options map[string]string
}

type indexHeap []int

func (h indexHeap) Len() int           { return len(h) }
func (h indexHeap) Less(i, j int) bool { return h[i] < h[j] }
func (h indexHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }

func (h *indexHeap) Push(x any) {
	*h = append(*h, x.(int))
}

func (h *indexHeap) Pop() any {
	old := *h
	n := len(old)
	value := old[n-1]
	*h = old[:n-1]
	return value
}

// NewCrypttabPlan 创建一个空的卷表。
func NewCrypttabPlan() *CrypttabPlan {
	return &CrypttabPlan{entries: make([]Entry, 0)}
}

// Add 登记一条卷记录。
func (p *CrypttabPlan) Add(entry Entry) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if err := validateEntryShape(entry); err != nil {
		p.stats.Rejected++
		return err
	}
	for _, existing := range p.entries {
		if existing.Name == entry.Name {
			p.stats.Rejected++
			return ErrDuplicateVolume
		}
	}

	p.entries = append(p.entries, cloneEntry(entry))
	p.stats.Added++
	return nil
}

// Load 用一批记录整体替换卷表。
func (p *CrypttabPlan) Load(entries []Entry) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if err := validateEntryList(entries); err != nil {
		p.stats.Rejected++
		return err
	}

	p.entries = cloneEntries(entries)
	p.stats.Added += len(entries)
	return nil
}

// Entries 按登记顺序返回卷记录副本。
func (p *CrypttabPlan) Entries() []Entry {
	p.mu.Lock()
	defer p.mu.Unlock()

	return cloneEntries(p.entries)
}

// Validate 校验整张卷表的密钥来源与选项。
func (p *CrypttabPlan) Validate() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	return validateEntries(p.entries)
}

// ResolveKey 返回指定卷的密钥来源。
func (p *CrypttabPlan) ResolveKey(name string) (KeySource, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, entry := range p.entries {
		if entry.Name != name {
			continue
		}
		parsed, err := parseEntry(entry)
		if err != nil {
			return KeySource{}, err
		}
		return parsed.source, nil
	}

	return KeySource{}, ErrUnknownVolume
}

// Plan 生成按依赖排序的解锁计划。
func (p *CrypttabPlan) Plan() (UnlockPlan, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	plan, err := p.buildPlanLocked()
	if err != nil {
		if errors.Is(err, ErrCycle) {
			p.stats.Cycles++
		}
		return UnlockPlan{}, err
	}

	p.stats.Builds++
	return plan, nil
}

// Order 返回计划中的卷名顺序。
func (p *CrypttabPlan) Order() ([]string, error) {
	plan, err := p.Plan()
	if err != nil {
		return nil, err
	}

	order := make([]string, len(plan.Steps))
	for i, step := range plan.Steps {
		order[i] = step.Name
	}
	return order, nil
}

// Dependents 返回直接依赖指定卷的卷名。
func (p *CrypttabPlan) Dependents(name string) ([]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	found := false
	for _, entry := range p.entries {
		if entry.Name == name {
			found = true
			break
		}
	}
	if !found {
		return nil, ErrUnknownVolume
	}

	dependents := make([]string, 0)
	for _, entry := range p.entries {
		dependency, ok := mapperVolume(entry.Device)
		if ok && dependency == name {
			dependents = append(dependents, entry.Name)
		}
	}
	return dependents, nil
}

// Execute 按计划顺序执行解锁回调。
func (p *CrypttabPlan) Execute(simulate func(PlanStep) error) (RunResult, error) {
	p.mu.Lock()
	plan, err := p.buildPlanLocked()
	if err != nil {
		if errors.Is(err, ErrCycle) {
			p.stats.Cycles++
		}
		p.mu.Unlock()
		return RunResult{}, err
	}
	p.stats.Executions++
	p.mu.Unlock()

	return p.executePlan(plan, simulate)
}

// Snapshot 导出版本 1 的卷表。
func (p *CrypttabPlan) Snapshot() (PlanState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	return PlanState{
		Version: 1,
		Entries: cloneEntries(p.entries),
	}, nil
}

// Restore 从快照恢复卷表。
func (p *CrypttabPlan) Restore(state PlanState) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if state.Version != 1 {
		p.stats.Rejected++
		return ErrInvalidInput
	}
	if err := validateEntryList(state.Entries); err != nil {
		p.stats.Rejected++
		return ErrInvalidInput
	}

	p.entries = cloneEntries(state.Entries)
	return nil
}

// Stats 返回登记与执行计数。
func (p *CrypttabPlan) Stats() PlanStats {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.stats
}

func (p *CrypttabPlan) buildPlanLocked() (UnlockPlan, error) {
	parsed := make([]parsedEntry, len(p.entries))
	for i, entry := range p.entries {
		value, err := parseEntry(entry)
		if err != nil {
			return UnlockPlan{}, err
		}
		parsed[i] = value
	}

	count := len(p.entries)
	positions := make(map[string]int, count)
	for i, entry := range p.entries {
		positions[entry.Name] = i
	}

	dependencies := make([][]int, count)
	dependents := make([][]int, count)
	indegree := make([]int, count)
	for i, entry := range p.entries {
		name, ok := mapperVolume(entry.Device)
		if !ok {
			continue
		}
		dependency, ok := positions[name]
		if !ok {
			continue
		}

		dependencies[i] = append(dependencies[i], dependency)
		dependents[dependency] = append(dependents[dependency], i)
		indegree[i]++
	}

	ready := &indexHeap{}
	heap.Init(ready)
	for i, degree := range indegree {
		if degree == 0 {
			heap.Push(ready, i)
		}
	}

	order := make([]int, 0, count)
	for ready.Len() > 0 {
		current := heap.Pop(ready).(int)
		order = append(order, current)
		for _, dependent := range dependents[current] {
			indegree[dependent]--
			if indegree[dependent] == 0 {
				heap.Push(ready, dependent)
			}
		}
	}
	if len(order) != count {
		return UnlockPlan{}, ErrCycle
	}

	steps := make([]PlanStep, 0, count)
	for _, index := range order {
		entry := p.entries[index]
		dependsOn := make([]string, 0, len(dependencies[index]))
		for _, dependency := range dependencies[index] {
			dependsOn = append(dependsOn, p.entries[dependency].Name)
		}

		steps = append(steps, PlanStep{
			Name:      entry.Name,
			Device:    entry.Device,
			DependsOn: dependsOn,
			Source:    parsed[index].source,
			Options:   cloneOptions(parsed[index].options),
		})
	}

	return UnlockPlan{Steps: steps}, nil
}

func (p *CrypttabPlan) executePlan(plan UnlockPlan, simulate func(PlanStep) error) (RunResult, error) {
	result := RunResult{
		Order:    make([]string, 0, len(plan.Steps)),
		Statuses: make(map[string]string, len(plan.Steps)),
	}
	for _, step := range plan.Steps {
		result.Order = append(result.Order, step.Name)
	}

	for i, step := range plan.Steps {
		skipped := false
		for _, dependency := range step.DependsOn {
			if result.Statuses[dependency] != "unlocked" {
				skipped = true
				break
			}
		}
		if skipped {
			result.Statuses[step.Name] = "skipped"
			result.Skipped++
			continue
		}

		_, nofail := step.Options["nofail"]
		var err error
		if simulate != nil {
			err = simulate(step)
		}
		if err == nil {
			result.Statuses[step.Name] = "unlocked"
			result.Unlocked++
			continue
		}

		result.Statuses[step.Name] = "failed"
		result.Failed++
		if nofail {
			continue
		}

		for _, remaining := range plan.Steps[i+1:] {
			result.Statuses[remaining.Name] = "skipped"
			result.Skipped++
		}
		p.addRunStats(result)
		return result, ErrUnlockFailed
	}

	p.addRunStats(result)
	return result, nil
}

func (p *CrypttabPlan) addRunStats(result RunResult) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.stats.Unlocked += result.Unlocked
	p.stats.Failed += result.Failed
	p.stats.Skipped += result.Skipped
}

func validateEntryList(entries []Entry) error {
	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		if err := validateEntryShape(entry); err != nil {
			return err
		}
		if _, exists := seen[entry.Name]; exists {
			return ErrDuplicateVolume
		}
		seen[entry.Name] = struct{}{}
	}
	return nil
}

func validateEntryShape(entry Entry) error {
	if strings.TrimSpace(entry.Name) == "" || strings.TrimSpace(entry.Device) == "" {
		return ErrInvalidEntry
	}
	return nil
}

func validateEntries(entries []Entry) error {
	for _, entry := range entries {
		if _, err := parseEntry(entry); err != nil {
			return err
		}
	}
	return nil
}

func parseEntry(entry Entry) (parsedEntry, error) {
	if entry.KeyFile != "" && entry.KeyScript != "" {
		return parsedEntry{}, ErrKeySourceConflict
	}

	options, size, offset, err := parseOptions(entry)
	if err != nil {
		return parsedEntry{}, err
	}

	source := KeySource{Size: size, Offset: offset}
	switch {
	case entry.KeyFile != "":
		source.Kind = "keyfile"
		source.Path = entry.KeyFile
	case entry.KeyScript != "":
		source.Kind = "keyscript"
		source.Path = entry.KeyScript
	default:
		source.Kind = "prompt"
	}

	return parsedEntry{source: source, options: options}, nil
}

func parseOptions(entry Entry) (map[string]string, int, int, error) {
	options := make(map[string]string)
	size := 0
	offset := 0
	hasSize := false
	hasOffset := false

	for _, raw := range entry.Options {
		for _, token := range splitOptionTokens(raw) {
			token = strings.TrimSpace(token)
			if token == "" {
				return nil, 0, 0, ErrInvalidOption
			}

			name, value, hasValue := strings.Cut(token, "=")
			name = strings.ToLower(strings.TrimSpace(name))
			value = strings.TrimSpace(value)
			if name == "" {
				return nil, 0, 0, ErrInvalidOption
			}
			if _, exists := options[name]; exists {
				return nil, 0, 0, ErrDuplicateOption
			}

			switch name {
			case "luks", "discard", "nofail", "readonly":
				if hasValue {
					return nil, 0, 0, ErrInvalidOption
				}
				options[name] = ""
			case "header":
				if !hasValue || value == "" {
					return nil, 0, 0, ErrInvalidOption
				}
				options[name] = value
			case "keyfile-size":
				if !hasValue || value == "" {
					return nil, 0, 0, ErrInvalidOption
				}
				parsed, err := strconv.Atoi(value)
				if err != nil || parsed <= 0 {
					return nil, 0, 0, ErrInvalidOption
				}
				size = parsed
				hasSize = true
				options[name] = value
			case "keyfile-offset":
				if !hasValue || value == "" {
					return nil, 0, 0, ErrInvalidOption
				}
				parsed, err := strconv.Atoi(value)
				if err != nil || parsed < 0 {
					return nil, 0, 0, ErrInvalidOption
				}
				offset = parsed
				hasOffset = true
				options[name] = value
			default:
				return nil, 0, 0, ErrUnknownOption
			}
		}
	}

	if (hasSize || hasOffset) && entry.KeyFile == "" {
		return nil, 0, 0, ErrInvalidOption
	}
	return options, size, offset, nil
}

func splitOptionTokens(raw string) []string {
	if !strings.Contains(raw, ",") {
		return []string{raw}
	}
	return strings.Split(raw, ",")
}

func mapperVolume(device string) (string, bool) {
	const prefix = "/dev/mapper/"
	if !strings.HasPrefix(device, prefix) {
		return "", false
	}
	name := strings.TrimPrefix(device, prefix)
	if name == "" {
		return "", false
	}
	return name, true
}

func cloneEntries(entries []Entry) []Entry {
	if entries == nil {
		return make([]Entry, 0)
	}
	cloned := make([]Entry, len(entries))
	for i, entry := range entries {
		cloned[i] = cloneEntry(entry)
	}
	return cloned
}

func cloneEntry(entry Entry) Entry {
	entry.Options = cloneStrings(entry.Options)
	return entry
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func cloneOptions(options map[string]string) map[string]string {
	cloned := make(map[string]string, len(options))
	for name, value := range options {
		cloned[name] = value
	}
	return cloned
}
